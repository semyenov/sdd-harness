package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type stubSemanticOV struct {
	hits  []openviking.SemanticHit
	err   error
	delay time.Duration
	calls atomic.Int32
}

func (s *stubSemanticOV) Health(context.Context) error { return nil }
func (s *stubSemanticOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}

func (s *stubSemanticOV) FindScoped(ctx context.Context, _ string, _ openviking.FindOptions) ([]openviking.SemanticHit, error) {
	s.calls.Add(1)
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if s.err != nil {
		return nil, s.err
	}
	return s.hits, nil
}

func setupSemanticSearchTestServer(t *testing.T, ov openviking.Publisher) (*httptest.Server, *store.MemoryStore, string) {
	t.Helper()
	mem := store.NewMemoryStore()
	ctx := context.Background()
	actor := store.Actor{
		ID:        "user-semantic",
		Name:      "Semantic Tester",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-semantic"),
		Active:    true,
	}
	if err := mem.UpsertActor(ctx, actor); err != nil {
		t.Fatalf("upsert actor: %v", err)
	}
	if _, _, err := mem.UpsertSpec(ctx, "secret-scanning", "Secret Scanning Spec", "Fail-closed secret scanning rules for all uploads.", ""); err != nil {
		t.Fatalf("upsert spec: %v", err)
	}
	if _, _, err := mem.UpsertSpec(ctx, "auth-flow", "Authentication Flow", "Session cookie and bearer token authentication.", ""); err != nil {
		t.Fatalf("upsert spec: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    mem,
		OV:      ov,
		Scanner: scanner,
		Version: "test",
	})
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, mem, "tok-semantic"
}

func doUISearchRequest(t *testing.T, ts *httptest.Server, token, rawQuery string) (*http.Response, UISearchBody) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/ui/search"+rawQuery, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()
	var body UISearchBody
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
	}
	return resp, body
}

func TestUISearchHybridSemanticAndDeduplication(t *testing.T) {
	ov := &stubSemanticOV{
		hits: []openviking.SemanticHit{
			// Duplicate of exact spec match (/specs/secret-scanning) - must be deduplicated.
			{
				URI:      "viking://resources/specs/secret-scanning/spec.md",
				Score:    0.95,
				Abstract: "Fail-closed secret scanning rules.",
			},
			// Distinct semantic spec hit - must appear in semantic group.
			{
				URI:      "viking://resources/specs/auth-flow/spec.md",
				Score:    0.88,
				Abstract: "Session cookie and bearer token authentication.",
			},
			// Out-of-scope URI - must be filtered out.
			{
				URI:      "viking://private/internal-notes.md",
				Score:    0.99,
				Abstract: "Private note that must not leak.",
			},
		},
	}
	ts, _, token := setupSemanticSearchTestServer(t, ov)

	resp, body := doUISearchRequest(t, ts, token, "?q=secret+scanning")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if body.Degraded {
		t.Fatalf("expected degraded=false, got true (warnings=%v)", body.Warnings)
	}
	if ov.calls.Load() != 1 {
		t.Fatalf("expected 1 OpenViking call, got %d", ov.calls.Load())
	}

	var exactSpecs, semanticItems []UISearchItem
	for _, g := range body.Groups {
		switch g.Key {
		case "specs":
			exactSpecs = g.Items
		case "semantic":
			semanticItems = g.Items
		}
	}
	if len(exactSpecs) != 1 || exactSpecs[0].ID != "secret-scanning" || exactSpecs[0].MatchType != "exact" {
		t.Fatalf("unexpected exact specs: %+v", exactSpecs)
	}
	if len(semanticItems) != 1 {
		t.Fatalf("expected 1 deduplicated & scoped semantic item, got %+v", semanticItems)
	}
	got := semanticItems[0]
	if got.ID != "auth-flow" || got.Href != "/specs/auth-flow" || got.MatchType != "semantic" || got.URI != "viking://resources/specs/auth-flow/spec.md" {
		t.Fatalf("unexpected semantic item: %+v", got)
	}
	if got.Score != 0.88 || got.Subtitle == "" {
		t.Fatalf("expected score and subtitle on semantic item, got %+v", got)
	}
}

func TestUISearchSemanticTimeoutFallback(t *testing.T) {
	ov := &stubSemanticOV{
		delay: 2 * time.Second,
	}
	ts, _, token := setupSemanticSearchTestServer(t, ov)

	start := time.Now()
	resp, body := doUISearchRequest(t, ts, token, "?q=secret+scanning")
	elapsed := time.Since(start)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on timeout fallback, got %d", resp.StatusCode)
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("expected fast timeout fallback (<1.5s), took %v", elapsed)
	}
	if !body.Degraded {
		t.Fatalf("expected degraded=true on timeout")
	}
	if len(body.Warnings) == 0 || body.Warnings[0] != "semantic search timed out" {
		t.Fatalf("expected timeout warning, got %v", body.Warnings)
	}
	if len(body.Groups) == 0 || body.Groups[0].Key != "specs" {
		t.Fatalf("expected exact matches preserved on timeout, got %+v", body.Groups)
	}
}

func TestUISearchSemanticErrorFallback(t *testing.T) {
	ov := &stubSemanticOV{
		err: errors.New("connection refused"),
	}
	ts, _, token := setupSemanticSearchTestServer(t, ov)

	resp, body := doUISearchRequest(t, ts, token, "?q=secret+scanning")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on OpenViking error, got %d", resp.StatusCode)
	}
	if !body.Degraded {
		t.Fatalf("expected degraded=true on OpenViking error")
	}
	if len(body.Groups) == 0 || body.Groups[0].Key != "specs" {
		t.Fatalf("expected exact matches preserved on error, got %+v", body.Groups)
	}
}

func TestUISearchShortQueryBypassesSemantic(t *testing.T) {
	ov := &stubSemanticOV{
		hits: []openviking.SemanticHit{
			{URI: "viking://resources/specs/auth-flow/spec.md", Score: 0.9},
		},
	}
	ts, _, token := setupSemanticSearchTestServer(t, ov)

	resp, body := doUISearchRequest(t, ts, token, "?q=au")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if ov.calls.Load() != 0 {
		t.Fatalf("expected 0 OpenViking calls for 2-char query, got %d", ov.calls.Load())
	}
	if body.Degraded {
		t.Fatalf("expected degraded=false for short query")
	}
}
