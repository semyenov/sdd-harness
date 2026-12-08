package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestVersionHeaderAndTeamOnboardingSnippet(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin",
		Name:      "Team Admin",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("admin-tok"),
		Active:    true,
	})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
		Version: "v0.2.0",
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Check X-SDD-Version header on /health.
	resp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("X-SDD-Version"); got != "v0.2.0" {
		t.Fatalf("expected X-SDD-Version=v0.2.0, got %q", got)
	}

	// 2. Login as admin and create a new actor via POST /team/actors.
	cookie, csrf := actorLoginCookieSession(t, ts, "admin-tok")
	form := url.Values{
		"csrf_token": {csrf},
		"id":         {"dev-onboard"},
		"name":       {"New Dev"},
		"role":       {"member"},
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/team/actors", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	postResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer postResp.Body.Close()
	rawBody, err := io.ReadAll(postResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	body := string(rawBody)
	for _, want := range []string{
		`id="one-time-onboarding-cmd"`,
		`/install.sh | sh`,
		`ctx setup --url`,
		`--token-stdin`,
		`Скопировать команду онбординга`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected /team response to contain %q", want)
		}
	}
}
