package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func doActorJSONReq(t *testing.T, method, targetURL, bearer string, headers map[string]string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, targetURL, reader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, targetURL, err)
	}
	rawResp, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, rawResp
}

func actorLoginCookieSession(t *testing.T, ts *httptest.Server, bearerToken string) (*http.Cookie, string) {
	t.Helper()
	resp, raw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/auth/session", "", nil, map[string]string{"token": bearerToken})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login failed status=%d body=%s", resp.StatusCode, string(raw))
	}
	var sessCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == SessionCookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatalf("missing %s cookie", SessionCookieName)
	}
	var body struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.CSRFToken == "" {
		t.Fatalf("missing csrf_token in login response: %s", string(raw))
	}
	return sessCookie, body.CSRFToken
}

func TestActorBootstrapPreservesRuntimeChangesAPI(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)
	ctx := context.Background()

	// Ротируем токен и меняем роль dev-1 через Admin API.
	rotResp, rotRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/dev-1/rotate-token", "tok-admin", nil, nil)
	if rotResp.StatusCode != http.StatusOK {
		t.Fatalf("rotate dev-1: status=%d body=%s", rotResp.StatusCode, string(rotRaw))
	}
	var rotBody struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rotRaw, &rotBody)
	if rotBody.Token == "" {
		t.Fatalf("expected rotated token")
	}
	roleResp, roleRaw := doActorJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/actors/dev-1/role", "tok-admin", nil, map[string]string{"role": "viewer"})
	if roleResp.StatusCode != http.StatusOK {
		t.Fatalf("patch role dev-1: status=%d body=%s", roleResp.StatusCode, string(roleRaw))
	}

	// Симулируем рестарт control-plane: повторный UpsertActor со старыми bootstrap-данными.
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Bootstrap Old Name",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev"),
		Active:    true,
	}); err != nil {
		t.Fatalf("re-bootstrap dev-1: %v", err)
	}
	// Старый bootstrap-токен остается недействительным (401), ротированный работает с новой ролью viewer.
	oldMeResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", "tok-dev", nil, nil)
	if oldMeResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old bootstrap token after restart, got %d", oldMeResp.StatusCode)
	}
	newMeResp, newMeRaw := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", rotBody.Token, nil, nil)
	if newMeResp.StatusCode != http.StatusOK || !strings.Contains(string(newMeRaw), `"role":"viewer"`) {
		t.Fatalf("expected 200 with preserved role=viewer, got status=%d body=%s", newMeResp.StatusCode, string(newMeRaw))
	}
}

func TestActorLifecycleAPICRUDAndSanitizedAudit(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)

	// 1. Create actor -> 201 Created + Cache-Control: no-store + one-time token.
	cResp, cRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors", "tok-admin", nil, map[string]string{
		"id":   "qa-1",
		"name": "QA One",
		"role": "member",
	})
	if cResp.StatusCode != http.StatusCreated {
		t.Fatalf("create actor: expected 201, got %d body=%s", cResp.StatusCode, string(cRaw))
	}
	if cResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("create actor missing Cache-Control: no-store, got %q", cResp.Header.Get("Cache-Control"))
	}
	var created struct {
		Actor contracts.PublicActor `json:"actor"`
		Token string                `json:"token"`
	}
	if err := json.Unmarshal(cRaw, &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Actor.ID != "qa-1" || created.Actor.Role != contracts.RoleMember || !created.Actor.Active || !strings.HasPrefix(created.Token, "sdd_") {
		t.Fatalf("unexpected create response: %+v", created)
	}

	// Дубликат -> 409 Conflict.
	dupResp, _ := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors", "tok-admin", nil, map[string]string{
		"id":   "qa-1",
		"name": "QA Dup",
		"role": "member",
	})
	if dupResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate actor, got %d", dupResp.StatusCode)
	}

	// Новый токен работает на /api/v1/me.
	meResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", created.Token, nil, nil)
	if meResp.StatusCode != http.StatusOK {
		t.Fatalf("new actor token should authenticate, got %d", meResp.StatusCode)
	}

	// 2. Смена роли -> viewer.
	rResp, rRaw := doActorJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/actors/qa-1/role", "tok-admin", nil, map[string]string{"role": "viewer"})
	if rResp.StatusCode != http.StatusOK || rResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("patch role: status=%d cc=%q body=%s", rResp.StatusCode, rResp.Header.Get("Cache-Control"), string(rRaw))
	}
	// Как viewer, qa-1 не может создавать задачи (403).
	taskResp, _ := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/tasks", created.Token, nil, map[string]string{"title": "blocked"})
	if taskResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for demoted viewer on POST /tasks, got %d", taskResp.StatusCode)
	}

	// 3. Ротация токена -> старый 401, новый 200.
	rotResp, rotRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/qa-1/rotate-token", "tok-admin", nil, nil)
	if rotResp.StatusCode != http.StatusOK || rotResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("rotate token: status=%d cc=%q body=%s", rotResp.StatusCode, rotResp.Header.Get("Cache-Control"), string(rotRaw))
	}
	var rotated struct {
		Actor contracts.PublicActor `json:"actor"`
		Token string                `json:"token"`
	}
	_ = json.Unmarshal(rotRaw, &rotated)
	if rotated.Token == "" || rotated.Token == created.Token {
		t.Fatalf("expected distinct rotated token")
	}
	oldTokResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", created.Token, nil, nil)
	if oldTokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old token after rotate, got %d", oldTokResp.StatusCode)
	}
	newTokResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", rotated.Token, nil, nil)
	if newTokResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for rotated token, got %d", newTokResp.StatusCode)
	}

	// 4. Деактивация -> скрыт в GET /api/v1/actors, виден в GET /api/v1/actors?include_inactive=true, без token_hash.
	dResp, dRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/qa-1/deactivate", "tok-admin", nil, nil)
	if dResp.StatusCode != http.StatusOK || dResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("deactivate: status=%d cc=%q body=%s", dResp.StatusCode, dResp.Header.Get("Cache-Control"), string(dRaw))
	}
	activeResp, activeRaw := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/actors", "tok-admin", nil, nil)
	if activeResp.StatusCode != http.StatusOK || strings.Contains(string(activeRaw), `"qa-1"`) {
		t.Fatalf("default GET /api/v1/actors should exclude inactive qa-1: status=%d body=%s", activeResp.StatusCode, string(activeRaw))
	}
	allResp, allRaw := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/actors?include_inactive=true", "tok-admin", nil, nil)
	if allResp.StatusCode != http.StatusOK || allResp.Header.Get("Cache-Control") != "no-store" || !strings.Contains(string(allRaw), `"qa-1"`) {
		t.Fatalf("GET /api/v1/actors?include_inactive=true should include qa-1: status=%d cc=%q body=%s", allResp.StatusCode, allResp.Header.Get("Cache-Control"), string(allRaw))
	}
	for _, secret := range []string{"token_hash", created.Token, rotated.Token, store.HashToken(created.Token), store.HashToken(rotated.Token)} {
		if strings.Contains(string(allRaw), secret) {
			t.Fatalf("actors list leaked secret/hash %q: %s", secret, string(allRaw))
		}
	}

	// 5. Активация возвращает доступ по ротированному токену.
	aResp, aRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/qa-1/activate", "tok-admin", nil, nil)
	if aResp.StatusCode != http.StatusOK || aResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("activate: status=%d body=%s", aResp.StatusCode, string(aRaw))
	}
	afterActResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", rotated.Token, nil, nil)
	if afterActResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 after reactivate, got %d", afterActResp.StatusCode)
	}

	// 6. Аудит содержит все lifecycle-события и НЕ содержит plaintext-токенов или их хешей.
	audits, err := repo.ListAuditEvents(context.Background(), store.AuditFilter{ViewerIsAdmin: true, Limit: 50})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	seenHooks := map[string]bool{}
	auditJSON, _ := json.Marshal(audits)
	for _, ev := range audits {
		seenHooks[ev.HookEvent] = true
	}
	for _, want := range []string{"actor.created", "actor.role_updated", "actor.token_rotated", "actor.deactivated", "actor.activated"} {
		if !seenHooks[want] {
			t.Fatalf("missing audit hook_event %q in %s", want, string(auditJSON))
		}
	}
	for _, forbidden := range []string{created.Token, rotated.Token, store.HashToken(created.Token), store.HashToken(rotated.Token)} {
		if strings.Contains(string(auditJSON), forbidden) {
			t.Fatalf("audit_events leaked token or hash %q", forbidden)
		}
	}
}

func TestActorLifecycleAPIRBACAndHumanOnly(t *testing.T) {
	ts, _ := setupWebAPITestServer(t, nil)

	callers := []struct {
		name    string
		bearer  string
		headers map[string]string
	}{
		{name: "member", bearer: "tok-dev"},
		{name: "viewer", bearer: "tok-viewer"},
		{name: "agent_admin", bearer: "tok-admin", headers: map[string]string{HeaderExecutorKind: "agent", HeaderAgentKind: "codex"}},
	}

	endpoints := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/v1/actors", map[string]string{"id": "x-1", "name": "X", "role": "member"}},
		{http.MethodPatch, "/api/v1/actors/dev-1/role", map[string]string{"role": "viewer"}},
		{http.MethodPost, "/api/v1/actors/dev-1/deactivate", nil},
		{http.MethodPost, "/api/v1/actors/dev-1/activate", nil},
		{http.MethodPost, "/api/v1/actors/dev-1/rotate-token", nil},
	}

	for _, c := range callers {
		for _, ep := range endpoints {
			resp, raw := doActorJSONReq(t, ep.method, ts.URL+ep.path, c.bearer, c.headers, ep.body)
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("caller=%s %s %s: expected 403, got %d body=%s", c.name, ep.method, ep.path, resp.StatusCode, string(raw))
			}
		}
	}
}

func TestActorLastActiveAdminGuardAndConcurrencyAPI(t *testing.T) {
	ts, _ := setupWebAPITestServer(t, nil)

	// Единственный активный admin: понижение и деактивация -> 409 Conflict.
	demResp, demRaw := doActorJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/actors/admin/role", "tok-admin", nil, map[string]string{"role": "member"})
	if demResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 demoting sole admin, got %d body=%s", demResp.StatusCode, string(demRaw))
	}
	deactResp, deactRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/admin/deactivate", "tok-admin", nil, nil)
	if deactResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 deactivating sole admin, got %d body=%s", deactResp.StatusCode, string(deactRaw))
	}

	// Создаем второго администратора и запускаем конкурентное удаление прав у обоих.
	cResp, cRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors", "tok-admin", nil, map[string]string{
		"id":   "admin-2",
		"name": "Second Admin",
		"role": "admin",
	})
	if cResp.StatusCode != http.StatusCreated {
		t.Fatalf("create admin-2: status=%d body=%s", cResp.StatusCode, string(cRaw))
	}
	var cBody struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(cRaw, &cBody)

	start := make(chan struct{})
	var wg sync.WaitGroup
	codes := make([]int, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		resp, _ := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/admin-2/deactivate", cBody.Token, nil, nil)
		codes[0] = resp.StatusCode
	}()
	go func() {
		defer wg.Done()
		<-start
		resp, _ := doActorJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/actors/admin/role", "tok-admin", nil, map[string]string{"role": "member"})
		codes[1] = resp.StatusCode
	}()
	close(start)
	wg.Wait()

	okCount := 0
	conflictCount := 0
	for _, code := range codes {
		switch code {
		case http.StatusOK:
			okCount++
		case http.StatusConflict:
			conflictCount++
		default:
			t.Fatalf("unexpected concurrent status code: %d (all=%v)", code, codes)
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected exactly one 200 and one 409, got codes=%v", codes)
	}
}

func openLiveSSE(t *testing.T, ts *httptest.Server, bearer string, cookie *http.Cookie) (*http.Response, *bufio.Reader, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	if err != nil {
		cancel()
		t.Fatalf("NewRequest SSE: %v", err)
	}
	req.Header.Set("Recovery-Version", RecoveryV1Version)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("connect SSE: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("expected 200 SSE, got %d body=%s", resp.StatusCode, string(raw))
	}
	br := bufio.NewReader(resp.Body)
	line, err := br.ReadString('\n')
	if err != nil || !strings.Contains(line, ": connected") {
		_ = resp.Body.Close()
		cancel()
		t.Fatalf("expected initial SSE connected comment, got line=%q err=%v", line, err)
	}
	return resp, br, cancel
}

func waitSSEClosed(t *testing.T, br *bufio.Reader, timeout time.Duration) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		for {
			_, err := br.ReadString('\n')
			if err != nil {
				done <- err
				return
			}
		}
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("expected EOF/error on closed SSE stream")
		}
	case <-time.After(timeout):
		t.Fatalf("SSE stream was not disconnected within %v", timeout)
	}
}

func TestActorDeactivationAndRotationRevokeSessionsAndSSE(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)

	// 1. dev-1 имеет активную cookie-сессию и открытый SSE-поток; viewer-1 тоже держит SSE-поток.
	devCookie, _ := actorLoginCookieSession(t, ts, "tok-dev")
	devSSE, devReader, cancelDevSSE := openLiveSSE(t, ts, "", devCookie)
	defer func() {
		cancelDevSSE()
		_ = devSSE.Body.Close()
	}()
	viewerSSE, viewerReader, cancelViewerSSE := openLiveSSE(t, ts, "tok-viewer", nil)
	defer func() {
		cancelViewerSSE()
		_ = viewerSSE.Body.Close()
	}()

	// Деактивируем dev-1 -> web_sessions удалена, SSE dev-1 немедленно закрыт, SSE viewer-1 остается живым.
	dResp, dRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/dev-1/deactivate", "tok-admin", nil, nil)
	if dResp.StatusCode != http.StatusOK {
		t.Fatalf("deactivate dev-1: status=%d body=%s", dResp.StatusCode, string(dRaw))
	}
	var deactOut struct {
		SessionsRevoked int64 `json:"sessions_revoked"`
		SSEDisconnected int   `json:"sse_disconnected"`
	}
	_ = json.Unmarshal(dRaw, &deactOut)
	if deactOut.SessionsRevoked < 1 || deactOut.SSEDisconnected < 1 {
		t.Fatalf("expected >=1 revoked session and >=1 disconnected SSE, got %+v", deactOut)
	}

	waitSSEClosed(t, devReader, 2*time.Second)

	// Cookie dev-1 и bearer-токен dev-1 больше не работают (401).
	meCookieReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	meCookieReq.AddCookie(devCookie)
	meCookieResp, _ := http.DefaultClient.Do(meCookieReq)
	_ = meCookieResp.Body.Close()
	if meCookieResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked dev-1 cookie, got %d", meCookieResp.StatusCode)
	}
	meTokResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", "tok-dev", nil, nil)
	if meTokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for deactivated dev-1 token, got %d", meTokResp.StatusCode)
	}

	// Поток viewer-1 продолжает получать новые события без обрыва.
	_, _ = repo.AppendEvent(context.Background(), contracts.Event{
		Kind:     contracts.EventSpecUpdated,
		EntityID: "sp-1",
		SpecID:   "sp-1",
		Revision: 1,
		Summary:  "viewer still live",
	})
	viewerGotEvent := make(chan bool, 1)
	go func() {
		for {
			line, err := viewerReader.ReadString('\n')
			if err != nil {
				viewerGotEvent <- false
				return
			}
			if strings.Contains(line, "viewer still live") {
				viewerGotEvent <- true
				return
			}
		}
	}()
	select {
	case ok := <-viewerGotEvent:
		if !ok {
			t.Fatalf("unrelated viewer SSE stream closed unexpectedly")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("unrelated viewer SSE stream did not receive live event")
	}

	// 2. Активируем dev-1, открываем новую cookie-сессию + SSE-поток, затем ротируем токен.
	actResp, _ := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/dev-1/activate", "tok-admin", nil, nil)
	if actResp.StatusCode != http.StatusOK {
		t.Fatalf("reactivate dev-1: status=%d", actResp.StatusCode)
	}
	devCookie2, _ := actorLoginCookieSession(t, ts, "tok-dev")
	devSSE2, devReader2, cancelDevSSE2 := openLiveSSE(t, ts, "", devCookie2)
	defer func() {
		cancelDevSSE2()
		_ = devSSE2.Body.Close()
	}()

	rotResp, rotRaw := doActorJSONReq(t, http.MethodPost, ts.URL+"/api/v1/actors/dev-1/rotate-token", "tok-admin", nil, nil)
	if rotResp.StatusCode != http.StatusOK {
		t.Fatalf("rotate dev-1: status=%d body=%s", rotResp.StatusCode, string(rotRaw))
	}
	var rotOut struct {
		Token           string `json:"token"`
		SessionsRevoked int64  `json:"sessions_revoked"`
		SSEDisconnected int    `json:"sse_disconnected"`
	}
	_ = json.Unmarshal(rotRaw, &rotOut)
	if rotOut.Token == "" || rotOut.SessionsRevoked < 1 || rotOut.SSEDisconnected < 1 {
		t.Fatalf("unexpected rotate response: %+v", rotOut)
	}

	waitSSEClosed(t, devReader2, 2*time.Second)

	// Старая cookie и старый токен -> 401; новый токен -> 200.
	meCookie2Req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	meCookie2Req.AddCookie(devCookie2)
	meCookie2Resp, _ := http.DefaultClient.Do(meCookie2Req)
	_ = meCookie2Resp.Body.Close()
	if meCookie2Resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for dev-1 cookie revoked by token rotation, got %d", meCookie2Resp.StatusCode)
	}
	oldTokResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", "tok-dev", nil, nil)
	if oldTokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old dev-1 token after rotation, got %d", oldTokResp.StatusCode)
	}
	newTokResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", rotOut.Token, nil, nil)
	if newTokResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for rotated dev-1 token, got %d", newTokResp.StatusCode)
	}
}

func noRedirectClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func TestTeamPageSSRDirectoryCSRFAndOneTimeToken(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)
	_ = repo.UpsertActor(context.Background(), store.Actor{
		ID:        "old-dev",
		Name:      "Former Dev",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-old-dev"),
		Active:    false,
	})

	client := noRedirectClient()

	// 1. Неаутентифицированный GET /team -> login form без утечки участников, CSP + no-store.
	unauthResp, err := client.Get(ts.URL + "/team")
	if err != nil {
		t.Fatalf("unauth GET /team: %v", err)
	}
	unauthRaw, _ := io.ReadAll(unauthResp.Body)
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusOK || unauthResp.Header.Get("Content-Security-Policy") != actionPageCSP || unauthResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unauth /team headers/status unexpected: status=%d csp=%q cc=%q", unauthResp.StatusCode, unauthResp.Header.Get("Content-Security-Policy"), unauthResp.Header.Get("Cache-Control"))
	}
	if strings.Contains(string(unauthRaw), "Former Dev") || !strings.Contains(string(unauthRaw), "login-form") {
		t.Fatalf("unauth /team leaked actors or missed login-form")
	}

	// 2. Обычный member видит полный справочник (включая Деактивирован), но без админских форм; POST -> 403.
	devCookie, devCSRF := actorLoginCookieSession(t, ts, "tok-dev")
	reqDev, _ := http.NewRequest(http.MethodGet, ts.URL+"/team", nil)
	reqDev.AddCookie(devCookie)
	respDev, err := client.Do(reqDev)
	if err != nil {
		t.Fatalf("member GET /team: %v", err)
	}
	rawDev, _ := io.ReadAll(respDev.Body)
	_ = respDev.Body.Close()
	htmlDev := string(rawDev)
	if respDev.StatusCode != http.StatusOK || respDev.Header.Get("Content-Security-Policy") != actionPageCSP || respDev.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("member /team unexpected headers: status=%d", respDev.StatusCode)
	}
	for _, want := range []string{`href="/team"`, "Team Admin", "Former Dev", "Деактивирован"} {
		if !strings.Contains(htmlDev, want) {
			t.Fatalf("member /team missing %q", want)
		}
	}
	if strings.Contains(htmlDev, `action="/team/actors"`) {
		t.Fatalf("member /team must not expose admin create form")
	}
	postMemberForm := url.Values{"csrf_token": {devCSRF}, "id": {"x-2"}, "name": {"Blocked"}, "role": {"member"}}
	reqMemberPost, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors", strings.NewReader(postMemberForm.Encode()))
	reqMemberPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqMemberPost.AddCookie(devCookie)
	respMemberPost, _ := client.Do(reqMemberPost)
	_ = respMemberPost.Body.Close()
	if respMemberPost.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for member POST /team/actors, got %d", respMemberPost.StatusCode)
	}

	// 3. Admin без валидного CSRF -> 403.
	adminCookie, adminCSRF := actorLoginCookieSession(t, ts, "tok-admin")
	badCSRF := url.Values{"csrf_token": {"wrong-csrf"}, "id": {"qa-ui"}, "name": {"QA UI"}, "role": {"member"}}
	reqBadCSRF, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors", strings.NewReader(badCSRF.Encode()))
	reqBadCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqBadCSRF.AddCookie(adminCookie)
	respBadCSRF, _ := client.Do(reqBadCSRF)
	_ = respBadCSRF.Body.Close()
	if respBadCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on bad CSRF, got %d", respBadCSRF.StatusCode)
	}

	// 4. Admin POST /team/actors с валидным CSRF -> 200 OK с одноразовым баннером токена + hx-history="false" + no-store + CSP.
	createForm := url.Values{"csrf_token": {adminCSRF}, "id": {"qa-ui"}, "name": {"QA UI"}, "role": {"member"}}
	reqCreate, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors", strings.NewReader(createForm.Encode()))
	reqCreate.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqCreate.AddCookie(adminCookie)
	respCreate, err := client.Do(reqCreate)
	if err != nil {
		t.Fatalf("admin POST /team/actors: %v", err)
	}
	rawCreate, _ := io.ReadAll(respCreate.Body)
	_ = respCreate.Body.Close()
	htmlCreate := string(rawCreate)
	if respCreate.StatusCode != http.StatusOK || respCreate.Header.Get("Cache-Control") != "no-store" || respCreate.Header.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("create HTML headers unexpected: status=%d cc=%q csp=%q", respCreate.StatusCode, respCreate.Header.Get("Cache-Control"), respCreate.Header.Get("Content-Security-Policy"))
	}
	if !strings.Contains(htmlCreate, `id="one-time-token-banner"`) || !strings.Contains(htmlCreate, `hx-history="false"`) {
		t.Fatalf("create HTML missing one-time token banner or hx-history=false")
	}
	reTok := regexp.MustCompile(`sdd_[0-9a-f]{64}`)
	createdTok := reTok.FindString(htmlCreate)
	if createdTok == "" {
		t.Fatalf("could not find one-time plaintext token in POST response")
	}

	// Выданный токен работает на /api/v1/me.
	meNewResp, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", createdTok, nil, nil)
	if meNewResp.StatusCode != http.StatusOK {
		t.Fatalf("token from /team create should authenticate, got %d", meNewResp.StatusCode)
	}

	// 5. Перезагрузка GET /team НЕ содержит одноразовый токен или его хеш.
	reqReload, _ := http.NewRequest(http.MethodGet, ts.URL+"/team", nil)
	reqReload.AddCookie(adminCookie)
	respReload, _ := client.Do(reqReload)
	rawReload, _ := io.ReadAll(respReload.Body)
	_ = respReload.Body.Close()
	htmlReload := string(rawReload)
	if !strings.Contains(htmlReload, "QA UI") {
		t.Fatalf("reloaded /team missing newly created actor QA UI")
	}
	for _, want := range []string{
		`class="tg-team-table"`,
		`class="tg-team-avatar`,
		`class="tg-team-menu"`,
		`<details class="tg-team-add"`,
		`data-copy-text="admin"`,
		`data-role="admin">Админ<`,
		`data-role="member">Участник<`,
		`disabled title="Нельзя деактивировать последнего активного администратора"`,
	} {
		if !strings.Contains(htmlReload, want) {
			t.Fatalf("reloaded admin /team missing editorial markup %q", want)
		}
	}
	if strings.Contains(htmlReload, `class="tg-maint-table"`) {
		t.Fatalf("reloaded /team must not reuse old tg-maint-table layout")
	}
	if strings.Contains(htmlReload, createdTok) || strings.Contains(htmlReload, store.HashToken(createdTok)) || strings.Contains(htmlReload, `id="one-time-token-banner"`) {
		t.Fatalf("reloaded /team must never re-display one-time token or hash")
	}

	// 6. Попытка деактивировать последнего admin через HTML форму -> 409 Conflict с русским сообщением об ошибке.
	deactSoleForm := url.Values{"csrf_token": {adminCSRF}}
	reqDeactSole, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors/admin/deactivate", strings.NewReader(deactSoleForm.Encode()))
	reqDeactSole.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqDeactSole.AddCookie(adminCookie)
	respDeactSole, _ := client.Do(reqDeactSole)
	rawDeactSole, _ := io.ReadAll(respDeactSole.Body)
	_ = respDeactSole.Body.Close()
	if respDeactSole.StatusCode != http.StatusConflict || respDeactSole.Header.Get("Cache-Control") != "no-store" || !strings.Contains(string(rawDeactSole), "последнего активного администратора") {
		t.Fatalf("expected 409 with Russian error banner on sole admin deactivate, got status=%d body=%s", respDeactSole.StatusCode, string(rawDeactSole))
	}

	// 7. Ротация токена через HTML форму -> одноразовый показ нового токена + отзыв старого.
	rotForm := url.Values{"csrf_token": {adminCSRF}}
	reqRot, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors/qa-ui/rotate-token", strings.NewReader(rotForm.Encode()))
	reqRot.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRot.AddCookie(adminCookie)
	respRot, _ := client.Do(reqRot)
	rawRot, _ := io.ReadAll(respRot.Body)
	_ = respRot.Body.Close()
	htmlRot := string(rawRot)
	if respRot.StatusCode != http.StatusOK || !strings.Contains(htmlRot, `hx-history="false"`) {
		t.Fatalf("rotate HTML failed status=%d", respRot.StatusCode)
	}
	rotatedTok := reTok.FindString(htmlRot)
	if rotatedTok == "" || rotatedTok == createdTok {
		t.Fatalf("expected distinct rotated token in HTML banner")
	}
	oldCheck, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", createdTok, nil, nil)
	if oldCheck.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old token should fail after HTML rotate, got %d", oldCheck.StatusCode)
	}
	newCheck, _ := doActorJSONReq(t, http.MethodGet, ts.URL+"/api/v1/me", rotatedTok, nil, nil)
	if newCheck.StatusCode != http.StatusOK {
		t.Fatalf("new token should succeed after HTML rotate, got %d", newCheck.StatusCode)
	}

	// 8. Смена роли, деактивация и активация через HTML формы -> 303 See Other -> /team.
	roleForm := url.Values{"csrf_token": {adminCSRF}, "role": {"viewer"}}
	reqRole, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors/qa-ui/role", strings.NewReader(roleForm.Encode()))
	reqRole.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRole.AddCookie(adminCookie)
	respRole, _ := client.Do(reqRole)
	_ = respRole.Body.Close()
	if respRole.StatusCode != http.StatusSeeOther || respRole.Header.Get("Location") != "/team" {
		t.Fatalf("expected 303 -> /team on role change, got status=%d loc=%q", respRole.StatusCode, respRole.Header.Get("Location"))
	}

	reqDeact, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors/qa-ui/deactivate", strings.NewReader(url.Values{"csrf_token": {adminCSRF}}.Encode()))
	reqDeact.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqDeact.AddCookie(adminCookie)
	respDeact, _ := client.Do(reqDeact)
	_ = respDeact.Body.Close()
	if respDeact.StatusCode != http.StatusSeeOther || respDeact.Header.Get("Location") != "/team" {
		t.Fatalf("expected 303 -> /team on deactivate, got status=%d", respDeact.StatusCode)
	}

	reqAct, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors/qa-ui/activate", strings.NewReader(url.Values{"csrf_token": {adminCSRF}}.Encode()))
	reqAct.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqAct.AddCookie(adminCookie)
	respAct, _ := client.Do(reqAct)
	_ = respAct.Body.Close()
	if respAct.StatusCode != http.StatusSeeOther || respAct.Header.Get("Location") != "/team" {
		t.Fatalf("expected 303 -> /team on activate, got status=%d", respAct.StatusCode)
	}
}
