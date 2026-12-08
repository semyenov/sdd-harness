package openviking

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestACLAdminAndOVPackValidation(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/admin/") && strings.Contains(r.URL.Path, "/users"):
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"already_exists","message":"exists"}}`))
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/role"):
			_, _ = w.Write([]byte(`{"status":"ok","result":{"updated":true}}`))
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/admin/"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"not_found"}}`))
		case strings.Contains(r.URL.Path, "/acl"):
			_, _ = w.Write([]byte(`{"status":"ok","result":{"entries":[{"principal":"dev-1","level":"read"}]}}`))
		default:
			_, _ = w.Write([]byte(`{"status":"ok","result":{}}`))
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")

	// Невалидные URI/уровни/имена .ovpack отклоняются ДО HTTP.
	if err := c.GrantACL(context.Background(), "viking://agent/skills", "dev-1", "read"); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI on non-resource URI, got %v", err)
	}
	if err := c.GrantACL(context.Background(), "viking://resources/specs", "dev-1", "superadmin"); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI on invalid ACL level, got %v", err)
	}
	for _, bad := range []string{"", "../evil.ovpack", "/tmp/a.ovpack", "snap.tar.gz", ".ovpack"} {
		if _, err := ValidateOVPackFilename(bad); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("ValidateOVPackFilename(%q) expected ErrInvalidURI, got %v", bad, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on validation errors, got %d", calls.Load())
	}
	if okName, err := ValidateOVPackFilename("snap-2026.ovpack"); err != nil || okName != "snap-2026.ovpack" {
		t.Fatalf("expected valid filename, got %q err=%v", okName, err)
	}

	// SyncActor active=true falls back to AdminSetRole on 409; active=false treats 404 as nil.
	if err := c.SyncActor(context.Background(), "default", "dev-1", "user", true); err != nil {
		t.Fatalf("SyncActor active: %v", err)
	}
	if err := c.SyncActor(context.Background(), "default", "dev-1", "user", false); err != nil {
		t.Fatalf("SyncActor inactive 404: %v", err)
	}
	if _, err := c.GetACL(context.Background(), "viking://resources/specs"); err != nil {
		t.Fatalf("GetACL: %v", err)
	}
	if err := c.GrantACL(context.Background(), "viking://resources/specs", "dev-1", "read"); err != nil {
		t.Fatalf("GrantACL: %v", err)
	}
	if err := c.RevokeACL(context.Background(), "viking://resources/specs", "dev-1"); err != nil {
		t.Fatalf("RevokeACL: %v", err)
	}
}
