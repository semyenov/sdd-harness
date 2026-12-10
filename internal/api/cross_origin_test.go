package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestCrossOriginProtectionMiddleware(t *testing.T) {
	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})

	t.Run("rejects cross-site POST with 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for cross-site POST, got %d (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("allows same-origin POST past cross-origin protection", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		if rec.Code == http.StatusForbidden {
			t.Fatalf("expected same-origin POST to pass CrossOriginProtection, got 403 (body=%s)", rec.Body.String())
		}
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized from auth middleware, got %d", rec.Code)
		}
	})

	t.Run("allows POST without browser Sec-Fetch-Site or Origin header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		if rec.Code == http.StatusForbidden {
			t.Fatalf("expected headerless POST to pass CrossOriginProtection, got 403 (body=%s)", rec.Body.String())
		}
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized from auth middleware, got %d", rec.Code)
		}
	})
}
