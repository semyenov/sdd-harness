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

	for i := range 2 {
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

		for i := range 2 {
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
		for i := range 2 {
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
	for range 5 {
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

		for i := range 3 {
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

		for i := range 3 {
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

type fakeTimeoutNetErr struct{}

func (fakeTimeoutNetErr) Error() string   { return "i/o timeout" }
func (fakeTimeoutNetErr) Timeout() bool   { return true }
func (fakeTimeoutNetErr) Temporary() bool { return true }

func TestWrapSanitizedErrorClassifiesHTTPAndCircuitOpen(t *testing.T) {
	uri := "viking://resources/specs/test.md"

	cases := []struct {
		name       string
		in         error
		wantKind   ErrorKind
		wantStatus int
		wantCode   string
		wantIs     []error
		wantNotIs  []error
	}{
		{
			name:       "http 403",
			in:         &ovsdk.Error{StatusCode: http.StatusForbidden, Code: "FORBIDDEN", Message: "raw secret body"},
			wantKind:   ErrorKindHTTP4xx,
			wantStatus: http.StatusForbidden,
			wantCode:   "FORBIDDEN",
			wantNotIs:  []error{ErrUnavailable, ErrPathBusy, ErrNotFound, ErrCircuitOpen},
		},
		{
			name:       "http 404",
			in:         &ovsdk.Error{StatusCode: http.StatusNotFound, Code: "NOT_FOUND", Message: "missing"},
			wantKind:   ErrorKindHTTP4xx,
			wantStatus: http.StatusNotFound,
			wantCode:   "NOT_FOUND",
			wantIs:     []error{ErrNotFound},
			wantNotIs:  []error{ErrUnavailable, ErrCircuitOpen},
		},
		{
			name:       "http 409 path_busy",
			in:         &ovsdk.Error{StatusCode: http.StatusConflict, Code: "CONFLICT", Message: "ResourceBusyError"},
			wantKind:   ErrorKindConflict409,
			wantStatus: http.StatusConflict,
			wantCode:   "CONFLICT",
			wantIs:     []error{ErrPathBusy},
			wantNotIs:  []error{ErrUnavailable, ErrCircuitOpen},
		},
		{
			name:       "http 409 non busy",
			in:         &ovsdk.Error{StatusCode: http.StatusConflict, Code: "ALREADY_EXISTS", Message: "duplicate"},
			wantKind:   ErrorKindConflict409,
			wantStatus: http.StatusConflict,
			wantCode:   "ALREADY_EXISTS",
			wantNotIs:  []error{ErrPathBusy, ErrUnavailable, ErrCircuitOpen},
		},
		{
			name:       "http 429",
			in:         &ovsdk.Error{StatusCode: http.StatusTooManyRequests, Code: "RATE_LIMIT", Message: "slow down"},
			wantKind:   ErrorKindHTTP4xx,
			wantStatus: http.StatusTooManyRequests,
			wantCode:   "RATE_LIMIT",
			wantIs:     []error{ErrUnavailable},
			wantNotIs:  []error{ErrCircuitOpen},
		},
		{
			name:       "http 503",
			in:         &ovsdk.Error{StatusCode: http.StatusServiceUnavailable, Code: "UNAVAILABLE", Message: "upstream down"},
			wantKind:   ErrorKindHTTP5xx,
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "UNAVAILABLE",
			wantIs:     []error{ErrUnavailable},
			wantNotIs:  []error{ErrCircuitOpen},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := wrapSanitizedError("put", uri, tc.in)
			var re *RemoteError
			if !errors.As(err, &re) {
				t.Fatalf("expected *RemoteError via errors.As, got %T (%v)", err, err)
			}
			if re.Kind != tc.wantKind || re.StatusCode != tc.wantStatus || re.Code != tc.wantCode {
				t.Fatalf("got RemoteError{Kind:%q Status:%d Code:%q}, want {%q %d %q}",
					re.Kind, re.StatusCode, re.Code, tc.wantKind, tc.wantStatus, tc.wantCode)
			}
			for _, target := range tc.wantIs {
				if !errors.Is(err, target) {
					t.Fatalf("expected errors.Is(err, %v) == true, got false (%v)", target, err)
				}
			}
			for _, target := range tc.wantNotIs {
				if errors.Is(err, target) {
					t.Fatalf("expected errors.Is(err, %v) == false, got true (%v)", target, err)
				}
			}

			// Re-wrapping an already structured RemoteError must preserve metadata instead of degrading to transport.
			rewrapped := wrapSanitizedError("put", uri, err)
			var re2 *RemoteError
			if !errors.As(rewrapped, &re2) || re2.Kind != tc.wantKind || re2.StatusCode != tc.wantStatus {
				t.Fatalf("re-wrapping RemoteError degraded metadata: %+v", re2)
			}
		})
	}

	t.Run("circuit open via client and relations", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"UNAVAILABLE","message":"down"}}`))
		}))
		defer srv.Close()

		c := NewClientWithConfig(ClientConfig{
			BaseURL:          srv.URL,
			BreakerThreshold: 2,
			BreakerCooldown:  time.Minute,
		})
		defer c.CloseIdleConnections()

		for range 2 {
			err := c.PutResource(context.Background(), uri, "T", "Body", nil)
			var re *RemoteError
			if !errors.As(err, &re) || re.Kind != ErrorKindHTTP5xx || re.StatusCode != http.StatusServiceUnavailable {
				t.Fatalf("expected HTTP 503 RemoteError, got %v", err)
			}
		}

		// Third call must short-circuit with circuit_open without hitting the server.
		err := c.PutResource(context.Background(), uri, "T", "Body", nil)
		if hits.Load() != 2 {
			t.Fatalf("expected circuit breaker to skip HTTP call, hits=%d", hits.Load())
		}
		var re *RemoteError
		if !errors.As(err, &re) || re.Kind != ErrorKindCircuitOpen || re.StatusCode != 0 {
			t.Fatalf("expected circuit_open RemoteError, got %+v (%v)", re, err)
		}
		if !errors.Is(err, ErrUnavailable) || !errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("expected ErrUnavailable and ErrCircuitOpen, got %v", err)
		}
		if !strings.Contains(err.Error(), "circuit open") {
			t.Fatalf("expected 'circuit open' in error string for compat, got %q", err.Error())
		}

		// Client.Relations must also emit *RemoteError with ErrorKindCircuitOpen when breaker is open.
		_, relErr := c.Relations(context.Background(), uri)
		var relRE *RemoteError
		if !errors.As(relErr, &relRE) || relRE.Kind != ErrorKindCircuitOpen || !errors.Is(relErr, ErrCircuitOpen) || !errors.Is(relErr, ErrUnavailable) {
			t.Fatalf("expected Relations circuit_open RemoteError, got %+v (%v)", relRE, relErr)
		}
	})
}

func TestWrapSanitizedErrorClassifiesTimeoutCancelAndTransport(t *testing.T) {
	uri := "viking://resources/specs/net.md"

	t.Run("deadline exceeded", func(t *testing.T) {
		err := wrapSanitizedError("put", uri, context.DeadlineExceeded)
		var re *RemoteError
		if !errors.As(err, &re) || re.Kind != ErrorKindTimeout || re.StatusCode != 0 {
			t.Fatalf("expected timeout RemoteError, got %+v (%v)", re, err)
		}
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("expected DeadlineExceeded and ErrUnavailable, got %v", err)
		}
	})

	t.Run("net timeout", func(t *testing.T) {
		err := wrapSanitizedError("find", uri, fakeTimeoutNetErr{})
		var re *RemoteError
		if !errors.As(err, &re) || re.Kind != ErrorKindTimeout || re.StatusCode != 0 || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("expected timeout RemoteError for net.Error timeout, got %+v (%v)", re, err)
		}
	})

	t.Run("context canceled", func(t *testing.T) {
		err := wrapSanitizedError("find", uri, context.Canceled)
		var re *RemoteError
		if !errors.As(err, &re) || re.Kind != ErrorKindCanceled || re.StatusCode != 0 {
			t.Fatalf("expected canceled RemoteError, got %+v (%v)", re, err)
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("transport error on closed server", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		closedURL := srv.URL
		srv.Close()

		c := NewClientWithConfig(ClientConfig{
			BaseURL:          closedURL,
			BreakerThreshold: 5,
		})
		defer c.CloseIdleConnections()

		err := c.PutResource(context.Background(), uri, "T", "Body", nil)
		var re *RemoteError
		if !errors.As(err, &re) || re.Kind != ErrorKindTransport || re.StatusCode != 0 {
			t.Fatalf("expected transport RemoteError, got %+v (%v)", re, err)
		}
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("expected ErrUnavailable, got %v", err)
		}
	})
}

func TestWrapSanitizedErrorStripsSensitiveSDKMessageAndCode(t *testing.T) {
	uri := "viking://resources/specs/safe.md"
	rawSecret := "tok_" + "sensitive_value_1234567890"
	rawEmail := "alice" + "@example.invalid"

	badCodes := []string{
		rawEmail,
		"Bearer " + rawSecret,
		"ERR:password=" + rawSecret,
		"INVALID/PATH",
		"code with spaces",
		strings.Repeat("A", 80),
		"код_кириллица",
	}
	for _, badCode := range badCodes {
		err := wrapSanitizedError("put", uri, &ovsdk.Error{
			StatusCode: http.StatusBadRequest,
			Code:       badCode,
			Message:    "leaked " + rawSecret + " for " + rawEmail,
		})
		var re *RemoteError
		if !errors.As(err, &re) {
			t.Fatalf("expected *RemoteError, got %T (%v)", err, err)
		}
		if re.Code != "" {
			t.Fatalf("expected unsafe code %q to be rejected to empty string, got %q", badCode, re.Code)
		}
		if strings.Contains(err.Error(), rawSecret) || strings.Contains(err.Error(), rawEmail) || strings.Contains(err.Error(), "leaked") {
			t.Fatalf("sensitive SDK payload leaked into RemoteError.Error(): %q", err.Error())
		}
	}

	// Valid ASCII allowlist code must be preserved.
	okErr := wrapSanitizedError("put", uri, &ovsdk.Error{
		StatusCode: http.StatusForbidden,
		Code:       "ACL_DENIED.v1-check",
		Message:    "secret=" + rawSecret,
	})
	var okRE *RemoteError
	if !errors.As(okErr, &okRE) || okRE.Code != "ACL_DENIED.v1-check" {
		t.Fatalf("expected valid allowlist code preserved, got %+v", okRE)
	}
	if strings.Contains(okErr.Error(), rawSecret) {
		t.Fatalf("raw message leaked into Error(): %q", okErr.Error())
	}
}
