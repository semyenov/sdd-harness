package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func setupWebAPITestServer(t *testing.T, depsOverride func(*Dependencies)) (*httptest.Server, *store.MemoryStore) {
	t.Helper()
	repo := store.NewMemoryStore()
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin",
		Name:      "Team Admin",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-admin"),
		Active:    true,
	})
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Developer 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev"),
		Active:    true,
	})
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "viewer-1",
		Name:      "Read Only Viewer",
		Role:      contracts.RoleViewer,
		TokenHash: store.HashToken("tok-viewer"),
		Active:    true,
	})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	deps := Dependencies{
		Repo:    repo,
		Scanner: scanner,
		Version: "test",
	}
	if depsOverride != nil {
		depsOverride(&deps)
	}
	router, _ := NewRouter(deps)
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, repo
}

func TestWebSessionCookieCSRFAndLogout(t *testing.T) {
	ts, _ := setupWebAPITestServer(t, nil)

	// 1. Обмен токена на HttpOnly-cookie сессию.
	loginReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/session", bytes.NewBufferString(`{"token":"tok-dev"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("X-Forwarded-Proto", "https")
	resp, err := http.DefaultClient.Do(loginReq)
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d", resp.StatusCode)
	}

	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatalf("expected %s cookie to be set", SessionCookieName)
	}
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || !sessionCookie.Secure {
		t.Fatalf("expected HttpOnly+SameSiteLax+Secure cookie flags, got %+v", sessionCookie)
	}

	var loginBody struct {
		Actor     contracts.PublicActor `json:"actor"`
		CSRFToken string                `json:"csrf_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&loginBody); err != nil {
		t.Fatalf("decode login body: %v", err)
	}
	if loginBody.Actor.ID != "dev-1" || loginBody.CSRFToken == "" {
		t.Fatalf("unexpected login body: %+v", loginBody)
	}

	// 2. GET /api/v1/me с cookie возвращает auth_mode=cookie и csrf_token.
	meReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	meReq.AddCookie(sessionCookie)
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil {
		t.Fatalf("me request: %v", err)
	}
	defer func() { _ = meResp.Body.Close() }()
	if meResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /me with cookie, got %d", meResp.StatusCode)
	}
	var meBody struct {
		ID        string `json:"id"`
		AuthMode  string `json:"auth_mode"`
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(meResp.Body).Decode(&meBody)
	if meBody.ID != "dev-1" || meBody.AuthMode != "cookie" || meBody.CSRFToken != loginBody.CSRFToken {
		t.Fatalf("unexpected /me body: %+v", meBody)
	}

	// 3. Изменяющий запрос по cookie без X-CSRF-Token -> 403 Forbidden.
	noCSRFReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks", bytes.NewBufferString(`{"title":"Blocked task"}`))
	noCSRFReq.Header.Set("Content-Type", "application/json")
	noCSRFReq.AddCookie(sessionCookie)
	noCSRFResp, err := http.DefaultClient.Do(noCSRFReq)
	if err != nil {
		t.Fatalf("no-csrf post: %v", err)
	}
	_ = noCSRFResp.Body.Close()
	if noCSRFResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without X-CSRF-Token, got %d", noCSRFResp.StatusCode)
	}

	// 4. Изменяющий запрос по cookie с валидным X-CSRF-Token -> 200 OK.
	okTaskReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks", bytes.NewBufferString(`{"title":"Allowed task"}`))
	okTaskReq.Header.Set("Content-Type", "application/json")
	okTaskReq.Header.Set("X-CSRF-Token", loginBody.CSRFToken)
	okTaskReq.AddCookie(sessionCookie)
	okTaskResp, err := http.DefaultClient.Do(okTaskReq)
	if err != nil {
		t.Fatalf("csrf post: %v", err)
	}
	_ = okTaskResp.Body.Close()
	if okTaskResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid X-CSRF-Token, got %d", okTaskResp.StatusCode)
	}

	// 5. GET /api/v1/events?once=true с cookie и Recovery-Version: recovery.v1 -> 200 OK.
	evReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true", nil)
	evReq.Header.Set("Recovery-Version", RecoveryV1Version)
	evReq.AddCookie(sessionCookie)
	evResp, err := http.DefaultClient.Do(evReq)
	if err != nil {
		t.Fatalf("events cookie request: %v", err)
	}
	_ = evResp.Body.Close()
	if evResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/events with cookie, got %d", evResp.StatusCode)
	}

	// 6. Logout отзывает сессию, после чего /me -> 401.
	logoutReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/auth/session", nil)
	logoutReq.Header.Set("X-CSRF-Token", loginBody.CSRFToken)
	logoutReq.AddCookie(sessionCookie)
	logoutResp, err := http.DefaultClient.Do(logoutReq)
	if err != nil {
		t.Fatalf("logout request: %v", err)
	}
	_ = logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", logoutResp.StatusCode)
	}

	meAfterReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	meAfterReq.AddCookie(sessionCookie)
	meAfterResp, err := http.DefaultClient.Do(meAfterReq)
	if err != nil {
		t.Fatalf("me after logout: %v", err)
	}
	_ = meAfterResp.Body.Close()
	if meAfterResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", meAfterResp.StatusCode)
	}
}

func TestActorsEndpointRedactsTokenHashAndViewerCanLogout(t *testing.T) {
	ts, _ := setupWebAPITestServer(t, nil)

	// GET /api/v1/actors не раскрывает token_hash.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/actors", nil)
	req.Header.Set("Authorization", "Bearer tok-viewer")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("list actors: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var rawBuf bytes.Buffer
	_, _ = rawBuf.ReadFrom(resp.Body)
	if strings.Contains(rawBuf.String(), "token_hash") || strings.Contains(rawBuf.String(), store.HashToken("tok-admin")) {
		t.Fatalf("actors response leaked token hash: %s", rawBuf.String())
	}

	// Viewer может войти и выйти из своей cookie-сессии, но не может создавать задачи.
	loginReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/session", bytes.NewBufferString(`{"token":"tok-viewer"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginResp, _ := http.DefaultClient.Do(loginReq)
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == SessionCookieName {
			sessCookie = c
		}
	}
	var loginBody struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(loginResp.Body).Decode(&loginBody)
	_ = loginResp.Body.Close()

	createReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks", bytes.NewBufferString(`{"title":"No"}`))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("X-CSRF-Token", loginBody.CSRFToken)
	createReq.AddCookie(sessCookie)
	createResp, _ := http.DefaultClient.Do(createReq)
	_ = createResp.Body.Close()
	if createResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer creating task, got %d", createResp.StatusCode)
	}

	logoutReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/auth/session", nil)
	logoutReq.Header.Set("X-CSRF-Token", loginBody.CSRFToken)
	logoutReq.AddCookie(sessCookie)
	logoutResp, _ := http.DefaultClient.Do(logoutReq)
	_ = logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusOK {
		t.Fatalf("expected viewer to be able to logout, got %d", logoutResp.StatusCode)
	}
}
