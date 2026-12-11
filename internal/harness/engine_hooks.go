package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func (e *Engine) handlePreTool(sess *SessionBinding, req hookwire.Request) hookwire.Response {
	snap := e.snapshotSession(sess)

	var inMergeConflict bool
	var mergeConflictPaths map[string]struct{}
	if isWriteTool(strings.ToLower(strings.TrimSpace(req.ToolName))) && snap.Phase != contracts.PhaseReview {
		branch := readGitBranchFast(snap.WorktreeRoot)
		if branch != "" && branch != "main" && branch != "master" && hasGitMergeHeadFast(snap.WorktreeRoot) {
			if paths := listGitUnmergedPaths(snap.WorktreeRoot); len(paths) > 0 {
				inMergeConflict = true
				mergeConflictPaths = paths
			}
		}
	}
	resp := e.policy.Evaluate(ToolCheckInput{
		Phase:              snap.Phase,
		WorktreeRoot:       snap.WorktreeRoot,
		PinnedSpecPath:     snap.PinnedSpecPath,
		ToolName:           req.ToolName,
		ToolArgs:           req.ToolArgs,
		InMergeConflict:    inMergeConflict,
		MergeConflictPaths: mergeConflictPaths,
		SpecSHA256:         snap.SpecSHA256,
	})
	if resp.Decision != hookwire.DecisionAllow {
		return resp
	}
	if isMutatingToolCall(req.ToolName, req.ToolArgs) {
		conflict, reason, claimed := e.CheckAndClaimWorktreeLease(sess, req)
		if conflict {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Status:   "lease_conflict",
				Reason:   reason,
			}
		}
		if claimed && e.cb.OnLeaseDirty != nil {
			e.cb.OnLeaseDirty()
		}
		if overlap, reason := e.CheckFileOverlapConflict(sess, req); overlap {
			return hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Status:   "file_overlap_conflict",
				Reason:   reason,
			}
		}
	}
	return resp
}

func (e *Engine) handlePostTool(ctx context.Context, sess *SessionBinding, req hookwire.Request) (hookwire.Response, string, string) {
	if req.ToolError != "" {
		return hookwire.Response{Decision: hookwire.DecisionAllow}, "", ""
	}
	toolLower := strings.ToLower(strings.TrimSpace(req.ToolName))
	if isWriteTool(toolLower) {
		worktreeRoot := e.snapshotSession(sess).WorktreeRoot
		if p := extractPath(req.ToolArgs); p != "" {
			if ev, err := CaptureFileEvidence(worktreeRoot, p); err == nil {
				e.mu.Lock()
				recordAgentWriteLocked(sess, ev.RelPath, ev.SHA256)
				e.recordTouchedFileLocked(sess, ev.RelPath)
				e.mu.Unlock()
				return hookwire.Response{Decision: hookwire.DecisionAllow}, ev.RelPath, ev.SHA256
			} else if errors.Is(err, os.ErrNotExist) {
				if rel, rErr := resolveInsideWorktree(worktreeRoot, p); rErr == nil {
					relSlash := filepath.ToSlash(rel)
					e.mu.Lock()
					recordAgentWriteLocked(sess, relSlash, "DELETED")
					e.recordTouchedFileLocked(sess, relSlash)
					e.mu.Unlock()
					return hookwire.Response{Decision: hookwire.DecisionAllow}, relSlash, "DELETED"
				}
			}
			return hookwire.Response{Decision: hookwire.DecisionAllow}, "", ""
		}
		// Инструменты без одиночного пути (например apply_patch): обновляем снимок измененных файлов.
		e.recordAgentDirtySnapshot(ctx, sess)
		return hookwire.Response{Decision: hookwire.DecisionAllow}, "", ""
	}
	if isMutatingToolCall(req.ToolName, req.ToolArgs) {
		e.recordAgentDirtySnapshot(ctx, sess)
	}
	if hint := buildPageWaitHint(req); hint != "" {
		return hookwire.Response{
			Decision:      hookwire.DecisionAllow,
			InjectContext: hint,
		}, "", ""
	}
	return hookwire.Response{Decision: hookwire.DecisionAllow}, "", ""
}

var pageUUIDPattern = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func buildPageWaitHint(req hookwire.Request) string {
	cmd := strings.TrimSpace(extractCommand(req.ToolArgs))
	if cmd == "" {
		return ""
	}
	lowerCmd := strings.ToLower(cmd)
	isPageCreate := strings.Contains(lowerCmd, "agent page create") || strings.Contains(lowerCmd, "agent checkpoint create")
	if !isPageCreate {
		return ""
	}
	if strings.Contains(lowerCmd, "--wait") {
		return ""
	}
	output := strings.TrimSpace(req.ToolOutput)
	if output == "" && req.ToolArgs != nil {
		for _, k := range []string{"output", "stdout", "tool_output", "result"} {
			if s, ok := req.ToolArgs[k].(string); ok && strings.TrimSpace(s) != "" {
				output = strings.TrimSpace(s)
				break
			}
		}
	}
	if output == "" {
		return ""
	}
	match := pageUUIDPattern.FindString(output)
	if match == "" {
		return ""
	}
	if _, err := uuid.Parse(match); err != nil {
		return ""
	}
	return fmt.Sprintf("Next: ctx agent page wait --id %s --timeout 2h", strings.ToLower(match))
}

func isOpenSpecManagedWorkspace(worktreeRoot, specSlug string) bool {
	if strings.TrimSpace(specSlug) != "" {
		return true
	}
	if _, err := os.Stat(filepath.Join(worktreeRoot, "openspec", "config.yaml")); err == nil {
		return true
	}
	if st, err := os.Stat(filepath.Join(worktreeRoot, "openspec", "changes")); err == nil && st.IsDir() {
		return true
	}
	return false
}

func (e *Engine) handleStop(ctx context.Context, sess *SessionBinding, req hookwire.Request) (hookwire.Response, string) {
	sessSnap := e.snapshotSession(sess)
	if sessSnap.Phase == contracts.PhaseSpec {
		if !isOpenSpecManagedWorkspace(sessSnap.WorktreeRoot, sessSnap.SpecSlug) {
			return hookwire.Response{Decision: hookwire.DecisionAllow, Status: "unmanaged_workspace"}, ""
		}
		if issues := openspec.ValidateAllActive(sessSnap.WorktreeRoot); len(issues) > 0 {
			e.mu.Lock()
			sess.StopRetries++
			retries := sess.StopRetries
			maxRetries := sess.MaxStopRetries
			e.mu.Unlock()
			if maxRetries <= 0 {
				maxRetries = defaultMaxStopRetries
			}
			var sb strings.Builder
			for _, is := range issues {
				sb.WriteString("- ")
				sb.WriteString(is.String())
				sb.WriteByte('\n')
			}
			if retries > maxRetries {
				return hookwire.Response{
					Decision: hookwire.DecisionAllow,
					Status:   "openspec_validation_limit_reached",
					Reason:   sb.String(),
				}, ""
			}
			return hookwire.Response{
				Decision: hookwire.DecisionContinue,
				Reason:   fmt.Sprintf("OpenSpec validation failed (attempt %d/%d). Fix spec before stopping:\n%s", retries, maxRetries, sb.String()),
			}, ""
		}
		return hookwire.Response{Decision: hookwire.DecisionAllow, Status: "spec_valid"}, ""
	}
	if sessSnap.Phase != contracts.PhaseImplement {
		return hookwire.Response{Decision: hookwire.DecisionAllow}, ""
	}
	if sessSnap.SpecDrifted {
		return hookwire.Response{
			Decision: hookwire.DecisionAllow,
			Status:   "spec_drift_blocks_admission",
			Reason:   "spec drift detected; admission skipped until re-pinned to latest approved spec",
		}, ""
	}
	if localSpec := detectLocalSpecChange(sessSnap); localSpec.Changed {
		return hookwire.Response{
			Decision: hookwire.DecisionAllow,
			Status:   "local_spec_changed_blocks_admission",
			Reason:   formatLocalSpecChangedNotice(sessSnap.SpecSlug, sessSnap.SpecSHA256, localSpec),
		}, ""
	}

	snap, err := InspectGit(ctx, sessSnap.WorktreeRoot)
	if err != nil {
		return hookwire.Response{
			Decision: hookwire.DecisionAllow,
			Status:   "git_unavailable",
			Reason:   err.Error(),
		}, ""
	}

	plan, err := LoadChecksPlan(sessSnap.WorktreeRoot)
	if err != nil {
		return hookwire.Response{
			Decision: hookwire.DecisionContinue,
			Reason:   fmt.Sprintf("invalid .ctx/checks.json: %v", err),
		}, ""
	}
	maxRetries := sessSnap.MaxStopRetries
	if plan != nil && plan.MaxStopRetries > 0 {
		maxRetries = plan.MaxStopRetries
	}
	if maxRetries <= 0 {
		maxRetries = defaultMaxStopRetries
	}

	results, passed := RunChecks(ctx, sessSnap.WorktreeRoot, plan)
	if !passed {
		e.mu.Lock()
		sess.StopRetries++
		retries := sess.StopRetries
		e.mu.Unlock()

		var failMsg strings.Builder
		var auditFailParts []string
		for _, r := range results {
			if !r.Passed {
				fmt.Fprintf(&failMsg, "check %q failed (exit %d):\n%s", r.Name, r.ExitCode, r.Output)
				auditFailParts = append(auditFailParts, fmt.Sprintf("check %q failed (exit %d)", r.Name, r.ExitCode))
			}
		}
		auditSummary := strings.Join(auditFailParts, "; ")
		if retries > maxRetries {
			adm := contracts.Admission{
				ID:           uuid.NewString(),
				SessionID:    sessSnap.SessionID,
				ActorID:      sessSnap.ActorID,
				RepoName:     sessSnap.RepoName,
				BranchName:   snap.Branch,
				CommitSHA:    snap.HeadSHA,
				SpecID:       sessSnap.SpecID,
				SpecSHA256:   sessSnap.SpecSHA256,
				ChecksPassed: false,
				Checks:       results,
				CreatedAt:    time.Now().UTC(),
			}
			if e.cb.OnAdmission != nil {
				_ = e.cb.OnAdmission(ctx, adm)
			}
			return hookwire.Response{
				Decision: hookwire.DecisionAllow,
				Status:   "checks_failed_limit_reached",
				Reason:   fmt.Sprintf("circuit breaker reached (%d/%d): %s", retries-1, maxRetries, failMsg.String()),
			}, fmt.Sprintf("circuit breaker reached (%d/%d): %s", retries-1, maxRetries, auditSummary)
		}
		return hookwire.Response{
			Decision: hookwire.DecisionContinue,
			Reason:   fmt.Sprintf("Deterministic Stop gate failed (attempt %d/%d). Fix before stopping:\n%s", retries, maxRetries, failMsg.String()),
		}, fmt.Sprintf("Deterministic Stop gate failed (attempt %d/%d): %s", retries, maxRetries, auditSummary)
	}

	adm := contracts.Admission{
		ID:           uuid.NewString(),
		SessionID:    sessSnap.SessionID,
		ActorID:      sessSnap.ActorID,
		RepoName:     sessSnap.RepoName,
		BranchName:   snap.Branch,
		CommitSHA:    snap.HeadSHA,
		SpecID:       sessSnap.SpecID,
		SpecSHA256:   sessSnap.SpecSHA256,
		ChecksPassed: true,
		Checks:       results,
		CreatedAt:    time.Now().UTC(),
	}
	_, _ = WriteAdmission(sessSnap.WorktreeRoot, adm)
	if e.cb.OnAdmission != nil {
		_ = e.cb.OnAdmission(ctx, adm)
	}
	return hookwire.Response{
		Decision: hookwire.DecisionAllow,
		Status:   "admitted",
	}, ""
}

var (
	safeShellBinPathRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	safeShellBinNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	safeShellSubcmdRe  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)

	shellSubcommandBinaries = map[string]bool{
		"go":      true,
		"git":     true,
		"docker":  true,
		"make":    true,
		"ctx":     true,
		"kubectl": true,
		"psql":    true,
		"goose":   true,
		"sqlc":    true,
	}
)

// formatSafeActivitySummary формирует безопасную короткую сводку активности инструмента
// без сырых аргументов, флагов, токенов, промптов и абсолютных путей ФС хоста.
func formatSafeActivitySummary(worktreeRoot, toolName string, args map[string]any) string {
	tool := sanitizeActivityText(toolName)
	tool = strings.ReplaceAll(tool, " ", "")
	if tool == "" {
		return ""
	}
	var summary string
	if p := extractPath(args); p != "" {
		if rel, err := resolveInsideWorktree(worktreeRoot, p); err == nil {
			rel = filepath.ToSlash(strings.TrimSpace(rel))
			if rel != "" && rel != "." {
				summary = tool + " " + rel
			} else {
				summary = tool
			}
		} else {
			summary = tool
		}
	} else if isShellTool(strings.ToLower(tool)) {
		if prefix := safeShellCommandPrefix(extractCommand(args)); prefix != "" {
			summary = tool + " " + prefix
		} else {
			summary = tool
		}
	} else {
		summary = tool
	}
	return sanitizeActivityText(summary)
}

func safeShellCommandPrefix(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return ""
	}
	rawBin := fields[0]
	if strings.HasPrefix(rawBin, "-") || !safeShellBinPathRe.MatchString(rawBin) {
		return ""
	}
	bin := filepath.Base(rawBin)
	if bin == "." || bin == ".." || bin == "/" || !safeShellBinNameRe.MatchString(bin) {
		return ""
	}
	if len(fields) > 1 && shellSubcommandBinaries[strings.ToLower(bin)] && safeShellSubcmdRe.MatchString(fields[1]) {
		return bin + " " + fields[1]
	}
	return bin
}

func sanitizeActivityText(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			continue
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(cleaned) > 160 {
		runes := []rune(cleaned)
		cleaned = string(runes[:160])
	}
	return cleaned
}
