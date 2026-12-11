package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func (e *Engine) handleSessionStart(ctx context.Context, sess *SessionBinding) hookwire.Response {
	snap := e.snapshotSession(sess)
	if snap.Phase == contracts.PhaseImplement && (!snap.SpecApproved || snap.SpecSlug == "" || snap.SpecSHA256 == "") {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   "SDD implement phase requires an approved spec_id and spec_sha256 binding; run `ctx agent phase implement --dir . --spec <change>`",
		}
	}
	hubDelta, hubSummary := e.checkHubUpdates(ctx, sess)
	snap = e.snapshotSession(sess)
	activeChanges := listActiveOpenSpecChanges(snap.WorktreeRoot)
	localSpec := detectLocalSpecChange(snap)
	openTasks := readOpenTasksSummary(snap.WorktreeRoot, 6)
	fp := guidanceFingerprint(snap, activeChanges, localSpec, len(openTasks) > 0)
	e.mu.Lock()
	sess.LastGuidedFingerprint = fp
	e.mu.Unlock()

	msg := e.buildGuidanceBlock(ctx, snap, activeChanges, openTasks, localSpec, hubSummary)
	e.seedCoEditBaseline(ctx, sess)
	if mainNotice := e.detectMainBranchAdvance(sess); mainNotice != "" {
		msg += "\n" + mainNotice
	}
	if hubDelta != "" {
		msg += "\n" + hubDelta
	}
	return hookwire.Response{
		Decision:      hookwire.DecisionAllow,
		InjectContext: msg,
	}
}

// checkHubUpdates выполняет быструю проверку метаданных control-plane без эмбеддингов.
// При отсутствии изменений возвращает пустой deltaLine; при новых утвержденных решениях
// или обновленных спецификациях возвращает короткую строку-сигнал для агента.
func (e *Engine) checkHubUpdates(ctx context.Context, sess *SessionBinding) (deltaLine string, summaryLine string) {
	if e.cb.OnCheckHubUpdates == nil || sess == nil {
		return "", ""
	}
	e.mu.Lock()
	sessCopy := *sess
	// Clear reference fields so callbacks cannot race on Engine-owned maps or slices.
	sessCopy.LastHubSpecs = nil
	sessCopy.LastHubProposals = nil
	sessCopy.PendingNotices = nil
	sessCopy.PendingPageDecisions = nil
	sessCopy.AgentWrittenHashes = nil
	sessCopy.ObservedFileHashes = nil
	sessCopy.AgentWriteSeqs = nil
	e.mu.Unlock()

	checkCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	snap, err := e.cb.OnCheckHubUpdates(checkCtx, sessCopy)
	if err != nil || snap == nil {
		return "", ""
	}

	curSpecs := make(map[string]string, len(snap.Specs))
	for _, sp := range snap.Specs {
		curSpecs[sp.Slug] = fmt.Sprintf("%d:%s:%s:%s", sp.Revision, sp.Status, sp.ApprovedSHA256, sp.CurrentSHA256)
	}
	curProps := make(map[string]string, len(snap.ApprovedProposals))
	for _, p := range snap.ApprovedProposals {
		curProps[p.ID] = p.BlobSHA256
	}

	summary := fmt.Sprintf("Team hub: %d specs, %d approved decisions (pull on demand via `ctx agent pack` / `search` / `spec get` / `proposal list`)", len(snap.Specs), len(snap.ApprovedProposals))

	e.mu.Lock()
	defer e.mu.Unlock()

	if sess.SpecID != "" && sess.SpecSlug != "" && sess.SpecSHA256 != "" {
		for _, sp := range snap.Specs {
			if sp.Slug != sess.SpecSlug {
				continue
			}
			liveSHA := sp.ApprovedSHA256
			if liveSHA == "" {
				liveSHA = sp.CurrentSHA256
			}
			if liveSHA != "" && !strings.EqualFold(liveSHA, sess.SpecSHA256) {
				sess.SpecDrifted = true
			}
			break
		}
	}

	sess.LastHubSummary = summary
	if !sess.HubChecked {
		sess.HubChecked = true
		sess.LastHubSpecs = curSpecs
		sess.LastHubProposals = curProps
		return "", summary
	}

	var changedSpecs []string
	for _, sp := range snap.Specs {
		if prev, ok := sess.LastHubSpecs[sp.Slug]; !ok || prev != curSpecs[sp.Slug] {
			changedSpecs = append(changedSpecs, fmt.Sprintf("%s (rev=%d)", sp.Slug, sp.Revision))
		}
	}
	var newProps []string
	for _, p := range snap.ApprovedProposals {
		if prev, ok := sess.LastHubProposals[p.ID]; !ok || prev != p.BlobSHA256 {
			title := strings.TrimSpace(p.Title)
			if title == "" {
				title = p.ID
			}
			newProps = append(newProps, title)
		}
	}

	sess.LastHubSpecs = curSpecs
	sess.LastHubProposals = curProps

	if len(changedSpecs) == 0 && len(newProps) == 0 {
		return "", summary
	}

	var changes []string
	if len(changedSpecs) > 0 {
		changes = append(changes, "specs=["+strings.Join(changedSpecs, ", ")+"]")
	}
	if len(newProps) > 0 {
		changes = append(changes, "approved decisions=["+strings.Join(newProps, ", ")+"]")
	}
	return "Team hub updated: " + strings.Join(changes, "; ") + " — pull details via `ctx agent spec get` / `ctx agent proposal list`.", summary
}

func (e *Engine) handleBeforeTurn(ctx context.Context, sess *SessionBinding, req hookwire.Request) hookwire.Response {
	snap := e.snapshotSession(sess)
	if snap.Phase == contracts.PhaseImplement && (!snap.SpecApproved || snap.SpecSlug == "" || snap.SpecSHA256 == "") {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   "SDD implement phase requires an approved spec binding before invoking the model; run `ctx agent phase implement --dir . --spec <change>`",
		}
	}
	if findings := e.scanner.DetectSecrets(req.Prompt); len(findings) > 0 {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Reason:   fmt.Sprintf("secret detected in prompt (%s); remove sensitive credentials before sending", findings[0].RuleID),
		}
	}

	// На каждом BeforeTurn быстро опрашиваем сервер; если ничего нового нет, ход проходит без лишнего шума.
	hubDelta, hubSummary := e.checkHubUpdates(ctx, sess)

	snap = e.snapshotSession(sess)
	activeChanges := listActiveOpenSpecChanges(snap.WorktreeRoot)
	localSpec := detectLocalSpecChange(snap)
	openTasks := readOpenTasksSummary(snap.WorktreeRoot, 6)

	e.mu.Lock()
	snap = snapshotSessionLocked(sess)
	fp := guidanceFingerprint(snap, activeChanges, localSpec, len(openTasks) > 0)
	sess.StopRetries = 0
	delta := sess.PendingDelta
	sess.PendingDelta = ""
	notices := append([]string(nil), sess.PendingNotices...)
	sess.PendingNotices = nil
	if reqPeerSID := contracts.SanitizeAgentSession(req.SessionID); reqPeerSID != "" {
		if peerNotices := e.peerPendingNotices[reqPeerSID]; len(peerNotices) > 0 {
			notices = append(notices, peerNotices...)
			delete(e.peerPendingNotices, reqPeerSID)
		}
	}
	drifted := snap.SpecDrifted
	needFullGuidance := sess.LastGuidedFingerprint != fp
	if needFullGuidance {
		sess.LastGuidedFingerprint = fp
	}
	e.mu.Unlock()

	var parts []string
	if needFullGuidance {
		parts = append(parts, e.buildGuidanceBlock(ctx, snap, activeChanges, openTasks, localSpec, hubSummary))
	} else {
		specLabel := snap.SpecSlug
		if specLabel == "" {
			specLabel = "none"
		}
		stepFile := deriveWorkflowStepFile(snap, activeChanges, len(openTasks), localSpec)
		nextHint := deriveNextStepHint(snap, activeChanges, len(openTasks), localSpec)
		parts = append(parts, fmt.Sprintf("SDD[phase=%s, spec=%s, step=%s, next=%s] (follow ctx skill step; report observed status & check results)", snap.Phase, specLabel, stepFile, nextHint))
	}
	if localSpec.Changed {
		parts = append(parts, formatLocalSpecChangedNotice(snap.SpecSlug, snap.SpecSHA256, localSpec))
	}
	if humanNotice := e.detectHumanEdits(ctx, sess); humanNotice != "" {
		parts = append(parts, humanNotice)
	}
	if mainNotice := e.detectMainBranchAdvance(sess); mainNotice != "" {
		parts = append(parts, mainNotice)
	}
	if drifted {
		parts = append(parts, "SPEC DRIFT: pinned spec has a newer revision in control-plane. Inspect via `ctx agent spec get` before finishing.")
	}
	if hubDelta != "" {
		parts = append(parts, hubDelta)
	}
	if delta != "" {
		parts = append(parts, "Team context updated: "+truncateUTF8(delta, 700))
	}
	if len(notices) > 0 {
		// Сохраняем самые свежие уведомления при ограничении бюджета 700 байт UTF-8.
		joined := strings.Join(notices, "\n")
		for len(joined) > 700 && len(notices) > 1 {
			notices = notices[1:]
			joined = strings.Join(notices, "\n")
		}
		parts = append(parts, truncateUTF8(joined, 700))
	}
	if e.cb.OnLookupContext != nil && strings.TrimSpace(req.Prompt) != "" {
		if hintLine := e.lookupPromptTickets(ctx, req.Prompt); hintLine != "" {
			parts = append(parts, hintLine)
		}
	}
	return hookwire.Response{
		Decision:      hookwire.DecisionAllow,
		InjectContext: strings.Join(parts, "\n"),
	}
}

func listActiveOpenSpecChanges(worktreeRoot string) []string {
	if worktreeRoot == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(worktreeRoot, "openspec", "changes"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != "archive" && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

type localSpecState struct {
	LiveSHA string
	Invalid bool
	Changed bool
}

func detectLocalSpecChange(sess sessionSnapshot) localSpecState {
	if (sess.Phase != contracts.PhaseImplement && sess.Phase != contracts.PhaseReview) || sess.SpecSlug == "" || sess.SpecSHA256 == "" || sess.WorktreeRoot == "" {
		return localSpecState{}
	}
	changeDir := filepath.Join(sess.WorktreeRoot, "openspec", "changes", sess.SpecSlug)
	if st, err := os.Stat(changeDir); err != nil || !st.IsDir() {
		return localSpecState{}
	}
	if issues := openspec.ValidateChange(sess.WorktreeRoot, sess.SpecSlug); len(issues) > 0 {
		return localSpecState{Invalid: true, Changed: true}
	}
	_, liveSHA, ok := openspec.ChangeSpecBundle(sess.WorktreeRoot, sess.SpecSlug)
	if !ok {
		return localSpecState{Invalid: true, Changed: true}
	}
	if !strings.EqualFold(liveSHA, sess.SpecSHA256) {
		return localSpecState{LiveSHA: liveSHA, Changed: true}
	}
	return localSpecState{LiveSHA: liveSHA}
}

func formatLocalSpecChangedNotice(slug, pinnedSHA string, st localSpecState) string {
	if st.Invalid {
		return fmt.Sprintf("LOCAL SPEC CHANGED: `openspec/changes/%s/` fails validation. Fix and run `ctx agent spec validate --dir . --change %s`, review with user, and re-pin via `ctx agent spec repin %s --dir .`.", slug, slug, slug)
	}
	return fmt.Sprintf("LOCAL SPEC CHANGED: `openspec/changes/%s/specs/*/spec.md` differs from pinned sha256 (%s != %s). Run `ctx agent spec validate --dir . --change %s`, confirm diff with user, and run `ctx agent spec repin %s --dir .`.", slug, shortSHA(pinnedSHA), shortSHA(st.LiveSHA), slug, slug)
}

func guidanceFingerprint(sess sessionSnapshot, activeChanges []string, localSpec localSpecState, hasOpenTasks bool) string {
	return fmt.Sprintf("%s|%s|%s|%v|%v|%v|%v|%v|%s|%d|%s",
		sess.Phase,
		sess.SpecSlug,
		shortSHA(sess.SpecSHA256),
		sess.SpecApproved,
		sess.SpecDrifted,
		localSpec.Changed,
		localSpec.Invalid,
		hasOpenTasks,
		shortSHA(localSpec.LiveSHA),
		sess.LastSeenSeq,
		strings.Join(activeChanges, ","),
	)
}

// DeriveSkillStep является единым источником маршрутизации шагов навыка sdd-harness
// для harnessd и ctxclient.
func DeriveSkillStep(phase contracts.SDDPhase, specSlug string, localDrifted bool, activeChangesCount, openTasksCount int) string {
	switch phase {
	case contracts.PhaseSpec:
		if activeChangesCount == 1 {
			return "step-02-spec.md"
		}
		return "step-01-brief-and-route.md"
	case contracts.PhaseImplement:
		if localDrifted || openTasksCount > 0 {
			return "step-03-implement.md"
		}
		if specSlug != "" {
			return "step-04-review.md"
		}
		return "step-03-implement.md"
	case contracts.PhaseReview:
		if specSlug != "" {
			if localDrifted {
				return "step-03-implement.md"
			}
			return "step-05-finalize-and-sync.md"
		}
		return "step-01-brief-and-route.md"
	default:
		return "step-01-brief-and-route.md"
	}
}

func deriveWorkflowStepFile(sess sessionSnapshot, activeChanges []string, openTasksCount int, localSpec localSpecState) string {
	return DeriveSkillStep(sess.Phase, sess.SpecSlug, localSpec.Changed, len(activeChanges), openTasksCount)
}

func deriveNextStepHint(sess sessionSnapshot, activeChanges []string, openTasksCount int, localSpec localSpecState) string {
	switch sess.Phase {
	case contracts.PhaseSpec:
		switch len(activeChanges) {
		case 0:
			return "ctx agent start <slug>"
		case 1:
			return fmt.Sprintf("ctx agent spec validate --dir . --change %s -> ctx agent checkpoint create --stage plan --change %s -> ctx agent phase implement --dir . --spec %s", activeChanges[0], activeChanges[0], activeChanges[0])
		default:
			return fmt.Sprintf("choose active change (%s) and run ctx agent phase implement --dir . --spec <change>", strings.Join(activeChanges, ", "))
		}
	case contracts.PhaseImplement:
		if localSpec.Changed && sess.SpecSlug != "" {
			return fmt.Sprintf("ctx agent spec validate --dir . --change %s -> user confirmation -> ctx agent spec repin %s --dir .", sess.SpecSlug, sess.SpecSlug)
		}
		if openTasksCount > 0 {
			return "implement open tasks in tasks.md and run verification checks"
		}
		if sess.SpecSlug != "" {
			return fmt.Sprintf("ctx agent check --dir . -> ctx agent checkpoint create --stage review --change %s -> ctx agent finish %s --dir .", sess.SpecSlug, sess.SpecSlug)
		}
		return "run verification checks before stopping"
	case contracts.PhaseReview:
		return "read-only review; switch phase via ctx agent phase if edits are required"
	default:
		return "ctx agent brief --dir ."
	}
}

func (e *Engine) buildGuidanceBlock(ctx context.Context, sess sessionSnapshot, activeChanges []string, tasks []string, localSpec localSpecState, hubSummary string) string {
	var b strings.Builder
	gitCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	snap, gitErr := InspectGit(gitCtx, sess.WorktreeRoot)
	cancel()

	if gitErr == nil && snap != nil {
		gitState := "clean"
		if snap.HasChanges {
			gitState = "dirty"
		}
		fmt.Fprintf(&b, "SDD harness active (phase=%s, worktree=%s, branch=%s, git=%s).", sess.Phase, sess.WorktreeRoot, snap.Branch, gitState)
	} else {
		fmt.Fprintf(&b, "SDD harness active (phase=%s, worktree=%s).", sess.Phase, sess.WorktreeRoot)
	}
	if sess.SpecSlug != "" {
		fmt.Fprintf(&b, " Pinned spec: %s (approved=%v, sha256=%s).", sess.SpecSlug, sess.SpecApproved, shortSHA(sess.SpecSHA256))
	}
	if len(activeChanges) > 0 {
		fmt.Fprintf(&b, "\nActive OpenSpec changes: %s", strings.Join(activeChanges, ", "))
	}
	wtCtx, wtCancel := context.WithTimeout(ctx, 400*time.Millisecond)
	linkedWT := InspectLinkedWorktrees(wtCtx, sess.WorktreeRoot, 4)
	wtCancel()
	if len(linkedWT) > 0 {
		items := make([]string, 0, len(linkedWT))
		for _, wt := range linkedWT {
			entry := fmt.Sprintf("%s [phase=%s", wt.Branch, wt.Phase)
			if wt.ChangeName != "" {
				entry += ", change=" + wt.ChangeName
				if wt.TotalTasks > 0 {
					entry += fmt.Sprintf(", tasks=%d/%d", wt.DoneTasks, wt.TotalTasks)
				}
			}
			if wt.TaskID != "" {
				entry += ", task=" + wt.TaskID
			}
			if touched, total := e.TouchedFilesSnapshot(wt.Path, 3); len(touched) > 0 {
				summary := strings.Join(touched, ",")
				if total > len(touched) {
					summary += fmt.Sprintf(",+%d", total-len(touched))
				}
				entry += ", files=" + summary
			}
			entry += "]"
			items = append(items, entry)
		}
		fmt.Fprintf(&b, "\nLinked worktrees/tasks: %s", strings.Join(items, "; "))
	}
	stepFile := deriveWorkflowStepFile(sess, activeChanges, len(tasks), localSpec)
	fmt.Fprintf(&b, "\nSkill step: %s | Next step: %s", stepFile, deriveNextStepHint(sess, activeChanges, len(tasks), localSpec))
	if len(tasks) > 0 {
		b.WriteString("\nOpen tasks:\n")
		for _, t := range tasks {
			fmt.Fprintf(&b, "  %s\n", t)
		}
	}
	if hubSummary != "" {
		fmt.Fprintf(&b, "\n%s", hubSummary)
	}
	if sess.Phase == contracts.PhaseSpec {
		if caps := listExistingCapabilities(sess.WorktreeRoot, 16); len(caps) > 0 {
			fmt.Fprintf(&b, "\nExisting OpenSpec capabilities (`openspec/specs/`): %s. Put delta specs under `openspec/changes/<change>/specs/<capability>/spec.md` using existing capability names when modifying them.", strings.Join(caps, ", "))
		}
	}
	const maxGuidanceBytes = 1800
	const truncatedSuffixBytes = len("\n\n... (truncated)\n")
	footer := "\nCLI (ctx agent): brief | start | phase | task (checklist) | team-task | log (note) | propose | checkpoint | page | mail | spec | pack | search | proposal | check | diff | wave | finish | sync | lease | handoff | maintainers | audit." +
		"\nMANDATORY: Use `ctx agent ...` for SDD/context; log L0 progress via `ctx agent log`, discoveries via `ctx agent propose`, full-doc gates via `ctx agent checkpoint create`; follow current Skill step; never bypass SDD gates; re-pin spec drift via `ctx agent spec repin` with confirmation; report actual checks."
	prefix := b.String()
	maxPrefix := maxGuidanceBytes - len(footer)
	if len(prefix) > maxPrefix {
		cut := max(maxPrefix-truncatedSuffixBytes, 0)
		prefix = strings.TrimRight(truncateUTF8(prefix, cut), "\n")
	}
	msg := prefix + footer
	if len(msg) > maxGuidanceBytes {
		msg = truncateUTF8(msg, maxGuidanceBytes-truncatedSuffixBytes)
	}
	return msg
}

func (e *Engine) lookupPromptTickets(ctx context.Context, prompt string) string {
	rawIDs := ticketRefRe.FindAllString(prompt, 6)
	if len(rawIDs) == 0 {
		return ""
	}
	seenID := make(map[string]bool)
	var ids []string
	for _, id := range rawIDs {
		if seenID[id] {
			continue
		}
		seenID[id] = true
		ids = append(ids, id)
		if len(ids) >= 3 {
			break
		}
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()

	seenURI := make(map[string]bool)
	var hints []string
	for _, id := range ids {
		if lookupCtx.Err() != nil {
			break
		}
		res, err := e.cb.OnLookupContext(lookupCtx, id)
		if err != nil {
			continue
		}
		for _, h := range res {
			if h.VikingURI == "" || seenURI[h.VikingURI] {
				continue
			}
			seenURI[h.VikingURI] = true
			hints = append(hints, fmt.Sprintf("%s: %s (%s)", id, h.Title, h.VikingURI))
			if len(hints) >= 4 {
				break
			}
		}
		if len(hints) >= 4 {
			break
		}
	}
	if len(hints) == 0 {
		return ""
	}
	return "Relevant shared context (use MCP to read full text): " + strings.Join(hints, "; ")
}

func readOpenTasksSummary(worktreeRoot string, maxItems int) []string {
	if worktreeRoot == "" || maxItems <= 0 {
		return nil
	}
	changesDir := filepath.Join(worktreeRoot, "openspec", "changes")
	entries, err := os.ReadDir(changesDir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != "archive" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []string
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(changesDir, name, "tasks.md"))
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "- [ ] ") {
				if len(trimmed) > 100 {
					trimmed = trimmed[:97] + "..."
				}
				out = append(out, trimmed)
				if len(out) >= maxItems {
					return out
				}
			}
		}
	}
	return out
}

func listExistingCapabilities(worktreeRoot string, limit int) []string {
	entries, err := os.ReadDir(filepath.Join(worktreeRoot, "openspec", "specs"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out = append(out, e.Name())
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}
