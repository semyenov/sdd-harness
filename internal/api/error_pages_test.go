package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func assertStyledHTMLErrorResponse(t *testing.T, resp *http.Response, body string, wantStatus int) {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("status = %d, want %d (body=%q)", resp.StatusCode, wantStatus, body[:min(len(body), 200)])
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", ct)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); csp == "" {
		t.Fatalf("missing Content-Security-Policy header")
	}
	if strings.Contains(body, `style="`) || strings.Contains(body, `style='`) {
		t.Fatalf("HTML error page must not contain inline style attributes")
	}
	if strings.Contains(body, "http://") {
		t.Fatalf("HTML error page must not contain http:// URLs")
	}
	if !strings.Contains(body, `href="/inbox"`) || !strings.Contains(body, `href="/tasks"`) {
		t.Fatalf("HTML error page missing /inbox or /tasks navigation links")
	}
}

func TestUIErrorPages_UnknownBrowserRoutes(t *testing.T) {
	st := store.NewMemoryStore()
	if err := st.UpsertActor(context.Background(), store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev-tok"),
		Active:    true,
	}); err != nil {
		t.Fatalf("upsert actor: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: st})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Unauthenticated structurally unknown/reserved paths return styled 404 HTML immediately without DB access.
	for _, path := range []string{"/nonexistent/unknown/path", "/inbox/nonexistent", "/t/some-task-id/reply"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		body := string(raw)

		assertStyledHTMLErrorResponse(t, resp, body, http.StatusNotFound)
		if !strings.Contains(body, "404") || !strings.Contains(body, "Страница не найдена") {
			t.Fatalf("GET %s: expected 404 Russian error page, got: %s", path, body[:min(len(body), 300)])
		}
	}

	// Authenticated unknown project/repo and removed single-letter paths return styled 404 HTML.
	for _, path := range []string{"/nonexistent", "/t/some-task-id"} {
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		if err != nil {
			t.Fatalf("new request %s: %v", path, err)
		}
		req.Header.Set("Authorization", "Bearer dev-tok")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		body := string(raw)

		assertStyledHTMLErrorResponse(t, resp, body, http.StatusNotFound)
		if !strings.Contains(body, "404") || !strings.Contains(body, "Страница не найдена") {
			t.Fatalf("GET %s: expected 404 Russian error page, got: %s", path, body[:min(len(body), 300)])
		}
	}
}

func TestUIErrorPages_AuthenticatedMissingResources(t *testing.T) {
	st := store.NewMemoryStore()
	actor := store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("dev-tok"),
		Active:    true,
	}
	if err := st.UpsertActor(context.Background(), actor); err != nil {
		t.Fatalf("upsert actor: %v", err)
	}

	router, _ := NewRouter(Dependencies{Repo: st})
	ts := httptest.NewServer(router)
	defer ts.Close()

	missingUUID := uuid.NewString()
	paths := []string{
		"/tasks/" + missingUUID,
		"/proposals/missing-proposal-id",
		"/specs/missing-spec-slug",
		"/pages/" + missingUUID,
		"/reviews/" + missingUUID,
	}

	for _, path := range paths {
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		if err != nil {
			t.Fatalf("new request %s: %v", path, err)
		}
		req.Header.Set("Authorization", "Bearer dev-tok")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		body := string(raw)

		assertStyledHTMLErrorResponse(t, resp, body, http.StatusNotFound)
		if !strings.Contains(body, "ctx-shell") {
			t.Fatalf("GET %s: expected authenticated topNavShell (ctx-shell) on 404 page", path)
		}
		if !strings.Contains(body, "404") {
			t.Fatalf("GET %s: expected 404 in body", path)
		}
	}
}

func TestUIErrorPages_ForbiddenAndMethodNotAllowed(t *testing.T) {
	st := store.NewMemoryStore()
	actor := store.Actor{
		ID:        "viewer-1",
		Name:      "Viewer One",
		Role:      contracts.RoleViewer,
		TokenHash: store.HashToken("viewer-tok"),
		Active:    true,
	}
	if err := st.UpsertActor(context.Background(), actor); err != nil {
		t.Fatalf("upsert actor: %v", err)
	}

	router, _ := NewRouter(Dependencies{Repo: st})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 403 Forbidden on POST /tasks/{id}/reply without cookie session.
	form := url.Values{"body_markdown": {"hello"}}
	req403, err := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+uuid.NewString()+"/reply", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("new 403 request: %v", err)
	}
	req403.Header.Set("Authorization", "Bearer viewer-tok")
	req403.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp403, err := http.DefaultClient.Do(req403)
	if err != nil {
		t.Fatalf("POST reply: %v", err)
	}
	raw403, _ := io.ReadAll(resp403.Body)
	_ = resp403.Body.Close()
	body403 := string(raw403)
	assertStyledHTMLErrorResponse(t, resp403, body403, http.StatusForbidden)
	if !strings.Contains(body403, "403") || !strings.Contains(body403, "Доступ запрещён") {
		t.Fatalf("expected 403 Russian error page, got: %s", body403[:min(len(body403), 300)])
	}

	// 405 Method Not Allowed on DELETE /inbox.
	req405, err := http.NewRequest(http.MethodDelete, ts.URL+"/inbox", nil)
	if err != nil {
		t.Fatalf("new 405 request: %v", err)
	}
	resp405, err := http.DefaultClient.Do(req405)
	if err != nil {
		t.Fatalf("DELETE /inbox: %v", err)
	}
	raw405, _ := io.ReadAll(resp405.Body)
	_ = resp405.Body.Close()
	body405 := string(raw405)
	assertStyledHTMLErrorResponse(t, resp405, body405, http.StatusMethodNotAllowed)
	if !strings.Contains(body405, "405") || !strings.Contains(body405, "Метод не поддерживается") {
		t.Fatalf("expected 405 Russian error page, got: %s", body405[:min(len(body405), 300)])
	}
}

func TestUIErrorPages_ServerError500StandaloneAndNoLeak(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/tasks/broken", nil)
	rec := httptest.NewRecorder()
	renderErrorPage(rec, req, Dependencies{}, http.StatusInternalServerError, "sensitive internal db error")

	resp := rec.Result()
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	body := string(raw)

	assertStyledHTMLErrorResponse(t, resp, body, http.StatusInternalServerError)
	if !strings.Contains(body, "500") || !strings.Contains(body, "Внутренняя ошибка сервера") {
		t.Fatalf("expected 500 Russian error page")
	}
	if strings.Contains(body, "sensitive internal db error") {
		t.Fatalf("500 error page must not leak internal error details")
	}
	if strings.Contains(body, "ctx-shell") {
		t.Fatalf("500 error page must render standalone card without ctx-shell")
	}
}

func TestUIErrorPages_APIRoutesAndAcceptJSONStayJSON(t *testing.T) {
	st := store.NewMemoryStore()
	router, _ := NewRouter(Dependencies{Repo: st})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cases := []struct {
		name   string
		path   string
		accept string
	}{
		{name: "unknown api route", path: "/api/v1/does-not-exist", accept: ""},
		{name: "browser route with Accept JSON", path: "/nonexistent", accept: "application/json"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, ts.URL+tc.path, nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if tc.accept != "" {
				req.Header.Set("Accept", tc.accept)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("GET %s: %v", tc.path, err)
			}
			raw, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()

			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", resp.StatusCode)
			}
			ct := resp.Header.Get("Content-Type")
			if !strings.Contains(ct, "json") {
				t.Fatalf("Content-Type = %q, want JSON", ct)
			}
			var payload map[string]any
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatalf("expected valid JSON body, got err=%v body=%q", err, string(raw))
			}
			if strings.Contains(string(raw), "<html") {
				t.Fatalf("expected JSON, got HTML: %s", string(raw))
			}
		})
	}
}
