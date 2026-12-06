package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAgentPageCLICreateRespondGetList(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, Scanner: scanner})
	srv := httptest.NewServer(router)
	defer srv.Close()

	// 1. Публикация через --input-file (многострочный Markdown).
	inputPath := filepath.Join(t.TempDir(), "page.json")
	specJSON := `{
		"idempotency_key": "cli-test-1",
		"title": "Выбор архитектуры страниц",
		"subtitle": "Сравнение подходов",
		"body_markdown": "## Контекст\n\n- Чистый Go\n- Без тяжелого SPA",
		"mode": "single",
		"options": [
			{"id": "go", "label": "Чистый Go", "style": "primary"},
			{"id": "spa", "label": "Оставить SPA", "style": "secondary"}
		]
	}`
	if err := os.WriteFile(inputPath, []byte(specJSON), 0o600); err != nil {
		t.Fatalf("write input file: %v", err)
	}

	var stdout, stderr bytes.Buffer
	err = runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "page", "create",
		"--input-file", inputPath,
	}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx agent page create --input-file failed: %v\nstderr=%s", err, stderr.String())
	}

	var created struct {
		ID            string `json:"id"`
		ContentSHA256 string `json:"content_sha256"`
		Status        string `json:"status"`
		PageURL       string `json:"page_url"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &created); err != nil {
		t.Fatalf("decode create output: %v\nout=%s", err, stdout.String())
	}
	if created.ID == "" || created.Status != "open" || created.PageURL != srv.URL+"/p/"+created.ID {
		t.Fatalf("unexpected create output: %+v", created)
	}

	// 2. Публикация через однострочные флаги с двоеточиями внутри описания (https://..., 10:00).
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "page", "create",
		"--title", "Быстрый выбор",
		"--body", "Выберите вариант",
		"--mode", "confirm",
		"--no-comment",
		"--option", "yes:Принять:См. https://example.com в 10:00:primary",
		"--option", "no:Отклонить:Причина: нужна доработка:danger",
	}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx agent page create flags failed: %v\nstderr=%s", err, stderr.String())
	}

	// 3. Человек открывает первую страницу в браузере (cookie + CSRF) и выбирает "go".
	loginBody, _ := json.Marshal(map[string]string{"token": "admin-tok"})
	loginResp, err := http.Post(srv.URL+"/api/v1/auth/session", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	var loginOut struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(loginResp.Body).Decode(&loginOut)
	loginResp.Body.Close()
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == api.SessionCookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatalf("missing session cookie")
	}

	form := url.Values{
		"_csrf":       {loginOut.CSRFToken},
		"page_sha256": {created.ContentSHA256},
		"option_id":   {"go"},
		"comment":     {"Подходит отлично"},
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest(http.MethodPost, created.PageURL+"/respond", strings.NewReader(form.Encode()))
	req.AddCookie(sessCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatalf("respond: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on respond, got %d", resp.StatusCode)
	}

	// 4. Агент читает ответ через ctx agent page get --id <uuid>.
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "page", "get",
		"--id", created.ID,
	}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx agent page get failed: %v\nstderr=%s", err, stderr.String())
	}
	var got struct {
		Page    store.ActionPage `json:"page"`
		PageURL string           `json:"page_url"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode get output: %v", err)
	}
	if got.Page.Status != store.ActionPageStatusAnswered || got.Page.Response == nil ||
		got.Page.Response.SelectedIDs[0] != "go" || got.Page.Response.Comment != "Подходит отлично" ||
		got.PageURL != created.PageURL {
		t.Fatalf("unexpected get output: %+v", got)
	}

	// 5. Агент получает список через ctx agent page list --status answered (с page_url).
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "page", "list",
		"--status", "answered",
	}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx agent page list failed: %v\nstderr=%s", err, stderr.String())
	}
	var listed struct {
		Pages []struct {
			store.ActionPage
			PageURL string `json:"page_url"`
		} `json:"pages"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &listed); err != nil {
		t.Fatalf("decode list output: %v", err)
	}
	if len(listed.Pages) != 1 || listed.Pages[0].ID != created.ID || listed.Pages[0].PageURL != created.PageURL {
		t.Fatalf("unexpected list output: %+v", listed)
	}

	// 6. buildPageURL сохраняет path-префикс reverse proxy.
	prefixed, err := buildPageURL("https://sdd.internal/portal/", "/p/"+created.ID)
	if err != nil || prefixed != "https://sdd.internal/portal/p/"+created.ID {
		t.Fatalf("expected preserved base path, got %q err=%v", prefixed, err)
	}
}
