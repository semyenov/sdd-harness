package openviking

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	ovsdk "github.com/volcengine/OpenViking/sdk/go"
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

func TestClientCircuitBreakerFastFail(t *testing.T) {
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"error","error":{"code":"unavailable","message":"down"}}`))
	}))
	defer srv.Close()

	c := NewClientWithConfig(ClientConfig{
		BaseURL:          srv.URL,
		APIKey:           "ov-key",
		BreakerThreshold: 2,
		BreakerCooldown:  time.Hour,
	})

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
}

type breakerTestTransport func(*http.Request) (*http.Response, error)

func (transport breakerTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestClientCircuitBreakerRecoversAfterCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const cooldown = time.Minute
		const baseURL = "http://openviking.test"
		c := NewClientWithConfig(ClientConfig{BaseURL: baseURL, BreakerThreshold: 2, BreakerCooldown: cooldown})
		hits := 0
		healthy := false
		transport := breakerTestTransport(func(req *http.Request) (*http.Response, error) {
			hits++
			status := http.StatusServiceUnavailable
			body := `{"status":"error","error":{"code":"unavailable","message":"down"}}`
			if healthy {
				if hits == 3 {
					if _, allowed := c.breaker.allow(); allowed {
						t.Error("breaker allowed a second probe while the first was pending")
					}
				}
				status = http.StatusOK
				body = `{"status":"ok","result":{"resources":[{"uri":"viking://resources/specs/a/spec.md","score":0.9,"abstract":"L0 summary"}]}}`
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
		})
		sdk, err := ovsdk.NewClient(ovsdk.Config{
			BaseURL:    baseURL,
			HTTPClient: &http.Client{Transport: transport},
		})
		if err != nil {
			t.Fatal(err)
		}
		c.sdk = sdk

		for i := 0; i < 2; i++ {
			if _, err := c.Find(t.Context(), "test", 5); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("call %d before cooldown: want ErrUnavailable, got %v", i+1, err)
			}
		}
		time.Sleep(cooldown - time.Nanosecond)
		if _, err := c.Find(t.Context(), "test", 5); !errors.Is(err, ErrUnavailable) || hits != 2 {
			t.Fatalf("call before cooldown ended: hits=%d err=%v", hits, err)
		}
		time.Sleep(2 * time.Nanosecond)
		healthy = true
		for i := 0; i < 2; i++ {
			res, err := c.Find(t.Context(), "test", 5)
			if err != nil || len(res) != 1 || res[0].Abstract != "L0 summary" {
				t.Fatalf("call %d after cooldown: result=%+v err=%v", i+1, res, err)
			}
		}
		if hits != 4 {
			t.Fatalf("expected one HTTP call per attempt outside the open state, got %d", hits)
		}
	})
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
	if done, ok := c.breaker.allow(); !ok {
		t.Fatal("context.Canceled must not trip circuit breaker")
	} else {
		done(true)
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

func TestIsPathBusyErrMatchesConflictAndLocked(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "409 CONFLICT with ResourceBusyError",
			err:  &ovsdk.Error{StatusCode: http.StatusConflict, Code: "CONFLICT", Message: "ResourceBusyError: path lock held"},
			want: true,
		},
		{
			name: "409 CONFLICT without busy in message",
			err:  &ovsdk.Error{StatusCode: http.StatusConflict, Code: "CONFLICT", Message: "concurrent write rejected"},
			want: true,
		},
		{
			name: "409 locked message",
			err:  &ovsdk.Error{StatusCode: http.StatusConflict, Code: "ERR_LOCK", Message: "target is locked"},
			want: true,
		},
		{
			name: "409 path_busy",
			err:  &ovsdk.Error{StatusCode: http.StatusConflict, Code: "path_busy", Message: ""},
			want: true,
		},
		{
			name: "409 unrelated conflict",
			err:  &ovsdk.Error{StatusCode: http.StatusConflict, Code: "ALREADY_EXISTS", Message: "duplicate entity"},
			want: false,
		},
		{
			name: "409 ALREADY_EXISTS with conflict word in message is not path busy",
			err:  &ovsdk.Error{StatusCode: http.StatusConflict, Code: "ALREADY_EXISTS", Message: "version conflict on entity"},
			want: false,
		},
		{
			name: "400 with CONFLICT code is not path busy",
			err:  &ovsdk.Error{StatusCode: http.StatusBadRequest, Code: "CONFLICT", Message: "invalid"},
			want: false,
		},
		{
			name: "plain ResourceBusyError string",
			err:  errors.New("openviking ResourceBusyError during write"),
			want: true,
		},
		{
			name: "nil error",
			err:  nil,
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isPathBusyErr(tc.err); got != tc.want {
				t.Fatalf("isPathBusyErr(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestClientPutResourceRetriesMoreThanFourConflictAttemptsAndPreservesBreaker(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/content/write" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if attempts.Add(1) <= 6 {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"CONFLICT","message":"ResourceBusyError: lock held by sync"}}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","result":{}}`))
	}))
	defer srv.Close()

	c := NewClientWithConfig(ClientConfig{
		BaseURL:          srv.URL,
		APIKey:           "ov-secret",
		RetryBaseDelay:   2 * time.Millisecond,
		BreakerThreshold: 2,
		BreakerCooldown:  time.Minute,
	})
	defer c.CloseIdleConnections()

	if err := c.PutResource(context.Background(), "viking://resources/team/decisions/conflict.md", "Conflict", "Body", nil); err != nil {
		t.Fatalf("PutResource should succeed after 6 409 CONFLICT retries, got: %v", err)
	}
	if got := attempts.Load(); got != 7 {
		t.Fatalf("expected 7 write attempts, got %d", got)
	}
	if done, ok := c.breaker.allow(); !ok {
		t.Fatal("HTTP 409 CONFLICT must not trip circuit breaker")
	} else {
		done(true)
	}
}

func TestDoWithPathBusyRetryHonorsContextDeadlineAndMaxInterval(t *testing.T) {
	if defaultPathBusyMaxInterval != 2*time.Second {
		t.Fatalf("defaultPathBusyMaxInterval = %v, want 2s", defaultPathBusyMaxInterval)
	}
	if defaultPathBusyMaxAttempts != 10 {
		t.Fatalf("defaultPathBusyMaxAttempts = %d, want 10", defaultPathBusyMaxAttempts)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Millisecond)
	defer cancel()

	var attempts atomic.Int32
	start := time.Now()
	err := doWithPathBusyRetry(ctx, 25*time.Millisecond, 10, func() error {
		attempts.Add(1)
		return &ovsdk.Error{StatusCode: http.StatusConflict, Code: "CONFLICT", Message: "ResourceBusyError"}
	})
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if got := attempts.Load(); got >= 10 {
		t.Fatalf("expected retry to stop before maxAttempts=10 on deadline, got %d attempts", got)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("retry did not stop promptly on context deadline: elapsed=%v", elapsed)
	}
}

func TestClientDefaultWriteTimeoutIs30Seconds(t *testing.T) {
	c := NewClient("http://127.0.0.1:1933", "ov-secret")
	defer c.CloseIdleConnections()

	if c.writeTimeout != 30*time.Second {
		t.Fatalf("default writeTimeout = %v, want 30s", c.writeTimeout)
	}
}

func TestClientPutResourceExhausted409AndDeadlineAfter409DoNotTripBreaker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/content/write" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"status":"error","error":{"code":"CONFLICT","message":"ResourceBusyError: lock held"}}`))
	}))
	defer srv.Close()

	t.Run("repeated exhausted 409 CONFLICT does not trip breaker", func(t *testing.T) {
		c := NewClientWithConfig(ClientConfig{
			BaseURL:          srv.URL,
			APIKey:           "ov-secret",
			RetryBaseDelay:   1 * time.Millisecond,
			BreakerThreshold: 2,
			BreakerCooldown:  time.Minute,
		})
		defer c.CloseIdleConnections()

		for i := 0; i < 3; i++ {
			err := c.PutResource(context.Background(), "viking://resources/team/decisions/always-busy.md", "Busy", "Body", nil)
			if !errors.Is(err, ErrPathBusy) {
				t.Fatalf("call %d: expected ErrPathBusy, got %v", i, err)
			}
		}
		if done, ok := c.breaker.allow(); !ok {
			t.Fatal("exhausted 409 CONFLICT retries must not trip circuit breaker")
		} else {
			done(true)
		}
	})

	t.Run("ctx deadline during 409 backoff preserves ErrPathBusy and does not trip breaker", func(t *testing.T) {
		c := NewClientWithConfig(ClientConfig{
			BaseURL:          srv.URL,
			APIKey:           "ov-secret",
			RetryBaseDelay:   30 * time.Millisecond,
			BreakerThreshold: 2,
			BreakerCooldown:  time.Minute,
		})
		defer c.CloseIdleConnections()

		for i := 0; i < 3; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
			err := c.PutResource(ctx, "viking://resources/team/decisions/deadline-busy.md", "Busy", "Body", nil)
			cancel()
			if !errors.Is(err, ErrPathBusy) {
				t.Fatalf("call %d: expected ErrPathBusy on deadline during 409 backoff, got %v", i, err)
			}
		}
		if done, ok := c.breaker.allow(); !ok {
			t.Fatal("deadline during 409 backoff must not trip circuit breaker")
		} else {
			done(true)
		}
	})
}
