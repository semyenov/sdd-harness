package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type AgentLeaseCmd struct {
	List     AgentLeaseListCmd     `cmd:"" default:"withargs" help:"Показать активные владения worktree (leases) агентов"`
	Takeover AgentLeaseTakeoverCmd `cmd:"" help:"Явно перехватить lease worktree на текущую сессию"`
	Release  AgentLeaseReleaseCmd  `cmd:"" help:"Освободить lease worktree"`
}

type AgentLeaseListCmd struct {
	Dir  string `default:"." help:"Каталог worktree или репозитория"`
	All  bool   `help:"Показать также освобожденные и истекшие leases"`
	JSON bool   `name:"json" help:"Вывести список leases в формате JSON"`
}

func (c *AgentLeaseListCmd) Run(cli *CLI) error {
	path := "/api/v1/leases?active_only=true"
	if c.All {
		path = "/api/v1/leases?active_only=false"
	}
	raw, err := cli.clientForDir(c.Dir).DoJSON(context.Background(), "GET", path, nil)
	if err != nil {
		return err
	}
	var resp struct {
		Leases []store.AgentLease `json:"leases"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	if c.JSON {
		out, _ := json.MarshalIndent(resp.Leases, "", "  ")
		fmt.Fprintln(cli.stdout(), string(out))
		return nil
	}
	if len(resp.Leases) == 0 {
		fmt.Fprintln(cli.stdout(), "Активных leases нет.")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Активные агенты / leases (%d):\n", len(resp.Leases))
	for _, l := range resp.Leases {
		agent := l.AgentKind
		if agent == "" {
			agent = "agent"
		}
		line := fmt.Sprintf("  - %s [%s/%s, phase=%s, state=%s, session=%s]", l.WorktreeKey, l.ActorID, agent, l.Phase, l.State, l.SessionID)
		if l.WaitingPageID != "" {
			line += " -> /p/" + l.WaitingPageID
		}
		if l.ConflictSummary != "" {
			line += " | КОНФЛИКТ: " + l.ConflictSummary
		}
		fmt.Fprintln(cli.stdout(), line)
	}
	return nil
}

type AgentLeaseTakeoverCmd struct {
	Dir       string `default:"." help:"Каталог worktree для перехвата lease"`
	Key       string `help:"Явный worktree_key (если пусто, вычисляется по каталогу и ветке)"`
	SessionID string `name:"session-id" help:"Явный session_id нового владельца"`
	Reason    string `help:"Причина перехвата"`
	JSON      bool   `name:"json" help:"Вывести результат в JSON"`
}

func (c *AgentLeaseTakeoverCmd) Run(cli *CLI) error {
	ctx := context.Background()
	worktreeKey, repoName, branch, rootDir, sess := resolveWorktreeLeaseCoords(ctx, c.Dir, c.Key)
	if worktreeKey == "" {
		return fmt.Errorf("не удалось определить worktree_key для %s", c.Dir)
	}
	client := cli.clientForDir(rootDir)
	// Не подставляем старый AgentConversationID из .ctx/session.json целевого worktree при takeover:
	// берем явный --session-id, переменную окружения SDD_SESSION_ID или генерируем новый cli-идентификатор.
	sessionID := contracts.SanitizeAgentSession(c.SessionID)
	if sessionID == "" {
		sessionID = contracts.SanitizeAgentSession(os.Getenv("SDD_SESSION_ID"))
	}
	if sessionID == "" {
		sessionID = "cli-" + uuid.NewString()[:12]
	}
	agentKind := contracts.SanitizeAgentKind(firstNonEmptyStr(client.AgentKind, os.Getenv("SDD_AGENT_KIND"), "agent"))
	phase := contracts.PhaseSpec
	taskID := ""
	if sess != nil {
		if contracts.IsValidSDDPhase(sess.Phase) {
			phase = sess.Phase
		}
		taskID = strings.TrimSpace(sess.TaskID)
	}
	payload := map[string]any{
		"worktree_key": worktreeKey,
		"task_id":      taskID,
		"repo_name":    repoName,
		"branch":       branch,
		"agent_kind":   agentKind,
		"session_id":   sessionID,
		"phase":        string(phase),
		"state":        store.AgentLeaseStateWorking,
		"reason":       strings.TrimSpace(c.Reason),
	}
	raw, err := client.DoJSON(ctx, "POST", "/api/v1/leases/takeover", payload)
	if err != nil {
		return err
	}
	// Обновляем локального владельца в .ctx/session.json корня worktree, если файл существует.
	if sess != nil && rootDir != "" {
		sess.AgentConversationID = sessionID
		sess.AgentConversationOwner = agentKind
		if branch != "" {
			sess.Branch = branch
		}
		_ = ctxclient.SaveSessionBinding(rootDir, *sess)
	}
	if c.JSON {
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	var resp struct {
		Lease store.AgentLease `json:"lease"`
	}
	_ = json.Unmarshal(raw, &resp)
	fmt.Fprintf(cli.stdout(), "Lease %s перехвачен сессией %s (%s, phase=%s).\n", resp.Lease.WorktreeKey, resp.Lease.SessionID, resp.Lease.AgentKind, resp.Lease.Phase)
	return nil
}

type AgentLeaseReleaseCmd struct {
	Dir  string `default:"." help:"Каталог worktree для освобождения lease"`
	Key  string `help:"Явный worktree_key"`
	JSON bool   `name:"json" help:"Вывести результат в JSON"`
}

func (c *AgentLeaseReleaseCmd) Run(cli *CLI) error {
	ctx := context.Background()
	worktreeKey, _, _, rootDir, sess := resolveWorktreeLeaseCoords(ctx, c.Dir, c.Key)
	if worktreeKey == "" {
		return fmt.Errorf("не удалось определить worktree_key для %s", c.Dir)
	}
	raw, err := cli.clientForDir(rootDir).DoJSON(ctx, "POST", "/api/v1/leases/release", map[string]string{
		"worktree_key": worktreeKey,
	})
	if err != nil {
		return err
	}
	// Сбрасываем локального владельца в .ctx/session.json, чтобы harnessd сразу освободил worktree.
	if sess != nil && rootDir != "" {
		sess.AgentConversationID = ""
		sess.AgentConversationOwner = ""
		_ = ctxclient.SaveSessionBinding(rootDir, *sess)
	}
	if c.JSON {
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Lease %s освобожден.\n", worktreeKey)
	return nil
}

func findWorktreeRootForLease(absDir string) string {
	cur := filepath.Clean(absDir)
	for {
		if harness.HasSessionFile(cur) {
			return cur
		}
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(absDir)
		}
		cur = parent
	}
}

func resolveWorktreeLeaseCoords(ctx context.Context, dir, explicitKey string) (worktreeKey, repoName, branch, rootDir string, sess *harness.SessionBinding) {
	target := strings.TrimSpace(dir)
	if target == "" {
		target = "."
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = target
	}
	rootDir = findWorktreeRootForLease(abs)
	if loaded, err := ctxclient.LoadSessionBinding(rootDir); err == nil && loaded != nil {
		sess = loaded
		repoName = strings.TrimSpace(loaded.RepoName)
	}
	branch, _ = ctxclient.GitCurrentBranch(ctx, rootDir)
	if branch == "HEAD" || branch == "DETACHED" {
		branch = ""
	}
	if key := contracts.SanitizeWorktreeKey(explicitKey); key != "" {
		return key, repoName, branch, rootDir, sess
	}
	return harness.WorktreeLogicalKey(repoName, rootDir, branch), repoName, branch, rootDir, sess
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
