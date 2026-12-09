package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestRebrandCTXOnSSRPages(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin One",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-rebrand-admin"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-rebrand-admin")

	pages := []struct {
		name     string
		path     string
		auth     bool
		mustHave []string
	}{
		{name: "login_unauth_inbox", path: "/inbox", auth: false, mustHave: []string{"Вход — CTX", "Вход в рабочее пространство"}},
		{name: "inbox", path: "/inbox", auth: true, mustHave: []string{"Входящие — CTX", "<span>CTX</span>"}},
		{name: "tasks", path: "/tasks", auth: true, mustHave: []string{"Задачи — CTX", "<span>CTX</span>"}},
		{name: "specs", path: "/specs", auth: true, mustHave: []string{"Спецификации — CTX", "<span>CTX</span>"}},
		{name: "proposals", path: "/proposals", auth: true, mustHave: []string{"Предложения — CTX", "<span>CTX</span>"}},
		{name: "agents", path: "/agents", auth: true, mustHave: []string{"Агенты — CTX", "<span>CTX</span>"}},
		{name: "architecture", path: "/architecture", auth: true, mustHave: []string{"Архитектура — CTX", "<span>CTX</span>"}},
		{name: "events", path: "/events", auth: true, mustHave: []string{"События — CTX", "<span>CTX</span>"}},
		{name: "team", path: "/team", auth: true, mustHave: []string{"Команда — CTX", "CTX Hub", "<span>CTX</span>"}},
	}

	for _, tc := range pages {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, ts.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.auth {
				req.AddCookie(cookie)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s returned status %d", tc.path, resp.StatusCode)
			}
			body := string(raw)
			for _, want := range tc.mustHave {
				if !strings.Contains(body, want) {
					t.Errorf("%s missing expected brand string %q", tc.path, want)
				}
			}
			for _, forbidden := range []string{"SDD Harness", "control-plane"} {
				if strings.Contains(body, forbidden) {
					t.Errorf("%s must not contain legacy brand string %q", tc.path, forbidden)
				}
			}
		})
	}
}
