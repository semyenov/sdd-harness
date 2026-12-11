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

func TestDispatcher_FailClosedPerFieldAndScannerState(t *testing.T) {
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	makeDispatcher := func(t *testing.T, sc *security.Scanner) (*Dispatcher, *store.MemoryStore, *atomic.Int32) {
		t.Helper()
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(srv.Close)

		achatN, err := NewAChatNotifier(AChatConfig{WebhookURL: srv.URL, ChatID: "team-chat"})
		if err != nil {
			t.Fatalf("NewAChatNotifier: %v", err)
		}
		repo := store.NewMemoryStore()
		return &Dispatcher{Scanner: sc, Repo: repo, AChat: achatN}, repo, &hits
	}

	t.Run("blocks secret past rune 500 in Summary", func(t *testing.T) {
		d, repo, hits := makeDispatcher(t, scanner)
		secretVal := "Sup3r!P@ss#2026$"
		longSummary := strings.Repeat("a", maxSummaryRunes+25) + " password=" + secretVal
		err := d.Dispatch(context.Background(), contracts.NotificationEvent{
			GateLevel: "L2",
			EntityID:  "page-long-secret",
			Title:     "Long summary",
			Summary:   longSummary,
			WebURL:    "https://hub.internal/pages/p-long",
		})
		if !errors.Is(err, ErrSecretBlocked) {
			t.Fatalf("expected ErrSecretBlocked for secret past 500 runes, got %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("expected 0 HTTP hits, got %d", hits.Load())
		}
		_, blocked := d.Stats(contracts.ConnectorKindAChat)
		if blocked != 1 {
			t.Fatalf("expected blocked=1, got %d", blocked)
		}
		audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
		if err != nil {
			t.Fatalf("ListAuditEvents: %v", err)
		}
		if len(audits) == 0 || audits[0].Decision != "deny" {
			t.Fatalf("expected deny audit event, got %+v", audits)
		}
		if strings.Contains(audits[0].Reason, secretVal) {
			t.Fatalf("raw secret leaked in audit reason: %q", audits[0].Reason)
		}
	})

	t.Run("blocks secret in EntityID without leaking it into audit_events", func(t *testing.T) {
		d, repo, hits := makeDispatcher(t, scanner)
		secretVal := "s3cr3tPass"
		rawEntityID := "postgres://admin:" + secretVal + "@db.internal:5432/ctx"
		err := d.Dispatch(context.Background(), contracts.NotificationEvent{
			GateLevel: "L2",
			EntityID:  rawEntityID,
			Title:     "Clean title",
			Summary:   "Clean summary",
			WebURL:    "https://hub.internal/pages/p-1",
		})
		if !errors.Is(err, ErrSecretBlocked) {
			t.Fatalf("expected ErrSecretBlocked for secret in EntityID, got %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("expected 0 HTTP hits, got %d", hits.Load())
		}
		audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
		if err != nil {
			t.Fatalf("ListAuditEvents: %v", err)
		}
		if len(audits) == 0 || audits[0].Decision != "deny" {
			t.Fatalf("expected deny audit event, got %+v", audits)
		}
		if audits[0].SessionID != "[REDACTED:ENTITY_ID]" || audits[0].FilePath != "[REDACTED:ENTITY_ID]" {
			t.Fatalf("expected redacted EntityID in audit event, got session=%q path=%q", audits[0].SessionID, audits[0].FilePath)
		}
		if strings.Contains(audits[0].SessionID+audits[0].FilePath+audits[0].Reason, secretVal) {
			t.Fatalf("raw secret leaked in audit event: %+v", audits[0])
		}
	})

	t.Run("blocks secret in WebURL", func(t *testing.T) {
		d, repo, hits := makeDispatcher(t, scanner)
		cred := "tok_1234567890"
		err := d.Dispatch(context.Background(), contracts.NotificationEvent{
			GateLevel: "L2",
			EntityID:  "page-url-secret",
			Title:     "Clean title",
			Summary:   "Clean summary",
			WebURL:    "https://user:" + cred + "@hub.internal/pages/p-url",
		})
		if !errors.Is(err, ErrSecretBlocked) {
			t.Fatalf("expected ErrSecretBlocked for secret in WebURL, got %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("expected 0 HTTP hits, got %d", hits.Load())
		}
		_, blocked := d.Stats(contracts.ConnectorKindAChat)
		if blocked != 1 {
			t.Fatalf("expected blocked=1 for secret in WebURL, got %d", blocked)
		}
		audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
		if err != nil {
			t.Fatalf("ListAuditEvents: %v", err)
		}
		if len(audits) == 0 || audits[0].Decision != "deny" {
			t.Fatalf("expected deny audit event for WebURL secret, got %+v", audits)
		}
		if strings.Contains(audits[0].Reason+audits[0].SessionID+audits[0].FilePath, cred) {
			t.Fatalf("raw WebURL credential leaked into audit event: %+v", audits[0])
		}
	})

	t.Run("blocks secret in Title", func(t *testing.T) {
		d, repo, hits := makeDispatcher(t, scanner)
		secretVal := "Sup3r!P@ss#2026$"
		err := d.Dispatch(context.Background(), contracts.NotificationEvent{
			GateLevel: "L2",
			EntityID:  "page-title-secret",
			Title:     "Alert password=" + secretVal,
			Summary:   "Clean summary",
			WebURL:    "https://hub.internal/pages/p-title",
		})
		if !errors.Is(err, ErrSecretBlocked) {
			t.Fatalf("expected ErrSecretBlocked for secret in Title, got %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("expected 0 HTTP hits, got %d", hits.Load())
		}
		_, blocked := d.Stats(contracts.ConnectorKindAChat)
		if blocked != 1 {
			t.Fatalf("expected blocked=1 for secret in Title, got %d", blocked)
		}
		audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
		if err != nil {
			t.Fatalf("ListAuditEvents: %v", err)
		}
		if len(audits) == 0 || audits[0].Decision != "deny" {
			t.Fatalf("expected deny audit event for Title secret, got %+v", audits)
		}
		if strings.Contains(audits[0].Reason+audits[0].SessionID+audits[0].FilePath, secretVal) {
			t.Fatalf("raw Title secret leaked into audit event: %+v", audits[0])
		}
	})

	t.Run("redacts EntityID PII in deny audit event when Summary triggers secret block", func(t *testing.T) {
		d, repo, hits := makeDispatcher(t, scanner)
		rawEmail := "alice@example.com"
		err := d.Dispatch(context.Background(), contracts.NotificationEvent{
			GateLevel: "L2",
			EntityID:  "page:" + rawEmail,
			Title:     "Clean title",
			Summary:   "password=Sup3r!P@ss#2026$",
			WebURL:    "https://hub.internal/pages/p-pii-deny",
		})
		if !errors.Is(err, ErrSecretBlocked) {
			t.Fatalf("expected ErrSecretBlocked, got %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("expected 0 HTTP hits, got %d", hits.Load())
		}
		_, blocked := d.Stats(contracts.ConnectorKindAChat)
		if blocked != 1 {
			t.Fatalf("expected blocked=1, got %d", blocked)
		}
		audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
		if err != nil {
			t.Fatalf("ListAuditEvents: %v", err)
		}
		if len(audits) == 0 || audits[0].Decision != "deny" {
			t.Fatalf("expected deny audit event, got %+v", audits)
		}
		if audits[0].SessionID != "page:[REDACTED:EMAIL]" || audits[0].FilePath != "page:[REDACTED:EMAIL]" {
			t.Fatalf("expected PII-redacted safeEntityID in deny audit event, got session=%q path=%q", audits[0].SessionID, audits[0].FilePath)
		}
		if strings.Contains(audits[0].SessionID+audits[0].FilePath+audits[0].Reason, rawEmail) {
			t.Fatalf("raw EntityID email leaked into deny audit event: %+v", audits[0])
		}
	})

	for _, scCase := range []struct {
		name string
		sc   *security.Scanner
	}{
		{name: "nil scanner", sc: nil},
		{name: "uninitialized scanner", sc: &security.Scanner{}},
	} {
		t.Run("fails closed on "+scCase.name+" without leaking EntityID PII", func(t *testing.T) {
			d, repo, hits := makeDispatcher(t, scCase.sc)
			rawEmail := "alice@example.com"
			err := d.Dispatch(context.Background(), contracts.NotificationEvent{
				GateLevel: "L2",
				EntityID:  "page-" + rawEmail,
				Title:     "Clean title",
				Summary:   "Clean summary",
				WebURL:    "https://hub.internal/pages/p-2",
			})
			if !errors.Is(err, ErrSecretBlocked) {
				t.Fatalf("expected ErrSecretBlocked on %s, got %v", scCase.name, err)
			}
			if hits.Load() != 0 {
				t.Fatalf("expected 0 HTTP hits, got %d", hits.Load())
			}
			_, blocked := d.Stats(contracts.ConnectorKindAChat)
			if blocked != 1 {
				t.Fatalf("expected blocked=1 on %s, got %d", scCase.name, blocked)
			}
			audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
			if err != nil {
				t.Fatalf("ListAuditEvents: %v", err)
			}
			if len(audits) == 0 || audits[0].Decision != "deny" {
				t.Fatalf("expected deny audit event, got %+v", audits)
			}
			if strings.Contains(audits[0].SessionID+audits[0].FilePath+audits[0].Reason, rawEmail) {
				t.Fatalf("raw PII leaked into audit event on %s: %+v", scCase.name, audits[0])
			}
			if audits[0].SessionID != "[REDACTED:ENTITY_ID]" || audits[0].FilePath != "[REDACTED:ENTITY_ID]" {
				t.Fatalf("expected redacted EntityID placeholder on %s, got %+v", scCase.name, audits[0])
			}
		})
	}
}

func TestDispatcher_MultilineAndPerFieldPIIRedaction(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	achatN, err := NewAChatNotifier(AChatConfig{WebhookURL: srv.URL, ChatID: "team-chat"})
	if err != nil {
		t.Fatalf("NewAChatNotifier: %v", err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	repo := store.NewMemoryStore()
	d := &Dispatcher{Scanner: scanner, Repo: repo, AChat: achatN}

	wantURL := "https://hub.internal/pages/p-42"
	longTail := strings.Repeat("x", maxSummaryRunes)
	err = d.Dispatch(context.Background(), contracts.NotificationEvent{
		GateLevel: "L2",
		EntityID:  "page:owner@example.com",
		Title:     "Line 1 for bob@example.org\nLine 2 тел +7 (999) 123-45-67",
		Summary:   "Первая строка ИНН 7707083893\nВторая строка СНИЛС 123-456-789-01\n" + longTail,
		WebURL:    wantURL,
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	if gotBody["web_url"] != wantURL {
		t.Fatalf("web_url corrupted by multiline fields: got %q, want %q", gotBody["web_url"], wantURL)
	}

	gotTitle, _ := gotBody["title"].(string)
	if !strings.Contains(gotTitle, "[REDACTED:EMAIL]") || !strings.Contains(gotTitle, "[REDACTED:PHONE]") {
		t.Fatalf("expected PII redacted in title, got %q", gotTitle)
	}
	if strings.Contains(gotTitle, "bob@example.org") || strings.Contains(gotTitle, "123-45-67") {
		t.Fatalf("raw PII leaked in title: %q", gotTitle)
	}

	gotSummary, _ := gotBody["summary"].(string)
	if !strings.Contains(gotSummary, "[REDACTED:INN]") || !strings.Contains(gotSummary, "[REDACTED:SNILS]") {
		t.Fatalf("expected PII redacted in summary, got %q", gotSummary)
	}
	if strings.Contains(gotSummary, "7707083893") || strings.Contains(gotSummary, "123-456-789-01") {
		t.Fatalf("raw PII leaked in summary: %q", gotSummary)
	}
	if !strings.HasSuffix(gotSummary, "...") || len([]rune(gotSummary)) > maxSummaryRunes+3 {
		t.Fatalf("expected summary truncated to %d runes + ellipsis after sanitization, got len=%d", maxSummaryRunes, len([]rune(gotSummary)))
	}

	gotEntityID, _ := gotBody["entity_id"].(string)
	if gotEntityID != "page:[REDACTED:EMAIL]" {
		t.Fatalf("expected redacted entity_id, got %q", gotEntityID)
	}

	audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	if len(audits) == 0 || audits[0].Decision != "allow" {
		t.Fatalf("expected allow audit event, got %+v", audits)
	}
	if audits[0].SessionID != "page:[REDACTED:EMAIL]" || audits[0].FilePath != "page:[REDACTED:EMAIL]" {
		t.Fatalf("expected redacted EntityID in allow audit event, got %+v", audits[0])
	}
	if strings.Contains(audits[0].SessionID+audits[0].FilePath, "owner@example.com") {
		t.Fatalf("raw PII leaked into allow audit event: %+v", audits[0])
	}
}

func TestSDD101Wave3_NotifyCanonicalWebURLAndFailClosedValidation(t *testing.T) {
	var hits atomic.Int32
	var lastWebURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		lastWebURL, _ = body["web_url"].(string)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	achatN, err := NewAChatNotifier(AChatConfig{WebhookURL: srv.URL, ChatID: "team-chat"})
	if err != nil {
		t.Fatalf("NewAChatNotifier: %v", err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	repo := store.NewMemoryStore()
	d := &Dispatcher{Scanner: scanner, Repo: repo, AChat: achatN}
	ctx := context.Background()

	// 1. Valid canonical relative and absolute URLs succeed.
	for _, goodURL := range []string{
		"/payments/pages/page-123",
		"https://ctx.internal/payments/pages/page-123",
	} {
		if err := d.Dispatch(ctx, contracts.NotificationEvent{
			GateLevel: "L2",
			EntityID:  "page-123",
			Title:     "Checkpoint",
			Summary:   "Review plan",
			WebURL:    goodURL,
		}); err != nil {
			t.Fatalf("Dispatch(%q) unexpected error: %v", goodURL, err)
		}
		if lastWebURL != goodURL {
			t.Fatalf("sent web_url = %q, want %q", lastWebURL, goodURL)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 valid dispatches, got %d", hits.Load())
	}

	// 2. Dangerous/malformed WebURL values fail closed with ErrInvalidWebURL, 0 extra HTTP sends, and no raw URL in audit.
	badURLs := []string{
		"javascript:alert(1)",
		"//evil.example/phish",
		"ftp://files.internal/x",
		"https://user@ctx.internal/pages/1",
		"/pages/../secret",
		"https://ctx.internal/pages/1\r\nX-Test: 1",
	}
	for _, bad := range badURLs {
		before := hits.Load()
		err := d.Dispatch(ctx, contracts.NotificationEvent{
			GateLevel: "L2",
			EntityID:  "page-bad",
			Title:     "Checkpoint",
			Summary:   "Review plan",
			WebURL:    bad,
		})
		if !errors.Is(err, ErrInvalidWebURL) {
			t.Fatalf("Dispatch(%q) err = %v, want ErrInvalidWebURL", bad, err)
		}
		if hits.Load() != before {
			t.Fatalf("Dispatch(%q) unexpectedly sent HTTP request", bad)
		}
	}
	// URL with embedded credentials is also blocked fail-closed (either by secret scanner or URL validator).
	if err := d.Dispatch(ctx, contracts.NotificationEvent{
		GateLevel: "L2",
		EntityID:  "page-cred",
		Title:     "Checkpoint",
		Summary:   "Review plan",
		WebURL:    "https://user:mycredval" + "@" + "ctx.internal/pages/1",
	}); !errors.Is(err, ErrSecretBlocked) && !errors.Is(err, ErrInvalidWebURL) {
		t.Fatalf("expected credentials URL to be blocked fail-closed, got %v", err)
	}

	audits, err := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 20})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	denyFound := false
	for _, a := range audits {
		if a.HookEvent == "connector.notify" && a.Decision == "deny" {
			denyFound = true
			if strings.Contains(a.Reason, "javascript:") || strings.Contains(a.Reason, "evil.example") || strings.Contains(a.Reason, "mycredval") {
				t.Fatalf("raw invalid URL leaked into audit reason: %q", a.Reason)
			}
		}
	}
	if !denyFound {
		t.Fatalf("expected connector.notify deny audit event for invalid WebURL")
	}
}
