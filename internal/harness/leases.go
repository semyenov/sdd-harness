package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/gitops"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

// RemoteLease -- компактный in-memory снимок удаленного lease из control-plane.
type RemoteLease struct {
	WorktreeKey     string             `json:"worktree_key"`
	TaskID          string             `json:"task_id,omitempty"`
	RepoName        string             `json:"repo_name,omitempty"`
	Branch          string             `json:"branch,omitempty"`
	ActorID         string             `json:"actor_id"`
	AgentKind       string             `json:"agent_kind,omitempty"`
	SessionID       string             `json:"session_id"`
	Phase           contracts.SDDPhase `json:"phase"`
	State           string             `json:"state"`
	WaitingPageID   string             `json:"waiting_page_id,omitempty"`
	ConflictSummary string             `json:"conflict_summary,omitempty"`
	ActivitySummary string             `json:"activity_summary,omitempty"`
	TaskProgress    string             `json:"task_progress,omitempty"`
	HeartbeatAt     time.Time          `json:"heartbeat_at"`
	ExpiresAt       time.Time          `json:"expires_at"`
}

func resolveGitDirFast(worktreeRoot string) string {
	root := strings.TrimSpace(worktreeRoot)
	if root == "" {
		return ""
	}
	dotGit := filepath.Join(root, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		return dotGit
	}
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(line, "gitdir:") {
		return ""
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	return filepath.Clean(target)
}

// readGitBranchFast читает текущую ветку из .git/HEAD без запуска подпроцесса git (<0.1ms).
// Для detached HEAD или не-git каталога возвращает пустую строку.
func readGitBranchFast(worktreeRoot string) string {
	gitDir := resolveGitDirFast(worktreeRoot)
	if gitDir == "" {
		return ""
	}
	headRaw, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(headRaw))
	const refPrefix = "ref: refs/heads/"
	if strings.HasPrefix(head, refPrefix) {
		return strings.TrimSpace(strings.TrimPrefix(head, refPrefix))
	}
	return ""
}

// hasGitMergeHeadFast проверяет наличие MERGE_HEAD в gitdir worktree без запуска подпроцесса git (<0.1ms).
func hasGitMergeHeadFast(worktreeRoot string) bool {
	gitDir := resolveGitDirFast(worktreeRoot)
	if gitDir == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(gitDir, "MERGE_HEAD"))
	return err == nil && !st.IsDir()
}

// listGitUnmergedPaths возвращает точное множество относительных путей (со слэшами `/`)
// текущих unmerged-файлов в worktree. Вызывается только при наличии MERGE_HEAD.
func listGitUnmergedPaths(worktreeRoot string) map[string]struct{} {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := gitops.NewReadOnlyCommand(ctx, "", "-C", worktreeRoot, "diff", "--name-only", "--diff-filter=U", "-z")
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	paths := make(map[string]struct{})
	for _, raw := range strings.Split(string(out), "\x00") {
		p := strings.TrimPrefix(filepath.ToSlash(raw), "./")
		if p != "" {
			paths[p] = struct{}{}
		}
	}
	if len(paths) == 0 {
		return nil
	}
	return paths
}

// WorktreeLogicalKey формирует безопасный логический ключ <repo>/<branch-or-dir> без локального пути ФС хоста.
func WorktreeLogicalKey(repoName, worktreeRoot, branch string) string {
	repo := strings.TrimSpace(repoName)
	if repo == "" && worktreeRoot != "" {
		clean := filepath.Clean(worktreeRoot)
		if filepath.Base(filepath.Dir(clean)) == ".worktrees" {
			repo = filepath.Base(filepath.Dir(filepath.Dir(clean)))
		} else {
			repo = filepath.Base(clean)
		}
	}
	suffix := strings.TrimSpace(branch)
	if suffix == "HEAD" || suffix == "DETACHED" {
		suffix = ""
	}
	if suffix == "" && worktreeRoot != "" {
		suffix = filepath.Base(filepath.Clean(worktreeRoot))
	}
	raw := suffix
	if repo != "" && suffix != "" && repo != suffix {
		raw = repo + "/" + suffix
	} else if repo != "" {
		raw = repo
	}
	return contracts.NormalizeWorktreeKey(raw)
}

func worktreeBranchForSession(s *SessionBinding) string {
	if s == nil {
		return ""
	}
	if b := strings.TrimSpace(s.Branch); b != "" && b != "HEAD" && b != "DETACHED" {
		return b
	}
	if s.SpecSlug != "" {
		return "feat/" + s.SpecSlug
	}
	return ""
}

func worktreeKeyForSession(s *SessionBinding) string {
	if s == nil {
		return ""
	}
	return WorktreeLogicalKey(s.RepoName, s.WorktreeRoot, worktreeBranchForSession(s))
}

// SyncRemoteLeases обновляет in-memory кэш активных удаленных leases в Engine без блокировки хуков.
func (e *Engine) SyncRemoteLeases(leases []RemoteLease) {
	now := time.Now().UTC()
	next := make(map[string]RemoteLease, len(leases))
	for _, l := range leases {
		key := contracts.SanitizeWorktreeKey(l.WorktreeKey)
		if key == "" || l.State == "released" || !l.ExpiresAt.After(now) {
			continue
		}
		l.WorktreeKey = key
		next[key] = l
	}
	e.mu.Lock()
	e.remoteLeases = next
	e.mu.Unlock()
}

// HandleRemoteLeaseEvent синхронизирует локальное состояние владения в Engine при SSE agent_lease.updated
// (takeover или release из UI/CLI), предотвращая воскрешение освобожденного lease и устаревшие блокировки.
func (e *Engine) HandleRemoteLeaseEvent(action, worktreeKey, actorID, agentKind, sessionID string) {
	key := contracts.SanitizeWorktreeKey(worktreeKey)
	if key == "" {
		return
	}
	act := strings.ToLower(strings.TrimSpace(action))
	now := time.Now().UTC()

	e.mu.Lock()
	defer e.mu.Unlock()

	if act == "released" {
		delete(e.remoteLeases, key)
		for _, s := range e.sessions {
			if s == nil {
				continue
			}
			wk := worktreeKeyForSession(s)
			altKey := WorktreeLogicalKey(s.RepoName, s.WorktreeRoot, "")
			if wk != key && altKey != key {
				continue
			}
			localSess := firstNonEmpty(strings.TrimSpace(s.LastHookSessionID), strings.TrimSpace(s.AgentConversationID))
			if sessionID == "" || localSess == "" || localSess == strings.TrimSpace(sessionID) {
				s.LastHookSessionID = ""
				s.LastAgentKind = ""
				s.LastActivitySummary = ""
				s.AgentConversationID = ""
				s.AgentConversationOwner = ""
				s.IsBusy = false
				s.LeaseReleased = true
			}
		}
		return
	}
	if act == "takeover" {
		if e.remoteLeases == nil {
			e.remoteLeases = make(map[string]RemoteLease)
		}
		e.remoteLeases[key] = RemoteLease{
			WorktreeKey: key,
			ActorID:     strings.TrimSpace(actorID),
			AgentKind:   contracts.SanitizeAgentKind(agentKind),
			SessionID:   contracts.SanitizeAgentSession(sessionID),
			State:       "working",
			HeartbeatAt: now,
			ExpiresAt:   now.Add(120 * time.Second),
		}
		for _, s := range e.sessions {
			if s == nil {
				continue
			}
			wk := worktreeKeyForSession(s)
			altKey := WorktreeLogicalKey(s.RepoName, s.WorktreeRoot, "")
			if wk != key && altKey != key {
				continue
			}
			newActor := strings.TrimSpace(actorID)
			newSess := contracts.SanitizeAgentSession(sessionID)
			localActor := strings.TrimSpace(s.ActorID)
			localSess := firstNonEmpty(strings.TrimSpace(s.LastHookSessionID), strings.TrimSpace(s.AgentConversationID))
			actorChanged := newActor != "" && localActor != "" && !isPlaceholderActorID(localActor) && localActor != newActor
			sessChanged := newSess != "" && localSess != "" && localSess != newSess
			if actorChanged || sessChanged {
				s.LastHookSessionID = ""
				s.LastAgentKind = ""
				s.LastActivitySummary = ""
				s.AgentConversationID = ""
				s.AgentConversationOwner = ""
				s.IsBusy = false
			}
		}
	}
}

func hasActiveLocalOwnerLocked(s *SessionBinding, now time.Time) (string, string, bool) {
	if s == nil || s.LeaseReleased {
		return "", "", false
	}
	ownerAgent := string(s.LastAgentKind)
	if ownerAgent == "" {
		ownerAgent = strings.TrimSpace(s.AgentConversationOwner)
	}
	ownerSess := strings.TrimSpace(s.LastHookSessionID)
	if ownerSess == "" {
		ownerSess = strings.TrimSpace(s.AgentConversationID)
	}
	if ownerAgent == "" && ownerSess == "" {
		return "", "", false
	}
	if !s.LastActiveAt.IsZero() {
		if !s.IsBusy && now.Sub(s.LastActiveAt) > 30*time.Minute {
			return "", "", false
		}
		if s.IsBusy && now.Sub(s.LastActiveAt) > 2*time.Hour {
			return "", "", false
		}
	}
	return ownerAgent, ownerSess, true
}

// CheckWorktreeLeaseConflict проверяет конфликт владения строго по in-memory состоянию (<1ms, без сети и диска).
// В тексте причины используется только логический worktree_key (без абсолютных путей ФС хоста).
func (e *Engine) CheckWorktreeLeaseConflict(sess *SessionBinding, req hookwire.Request) (bool, string) {
	if sess == nil {
		return false, ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.checkWorktreeLeaseConflictLocked(sess, req, time.Now().UTC())
}

func isClaimReadyCLIOwner(agentKind, sessionID, worktreeSessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if strings.HasPrefix(sid, "ctx-cli-") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(agentKind), "agent") && (sid == "" || sid == strings.TrimSpace(worktreeSessionID)) {
		return true
	}
	return false
}

// CheckAndClaimWorktreeLease атомарно под одним e.mu.Lock проверяет конфликт владения
// (локальный и удаленный) и при свободном worktree немедленно закрепляет локальное владение
// за вызывающей агентской сессией (исключая TOCTOU-гонку между двумя одновременными PreToolUse).
func (e *Engine) CheckAndClaimWorktreeLease(sess *SessionBinding, req hookwire.Request) (conflict bool, reason string, claimed bool) {
	if sess == nil {
		return false, "", false
	}
	now := time.Now().UTC()
	incomingSess := strings.TrimSpace(req.SessionID)

	e.mu.Lock()
	defer e.mu.Unlock()

	if c, r := e.checkWorktreeLeaseConflictLocked(sess, req, now); c {
		return true, r, false
	}
	if req.Agent != "" && incomingSess != "" {
		ownerAgent, ownerSess, hasActiveOwner := hasActiveLocalOwnerLocked(sess, now)
		if !hasActiveOwner || isClaimReadyCLIOwner(ownerAgent, ownerSess, sess.SessionID) {
			sess.LastAgentKind = req.Agent
			sess.LastHookSessionID = incomingSess
			sess.LeaseReleased = false
			sess.IsBusy = true
			sess.LastActiveAt = now
			return false, "", true
		}
	}
	return false, "", false
}

func (e *Engine) checkWorktreeLeaseConflictLocked(sess *SessionBinding, req hookwire.Request, now time.Time) (bool, string) {
	incomingAgent := strings.TrimSpace(string(req.Agent))
	incomingSess := strings.TrimSpace(req.SessionID)

	wk := worktreeKeyForSession(sess)
	displayKey := firstNonEmpty(wk, WorktreeLogicalKey(sess.RepoName, sess.WorktreeRoot, ""), "worktree")

	// 1. Локальная проверка владельца активного worktree.
	if ownerAgent, ownerSess, active := hasActiveLocalOwnerLocked(sess, now); active && !isClaimReadyCLIOwner(ownerAgent, ownerSess, sess.SessionID) {
		agentMismatch := ownerAgent != "" && (incomingAgent == "" || !strings.EqualFold(ownerAgent, incomingAgent))
		sessMismatch := ownerSess != "" && (incomingSess == "" || ownerSess != incomingSess)
		if agentMismatch || sessMismatch {
			return true, fmt.Sprintf(
				"worktree %s занят активной сессией %s (session=%s); для явного перехвата выполните: ctx agent lease takeover --key %s",
				displayKey, firstNonEmpty(ownerAgent, "agent"), firstNonEmpty(ownerSess, "unknown"), displayKey,
			)
		}
	}

	// 2. Проверка по кэшированному удаленному lease из control-plane.
	if len(e.remoteLeases) > 0 {
		altKey := WorktreeLogicalKey(sess.RepoName, sess.WorktreeRoot, "")
		for _, candidate := range []string{wk, altKey} {
			if candidate == "" {
				continue
			}
			rl, ok := e.remoteLeases[candidate]
			if !ok || rl.State == "released" || !rl.ExpiresAt.After(now) {
				continue
			}
			actorMismatch := rl.ActorID != "" && strings.TrimSpace(sess.ActorID) != "" &&
				!isPlaceholderActorID(sess.ActorID) && rl.ActorID != strings.TrimSpace(sess.ActorID)
			if !actorMismatch {
				if strings.HasPrefix(strings.TrimSpace(rl.SessionID), "ctx-cli-") {
					continue
				}
				if strings.TrimSpace(rl.SessionID) != "" && strings.TrimSpace(rl.SessionID) == strings.TrimSpace(sess.SessionID) &&
					(rl.AgentKind == "" || strings.EqualFold(rl.AgentKind, "agent") || strings.EqualFold(rl.AgentKind, incomingAgent)) {
					continue
				}
			}
			sessMismatch := rl.SessionID != "" && (incomingSess == "" || rl.SessionID != incomingSess)
			if actorMismatch || sessMismatch {
				return true, fmt.Sprintf(
					"worktree %s занят удаленным lease %s (%s, session=%s); для явного перехвата выполните: ctx agent lease takeover --key %s",
					candidate, rl.ActorID, firstNonEmpty(rl.AgentKind, "agent"), rl.SessionID, candidate,
				)
			}
		}
	}
	return false, ""
}

func (d *Daemon) notifyLeaseDirty() {
	if d.leaseWakeCh == nil {
		return
	}
	select {
	case d.leaseWakeCh <- struct{}{}:
	default:
	}
}

func (d *Daemon) leaseLoop(ctx context.Context) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	if isPlaceholderActorID(d.currentActorID()) {
		_ = d.ResolveActorFromControlPlane(ctx)
	}
	d.syncLeasesOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.syncLeasesOnce(ctx)
		case <-d.leaseWakeCh:
			d.syncLeasesOnce(ctx)
		}
	}
}

// syncLeasesOnce асинхронно отправляет heartbeats активных сессий, обновляет in-memory кэш
// удаленных leases и карту затронутых файлов по активным worktree (fail-open).
func (d *Daemon) syncLeasesOnce(ctx context.Context) {
	if d.engine == nil {
		return
	}
	d.engine.RefreshTouchedFiles(ctx)

	baseURL := strings.TrimRight(strings.TrimSpace(d.cfg.ControlPlaneURL), "/")
	if baseURL == "" {
		return
	}

	for _, sess := range d.engine.SessionsSnapshot() {
		if sess.IsFallback || sess.LeaseReleased || !isActiveWorktreeDir(sess.WorktreeRoot) {
			continue
		}
		if sess.Phase == contracts.PhaseSpec && strings.TrimSpace(sess.SpecSlug) == "" {
			continue
		}
		// Отправляем heartbeat только если известен реальный session_id агента (не UUID .ctx/session.json).
		sessionID := contracts.SanitizeAgentSession(firstNonEmpty(sess.LastHookSessionID, sess.AgentConversationID))
		if sessionID == "" {
			continue
		}
		wk := worktreeKeyForSession(&sess)
		if wk == "" {
			continue
		}
		agentKind := contracts.SanitizeAgentKind(firstNonEmpty(string(sess.LastAgentKind), sess.AgentConversationOwner, "agent"))
		state := "idle"
		if sess.IsBusy {
			state = "working"
		}
		branch := worktreeBranchForSession(&sess)
		taskProgress := ""
		if strings.TrimSpace(sess.SpecSlug) != "" {
			if done, total := countChangeTasks(sess.WorktreeRoot, sess.SpecSlug); total > 0 {
				taskProgress = fmt.Sprintf("%d/%d", done, total)
			}
		}
		payload := map[string]any{
			"worktree_key": wk,
			"task_id":      strings.TrimSpace(sess.TaskID),
			"repo_name":    strings.TrimSpace(sess.RepoName),
			"branch":       branch,
			"agent_kind":   agentKind,
			"session_id":   sessionID,
			"phase":        string(sess.Phase),
			"state":        state,
		}
		if summary := strings.TrimSpace(sess.LastActivitySummary); summary != "" {
			payload["activity_summary"] = summary
		}
		if taskProgress != "" {
			payload["task_progress"] = taskProgress
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			continue
		}
		hbCtx, hbCancel := context.WithTimeout(ctx, 2*time.Second)
		req, err := http.NewRequestWithContext(hbCtx, http.MethodPost, baseURL+"/api/v1/leases/heartbeat", bytes.NewReader(raw))
		if err != nil {
			hbCancel()
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Executor-Kind", contracts.ExecutorAgent)
		req.Header.Set("X-Agent-Kind", agentKind)
		req.Header.Set("X-Agent-Session", sessionID)
		if d.cfg.Token != "" {
			req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
		}
		resp, err := d.http.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}
		hbCancel()
	}

	getCtx, getCancel := context.WithTimeout(ctx, 3*time.Second)
	defer getCancel()
	req, err := http.NewRequestWithContext(getCtx, http.MethodGet, baseURL+"/api/v1/leases?active_only=true", nil)
	if err != nil {
		return
	}
	if d.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+d.cfg.Token)
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var out struct {
		Leases []RemoteLease `json:"leases"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return
	}
	d.engine.SyncRemoteLeases(out.Leases)
}
