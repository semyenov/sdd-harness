package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestCLIAgentPageCloseAndWaitExitsOnClosed(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: st, Scanner: scanner})
	srv := httptest.NewServer(router)
	defer srv.Close()

	// 1. Создаем открытую страницу через CLI.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "page", "create",
		"--title", "Страница к закрытию",
		"--body", "Описание",
		"--mode", "confirm",
		"--option", "ok:Принять",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent page create failed: %v\nstderr=%s", err, stderr.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("unexpected create output: %s err=%v", stdout.String(), err)
	}

	// 2. Закрываем страницу через `ctx agent page close`.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "page", "close",
		"--id", created.ID,
		"--reason", "Подтверждено в чате",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent page close failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"status":"closed"`) || !strings.Contains(stdout.String(), `"close_reason":"Подтверждено в чате"`) {
		t.Fatalf("unexpected close output:\n%s", stdout.String())
	}

	// 3. `ctx agent page wait` немедленно завершается на закрытой странице, не дожидаясь таймаута.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "page", "wait",
		"--id", created.ID,
		"--timeout", (3 * time.Second).String(),
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent page wait on closed page failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"status":"closed"`) {
		t.Fatalf("expected closed status in wait output:\n%s", stdout.String())
	}

	// 4. Живое закрытие во время активного ожидания `ctx agent page wait` завершает команду через фоновый тикер до истечения таймаута.
	pLive, _, err := st.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Live close page",
		BodyMarkdown: "Body",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(250 * time.Millisecond)
		_, _, _ = st.CloseActionPage(context.Background(), pLive.ID, "dev-1", "Закрыто во время ожидания")
	}()
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "page", "wait",
		"--id", pLive.ID,
		"--timeout", (6 * time.Second).String(),
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent page wait on live-closed page failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"status":"closed"`) || !strings.Contains(stdout.String(), `"close_reason":"Закрыто во время ожидания"`) {
		t.Fatalf("expected live-closed status in wait output:\n%s", stdout.String())
	}
}
