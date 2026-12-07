package openviking

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestActorIdentityPropagationAndRoleDowngrade(t *testing.T) {
	var gotUser, gotRole, gotAccount string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAccount = r.Header.Get("X-OpenViking-Account")
		gotUser = r.Header.Get("X-OpenViking-User")
		gotRole = r.Header.Get("X-OpenViking-Role")
		_, _ = w.Write([]byte(`{"status":"ok","result":{"resources":[]}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")
	defer c.CloseIdleConnections()

	// Попытка передать "admin" в пользовательский WithActorIdentity должна принудительно понижаться до "user".
	userCtx := WithActorIdentity(context.Background(), "acme", "dev-1", "admin")
	if _, err := c.Find(userCtx, "query", 5); err != nil {
		t.Fatalf("Find with user identity: %v", err)
	}
	if gotAccount != "acme" || gotUser != "dev-1" || gotRole != "user" {
		t.Fatalf("expected acme/dev-1/user, got %q/%q/%q", gotAccount, gotUser, gotRole)
	}

	// Системный publisher сохраняет роль admin.
	sysCtx := WithSystemPublisher(context.Background())
	if _, err := c.Find(sysCtx, "query", 5); err != nil {
		t.Fatalf("Find with system publisher: %v", err)
	}
	if gotUser != "control-plane" || gotRole != "admin" {
		t.Fatalf("expected control-plane/admin, got %q/%q", gotUser, gotRole)
	}

	// Fail-closed проверка неактивного или пустого актора.
	if err := ValidateActorForRead(false, "dev-1"); !errors.Is(err, ErrIdentityForbidden) {
		t.Fatalf("expected ErrIdentityForbidden for inactive actor, got %v", err)
	}
	if err := ValidateActorForRead(true, "bad\r\nid"); !errors.Is(err, ErrIdentityForbidden) {
		t.Fatalf("expected ErrIdentityForbidden for CRLF actor id, got %v", err)
	}
}
