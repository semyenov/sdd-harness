package api_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSyncSchedulingFailures(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()
	if err := repo.UpsertActor(ctx, store.Actor{ID: "admin", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("token"), Active: true}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []store.Source{{Name: "a", Kind: "git", Enabled: true}, {Name: "b", Kind: "git", Enabled: true}, {Name: "c", Kind: "git", Enabled: true}, {Name: "disabled", Kind: "git", Enabled: false}} {
		if err := repo.UpsertSource(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	var attempted []string
	fail := true
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, Enqueue: func(_ context.Context, name string) error {
		attempted = append(attempted, name)
		if fail && (name == "b" || name == "new") {
			return errors.New("secret credential from upstream")
		}
		return nil
	}})
	ts := httptest.NewServer(router)
	defer ts.Close()
	post := func(path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer token")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(data)
	}
	status, body := post("/api/v1/sources/sync", `{}`)
	if status < 400 || strings.Contains(body, "credential") || strings.Contains(body, `"queued":true`) {
		t.Fatalf("unexpected failure response %d %s", status, body)
	}
	seen := map[string]int{}
	for _, name := range attempted {
		seen[name]++
	}
	for _, name := range []string{"a", "b", "c"} {
		if seen[name] != 1 {
			t.Errorf("source %q attempts = %d", name, seen[name])
		}
	}
	if seen["disabled"] != 0 {
		t.Error("disabled source attempted")
	}
	attempted = nil
	fail = false
	status, body = post("/api/v1/sources/sync", `{}`)
	if status != http.StatusOK || !strings.Contains(body, `"queued":true`) {
		t.Fatalf("retry: %d %s", status, body)
	}
	fail = true
	status, body = post("/api/v1/sources", `{"name":"new","kind":"git","config":{},"sync_now":true}`)
	if status < 400 || !strings.Contains(body, "may already be saved") || strings.Contains(body, "credential") {
		t.Fatalf("registration: %d %s", status, body)
	}
	if _, err := repo.GetSourceByName(ctx, "new"); err != nil {
		t.Fatalf("source was not saved: %v", err)
	}
	status, body = post("/api/v1/sources/sync", `{"source_name":"b"}`)
	if status < 400 || strings.Contains(body, "credential") {
		t.Fatalf("named sync: %d %s", status, body)
	}
}
