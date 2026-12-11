package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type AgentLeaseCmd struct {
	List     AgentLeaseListCmd     `cmd:"" default:"withargs" help:"Показать активные владения worktree (leases) агентов"`
	Register AgentLeaseRegisterCmd `cmd:"" help:"Зарегистрировать lease субагента в CTX Hub и создать .ctx/session.json"`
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
	printAgentLeaseTree(cli.stdout(), resp.Leases)
	return nil
}

func formatAgentLeaseLine(l store.AgentLease, orphanParent string) string {
	agent := l.AgentKind
	if agent == "" {
		agent = "agent"
	}
	rolePart := ""
	if strings.TrimSpace(l.Role) != "" {
		rolePart = ", role=" + l.Role
	}
	line := fmt.Sprintf("%s [%s/%s%s, phase=%s, state=%s, session=%s]", l.WorktreeKey, l.ActorID, agent, rolePart, l.Phase, l.State, l.SessionID)
	if orphanParent != "" {
		line += fmt.Sprintf(" (parent=%s, неактивен)", orphanParent)
	}
	if l.WaitingPageID != "" {
		line += " -> /pages/" + l.WaitingPageID
	}
	if l.ConflictSummary != "" {
		line += " | КОНФЛИКТ: " + l.ConflictSummary
	}
	return line
}

func printAgentLeaseTree(w interface{ Write([]byte) (int, error) }, leases []store.AgentLease) {
	byKey := make(map[string]store.AgentLease, len(leases))
	children := make(map[string][]store.AgentLease)
	for _, l := range leases {
		byKey[l.WorktreeKey] = l
	}
	roots := make([]store.AgentLease, 0, len(leases))
	for _, l := range leases {
		if l.ParentWorktreeKey != "" {
			if _, ok := byKey[l.ParentWorktreeKey]; ok {
				children[l.ParentWorktreeKey] = append(children[l.ParentWorktreeKey], l)
				continue
			}
		}
		roots = append(roots, l)
	}
	visited := make(map[string]bool, len(leases))
	var walk func(l store.AgentLease, depth int, orphanParent string)
	walk = func(l store.AgentLease, depth int, orphanParent string) {
		if visited[l.WorktreeKey] || depth > 16 {
			return
		}
		visited[l.WorktreeKey] = true
		prefix := "  - "
		if depth > 0 {
			prefix = strings.Repeat("  ", depth+1) + "|- "
		}
		fmt.Fprintln(w, prefix+formatAgentLeaseLine(l, orphanParent))
		for _, ch := range children[l.WorktreeKey] {
			walk(ch, depth+1, "")
		}
	}
	for _, r := range roots {
		orphanParent := ""
		if r.ParentWorktreeKey != "" {
			orphanParent = r.ParentWorktreeKey
		}
		walk(r, 0, orphanParent)
	}
	for _, l := range leases {
		if !visited[l.WorktreeKey] {
			walk(l, 0, l.ParentWorktreeKey)
		}
	}
}

type AgentLeaseRegisterCmd struct {
	Task          string `name:"task" aliases:"task-id" help:"Идентификатор или ключ задачи (например, SDD-28 или UUID)"`
	Role          string `name:"role" default:"worker" help:"Роль субагента (например, worker, reviewer, explorer)"`
	Dir           string `default:"." help:"Каталог worktree для регистрации lease"`
	Key           string `help:"Явный worktree_key (если пусто, вычисляется по каталогу и ветке)"`
	ParentKey     string `name:"parent-key" help:"Явный worktree_key родительской сессии (или SDD_PARENT_WORKTREE_KEY)"`
	ParentSession string `name:"parent-session" help:"Явный session_id родительской сессии (или SDD_PARENT_SESSION_ID)"`
	SessionID     string `name:"session-id" help:"Явный session_id агента"`
	Phase         string `default:"implement" help:"SDD-фаза сессии (spec, implement, review)"`
	JSON          bool   `name:"json" help:"Вывести результат в JSON"`
}

func (c *AgentLeaseRegisterCmd) Run(cli *CLI) error {
	ctx := context.Background()
	worktreeKey, repoName, branch, rootDir, sess := resolveWorktreeLeaseCoords(ctx, c.Dir, c.Key)
	if worktreeKey == "" {
		return fmt.Errorf("не удалось определить worktree_key для %s", c.Dir)
	}
	client := cli.clientForDir(rootDir)
	sessionID := resolveRealAgentSessionID(c.SessionID)
	if sessionID == "" && sess != nil {
		sessionID = contracts.SanitizeAgentSession(sess.AgentConversationID)
	}
	if sessionID == "" {
		sessionID = contracts.SanitizeAgentSession(fmt.Sprintf("subagent-%s-%d", strings.ReplaceAll(worktreeKey, "/", "-"), time.Now().UTC().UnixNano()))
	}
	role := strings.TrimSpace(c.Role)
	if role == "" {
		role = "worker"
	}
	agentKind := contracts.SanitizeAgentKind(firstNonEmptyStr(client.AgentKind, os.Getenv("SDD_AGENT_KIND"), role, "agent"))
	phase := contracts.SDDPhase(strings.TrimSpace(c.Phase))
	if !contracts.IsValidSDDPhase(phase) {
		if sess != nil && contracts.IsValidSDDPhase(sess.Phase) {
			phase = sess.Phase
		} else {
			phase = contracts.PhaseImplement
		}
	}
	taskID := strings.TrimSpace(c.Task)
	if taskID == "" && sess != nil {
		taskID = strings.TrimSpace(sess.TaskID)
	}
	if taskID != "" {
		if resolved, err := resolveTaskForClose(ctx, client, taskID); err == nil && resolved != nil && strings.TrimSpace(resolved.ID) != "" {
			taskID = strings.TrimSpace(resolved.ID)
		}
	}
	parentKey := contracts.SanitizeWorktreeKey(firstNonEmptyStr(c.ParentKey, os.Getenv("SDD_PARENT_WORKTREE_KEY")))
	parentSession := contracts.SanitizeAgentSession(firstNonEmptyStr(c.ParentSession, os.Getenv("SDD_PARENT_SESSION_ID")))
	activitySummary := fmt.Sprintf("subagent:%s registered", role)
	payload := map[string]any{
		"worktree_key":     worktreeKey,
		"task_id":          taskID,
		"repo_name":        repoName,
		"branch":           branch,
		"agent_kind":       agentKind,
		"session_id":       sessionID,
		"role":             strings.ToLower(role),
		"phase":            string(phase),
		"state":            store.AgentLeaseStateWorking,
		"activity_summary": activitySummary,
	}
	if parentKey != "" {
		payload["parent_worktree_key"] = parentKey
	}
	if parentSession != "" {
		payload["parent_session_id"] = parentSession
	}
	if _, err := client.DoJSON(ctx, "POST", "/api/v1/leases/heartbeat", payload); err != nil {
		return err
	}

	binding := harness.SessionBinding{
		WorktreeRoot: rootDir,
		RepoName:     repoName,
		Branch:       branch,
		Phase:        phase,
		TaskID:       taskID,
	}
	if sess != nil {
		binding = *sess
		if binding.WorktreeRoot == "" {
			binding.WorktreeRoot = rootDir
		}
		if repoName != "" {
			binding.RepoName = repoName
		}
		if branch != "" {
			binding.Branch = branch
		}
		if taskID != "" {
			binding.TaskID = taskID
		}
		binding.Phase = phase
	}
	binding.AgentConversationID = sessionID
	binding.AgentConversationOwner = agentKind
	binding.LeaseReleasedAt = ""
	if rootDir != "" {
		if err := ctxclient.SaveSessionBinding(rootDir, binding); err != nil {
			return err
		}
	}

	if c.JSON {
		resp := map[string]any{
			"session_id":   sessionID,
			"worktree_key": worktreeKey,
			"task_id":      taskID,
			"role":         strings.ToLower(role),
			"state":        store.AgentLeaseStateWorking,
		}
		if parentKey != "" {
			resp["parent_worktree_key"] = parentKey
		}
		if parentSession != "" {
			resp["parent_session_id"] = parentSession
		}
		out, _ := json.MarshalIndent(resp, "", "  ")
		fmt.Fprintln(cli.stdout(), string(out))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Lease зарегистрирован: session_id=%s worktree_key=%s (role=%s, state=%s)\n", sessionID, worktreeKey, role, store.AgentLeaseStateWorking)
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
	// Определяем реальный session_id из --session-id или переменных окружения агентской сессии.
	// Синтетические cli-<hex> сессии не генерируются, чтобы не вызывать самоблокировку вызывающего агента.
	sessionID := resolveRealAgentSessionID(c.SessionID)
	if sessionID == "" {
		raw, err := client.DoJSON(ctx, "POST", "/api/v1/leases/release", map[string]string{
			"worktree_key": worktreeKey,
		})
		var apiErr *ctxclient.APIError
		remoteNotFound := errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
		if err != nil && !remoteNotFound {
			return err
		}
		if sess != nil && rootDir != "" {
			sess.AgentConversationID = ""
			sess.AgentConversationOwner = ""
			sess.LeaseReleasedAt = time.Now().UTC().Format(time.RFC3339Nano)
			if branch != "" {
				sess.Branch = branch
			}
			_ = ctxclient.SaveSessionBinding(rootDir, *sess)
		}
		if c.JSON {
			if len(raw) > 0 && err == nil {
				fmt.Fprintln(cli.stdout(), string(raw))
			} else {
				out, _ := json.MarshalIndent(map[string]any{
					"worktree_key": worktreeKey,
					"status":       "claim_ready",
				}, "", "  ")
				fmt.Fprintln(cli.stdout(), string(out))
			}
			return nil
		}
		fmt.Fprintf(cli.stdout(), "Lease %s освобожден для захвата текущей агентской сессией на следующем действии.\n", worktreeKey)
		return nil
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
		sess.LeaseReleasedAt = ""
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
		sess.LeaseReleasedAt = time.Now().UTC().Format(time.RFC3339Nano)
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

func resolveRealAgentSessionID(explicit string) string {
	for _, candidate := range []string{
		explicit,
		os.Getenv("SDD_SESSION_ID"),
		os.Getenv("AGY_CONVERSATION_ID"),
		os.Getenv("CODEX_SESSION_ID"),
		os.Getenv("PI_SESSION_ID"),
	} {
		if id := contracts.SanitizeAgentSession(candidate); id != "" {
			return id
		}
	}
	return ""
}
