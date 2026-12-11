package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maxCoEditScanFiles = 64

func isIgnoredHarnessRelPath(relSlash string) bool {
	p := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relSlash)), "./")
	if p == "" {
		return true
	}
	for _, prefix := range []string{".ctx/", ".context/", ".worktrees/", ".pi-go/", ".codex/"} {
		if strings.HasPrefix(p, prefix) || p == strings.TrimSuffix(prefix, "/") {
			return true
		}
	}
	if p == ".agents/hooks.json" || p == ".agents/mcp_config.json" {
		return true
	}
	return false
}

// recordAgentWriteLocked фиксирует SHA-256 файла (или "DELETED"), записанного самим агентом на PostToolUse.
func recordAgentWriteLocked(sess *SessionBinding, relPath, sha256Hex string) {
	if sess == nil {
		return
	}
	p := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./")
	if p == "" || sha256Hex == "" || isIgnoredHarnessRelPath(p) {
		return
	}
	if sess.AgentWrittenHashes == nil {
		sess.AgentWrittenHashes = make(map[string]string)
	}
	if sess.ObservedFileHashes == nil {
		sess.ObservedFileHashes = make(map[string]string)
	}
	if sess.AgentWriteSeqs == nil {
		sess.AgentWriteSeqs = make(map[string]uint64)
	}
	sess.WriteSeq++
	sess.AgentWrittenHashes[p] = sha256Hex
	sess.ObservedFileHashes[p] = sha256Hex
	sess.AgentWriteSeqs[p] = sess.WriteSeq
}

func scanWorktreeDirtyHashes(ctx context.Context, worktreeRoot string) (map[string]string, bool, bool) {
	if strings.TrimSpace(worktreeRoot) == "" {
		return nil, false, false
	}
	gitCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	out, err := runGit(gitCtx, worktreeRoot, "status", "--porcelain=v1", "-z", "-uall")
	cancel()
	if err != nil {
		return nil, false, false
	}
	dirtyPaths, truncated := parsePorcelainZPaths(out, maxCoEditScanFiles)
	liveHashes := make(map[string]string, len(dirtyPaths))
	for _, rel := range dirtyPaths {
		ev, evErr := CaptureFileEvidence(worktreeRoot, rel)
		if evErr != nil {
			if errors.Is(evErr, os.ErrNotExist) {
				liveHashes[rel] = "DELETED"
			}
			continue
		}
		liveHashes[ev.RelPath] = ev.SHA256
	}
	return liveHashes, truncated, true
}

// seedCoEditBaseline на SessionStart тихо фиксирует исходное состояние dirty-файлов worktree
// (например, шаблон OpenSpec после ctx agent start), чтобы избежать ложных срабатываний на первом ходе.
func (e *Engine) seedCoEditBaseline(ctx context.Context, sess *SessionBinding) {
	if sess == nil {
		return
	}
	worktreeRoot := e.snapshotSession(sess).WorktreeRoot
	if strings.TrimSpace(worktreeRoot) == "" {
		return
	}
	liveHashes, _, ok := scanWorktreeDirtyHashes(ctx, worktreeRoot)
	if !ok {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if sess.ObservedFileHashes == nil {
		sess.ObservedFileHashes = make(map[string]string, len(liveHashes))
	}
	for p, h := range liveHashes {
		if _, exists := sess.ObservedFileHashes[p]; !exists {
			sess.ObservedFileHashes[p] = h
		}
	}
}

// recordAgentDirtySnapshot обновляет AgentWrittenHashes/ObservedFileHashes после инструментов,
// изменяющих файлы без одного явного пути (apply_patch, мутирующие shell-команды вроде gofmt -w).
func (e *Engine) recordAgentDirtySnapshot(ctx context.Context, sess *SessionBinding) {
	if sess == nil {
		return
	}
	worktreeRoot := e.snapshotSession(sess).WorktreeRoot
	if strings.TrimSpace(worktreeRoot) == "" {
		return
	}
	liveHashes, truncated, ok := scanWorktreeDirtyHashes(ctx, worktreeRoot)
	if !ok {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !truncated {
		for p := range sess.ObservedFileHashes {
			if _, stillDirty := liveHashes[p]; !stillDirty {
				delete(sess.ObservedFileHashes, p)
				delete(sess.AgentWrittenHashes, p)
			}
		}
	}
	for p, h := range liveHashes {
		if prev, seen := sess.ObservedFileHashes[p]; !seen || prev != h {
			recordAgentWriteLocked(sess, p, h)
			e.recordTouchedFileLocked(sess, p)
		}
	}
}

// detectHumanEdits сканирует измененные файлы worktree через `git status --porcelain=v1 -z -uall`
// и сравнивает SHA-256 с AgentWrittenHashes и ObservedFileHashes, отличая ручные правки человека
// от записей самого агента и не повторяя уведомление для уже замеченных неизмененных правок.
func (e *Engine) detectHumanEdits(ctx context.Context, sess *SessionBinding) string {
	if sess == nil {
		return ""
	}
	e.mu.Lock()
	scanStartSeq := sess.WriteSeq
	worktreeRoot := sess.WorktreeRoot
	e.mu.Unlock()
	if strings.TrimSpace(worktreeRoot) == "" {
		return ""
	}

	liveHashes, truncated, ok := scanWorktreeDirtyHashes(ctx, worktreeRoot)
	if !ok {
		return ""
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if sess.ObservedFileHashes == nil {
		sess.ObservedFileHashes = make(map[string]string)
	}
	// Очищаем вернувшиеся в чистое состояние файлы только если список не был усечен по maxCoEditScanFiles.
	if !truncated {
		for p := range sess.ObservedFileHashes {
			if sess.AgentWriteSeqs[p] > scanStartSeq {
				continue
			}
			if _, stillDirty := liveHashes[p]; !stillDirty {
				delete(sess.ObservedFileHashes, p)
				delete(sess.AgentWrittenHashes, p)
			}
		}
	}

	var humanFiles []string
	for p, liveSHA := range liveHashes {
		// Исключаем TOCTOU-гонку: если параллельный PostToolUse записал этот файл после старта сканирования, пропускаем.
		if sess.AgentWriteSeqs[p] > scanStartSeq {
			continue
		}
		agentSHA, writtenByAgent := sess.AgentWrittenHashes[p]
		obsSHA, observed := sess.ObservedFileHashes[p]
		if writtenByAgent && liveSHA == agentSHA {
			sess.ObservedFileHashes[p] = liveSHA
			continue
		}
		if observed && liveSHA == obsSHA {
			continue
		}
		humanFiles = append(humanFiles, p)
		sess.ObservedFileHashes[p] = liveSHA
	}
	if len(humanFiles) == 0 {
		return ""
	}
	sort.Strings(humanFiles)
	shown := humanFiles
	suffix := ""
	if len(shown) > 10 {
		suffix = fmt.Sprintf(" (+%d more)", len(shown)-10)
		shown = shown[:10]
	}
	return fmt.Sprintf(
		"HUMAN EDITS DETECTED: %s%s -- read these files to incorporate and preserve the user's manual edits; do not overwrite them or treat them as drift.",
		strings.Join(shown, ", "),
		suffix,
	)
}

func parsePorcelainZPaths(raw string, limit int) ([]string, bool) {
	if raw == "" {
		return nil, false
	}
	seen := make(map[string]struct{})
	var out []string
	truncated := false
	cur := raw
	for cur != "" {
		record, rest, ok := strings.Cut(cur, "\x00")
		if !ok || len(record) < 4 || record[2] != ' ' {
			break
		}
		cur = rest
		code := record[:2]
		p := strings.TrimPrefix(filepath.ToSlash(record[3:]), "./")
		if strings.ContainsAny(code, "RC") {
			// Для rename/copy пропускаем второй NUL-токен (исходный путь).
			if _, nextRest, found := strings.Cut(cur, "\x00"); found {
				cur = nextRest
			}
		}
		if p == "" || strings.HasSuffix(p, "/") || isIgnoredHarnessRelPath(p) {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		if limit > 0 && len(out) >= limit {
			truncated = true
			break
		}
		out = append(out, p)
	}
	return out, truncated
}

// resolveGitCommonDir находит общий .git каталог репозитория (учитывая linked worktree через .git -> gitdir/commondir)
// без запуска подпроцессов (<0.2ms).
func resolveGitCommonDir(worktreeRoot string) (gitDir string, commonDir string) {
	root := strings.TrimSpace(worktreeRoot)
	if root == "" {
		return "", ""
	}
	dotGit := filepath.Join(root, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return "", ""
	}
	if info.IsDir() {
		return dotGit, dotGit
	}
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return "", ""
	}
	line := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(line, "gitdir:") {
		return "", ""
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" {
		return "", ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	gitDir = filepath.Clean(target)
	commonDir = gitDir
	if cdRaw, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		cd := strings.TrimSpace(string(cdRaw))
		if cd != "" {
			if !filepath.IsAbs(cd) {
				cd = filepath.Join(gitDir, cd)
			}
			commonDir = filepath.Clean(cd)
		}
	}
	return gitDir, commonDir
}

func readGitRefSHAFast(commonDir, refName string) string {
	if commonDir == "" || refName == "" {
		return ""
	}
	if raw, err := os.ReadFile(filepath.Join(commonDir, filepath.FromSlash(refName))); err == nil {
		sha := strings.TrimSpace(string(raw))
		if len(sha) >= 7 {
			return sha
		}
	}
	if packed, err := os.ReadFile(filepath.Join(commonDir, "packed-refs")); err == nil {
		for line := range strings.SplitSeq(string(packed), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "^") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[1] == refName {
				return fields[0]
			}
		}
	}
	return ""
}

// detectMainBranchAdvance проверяет локальное продвижение основной ветки (main/master)
// для активных feature-worktree без запуска подпроцессов и возвращает однократное L0-уведомление.
func (e *Engine) detectMainBranchAdvance(sess *SessionBinding) string {
	if sess == nil {
		return ""
	}
	worktreeRoot := e.snapshotSession(sess).WorktreeRoot
	if strings.TrimSpace(worktreeRoot) == "" {
		return ""
	}
	curBranch := readGitBranchFast(worktreeRoot)
	if curBranch == "" || curBranch == "main" || curBranch == "master" {
		return ""
	}
	_, commonDir := resolveGitCommonDir(worktreeRoot)
	if commonDir == "" {
		return ""
	}
	baseName := "main"
	liveSHA := readGitRefSHAFast(commonDir, "refs/heads/main")
	if liveSHA == "" {
		baseName = "master"
		liveSHA = readGitRefSHAFast(commonDir, "refs/heads/master")
	}
	if liveSHA == "" {
		return ""
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	prevSHA := sess.LastKnownMainSHA
	sess.LastKnownMainSHA = liveSHA
	if prevSHA == "" || prevSHA == liveSHA {
		return ""
	}
	return fmt.Sprintf(
		"L0 MAIN ADVANCED: %s updated (%s -> %s); проверьте конфликты через `ctx agent brief --dir .`.",
		baseName, shortSHA(prevSHA), shortSHA(liveSHA),
	)
}
