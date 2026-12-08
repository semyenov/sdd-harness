package openviking

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSkillManagerCRUDAndNameValidation(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/skills":
			_, _ = w.Write([]byte(`{"status":"ok","result":{"skills":[{"name":"sdd-harness","uri":"viking://agent/skills/sdd-harness","description":"SDD workflow"}]}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/skills/find":
			_, _ = w.Write([]byte(`{"status":"ok","result":{"skills":[{"name":"sdd-harness","uri":"viking://agent/skills/sdd-harness","score":0.91}]}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/skills/sdd-harness":
			_, _ = w.Write([]byte(`{"status":"ok","result":{"name":"sdd-harness","content":"# Skill"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/skills/validate":
			_, _ = w.Write([]byte(`{"status":"ok","result":{"valid":true}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/skills/sdd-harness":
			_, _ = w.Write([]byte(`{"status":"ok","result":{"updated":true}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/skills/sdd-harness":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"not_found","message":"missing"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")

	// Недопустимые имена скиллов отклоняются до HTTP.
	for _, bad := range []string{"", "../evil", "a/b", "bad name"} {
		if _, err := c.GetSkill(context.Background(), bad); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("GetSkill(%q) expected ErrInvalidURI, got %v", bad, err)
		}
		if err := c.UpdateSkill(context.Background(), bad, "# body"); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("UpdateSkill(%q) expected ErrInvalidURI, got %v", bad, err)
		}
		if err := c.DeleteSkill(context.Background(), bad); !errors.Is(err, ErrInvalidURI) {
			t.Fatalf("DeleteSkill(%q) expected ErrInvalidURI, got %v", bad, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls for invalid skill names, got %d", calls.Load())
	}

	skills, err := c.ListSkills(context.Background())
	if err != nil || len(skills) != 1 || skills[0].Name != "sdd-harness" {
		t.Fatalf("ListSkills: %+v err=%v", skills, err)
	}
	found, err := c.FindSkills(context.Background(), "sdd", 5)
	if err != nil || len(found) != 1 || found[0].Score != 0.91 {
		t.Fatalf("FindSkills: %+v err=%v", found, err)
	}
	got, err := c.GetSkill(context.Background(), "sdd-harness")
	if err != nil || got["name"] != "sdd-harness" {
		t.Fatalf("GetSkill: %#v err=%v", got, err)
	}
	val, err := c.ValidateSkill(context.Background(), "# Skill")
	if err != nil || !val.Valid {
		t.Fatalf("ValidateSkill: %+v err=%v", val, err)
	}
	if err := c.UpdateSkill(context.Background(), "sdd-harness", "# Updated"); err != nil {
		t.Fatalf("UpdateSkill: %v", err)
	}
	// DeleteSkill 404 is idempotent nil.
	if err := c.DeleteSkill(context.Background(), "sdd-harness"); err != nil {
		t.Fatalf("DeleteSkill 404 idempotent: %v", err)
	}
}
