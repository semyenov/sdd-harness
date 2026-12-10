package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestDispatcher_RiskLevelRoutingL0ToL3(t *testing.T) {
	var achatHits atomic.Int32
	var owaHits atomic.Int32

	achatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		achatHits.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["web_url"] == "" {
			t.Errorf("expected web_url in achat payload")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer achatSrv.Close()

	owaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		owaHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer owaSrv.Close()

	achatN, err := NewAChatNotifier(AChatConfig{WebhookURL: achatSrv.URL, ChatID: "team-chat"})
	if err != nil {
		t.Fatalf("NewAChatNotifier: %v", err)
	}
	owaN, err := NewOWANotifier(OWAConfig{EndpointURL: owaSrv.URL, Recipients: []string{"lead@example.com"}})
	if err != nil {
		t.Fatalf("NewOWANotifier: %v", err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	repo := store.NewMemoryStore()
	d := &Dispatcher{Scanner: scanner, Repo: repo, AChat: achatN, OWA: owaN}

	ctx := context.Background()
	for _, ev := range []contracts.NotificationEvent{
		{GateLevel: "L0", EntityID: "p0", Title: "Routine", Summary: "L0 routine", WebURL: "/pages/p0"},
		{GateLevel: "L1", EntityID: "p1", Title: "Notice", Summary: "L1 notice", WebURL: "/pages/p1"},
		{GateLevel: "L2", EntityID: "p2", Title: "Checkpoint", Summary: "L2 checkpoint", WebURL: "/pages/p2"},
		{GateLevel: "L3", EntityID: "p3", Title: "Release Gate", Summary: "L3 formal approval", WebURL: "/pages/p3"},
	} {
		if err := d.Dispatch(ctx, ev); err != nil {
			t.Fatalf("Dispatch(%s): %v", ev.GateLevel, err)
		}
	}

	if got := achatHits.Load(); got != 3 {
		t.Fatalf("expected 3 A-Chat notifications (L1, L2, L3), got %d", got)
	}
	if got := owaHits.Load(); got != 1 {
		t.Fatalf("expected 1 OWA notification (L3 only), got %d", got)
	}
}

func TestDispatcher_FailClosedBlocksSecretOutbound(t *testing.T) {
	var achatHits atomic.Int32
	achatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		achatHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer achatSrv.Close()

	achatN, err := NewAChatNotifier(AChatConfig{WebhookURL: achatSrv.URL, ChatID: "team-chat"})
	if err != nil {
		t.Fatalf("NewAChatNotifier: %v", err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	repo := store.NewMemoryStore()
	d := &Dispatcher{Scanner: scanner, Repo: repo, AChat: achatN}

	secretVal := "ghp_" + "1234567890abcdef1234567890abcdef1234"
	err = d.Dispatch(context.Background(), contracts.NotificationEvent{
		GateLevel: "L2",
		EntityID:  "page-secret",
		Title:     "Leak check",
		Summary:   "token=" + secretVal,
		WebURL:    "/pages/page-secret",
	})
	if !errors.Is(err, ErrSecretBlocked) {
		t.Fatalf("expected ErrSecretBlocked, got %v", err)
	}
	if achatHits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests on secret block, got %d", achatHits.Load())
	}

	audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	foundDeny := false
	for _, a := range audits {
		if a.HookEvent == "connector.notify" && a.Decision == "deny" {
			foundDeny = true
			if strings.Contains(a.Reason, secretVal) {
				t.Fatalf("raw secret leaked into audit reason: %q", a.Reason)
			}
		}
	}
	if !foundDeny {
		t.Fatalf("expected connector.notify deny audit event, got %+v", audits)
	}
}
