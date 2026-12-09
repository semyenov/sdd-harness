package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestCLIAgentMailSubscribeAndUnsubscribe(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	tok := "tok-cli-sub"
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken(tok),
		Active:    true,
	})
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "CLI subscribe task",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	sc, err := security.NewScanner()
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, Scanner: sc})
	ts := httptest.NewServer(router)
	defer ts.Close()

	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("CONTROL_PLANE_URL", ts.URL)
	t.Setenv("CONTROL_PLANE_TOKEN", tok)

	var out, errOut bytes.Buffer
	if err := runCLI([]string{
		"agent", "mail", "subscribe",
		"--task-id", task.ID,
		"--address", "codex@sdd-harness/feat-cli",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("mail subscribe failed: %v (stderr=%s)", err, errOut.String())
	}

	subs, err := repo.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("list subs: %v", err)
	}
	found := false
	for _, s := range subs {
		if s.SubscriberAddress == "codex@sdd-harness/feat-cli" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected codex@sdd-harness/feat-cli subscribed, got %+v", subs)
	}

	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"agent", "mail", "unsubscribe",
		"--task-id", task.ID,
		"--address", "codex@sdd-harness/feat-cli",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("mail unsubscribe failed: %v (stderr=%s)", err, errOut.String())
	}

	subsAfter, _ := repo.ListTaskSubscriptions(ctx, task.ID)
	for _, s := range subsAfter {
		if s.SubscriberAddress == "codex@sdd-harness/feat-cli" {
			t.Fatalf("expected codex@sdd-harness/feat-cli unsubscribed")
		}
	}
}
