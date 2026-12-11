package jobs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/sources/achat"
	"github.com/sdd-harness/sdd-harness/internal/sources/owa"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestRunConnectorTriggerIngest_OWACreatesProposalOnly(t *testing.T) {
	owaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":          "owa-42",
			"subject":     "Release Checklist",
			"from":        "teamlead@corp.local",
			"received_at": "2026-12-10T11:00:00Z",
			"body_html":   "<p>Please review <b>checkpoint</b>.</p>",
		})
	}))
	defer owaSrv.Close()

	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	rt := &ConnectorRuntime{
		OWA: owa.ServerConfig{BaseURL: owaSrv.URL, Token: "secret-owa-tok"},
	}

	summary, err := RunConnectorTriggerIngest(context.Background(), repo, scanner, rt, contracts.ConnectorIngestTrigger{
		Kind:      contracts.ConnectorKindOWA,
		TargetIDs: []string{"owa-42"},
		MaxItems:  5,
		ActorID:   "maintainer-1",
	})
	if err != nil {
		t.Fatalf("RunConnectorTriggerIngest: %v", err)
	}
	if summary.ProposalsCreated != 1 || summary.BlockedSecrets != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	proposals, err := repo.ListProposals(context.Background(), "")
	if err != nil {
		t.Fatalf("ListProposals: %v", err)
	}
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	if !strings.Contains(proposals[0].Title, "Release Checklist") {
		t.Fatalf("unexpected proposal title: %q", proposals[0].Title)
	}
}

func TestRunConnectorTriggerIngest_AChatBlocksSecretAndMasksPII(t *testing.T) {
	secretVal := "ghp_" + "abcdef1234567890abcdef1234567890abcd"
	achatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"messages": []map[string]any{
				{
					"id":      "m-secret",
					"chat_id": "chat-1",
					"sender":  "dev",
					"sent_at": "2026-12-10T11:01:00Z",
					"body":    "leaked key " + secretVal,
				},
				{
					"id":      "m-pii",
					"chat_id": "chat-1",
					"sender":  "dev",
					"sent_at": "2026-12-10T11:02:00Z",
					"body":    "contact user.name@company.ru or +7 999 123-45-67",
				},
			},
		})
	}))
	defer achatSrv.Close()

	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	rt := &ConnectorRuntime{
		AChat: achat.ServerConfig{BaseURL: achatSrv.URL, BotToken: "bot-tok"},
	}

	summary, err := RunConnectorTriggerIngest(context.Background(), repo, scanner, rt, contracts.ConnectorIngestTrigger{
		Kind:      contracts.ConnectorKindAChat,
		TargetIDs: []string{"chat-1"},
		MaxItems:  10,
	})
	if err != nil {
		t.Fatalf("RunConnectorTriggerIngest: %v", err)
	}
	if summary.BlockedSecrets != 1 || summary.ProposalsCreated != 1 {
		t.Fatalf("expected 1 blocked secret and 1 proposal, got %+v", summary)
	}

	proposals, err := repo.ListProposals(context.Background(), "")
	if err != nil {
		t.Fatalf("ListProposals: %v", err)
	}
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	if strings.Contains(proposals[0].BodyText, "user.name@company.ru") {
		t.Fatalf("expected email PII to be masked, got: %s", proposals[0].BodyText)
	}

	audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	foundDeny := false
	for _, a := range audits {
		if a.HookEvent == "connector.ingest" && a.Decision == "deny" {
			foundDeny = true
			if strings.Contains(a.Reason, secretVal) {
				t.Fatalf("raw secret leaked into audit reason")
			}
		}
	}
	if !foundDeny {
		t.Fatalf("expected connector.ingest deny audit event")
	}
}

func TestRunConnectorTriggerIngest_FailClosedWhenScannerNil(t *testing.T) {
	repo := store.NewMemoryStore()
	rt := &ConnectorRuntime{
		OWA: owa.ServerConfig{BaseURL: "http://127.0.0.1:1"},
	}
	_, err := RunConnectorTriggerIngest(context.Background(), repo, nil, rt, contracts.ConnectorIngestTrigger{
		Kind:      contracts.ConnectorKindOWA,
		TargetIDs: []string{"m-1"},
	})
	if err == nil {
		t.Fatal("expected fail-closed error when scanner is nil")
	}
}

func TestSendConnectorNotificationArgs_RiverDedupOpts(t *testing.T) {
	opts := (SendConnectorNotificationArgs{}).InsertOpts()
	if !opts.UniqueOpts.ByArgs || opts.UniqueOpts.ByPeriod <= 0 {
		t.Fatalf("expected River UniqueOpts ByArgs with positive period, got %+v", opts.UniqueOpts)
	}
}

func TestRunConnectorTriggerIngest_SanitizesTitlePIIAndBlocksTitleSecret(t *testing.T) {
	secretVal := "ghp_" + "abcdef1234567890abcdef1234567890abcd"
	owaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/messages/owa-pii":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          "owa-pii",
				"subject":     "Call bob@corp.example at +7 999 555-44-33",
				"from":        "sender@corp.local",
				"received_at": "2026-12-10T11:00:00Z",
				"body_html":   "<p>Clean body</p>",
			})
		case "/api/v1/messages/owa-secret":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          "owa-secret",
				"subject":     "Leaked token " + secretVal,
				"from":        "sender@corp.local",
				"received_at": "2026-12-10T11:05:00Z",
				"body_html":   "<p>Clean body without secrets</p>",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer owaSrv.Close()

	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	rt := &ConnectorRuntime{
		OWA: owa.ServerConfig{BaseURL: owaSrv.URL, Token: "tok"},
	}

	summary, err := RunConnectorTriggerIngest(context.Background(), repo, scanner, rt, contracts.ConnectorIngestTrigger{
		Kind:      contracts.ConnectorKindOWA,
		TargetIDs: []string{"owa-pii", "owa-secret"},
		MaxItems:  10,
		ActorID:   "maintainer-1",
	})
	if err != nil {
		t.Fatalf("RunConnectorTriggerIngest: %v", err)
	}
	if summary.ProposalsCreated != 1 || summary.BlockedSecrets != 1 {
		t.Fatalf("expected 1 proposal and 1 blocked secret, got %+v", summary)
	}

	proposals, err := repo.ListProposals(context.Background(), "")
	if err != nil {
		t.Fatalf("ListProposals: %v", err)
	}
	if len(proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(proposals))
	}
	if strings.Contains(proposals[0].Title, "bob@corp.example") || strings.Contains(proposals[0].Title, "555-44-33") {
		t.Fatalf("raw PII leaked into proposal title: %q", proposals[0].Title)
	}
	if !strings.Contains(proposals[0].Title, "[REDACTED:EMAIL]") || !strings.Contains(proposals[0].Title, "[REDACTED:PHONE]") {
		t.Fatalf("expected PII placeholders in proposal title, got %q", proposals[0].Title)
	}

	audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	foundDeny := false
	for _, a := range audits {
		if a.HookEvent == "connector.ingest" && a.Decision == "deny" {
			foundDeny = true
			if strings.Contains(a.Reason, secretVal) {
				t.Fatalf("raw secret leaked into audit reason")
			}
		}
	}
	if !foundDeny {
		t.Fatalf("expected connector.ingest deny audit event for secret title")
	}
}
