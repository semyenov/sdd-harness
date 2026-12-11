package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestLegacyShortRoutesReturn404(t *testing.T) {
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

	legacyPaths := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/t/some-task-id"},
		{http.MethodPost, "/t/some-task-id/reply"},
		{http.MethodGet, "/s/some-spec-slug"},
		{http.MethodPost, "/s/some-spec-slug/open-decision"},
		{http.MethodGet, "/p/some-page-id"},
		{http.MethodPost, "/p/some-page-id/respond"},
		{http.MethodGet, "/r/some-review-id"},
	}

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	for _, tc := range legacyPaths {
		req, err := http.NewRequest(tc.method, ts.URL+tc.path, nil)
		if err != nil {
			t.Fatalf("new request %s %s: %v", tc.method, tc.path, err)
		}
		req.Header.Set("Authorization", "Bearer dev-tok")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", tc.method, tc.path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("legacy route %s %s returned status %d, want 404", tc.method, tc.path, resp.StatusCode)
		}
	}
}
