package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestCLIAgentMailSendToWorktreeToSessionAndList(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	if err := st.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev1-tok"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(ctx, store.CreateTaskInput{Title: "Peer CLI", TicketKey: "SDD-99", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: st, Scanner: scanner})
	srv := httptest.NewServer(router)
	defer srv.Close()

	// Регистрируем активный lease для целевого worktree feat/b (sess-b).
	hbBody, _ := json.Marshal(map[string]any{
		"worktree_key": "sdd-harness/feat/b",
		"repo_name":    "sdd-harness",
		"branch":       "feat/b",
		"task_id":      task.ID,
		"agent_kind":   "agy",
		"session_id":   "sess-b",
		"phase":        "implement",
		"state":        "working",
	})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/leases/heartbeat", bytes.NewReader(hbBody))
	req.Header.Set("Authorization", "Bearer dev1-tok")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("heartbeat failed: err=%v status=%v", err, resp)
	}
	_ = resp.Body.Close()

	// 1. Создаем worktree-каталог агента sess-a (с .ctx/session.json без task_id) и отправляем consult через --to-worktree feat/b.
	wtA := t.TempDir()
	sessPath := harness.SessionFilePath(wtA)
	if err := os.MkdirAll(filepath.Dir(sessPath), 0o755); err != nil {
		t.Fatal(err)
	}
	sessRaw, _ := json.Marshal(harness.SessionBinding{
		SessionID:              "sess-a",
		AgentConversationID:    "sess-a",
		AgentConversationOwner: "agy",
		Phase:                  contracts.PhaseImplement,
	})
	if err := os.WriteFile(sessPath, sessRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "send",
		"--dir", wtA,
		"--kind", "consult",
		"--to-worktree", "feat/b",
		"--body", "Check schema compatibility",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail send --to-worktree failed: %v\nstderr=%s", err, stderr.String())
	}
	var sendResp struct {
		Message struct {
			ID                   string `json:"id"`
			RecipientActorID     string `json:"recipient_actor_id"`
			RecipientSessionID   string `json:"recipient_session_id"`
			RecipientWorktreeKey string `json:"recipient_worktree_key"`
		} `json:"message"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &sendResp); err != nil {
		t.Fatalf("decode send output: %v raw=%s", err, stdout.String())
	}
	if sendResp.Message.RecipientActorID != "dev-1" || sendResp.Message.RecipientSessionID != "sess-b" || sendResp.Message.RecipientWorktreeKey != "sdd-harness/feat/b" {
		t.Fatalf("unexpected resolved recipient: %+v", sendResp.Message)
	}

	// 2. Читаем тред через алиас `ctx agent mail list --task-id <id>`.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "list",
		"--task-id", task.ID,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail list failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Check schema compatibility") {
		t.Fatalf("expected message in mail list output, got: %s", stdout.String())
	}

	// 3. Отправляем consult через --to-session sess-b.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "send",
		"--dir", wtA,
		"--kind", "consult",
		"--to-session", "sess-b",
		"--body", "Direct session consult",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail send --to-session failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"recipient_session_id":"sess-b"`) {
		t.Fatalf("expected recipient_session_id=sess-b in output, got: %s", stdout.String())
	}

	// 4. Фильтр --to отсекает чужого актора; неоднозначность --to-session предлагает уточнить --to-worktree.
	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	hbBody2, _ := json.Marshal(map[string]any{
		"worktree_key": "sdd-harness/feat/c",
		"repo_name":    "sdd-harness",
		"branch":       "feat/c",
		"task_id":      task.ID,
		"agent_kind":   "agy",
		"session_id":   "sess-b",
		"phase":        "implement",
		"state":        "working",
	})
	req2, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/leases/heartbeat", bytes.NewReader(hbBody2))
	req2.Header.Set("Authorization", "Bearer dev1-tok")
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("heartbeat 2 failed: err=%v status=%v", err, resp2)
	}
	_ = resp2.Body.Close()

	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "send",
		"--dir", wtA,
		"--kind", "consult",
		"--to", "dev-2",
		"--to-worktree", "feat/b",
		"--body", "Wrong actor filter",
	}, nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "не найден активный lease") {
		t.Fatalf("expected no matching lease for --to dev-2, got err=%v", err)
	}

	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "send",
		"--dir", wtA,
		"--kind", "consult",
		"--to-session", "sess-b",
		"--body", "Ambiguous session",
	}, nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "уточните --to-worktree") {
		t.Fatalf("expected ambiguity hint for --to-session, got err=%v", err)
	}
}
