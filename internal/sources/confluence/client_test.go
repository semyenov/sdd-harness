package confluence

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type recordingPublisher struct {
	writes []string
	titles []string
}

func (*recordingPublisher) Health(context.Context) error { return nil }
func (p *recordingPublisher) PutResource(_ context.Context, uri, title, body string, _ map[string]any) error {
	p.writes = append(p.writes, uri+"\n"+body)
	p.titles = append(p.titles, title)
	return nil
}

func TestSyncPagesRedactsBlocksAndPreservesSnapshotOnOutage(t *testing.T) {
	ctx := context.Background()
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" || r.URL.Query().Get("expand") != "body.view,body.storage,version,space" {
			t.Errorf("unexpected request headers or query: %v %v", r.Header, r.URL.Query())
		}
		if fail {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/rest/api/content/1":
			fmt.Fprint(w, `{"id":"1","title":"Guide","space":{"key":"DOC"},"version":{"number":3},"body":{"view":{"value":"<p>Contact user@example.com</p>"}},"_links":{"webui":"/pages/1"}}`)
		case "/rest/api/content/2":
			fmt.Fprint(w, `{"id":"2","title":"Private","space":{"key":"DOC"},"version":{"number":1},"body":{"view":{"value":"<pre>-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA...\n-----END RSA PRIVATE KEY-----</pre>"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "source-1", Name: "wiki"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	pub := &recordingPublisher{}
	cfg := Config{BaseURL: srv.URL, PAT: "test-token", PageIDs: []string{"1", "2"}}
	summary, err := Sync(ctx, repo, pub, scanner, "source-1", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SyncedPages != 1 || summary.BlockedSecret != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	materials, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(materials) != 1 {
		t.Fatalf("materials: %+v, %v", materials, err)
	}
	m := materials[0]
	if m.ExternalKey != "confluence:DOC:1" || m.SourceVersion != "3" || m.VikingURI != "viking://resources/confluence/DOC/1.md" || m.Provenance["url"] != srv.URL+"/pages/1" {
		t.Fatalf("unexpected material: %+v", m)
	}
	if strings.Contains(m.BodyText, "user@example.com") || !strings.Contains(m.BodyText, "[REDACTED:EMAIL]") {
		t.Fatalf("body not redacted: %q", m.BodyText)
	}
	if len(pub.writes) < 2 || strings.Contains(pub.writes[0], "user@example.com") {
		t.Fatalf("unexpected publications: %v", pub.writes)
	}
	hasOverview := false
	for _, w := range pub.writes {
		if strings.Contains(w, "viking://resources/confluence/DOC/.overview.md") {
			hasOverview = true
			break
		}
	}
	if !hasOverview {
		t.Fatalf("expected confluence directory overview to be published, got: %v", pub.writes)
	}
	initialWrites := len(pub.writes)
	audits := repo.AuditEvents()
	if len(audits) != 1 || audits[0].Decision != "deny" || audits[0].FilePath != "confluence:DOC:2" {
		t.Fatalf("unexpected audit: %+v", audits)
	}
	events, err := repo.ListEventsSince(ctx, 0, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events: %+v, %v", events, err)
	}
	if _, err := Sync(ctx, repo, pub, scanner, "source-1", cfg); err != nil {
		t.Fatal(err)
	}
	if len(pub.writes) != initialWrites {
		t.Fatalf("unchanged page republished: %v", pub.writes)
	}
	events, _ = repo.ListEventsSince(ctx, 0, 10)
	if len(events) != 1 {
		t.Fatalf("unchanged page emitted event: %+v", events)
	}
	fail = true
	if _, err := Sync(ctx, repo, pub, scanner, "source-1", cfg); err == nil {
		t.Fatal("expected outage error")
	}
	materials, err = repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(materials) != 1 || materials[0].BodyText != m.BodyText || materials[0].Revision != m.Revision {
		t.Fatalf("snapshot changed on outage: %+v, %v", materials, err)
	}
	source, err := repo.GetSourceByName(ctx, "wiki")
	if err != nil || !strings.Contains(source.LastError, "HTTP 503") {
		t.Fatalf("source error not recorded: %+v, %v", source, err)
	}
}

func TestSyncSanitizesTitlePIIAndBlocksTitleSecret(t *testing.T) {
	ctx := context.Background()
	secretTitle := "Release token bearer " + "abcdefghijklmnopqrstuvwxyz0123456789"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/content/10":
			fmt.Fprint(w, `{"id":"10","title":"Runbook alice@corp.example +7 999 123-45-67","space":{"key":"OPS"},"version":{"number":1},"body":{"view":{"value":"<p>Clean body</p>"}},"_links":{"webui":"/pages/10"}}`)
		case "/rest/api/content/11":
			fmt.Fprintf(w, `{"id":"11","title":%q,"space":{"key":"OPS"},"version":{"number":1},"body":{"view":{"value":"<p>Clean body</p>"}},"_links":{"webui":"/pages/11"}}`, secretTitle)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-title", Name: "wiki-title"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	pub := &recordingPublisher{}
	summary, err := Sync(ctx, repo, pub, scanner, "src-title", Config{
		BaseURL: srv.URL,
		PAT:     "test-token",
		PageIDs: []string{"10", "11"},
	})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if summary.SyncedPages != 1 || summary.BlockedSecret != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	materials, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(materials) != 1 {
		t.Fatalf("materials: %+v, err=%v", materials, err)
	}
	if strings.Contains(materials[0].Title, "alice@corp.example") || strings.Contains(materials[0].Title, "999") {
		t.Fatalf("raw PII leaked into material title: %q", materials[0].Title)
	}
	if !strings.Contains(materials[0].Title, "[REDACTED:EMAIL]") || !strings.Contains(materials[0].Title, "[REDACTED:PHONE]") {
		t.Fatalf("expected PII placeholders in material title, got: %q", materials[0].Title)
	}

	events, err := repo.ListEventsSince(ctx, 0, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events: %+v, err=%v", events, err)
	}
	if strings.Contains(events[0].Summary, "alice@corp.example") || strings.Contains(events[0].Summary, "999") {
		t.Fatalf("raw PII leaked into event summary: %q", events[0].Summary)
	}

	for _, title := range pub.titles {
		if strings.Contains(title, "alice@corp.example") || strings.Contains(title, "999") {
			t.Fatalf("raw PII leaked into published title: %q", title)
		}
	}
	for _, w := range pub.writes {
		if strings.Contains(w, "alice@corp.example") || strings.Contains(w, "999") {
			t.Fatalf("raw PII leaked into published body/overview: %q", w)
		}
	}

	audits := repo.AuditEvents()
	if len(audits) != 1 || audits[0].Decision != "deny" || audits[0].FilePath != "confluence:OPS:11" {
		t.Fatalf("expected deny audit for secret title page, got %+v", audits)
	}
	if strings.Contains(audits[0].Reason, secretTitle) {
		t.Fatalf("raw secret title leaked into audit reason: %q", audits[0].Reason)
	}
}
