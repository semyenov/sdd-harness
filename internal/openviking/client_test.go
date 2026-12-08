package openviking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientPutResourceUsesContentWriteAndTrustedHeaders(t *testing.T) {
	var gotPath string
	var gotAPIKey, gotAccount, gotUser, gotRole string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("X-API-Key")
		gotAccount = r.Header.Get("X-OpenViking-Account")
		gotUser = r.Header.Get("X-OpenViking-User")
		gotRole = r.Header.Get("X-OpenViking-Role")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")
	err := c.PutResource(
		context.Background(),
		"viking://resources/team/decisions/abc.md",
		"Decision Title",
		"Body text",
		map[string]any{
			"kind":   "team_proposal",
			"author": "admin",
			"url":    "https://example.local/skip-me",
		},
	)
	if err != nil {
		t.Fatalf("PutResource: %v", err)
	}
	if gotPath != "/api/v1/content/write" {
		t.Fatalf("expected /api/v1/content/write, got %q", gotPath)
	}
	if gotAPIKey != "ov-secret" || gotAccount != "default" || gotUser != "control-plane" || gotRole != "admin" {
		t.Fatalf("unexpected trusted headers: key=%q account=%q user=%q role=%q", gotAPIKey, gotAccount, gotUser, gotRole)
	}
	if gotBody["uri"] != "viking://resources/team/decisions/abc.md" {
		t.Fatalf("unexpected uri: %v", gotBody["uri"])
	}
	if gotBody["mode"] != "replace" {
		t.Fatalf("unexpected mode: %v", gotBody["mode"])
	}
	if gotBody["content"] != "# Decision Title\n\nBody text" {
		t.Fatalf("unexpected content: %q", gotBody["content"])
	}
	tags, _ := gotBody["tags"].([]any)
	if len(tags) != 2 || tags[0] != "author=admin" || tags[1] != "kind=team_proposal" {
		t.Fatalf("unexpected tags: %#v", tags)
	}
}

func TestClientRefusesNonResourceURI(t *testing.T) {
	c := NewClient("http://127.0.0.1:1933", "ov-secret")
	if err := c.PutResource(context.Background(), "viking://user/private.md", "X", "Y", nil); err == nil {
		t.Fatal("expected error for non-resource URI")
	}
}

func TestSlugifyAndPublishDirectoryOverviewsAndSkills(t *testing.T) {
	if got := Slugify("Spec ctx-operator-tui (proposal.md)"); got != "spec-ctx-operator-tui-proposal-md" {
		t.Fatalf("unexpected slug: %q", got)
	}
	if got := Slugify("Только кириллица"); got != "item" {
		t.Fatalf("expected fallback slug 'item', got %q", got)
	}

	indexed := make(map[string]string)
	var skills []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v1/content/ensure_directory_index":
			uri, _ := body["uri"].(string)
			fb, _ := body["fallback_abstract"].(string)
			indexed[uri] = fb
		case "/api/v1/skills":
			data, _ := body["data"].(string)
			skills = append(skills, data)
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")
	if err := PublishDirectoryOverviews(context.Background(), c, []DirectoryEntry{
		{URI: "viking://resources/specs/team-context-hub/spec.md", Title: "Team Context Hub", SourceVersion: "abcdef1234567890"},
		{URI: "viking://resources/team/decisions/adr-1.md", Title: "ADR 1", SourceVersion: "112233445566"},
	}); err != nil {
		t.Fatalf("PublishDirectoryOverviews: %v", err)
	}
	for _, want := range []string{
		"viking://resources",
		"viking://resources/specs",
		"viking://resources/specs/team-context-hub",
		"viking://resources/team",
		"viking://resources/team/decisions",
	} {
		if fb, ok := indexed[want]; !ok || strings.TrimSpace(fb) == "" {
			t.Fatalf("expected EnsureDirectoryIndex for %s with non-empty fallback_abstract; got %v", want, indexed)
		}
	}

	if err := PublishBuiltinSkills(context.Background(), c); err != nil {
		t.Fatalf("PublishBuiltinSkills: %v", err)
	}
	if len(skills) != 3 {
		t.Fatalf("expected 3 builtin skills published, got %d", len(skills))
	}
}

func TestClientPathBusyRetryAndIdempotentRm(t *testing.T) {
	var writeAttempts atomic.Int32
	var rmAttempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/content/write" && r.Method == http.MethodPost:
			n := writeAttempts.Add(1)
			if n <= 2 {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"status":"error","error":{"code":"path_busy","message":"path_busy retry later"}}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok","result":{}}`))
		case r.URL.Path == "/api/v1/fs" && r.Method == http.MethodDelete:
			n := rmAttempts.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"status":"error","error":{"code":"path_busy","message":"path_busy"}}`))
				return
			}
			if n == 2 {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"status":"ok","result":{}}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"not_found","message":"missing"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClientWithConfig(ClientConfig{
		BaseURL:        srv.URL,
		APIKey:         "super-secret-api-key",
		RetryBaseDelay: 5 * time.Millisecond,
	})
	defer c.CloseIdleConnections()

	if err := c.PutResource(context.Background(), "viking://resources/specs/demo/spec.md", "Demo", "Body", nil); err != nil {
		t.Fatalf("PutResource retry failed: %v", err)
	}
	if got := writeAttempts.Load(); got != 3 {
		t.Fatalf("expected 3 write attempts, got %d", got)
	}

	if err := c.Rm(context.Background(), "viking://resources/specs/demo/spec.md", false); err != nil {
		t.Fatalf("Rm retry failed: %v", err)
	}
	if got := rmAttempts.Load(); got != 2 {
		t.Fatalf("expected 2 rm attempts, got %d", got)
	}

	// Повторный Rm при 404 должен завершаться идемпотентно без ошибки.
	if err := c.Rm(context.Background(), "viking://resources/specs/demo/spec.md", false); err != nil {
		t.Fatalf("expected idempotent nil on 404 Rm, got: %v", err)
	}
}

func TestClientCircuitBreakerFastFailAndRecovery(t *testing.T) {
	var hits atomic.Int32
	var healthy atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !healthy.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"unavailable","message":"down"}}`))
			return
		}
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok","healthy":true}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","result":{"resources":[{"uri":"viking://resources/specs/a/spec.md","score":0.9,"abstract":"L0 summary"}]}}`))
	}))
	defer srv.Close()

	now := time.Now()
	c := NewClientWithConfig(ClientConfig{
		BaseURL:          srv.URL,
		APIKey:           "ov-key",
		BreakerThreshold: 2,
		BreakerCooldown:  10 * time.Second,
	})
	c.breaker.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		if _, err := c.Find(context.Background(), "test", 5); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("attempt %d: expected ErrUnavailable, got %v", i, err)
		}
	}
	beforeOpen := hits.Load()
	if _, err := c.Find(context.Background(), "test", 5); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected fast-fail ErrUnavailable, got %v", err)
	}
	if hits.Load() != beforeOpen {
		t.Fatalf("expected circuit breaker to short-circuit without HTTP call")
	}

	// После cooldown и восстановления сервиса цепь снова замыкается.
	now = now.Add(11 * time.Second)
	healthy.Store(true)
	res, err := c.Find(context.Background(), "test", 5)
	if err != nil {
		t.Fatalf("expected recovery after cooldown, got %v", err)
	}
	if len(res) != 1 || res[0].Abstract != "L0 summary" {
		t.Fatalf("unexpected find result after recovery: %#v", res)
	}
}

func TestClientURIValidationRequestIDAndTieredAPIs(t *testing.T) {
	var seenReqIDs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenReqIDs = append(seenReqIDs, r.Header.Get("X-Request-ID"))
		switch {
		case r.URL.Path == "/api/v1/content/abstract":
			_, _ = w.Write([]byte(`{"status":"ok","result":"Short L0 abstract"}`))
		case r.URL.Path == "/api/v1/content/overview":
			_, _ = w.Write([]byte(`{"status":"ok","result":"Structured L1 overview"}`))
		case r.URL.Path == "/api/v1/content/read":
			_, _ = w.Write([]byte(`{"status":"ok","result":"Full L2 body"}`))
		case r.URL.Path == "/api/v1/relations" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"status":"ok","result":[{"uri":"viking://resources/team/decisions/d1.md","reason":"adr"}]}`))
		case r.URL.Path == "/api/v1/relations/link" && (r.Method == http.MethodPost || r.Method == http.MethodDelete):
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")
	defer c.CloseIdleConnections()

	// Fail-closed на невалидные URI до сетевого вызова (включая // и %2e%2e).
	for _, bad := range []string{
		"viking://user/secret.md",
		"viking://resources/",
		"viking://resources//",
		"viking://resources//foo.md",
		"viking://resources/specs/../user/secret.md",
		"viking://resources/specs/%2e%2e/user/secret.md",
		"viking://resources/specs//bad.md",
		"viking://resources/specs/a?x=1",
	} {
		if err := c.PutResource(context.Background(), bad, "T", "B", nil); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("PutResource(%q): expected ErrInvalidURI, got %v", bad, err)
		}
		if err := c.Rm(context.Background(), bad, false); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("Rm(%q): expected ErrInvalidURI, got %v", bad, err)
		}
		if err := c.Link(context.Background(), bad, "viking://resources/specs/a/spec.md", "r"); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("Link(from=%q): expected ErrInvalidURI, got %v", bad, err)
		}
		if err := c.Link(context.Background(), "viking://resources/specs/a/spec.md", bad, "r"); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("Link(to=%q): expected ErrInvalidURI, got %v", bad, err)
		}
		if err := c.Unlink(context.Background(), "viking://resources/specs/a/spec.md", bad); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("Unlink(to=%q): expected ErrInvalidURI, got %v", bad, err)
		}
	}
	if len(seenReqIDs) != 0 {
		t.Fatalf("invalid URIs must fail closed before hitting server, got %d requests", len(seenReqIDs))
	}

	// Отмена контекста клиентом не должна размыкать circuit breaker.
	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	for i := 0; i < 5; i++ {
		_, _ = c.Abstract(canceledCtx, "viking://resources/specs/a/spec.md")
	}
	if !c.breaker.allow() {
		t.Fatal("context.Canceled must not trip circuit breaker")
	}

	reqCtx := WithRequestID(context.Background(), "req-123")
	l0, err := c.Abstract(reqCtx, "viking://resources/specs/a/spec.md")
	if err != nil || l0 != "Short L0 abstract" {
		t.Fatalf("Abstract: l0=%q err=%v", l0, err)
	}
	l1, err := c.Overview(context.Background(), "viking://resources/specs/a/spec.md")
	if err != nil || l1 != "Structured L1 overview" {
		t.Fatalf("Overview: l1=%q err=%v", l1, err)
	}
	l2, err := c.Read(reqCtx, "viking://resources/specs/a/spec.md")
	if err != nil || l2 != "Full L2 body" {
		t.Fatalf("Read: l2=%q err=%v", l2, err)
	}
	if err := c.Link(reqCtx, "viking://resources/specs/a/spec.md", "viking://resources/team/decisions/d1.md", "adr"); err != nil {
		t.Fatalf("Link: %v", err)
	}
	rels, err := c.Relations(reqCtx, "viking://resources/specs/a/spec.md")
	if err != nil || len(rels) != 1 || rels[0].URI != "viking://resources/team/decisions/d1.md" {
		t.Fatalf("Relations: %#v err=%v", rels, err)
	}
	if err := c.Unlink(reqCtx, "viking://resources/specs/a/spec.md", "viking://resources/team/decisions/d1.md"); err != nil {
		t.Fatalf("Unlink: %v", err)
	}

	// Проверяем, что X-Request-ID передался в reqCtx и НЕ утек в базовый клиент (Overview без reqCtx).
	if len(seenReqIDs) != 6 || seenReqIDs[0] != "req-123" || seenReqIDs[1] != "" || seenReqIDs[2] != "req-123" {
		t.Fatalf("unexpected X-Request-ID sequence (base client must not mutate): %#v", seenReqIDs)
	}
	// Проверка санитизации: секретный APIKey не должен утекать в ошибки.
	if err := c.PutResource(context.Background(), "viking://user/bad.md", "X", "Y", nil); strings.Contains(err.Error(), "ov-secret") {
		t.Fatalf("error leaked APIKey: %v", err)
	}
}

func TestClientFindUsesNormalizedTargetURI(t *testing.T) {
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search/find" {
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			t.Errorf("decode find body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","result":{"resources":[]}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")
	defer c.CloseIdleConnections()

	if _, err := c.Find(context.Background(), "policy check", 5); err != nil {
		t.Fatalf("Find failed: %v", err)
	}
	if got, _ := gotPayload["target_uri"].(string); got != "viking://resources" {
		t.Fatalf("Find target_uri=%q, want %q", got, "viking://resources")
	}
	for _, field := range []string{"include_provenance", "read_content"} {
		v, ok := gotPayload[field].(bool)
		if !ok || v {
			t.Fatalf("Find %s=%#v, want explicit bool false (not null)", field, gotPayload[field])
		}
	}
}
