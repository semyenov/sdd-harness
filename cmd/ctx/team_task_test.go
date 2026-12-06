package main

import (
	"bytes"
	"encoding/json"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTeamTaskAcrossCheckouts(t *testing.T) {
	repo := store.NewMemoryStore()
	for _, id := range []string{"alice", "bob"} {
		if err := repo.UpsertActor(t.Context(), store.Actor{ID: id, Name: id, Role: contracts.RoleMember, Active: true, TokenHash: store.HashToken(id)}); err != nil {
			t.Fatal(err)
		}
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo})
	srv := httptest.NewServer(router)
	defer srv.Close()
	invoke := func(actor string, args ...string) (string, error) {
		var out, diagnostics bytes.Buffer
		base := []string{"--url", srv.URL, "--token", actor, "agent", "team-task"}
		err := runCLI(append(base, args...), nil, &out, &diagnostics)
		return out.String(), err
	}
	var expected string
	for _, actor := range []string{"alice", "bob"} {
		dir := filepath.Join(t.TempDir(), "openspec", "changes", "demo")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		raw, err := invoke(actor, "ensure", "--project", "demo", "--ticket", "T-1", "--title", "Contract", "--change-dir", dir)
		if err != nil {
			t.Fatal(err)
		}
		var task api.ProjectTaskIdentity
		if err = json.Unmarshal([]byte(raw), &task); err != nil {
			t.Fatal(err)
		}
		bound, err := ctxclient.SharedTaskID(dir, false)
		if err != nil || bound != task.ID || (expected != "" && expected != bound) {
			t.Fatalf("binding %s %s %v", bound, expected, err)
		}
		expected = bound
		if _, err = invoke(actor, "open", "--project", "demo", "--ticket", "T-1"); err != nil {
			t.Fatal(err)
		}
		if _, err = invoke(actor, "mine", "--project", "demo"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := invoke("bob", "update", "--id", expected, "--input", `{"action":"accept"}`); err == nil {
		t.Fatal("agent accepted its own result")
	}
	srv.Close()
	if _, err := invoke("bob", "open", "--project", "demo", "--ticket", "T-1"); err == nil {
		t.Fatal("false offline success")
	}
}
