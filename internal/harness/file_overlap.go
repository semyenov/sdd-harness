package harness

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/gitops"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

const fileOverlapGitTimeout = 2 * time.Second

type touchedPeerMeta struct {
	TaskID    string
	ActorID   string
	AgentKind string
	SessionID string
	RepoName  string
	Branch    string
}

func peerMetaFromSession(s *SessionBinding) touchedPeerMeta {
	if s == nil {
		return touchedPeerMeta{}
	}
	return touchedPeerMeta{
		TaskID:    strings.TrimSpace(s.TaskID),
		ActorID:   strings.TrimSpace(s.ActorID),
		AgentKind: contracts.SanitizeAgentKind(firstNonEmpty(string(s.LastAgentKind), s.AgentConversationOwner)),
		SessionID: contracts.SanitizeAgentSession(firstNonEmpty(s.LastHookSessionID, s.AgentConversationID)),
		RepoName:  strings.TrimSpace(s.RepoName),
		Branch:    worktreeBranchForSession(s),
	}
}

// isOverlapIgnoredPath возвращает true для служебных и изолированных путей,
// которые не участвуют в кросс-worktree блокировке пересечений файлов.
func isOverlapIgnoredPath(relPath string) bool {
	norm := normalizeOverlapRelPath(relPath)
	if norm == "" {
		return true
	}
	ignoredPrefixes := []string{
		"openspec/changes",
		".ctx",
		".context",
		".agents",
		".codex",
		".pi-go",
		".git",
	}
	for _, pref := range ignoredPrefixes {
		if norm == pref || strings.HasPrefix(norm, pref+"/") {
			return true
		}
	}
	return false
}

func normalizeOverlapRelPath(relPath string) string {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return ""
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	slash = strings.TrimPrefix(slash, "./")
	if slash == "" || slash == "." || slash == ".." || strings.HasPrefix(slash, "../") || strings.HasPrefix(slash, "/") {
		return ""
	}
	return slash
}

func isMainWorktreeBranch(branch string) bool {
	b := strings.TrimSpace(branch)
	return b == "main" || b == "master"
}

// repoGroupKey связывает связанные worktree одного репозитория в общую группу,
// не смешивая worktree разных репозиториев.
func repoGroupKey(worktreeRoot, repoName string) string {
	clean := filepath.Clean(strings.TrimSpace(worktreeRoot))
	if clean != "" && clean != "." {
		if filepath.Base(filepath.Dir(clean)) == ".worktrees" {
			return filepath.Dir(filepath.Dir(clean))
		}
	}
	if rn := strings.TrimSpace(repoName); rn != "" {
		return "repo:" + rn
	}
	if clean != "" && clean != "." {
		return clean
	}
	return ""
}

func resolveOverlapRelPath(worktreeRoot, rawPath string) string {
	raw := strings.TrimSpace(rawPath)
	if raw == "" || strings.TrimSpace(worktreeRoot) == "" {
		return ""
	}
	if !filepath.IsAbs(raw) {
		return normalizeOverlapRelPath(raw)
	}
	cleanRoot := filepath.Clean(worktreeRoot)
	cleanTarget := filepath.Clean(raw)
	if rel, err := filepath.Rel(cleanRoot, cleanTarget); err == nil {
		if norm := normalizeOverlapRelPath(rel); norm != "" {
			return norm
		}
	}
	// Фоллбэк для симлинков (например /var -> /private/var на macOS).
	if rel, err := resolveInsideWorktree(worktreeRoot, raw); err == nil {
		return normalizeOverlapRelPath(rel)
	}
	return ""
}

// recordTouchedFileLocked фиксирует измененный относительный путь и peer-метаданные для активного feature worktree.
// Вызывается под e.mu.Lock().
func (e *Engine) recordTouchedFileLocked(sess *SessionBinding, relPath string) {
	if sess == nil || strings.TrimSpace(sess.WorktreeRoot) == "" {
		return
	}
	if isMainWorktreeBranch(sess.Branch) {
		return
	}
	norm := normalizeOverlapRelPath(relPath)
	if isOverlapIgnoredPath(norm) {
		return
	}
	if e.touchedFiles == nil {
		e.touchedFiles = make(map[string]map[string]struct{})
	}
	if e.touchedPeers == nil {
		e.touchedPeers = make(map[string]touchedPeerMeta)
	}
	root := filepath.Clean(sess.WorktreeRoot)
	files := e.touchedFiles[root]
	if files == nil {
		files = make(map[string]struct{})
		e.touchedFiles[root] = files
	}
	files[norm] = struct{}{}
	e.touchedPeers[root] = peerMetaFromSession(sess)
	e.touchedSeq++
	if e.touchedWriteSeq == nil {
		e.touchedWriteSeq = make(map[string]uint64)
	}
	e.touchedWriteSeq[root] = e.touchedSeq
}

// SetTouchedFilesForWorktree полностью заменяет кэш затронутых файлов для worktreeRoot.
func (e *Engine) SetTouchedFilesForWorktree(worktreeRoot string, files []string) {
	root := canonicalDir(worktreeRoot)
	if root == "" {
		return
	}
	next := make(map[string]struct{}, len(files))
	for _, f := range files {
		norm := normalizeOverlapRelPath(f)
		if !isOverlapIgnoredPath(norm) {
			next[norm] = struct{}{}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.touchedFiles == nil {
		e.touchedFiles = make(map[string]map[string]struct{})
	}
	if e.touchedWriteSeq == nil {
		e.touchedWriteSeq = make(map[string]uint64)
	}
	e.touchedSeq++
	if len(next) == 0 {
		delete(e.touchedFiles, root)
		delete(e.touchedPeers, root)
		delete(e.touchedWriteSeq, root)
		return
	}
	e.touchedFiles[root] = next
	e.touchedWriteSeq[root] = e.touchedSeq
}

// TouchedFilesSnapshot возвращает отсортированный in-memory срез до limit затронутых файлов
// указанного worktree и их общее число (без дискового I/O).
func (e *Engine) TouchedFilesSnapshot(worktreeRoot string, limit int) ([]string, int) {
	if e == nil || strings.TrimSpace(worktreeRoot) == "" {
		return nil, 0
	}
	root := filepath.Clean(worktreeRoot)
	e.mu.Lock()
	files := e.touchedFiles[root]
	if len(files) == 0 {
		e.mu.Unlock()
		return nil, 0
	}
	all := make([]string, 0, len(files))
	for f := range files {
		all = append(all, f)
	}
	e.mu.Unlock()

	sort.Strings(all)
	total := len(all)
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, total
}

type overlapPeer struct {
	key       string
	taskID    string
	agentKind string
}

// CheckFileOverlapConflict проверяет строго по in-memory карте e.touchedFiles (<0.1ms, без диска и сети),
// не изменен ли целевой файл уже в другом активном feature worktree того же репозитория.
// В тексте причины используется только логический worktree_key и peer task_id (без абсолютных путей ФС хоста).
func (e *Engine) CheckFileOverlapConflict(sess *SessionBinding, req hookwire.Request) (bool, string) {
	if sess == nil {
		return false, ""
	}
	toolLower := strings.ToLower(strings.TrimSpace(req.ToolName))
	if !isWriteTool(toolLower) {
		return false, ""
	}
	rawPaths := extractWritePaths(toolLower, req.ToolArgs)
	if len(rawPaths) == 0 {
		return false, ""
	}

	sessSnap := e.snapshotSession(sess)
	if strings.TrimSpace(sessSnap.WorktreeRoot) == "" || isMainWorktreeBranch(sessSnap.Branch) {
		return false, ""
	}

	relPaths := make([]string, 0, len(rawPaths))
	seenRel := make(map[string]struct{}, len(rawPaths))
	for _, rawPath := range rawPaths {
		relSlash := resolveOverlapRelPath(sessSnap.WorktreeRoot, rawPath)
		if isOverlapIgnoredPath(relSlash) {
			continue
		}
		if _, dup := seenRel[relSlash]; dup {
			continue
		}
		seenRel[relSlash] = struct{}{}
		relPaths = append(relPaths, relSlash)
	}
	if len(relPaths) == 0 {
		return false, ""
	}

	selfRoot := filepath.Clean(sessSnap.WorktreeRoot)
	selfGroup := repoGroupKey(selfRoot, sessSnap.RepoName)
	if selfGroup == "" {
		return false, ""
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if len(e.touchedFiles) == 0 {
		return false, ""
	}
	for _, relSlash := range relPaths {
		if conflict, reason := e.findOverlapConflictLocked(selfRoot, selfGroup, sessSnap.RepoName, relSlash); conflict {
			return true, reason
		}
	}
	return false, ""
}

func (e *Engine) findOverlapConflictLocked(selfRoot, selfGroup, defaultRepo, relSlash string) (bool, string) {
	var peers []overlapPeer
	seenKeys := make(map[string]struct{})
	for otherRoot, files := range e.touchedFiles {
		cleanOther := filepath.Clean(otherRoot)
		if cleanOther == selfRoot || len(files) == 0 {
			continue
		}
		if _, touched := files[relSlash]; !touched {
			continue
		}
		otherSess := e.sessions[cleanOther]
		cachedMeta := e.touchedPeers[cleanOther]
		otherRepo := firstNonEmpty(cachedMeta.RepoName, defaultRepo)
		otherBranch := cachedMeta.Branch
		peerTaskID := cachedMeta.TaskID
		peerAgent := cachedMeta.AgentKind

		if otherSess != nil {
			if otherSess.LeaseReleased || isMainWorktreeBranch(otherSess.Branch) {
				continue
			}
			liveMeta := peerMetaFromSession(otherSess)
			otherRepo = firstNonEmpty(liveMeta.RepoName, otherRepo)
			otherBranch = firstNonEmpty(liveMeta.Branch, otherBranch)
			peerTaskID = firstNonEmpty(liveMeta.TaskID, peerTaskID)
			peerAgent = firstNonEmpty(liveMeta.AgentKind, peerAgent)
		} else if isMainWorktreeBranch(otherBranch) {
			continue
		}
		if repoGroupKey(cleanOther, otherRepo) != selfGroup {
			continue
		}
		var logicalKey string
		if otherSess != nil {
			logicalKey = firstNonEmpty(worktreeKeyForSession(otherSess), WorktreeLogicalKey(otherRepo, cleanOther, otherBranch))
		} else {
			logicalKey = WorktreeLogicalKey(otherRepo, cleanOther, otherBranch)
		}
		logicalKey = firstNonEmpty(contracts.SanitizeWorktreeKey(logicalKey), "other-worktree")
		if _, dup := seenKeys[logicalKey]; !dup {
			seenKeys[logicalKey] = struct{}{}
			peers = append(peers, overlapPeer{
				key:       logicalKey,
				taskID:    strings.TrimSpace(peerTaskID),
				agentKind: strings.TrimSpace(peerAgent),
			})
		}
	}

	if len(peers) == 0 {
		return false, ""
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].key < peers[j].key })

	keys := make([]string, 0, len(peers))
	var primaryWithTask *overlapPeer
	for i := range peers {
		keys = append(keys, peers[i].key)
		if primaryWithTask == nil && peers[i].taskID != "" {
			primaryWithTask = &peers[i]
		}
	}
	if primaryWithTask != nil {
		agentPart := ""
		if primaryWithTask.agentKind != "" {
			agentPart = ", agent=" + primaryWithTask.agentKind
		}
		return true, fmt.Sprintf(
			"файл %s уже изменен в другом активном worktree %s (task=%s%s; file_overlap_conflict); свяжитесь с соседним агентом через `ctx agent mail send --task-id %s --kind consult --body \"...\"` или дождитесь его слияния и выполните `ctx agent merge-sync`",
			relSlash, strings.Join(keys, ", "), primaryWithTask.taskID, agentPart, primaryWithTask.taskID,
		)
	}
	return true, fmt.Sprintf(
		"файл %s уже изменен в другом активном worktree %s (file_overlap_conflict); проверьте владельца через `ctx agent lease list`, дождитесь слияния или скоординируйте владение файлом, прежде чем редактировать его параллельно",
		relSlash, strings.Join(keys, ", "),
	)
}

// RefreshTouchedFiles асинхронно обновляет in-memory карту e.touchedFiles и e.touchedPeers из состояния git
// для всех активных не-main worktree и очищает записи для удаленных или очищенных worktree.
// Вызывается в фоновом цикле Daemon.syncLeasesOnce (не на горячем пути хуков).
func (e *Engine) RefreshTouchedFiles(ctx context.Context) {
	if e == nil {
		return
	}
	candidates := make(map[string]struct{})
	repoRoots := make(map[string]struct{})

	e.mu.Lock()
	scanStartSeq := e.touchedSeq
	for root := range e.sessions {
		clean := filepath.Clean(root)
		if clean == "" || clean == "." {
			continue
		}
		candidates[clean] = struct{}{}
		collectRepoRootCandidate(repoRoots, clean)
	}
	for root := range e.touchedFiles {
		clean := filepath.Clean(root)
		if clean == "" || clean == "." {
			continue
		}
		candidates[clean] = struct{}{}
		collectRepoRootCandidate(repoRoots, clean)
	}
	e.mu.Unlock()

	// Дополнительно обнаруживаем соседние worktree в <repoRoot>/.worktrees/*,
	// в которых есть .ctx/session.json или .context/session.json.
	for repoRoot := range repoRoots {
		wtParent := filepath.Join(repoRoot, ".worktrees")
		entries, err := os.ReadDir(wtParent)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			child := canonicalDir(filepath.Join(wtParent, ent.Name()))
			if !isActiveWorktreeDir(child) {
				continue
			}
			if _, statErr := os.Stat(SessionFilePath(child)); statErr == nil {
				candidates[child] = struct{}{}
			}
		}
	}

	next := make(map[string]map[string]struct{}, len(candidates))
	nextPeers := make(map[string]touchedPeerMeta, len(candidates))
	for root := range candidates {
		if ctx.Err() != nil {
			return
		}
		if !isActiveWorktreeDir(root) {
			continue
		}
		branch := readGitBranchFast(root)
		if isMainWorktreeBranch(branch) {
			continue
		}
		files, ok := scanWorktreeTouchedFiles(ctx, root)
		if !ok {
			continue
		}
		if len(files) > 0 {
			next[root] = files
			meta := touchedPeerMeta{Branch: branch}
			if loaded, loadedOK := loadSessionFile(root); loadedOK && loaded != nil {
				meta = peerMetaFromSession(loaded)
				if meta.Branch == "" {
					meta.Branch = branch
				}
			}
			nextPeers[root] = meta
		}
	}

	e.mu.Lock()
	for root, curFiles := range e.touchedFiles {
		if e.touchedWriteSeq[root] > scanStartSeq && len(curFiles) > 0 {
			merged := next[root]
			if merged == nil {
				merged = make(map[string]struct{}, len(curFiles))
				next[root] = merged
			}
			for f := range curFiles {
				merged[f] = struct{}{}
			}
			if pm, ok := e.touchedPeers[root]; ok {
				nextPeers[root] = pm
			}
		}
	}
	for root := range e.touchedWriteSeq {
		if _, ok := next[root]; !ok {
			delete(e.touchedWriteSeq, root)
		}
	}
	e.touchedFiles = next
	e.touchedPeers = nextPeers
	e.mu.Unlock()
}

func collectRepoRootCandidate(repoRoots map[string]struct{}, worktreeRoot string) {
	clean := filepath.Clean(worktreeRoot)
	if clean == "" || clean == "." {
		return
	}
	if filepath.Base(filepath.Dir(clean)) == ".worktrees" {
		repoRoots[filepath.Dir(filepath.Dir(clean))] = struct{}{}
		return
	}
	repoRoots[clean] = struct{}{}
}

func scanWorktreeTouchedFiles(ctx context.Context, worktreeRoot string) (map[string]struct{}, bool) {
	gitCtx, cancel := context.WithTimeout(ctx, fileOverlapGitTimeout)
	defer cancel()

	statusOut, err := runGitOverlap(gitCtx, worktreeRoot, "status", "--porcelain=v1", "-z", "-uall")
	if err != nil {
		return nil, false
	}

	touched := make(map[string]struct{})
	addPath := func(raw string) {
		norm := normalizeOverlapRelPath(raw)
		if !isOverlapIgnoredPath(norm) {
			touched[norm] = struct{}{}
		}
	}

	rest := statusOut
	for rest != "" {
		rec, tail, ok := strings.Cut(rest, "\x00")
		if !ok || len(rec) < 4 || rec[2] != ' ' {
			break
		}
		rest = tail
		code := rec[:2]
		addPath(rec[3:])
		if strings.ContainsAny(code, "RC") {
			orig, tail2, found := strings.Cut(rest, "\x00")
			if !found {
				break
			}
			rest = tail2
			addPath(orig)
		}
	}

	// Дополнительно собираем закоммиченные изменения ветки относительно main/master.
	for _, base := range []string{"main", "master"} {
		if _, vErr := runGitOverlap(gitCtx, worktreeRoot, "rev-parse", "--verify", "--quiet", base); vErr != nil {
			continue
		}
		if diffOut, dErr := runGitOverlap(gitCtx, worktreeRoot, "diff", "--name-only", "-z", base+"...HEAD"); dErr == nil {
			for p := range strings.SplitSeq(diffOut, "\x00") {
				if p != "" {
					addPath(p)
				}
			}
		}
		break
	}

	return touched, true
}

func runGitOverlap(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := gitops.NewReadOnlyCommand(ctx, dir, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return stdout.String(), nil
}
