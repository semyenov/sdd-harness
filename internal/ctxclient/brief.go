package ctxclient

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// BriefChangeSummary описывает одно активное изменение OpenSpec в сводке ctx brief.
type BriefChangeSummary struct {
	Name       string `json:"name"`
	DoneTasks  int    `json:"done_tasks"`
	TotalTasks int    `json:"total_tasks"`
	Issues     int    `json:"issues"`
}

// BriefConflictWarning описывает обнаруженный read-only `git merge-tree` конфликт с другой веткой.
type BriefConflictWarning struct {
	TargetBranch string   `json:"target_branch"`
	Files        []string `json:"files,omitempty"`
}

// BriefLeaseSummary описывает активный lease агента из control-plane.
type BriefLeaseSummary struct {
	WorktreeKey     string `json:"worktree_key"`
	TaskID          string `json:"task_id,omitempty"`
	Branch          string `json:"branch,omitempty"`
	ActorID         string `json:"actor_id"`
	AgentKind       string `json:"agent_kind,omitempty"`
	SessionID       string `json:"session_id"`
	Phase           string `json:"phase"`
	State           string `json:"state"`
	WaitingPageID   string `json:"waiting_page_id,omitempty"`
	ConflictSummary string `json:"conflict_summary,omitempty"`
}

// BriefWorktreeSummary описывает связанный worktree в сводке ctx brief.
type BriefWorktreeSummary struct {
	Path         string                 `json:"path"`
	Branch       string                 `json:"branch"`
	Phase        string                 `json:"phase"`
	ChangeName   string                 `json:"change_name,omitempty"`
	TaskID       string                 `json:"task_id,omitempty"`
	DoneTasks    int                    `json:"done_tasks,omitempty"`
	TotalTasks   int                    `json:"total_tasks,omitempty"`
	DirtyCount   int                    `json:"dirty_count"`
	BehindMain   int                    `json:"behind_main,omitempty"`
	TouchedFiles []string               `json:"touched_files,omitempty"`
	Conflicts    []BriefConflictWarning `json:"conflicts,omitempty"`
}

// BriefControlPlaneSummary описывает доступность control-plane и его хранилищ в сводке ctx brief.
type BriefControlPlaneSummary struct {
	URL              string `json:"url"`
	Reachable        bool   `json:"reachable"`
	Status           string `json:"status,omitempty"`
	PostgresOK       bool   `json:"postgres_ok"`
	OpenVikingOK     bool   `json:"openviking_ok"`
	PendingProposals int    `json:"pending_proposals,omitempty"`
	OpenInboxCount   int    `json:"open_inbox_count,omitempty"`
	Error            string `json:"error,omitempty"`
}

// BriefAuditMarkersSummary описывает незакрытые pre-action маркеры аудита harnessd (read-only).
type BriefAuditMarkersSummary struct {
	Count   int      `json:"count"`
	Markers []string `json:"markers,omitempty"`
}

// BriefSummary объединяет read-only состояние текущего worktree, связанных задач,
// материализованных материалов и control-plane без секретов и сырого session.json.
type BriefSummary struct {
	WorktreeRoot           string                    `json:"worktree_root"`
	Branch                 string                    `json:"branch"`
	DirtyCount             int                       `json:"dirty_count"`
	Phase                  string                    `json:"phase"`
	SpecSlug               string                    `json:"spec_slug,omitempty"`
	SpecApproved           bool                      `json:"spec_approved"`
	SpecSHA256Short        string                    `json:"spec_sha256_short,omitempty"`
	SpecDrifted            bool                      `json:"spec_drifted"`
	LocalSpecDrifted       bool                      `json:"local_spec_drifted"`
	ActiveChanges          []BriefChangeSummary      `json:"active_changes,omitempty"`
	LinkedWorktrees        []BriefWorktreeSummary    `json:"linked_worktrees,omitempty"`
	Conflicts              []BriefConflictWarning    `json:"conflicts,omitempty"`
	ActiveLeases           []BriefLeaseSummary       `json:"active_leases,omitempty"`
	WavePlan               *openspec.WavePlanReport  `json:"wave_plan,omitempty"`
	ArchL0Summary          string                    `json:"arch_l0_summary,omitempty"`
	DiscoveryState         *openspec.DiscoveryState  `json:"discovery_state,omitempty"`
	UnresolvedAuditMarkers *BriefAuditMarkersSummary `json:"unresolved_audit_markers,omitempty"`
	PendingOperatorActions int                       `json:"pending_operator_actions,omitempty"`
	Materials              []string                  `json:"materials,omitempty"`
	SkillStep              string                    `json:"skill_step"`
	NextStep               NextStep                  `json:"next_step"`
	ControlPlane           BriefControlPlaneSummary  `json:"control_plane"`
}

// BriefOptions управляет глубиной и стоимостью сборки сводки ctx brief.
type BriefOptions struct {
	// Full включает полный радар попарных конфликтов merge-tree между всеми ветками
	// и меж-worktree сканирование волн OpenSpec. При Full=false (по умолчанию для быстрого
	// текстового вывода) проверяется только текущая ветка и локальные волны.
	Full bool
}

// BuildBrief собирает полную read-only сводку для команды ctx brief.
func BuildBrief(ctx context.Context, client *Client, worktreeDir string) (*BriefSummary, error) {
	return BuildBriefWithOptions(ctx, client, worktreeDir, BriefOptions{Full: true})
}

// BuildBriefWithOptions собирает read-only сводку для команды ctx brief с учетом BriefOptions.
func BuildBriefWithOptions(ctx context.Context, client *Client, worktreeDir string, opts BriefOptions) (*BriefSummary, error) {
	if strings.TrimSpace(worktreeDir) == "" {
		worktreeDir = "."
	}
	absDir := canonicalPath(worktreeDir)
	branch, _ := GitCurrentBranch(ctx, absDir)
	if branch == "" || branch == "HEAD" {
		branch = "DETACHED"
	}
	gitFiles, _ := GitStatus(ctx, absDir)
	session, _ := LoadSessionBinding(absDir)
	changes, _ := ListOpenSpecChanges(absDir)
	step, active, err := InspectNextStep(ctx, absDir, false)
	if err != nil {
		return nil, err
	}

	phase := string(contracts.PhaseSpec)
	var specSlug, specSHAShort string
	var specApproved, specDrifted, localDrifted bool
	if session != nil {
		if strings.TrimSpace(string(session.Phase)) != "" {
			phase = string(session.Phase)
		}
		specSlug = strings.TrimSpace(session.SpecSlug)
		specApproved = session.SpecApproved
		specDrifted = session.SpecDrifted
		if len(session.SpecSHA256) > 12 {
			specSHAShort = session.SpecSHA256[:12]
		} else {
			specSHAShort = session.SpecSHA256
		}
		if (session.Phase == contracts.PhaseImplement || session.Phase == contracts.PhaseReview) && specSlug != "" && session.SpecSHA256 != "" {
			if _, liveSHA, ok := openspec.ChangeSpecBundle(absDir, specSlug); ok && !strings.EqualFold(liveSHA, session.SpecSHA256) {
				localDrifted = true
			}
		}
	}
	if briefBytes, readErr := os.ReadFile(harness.StateFilePath(absDir, "brief.md")); readErr == nil {
		if strings.Contains(string(briefBytes), "SPEC DRIFT DETECTED") {
			specDrifted = true
		}
	}

	activeSummaries := make([]BriefChangeSummary, 0, len(changes))
	openTasksCount := 0
	for _, ch := range changes {
		activeSummaries = append(activeSummaries, BriefChangeSummary{
			Name:       ch.Name,
			DoneTasks:  ch.DoneTasks,
			TotalTasks: ch.TotalTasks,
			Issues:     len(ch.Issues),
		})
		if active != nil && ch.Name == active.Name {
			openTasksCount = ch.TotalTasks - ch.DoneTasks
		}
	}

	linkedSummaries, currentConflicts := collectLinkedWorktreeBriefsWithOptions(ctx, absDir, branch, opts.Full)
	materials := listBriefMaterialFiles(absDir, 16)

	cpSummary, activeLeases := populateBriefControlPlane(ctx, client)

	waveRoots := []string{absDir}
	if opts.Full {
		for _, wt := range linkedSummaries {
			if strings.TrimSpace(wt.Path) != "" {
				waveRoots = append(waveRoots, wt.Path)
			}
		}
	}
	var wavePlan *openspec.WavePlanReport
	if wp, wpErr := openspec.AnalyzeActiveWavesAcrossRoots(waveRoots); wpErr == nil && (len(wp.Waves) > 0 || len(wp.Cycles) > 0 || len(wp.PathOverlaps) > 0) {
		wavePlan = &wp
	}
	var archL0Summary string
	if archManifest, archErr := openspec.LoadArchitecture(absDir); archErr == nil && archManifest != nil {
		archL0Summary = openspec.RenderC4L0Summary(archManifest)
	}
	discoveryState, _ := openspec.InspectDiscoveryState(absDir)
	auditMarkers := inspectUnresolvedAuditMarkersReadOnly()
	pendingOps := CountPendingOperatorActions(ctx, absDir)

	skillStep := deriveBriefSkillStep(phase, len(changes), openTasksCount, specSlug, localDrifted)
	if discoveryState != nil && discoveryState.Status == openspec.DiscoveryStatusNeedsDiscovery && len(changes) == 0 {
		skillStep = "step-00-brownfield-discover.md"
		step = NextStep{
			ID:         "brownfield_discover",
			Phase:      phase,
			Title:      "Запустить Brownfield Context Discovery",
			Reason:     "Репозиторий содержит код, но отсутствуют базовые артефакты контекста (openspec/architecture.yaml, AGENTS.md, openspec/specs/).",
			CLICommand: "ctx agent discover --dir .",
		}
	}

	return &BriefSummary{
		WorktreeRoot:           absDir,
		Branch:                 branch,
		DirtyCount:             len(gitFiles),
		Phase:                  phase,
		SpecSlug:               specSlug,
		SpecApproved:           specApproved,
		SpecSHA256Short:        specSHAShort,
		SpecDrifted:            specDrifted,
		LocalSpecDrifted:       localDrifted,
		ActiveChanges:          activeSummaries,
		LinkedWorktrees:        linkedSummaries,
		Conflicts:              currentConflicts,
		ActiveLeases:           activeLeases,
		WavePlan:               wavePlan,
		ArchL0Summary:          archL0Summary,
		DiscoveryState:         discoveryState,
		UnresolvedAuditMarkers: auditMarkers,
		PendingOperatorActions: pendingOps,
		Materials:              materials,
		SkillStep:              skillStep,
		NextStep:               step,
		ControlPlane:           cpSummary,
	}, nil
}

func populateBriefControlPlane(ctx context.Context, client *Client) (BriefControlPlaneSummary, []BriefLeaseSummary) {
	cpSummary := BriefControlPlaneSummary{}
	if client == nil {
		return cpSummary, nil
	}
	cpSummary.URL = client.BaseURL
	healthCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	h, healthErr := client.Health(healthCtx)
	cancel()
	if healthErr != nil {
		cpSummary.Error = healthErr.Error()
		return cpSummary, nil
	}
	if h == nil {
		return cpSummary, nil
	}
	cpSummary.Reachable = true
	cpSummary.Status = h.Status
	cpSummary.PostgresOK = h.PostgresOK
	cpSummary.OpenVikingOK = h.OpenVikingOK

	var (
		pendingProposals int
		openInboxCount   int
		activeLeases     []BriefLeaseSummary
		hubWG            sync.WaitGroup
	)
	hubWG.Go(func() {
		propCtx, propCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer propCancel()
		if props, propErr := client.ListProposals(propCtx, contracts.ProposalPending); propErr == nil {
			pendingProposals = len(props)
		}
	})
	hubWG.Go(func() {
		inboxCtx, inboxCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer inboxCancel()
		if rawInbox, inboxErr := client.DoJSON(inboxCtx, "GET", "/api/v1/inbox?scope=mine", nil); inboxErr == nil {
			var inboxResp struct {
				Items []json.RawMessage `json:"items"`
			}
			if json.Unmarshal(rawInbox, &inboxResp) == nil {
				openInboxCount = len(inboxResp.Items)
			}
		}
	})
	hubWG.Go(func() {
		leaseCtx, leaseCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer leaseCancel()
		if rawLeases, leaseErr := client.DoJSON(leaseCtx, "GET", "/api/v1/leases?active_only=true", nil); leaseErr == nil {
			var leaseResp struct {
				Leases []BriefLeaseSummary `json:"leases"`
			}
			if json.Unmarshal(rawLeases, &leaseResp) == nil {
				activeLeases = leaseResp.Leases
			}
		}
	})
	hubWG.Wait()

	cpSummary.PendingProposals = pendingProposals
	cpSummary.OpenInboxCount = openInboxCount
	return cpSummary, activeLeases
}

// FormatArchL0Text formats the C4 L0 architecture section for plain-text brief output.
// Returns an empty string when no architecture summary is present.
func (b *BriefSummary) FormatArchL0Text() string {
	if b == nil || strings.TrimSpace(b.ArchL0Summary) == "" {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("Architecture (C4 L0):\n")
	for line := range strings.SplitSeq(strings.TrimSpace(b.ArchL0Summary), "\n") {
		sb.WriteString("  ")
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return sb.String()
}

// inspectUnresolvedAuditMarkersReadOnly читает незакрытые pre-action маркеры аудита harnessd
// строго в режиме чтения без создания каталогов на диске.
func inspectUnresolvedAuditMarkersReadOnly() *BriefAuditMarkersSummary {
	stateDir := ctxpaths.StateDir()
	markersDir := filepath.Join(stateDir, "audit_spool", "markers")
	entries, err := os.ReadDir(markersDir)
	if err != nil {
		return nil
	}
	var ids []string
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(markersDir, ent.Name()))
		if rErr != nil {
			ids = append(ids, strings.TrimSuffix(ent.Name(), ".json"))
			continue
		}
		var m harness.PendingActionMarker
		if json.Unmarshal(raw, &m) == nil && strings.TrimSpace(m.ActionID) != "" {
			label := m.ActionID
			if m.ToolName != "" {
				label += " (" + m.ToolName + ")"
			}
			ids = append(ids, label)
		} else {
			ids = append(ids, strings.TrimSuffix(ent.Name(), ".json"))
		}
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)
	return &BriefAuditMarkersSummary{
		Count:   len(ids),
		Markers: ids,
	}
}

func deriveBriefSkillStep(phase string, activeChangesCount, openTasksCount int, specSlug string, localDrifted bool) string {
	return harness.DeriveSkillStep(contracts.SDDPhase(phase), specSlug, localDrifted, activeChangesCount, openTasksCount)
}

const maxCompactGitStatusWorktrees = 16

func localWorktreesDirPrefix(currentRoot string) string {
	clean := canonicalPath(currentRoot)
	if clean == "" {
		return ""
	}
	if filepath.Base(filepath.Dir(clean)) == ".worktrees" {
		return filepath.Dir(clean) + string(filepath.Separator)
	}
	return filepath.Join(clean, ".worktrees") + string(filepath.Separator)
}

func isLocalWorktreePath(localPrefix, wtPath string) bool {
	if localPrefix == "" || wtPath == "" {
		return false
	}
	return strings.HasPrefix(canonicalPath(wtPath), localPrefix)
}

func linkedWorktreePriority(localPrefix string, wt WorktreeInfo) int {
	local := isLocalWorktreePath(localPrefix, wt.Path)
	active := false
	if wt.Session != nil {
		if wt.Session.Phase == contracts.PhaseImplement || wt.Session.Phase == contracts.PhaseReview || strings.TrimSpace(wt.Session.SpecSlug) != "" {
			active = true
		}
	}
	switch {
	case local && active:
		return 0
	case local:
		return 1
	case active:
		return 2
	default:
		return 3
	}
}

func prioritizeLinkedWorktrees(currentRoot string, list []WorktreeInfo) {
	if len(list) < 2 {
		return
	}
	localPrefix := localWorktreesDirPrefix(currentRoot)
	sort.SliceStable(list, func(i, j int) bool {
		return linkedWorktreePriority(localPrefix, list[i]) < linkedWorktreePriority(localPrefix, list[j])
	})
}

func listOpenSpecChangesLight(repoRoot string) []OpenSpecChangeInfo {
	changesDir := filepath.Join(repoRoot, "openspec", "changes")
	entries, err := os.ReadDir(changesDir)
	if err != nil {
		return nil
	}
	var out []OpenSpecChangeInfo
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		cDir := filepath.Join(changesDir, e.Name())
		info := OpenSpecChangeInfo{
			Name: e.Name(),
			Dir:  cDir,
		}
		if tasks, tErr := ParseTasksFile(filepath.Join(cDir, "tasks.md")); tErr == nil {
			info.Tasks = tasks
			info.TotalTasks = len(tasks)
			for _, t := range tasks {
				if t.Checked {
					info.DoneTasks++
				}
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func collectLinkedWorktreeBriefsWithOptions(ctx context.Context, currentRoot, currentBranch string, full bool) ([]BriefWorktreeSummary, []BriefConflictWarning) {
	wts, err := listWorktreesWithOptions(ctx, currentRoot, "", full)
	if err != nil {
		return nil, nil
	}
	baseBranch := detectBaseBranch(ctx, currentRoot)
	baseBranchLocal := strings.TrimPrefix(strings.TrimSpace(baseBranch), "origin/")
	var filtered []WorktreeInfo
	for _, wt := range wts {
		if wt.Bare || canonicalPath(wt.Path) == currentRoot {
			continue
		}
		filtered = append(filtered, wt)
	}
	prioritizeLinkedWorktrees(currentRoot, filtered)
	localPrefix := localWorktreesDirPrefix(currentRoot)

	out := make([]BriefWorktreeSummary, len(filtered))
	sem := make(chan struct{}, 8)
	var wtWG sync.WaitGroup
	for idx, wt := range filtered {
		wtWG.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			phase := string(contracts.PhaseReview)
			changeName := ""
			taskID := ""
			if wt.Session != nil {
				if strings.TrimSpace(string(wt.Session.Phase)) != "" {
					phase = string(wt.Session.Phase)
				}
				changeName = strings.TrimSpace(wt.Session.SpecSlug)
				taskID = strings.TrimSpace(wt.Session.TaskID)
			}
			var doneTasks, totalTasks int
			if full || wt.Session != nil {
				if changes := listOpenSpecChangesLight(wt.Path); len(changes) > 0 {
					if active := ResolveActiveChange(wt.Path, wt.Branch, wt.Session, changes); active != nil {
						changeName = active.Name
						doneTasks = active.DoneTasks
						totalTasks = active.TotalTasks
					}
				}
			}
			dirtyCount := wt.DirtyCount
			if !full && (isLocalWorktreePath(localPrefix, wt.Path) || idx < maxCompactGitStatusWorktrees) {
				stCtx, cancel := context.WithTimeout(ctx, time.Second)
				if files, sErr := GitStatus(stCtx, wt.Path); sErr == nil {
					dirtyCount = len(files)
				}
				cancel()
			}
			var touched []string
			isBaseWT := wt.IsMain || wt.Branch == "main" || wt.Branch == "master" || (baseBranchLocal != "" && wt.Branch == baseBranchLocal)
			if full && !isBaseWT {
				touched = collectBriefTouchedFiles(ctx, wt.Path, baseBranch, 6)
			}
			behind := 0
			if full {
				behind = countCommitsBehindMain(ctx, wt.Path)
			}
			out[idx] = BriefWorktreeSummary{
				Path:         canonicalPath(wt.Path),
				Branch:       wt.Branch,
				Phase:        phase,
				ChangeName:   changeName,
				TaskID:       taskID,
				DoneTasks:    doneTasks,
				TotalTasks:   totalTasks,
				DirtyCount:   dirtyCount,
				BehindMain:   behind,
				TouchedFiles: touched,
			}
		})
	}
	wtWG.Wait()

	// В быстром режиме на базовой ветке не запускаем дорогой O(N^2) радар merge-tree.
	if !full && (currentBranch == "" || currentBranch == "DETACHED" || currentBranch == "HEAD" || isBaseBranchName(currentBranch, baseBranch, baseBranchLocal)) {
		return out, nil
	}

	currentConflicts := runBriefMergeTreeRadar(ctx, currentRoot, currentBranch, baseBranch, baseBranchLocal, out, full)
	return out, currentConflicts
}

func isBaseBranchName(branch, baseBranch, baseBranchLocal string) bool {
	b := strings.TrimSpace(branch)
	if b == "" {
		return false
	}
	return (baseBranch != "" && b == baseBranch) || (baseBranchLocal != "" && b == baseBranchLocal)
}

func runBriefMergeTreeRadar(ctx context.Context, currentRoot, currentBranch, baseBranch, baseBranchLocal string, out []BriefWorktreeSummary, full bool) []BriefConflictWarning {
	// Read-only радар конфликтов git merge-tree против базовой ветки и попарно между активными ветками
	// (с ограничением по числу веток и общему таймауту, чтобы ctx brief оставался быстрым).
	mtCtx, mtCancel := context.WithTimeout(ctx, 5*time.Second)
	defer mtCancel()
	var currentConflicts []BriefConflictWarning
	checkPair := func(a, b string) (*MergeTreeResult, bool) {
		if mtCtx.Err() != nil {
			return nil, false
		}
		if a == "" || b == "" || a == "DETACHED" || b == "DETACHED" || a == "HEAD" || b == "HEAD" || a == b {
			return nil, false
		}
		res, mErr := GitMergeTreeCheckRefs(mtCtx, currentRoot, a, b)
		if mErr != nil || res == nil || res.Clean {
			return nil, false
		}
		return res, true
	}

	currentIsValid := currentBranch != "" && currentBranch != "DETACHED" && currentBranch != "HEAD"
	currentIsBase := isBaseBranchName(currentBranch, baseBranch, baseBranchLocal)
	if currentIsValid && baseBranch != "" && !currentIsBase {
		if res, conflicted := checkPair(baseBranch, currentBranch); conflicted {
			currentConflicts = append(currentConflicts, BriefConflictWarning{
				TargetBranch: baseBranch,
				Files:        res.ConflictFiles,
			})
		}
	}
	if !full {
		return currentConflicts
	}
	const maxRadarWorktrees = 12
	checkedCount := min(len(out), maxRadarWorktrees)
	for i := range checkedCount {
		b := out[i].Branch
		if b == "" || b == "DETACHED" || b == "HEAD" {
			continue
		}
		bIsBase := isBaseBranchName(b, baseBranch, baseBranchLocal)
		if baseBranch != "" && !bIsBase {
			if res, conflicted := checkPair(baseBranch, b); conflicted {
				out[i].Conflicts = append(out[i].Conflicts, BriefConflictWarning{
					TargetBranch: baseBranch,
					Files:        res.ConflictFiles,
				})
			}
		}
		if currentIsValid && !currentIsBase && !bIsBase && currentBranch != b {
			if res, conflicted := checkPair(currentBranch, b); conflicted {
				currentConflicts = append(currentConflicts, BriefConflictWarning{
					TargetBranch: b,
					Files:        res.ConflictFiles,
				})
				out[i].Conflicts = append(out[i].Conflicts, BriefConflictWarning{
					TargetBranch: currentBranch,
					Files:        res.ConflictFiles,
				})
			}
		}
	}
	for i := range checkedCount {
		if out[i].Branch == "" || out[i].Branch == "DETACHED" || out[i].Branch == "HEAD" || isBaseBranchName(out[i].Branch, baseBranch, baseBranchLocal) {
			continue
		}
		for j := i + 1; j < checkedCount; j++ {
			if out[j].Branch == "" || out[j].Branch == "DETACHED" || out[j].Branch == "HEAD" || isBaseBranchName(out[j].Branch, baseBranch, baseBranchLocal) || out[j].Branch == out[i].Branch {
				continue
			}
			if res, conflicted := checkPair(out[i].Branch, out[j].Branch); conflicted {
				out[i].Conflicts = append(out[i].Conflicts, BriefConflictWarning{
					TargetBranch: out[j].Branch,
					Files:        res.ConflictFiles,
				})
				out[j].Conflicts = append(out[j].Conflicts, BriefConflictWarning{
					TargetBranch: out[i].Branch,
					Files:        res.ConflictFiles,
				})
			}
		}
	}
	return currentConflicts
}

func detectBaseBranch(ctx context.Context, dir string) string {
	if resolved, err := ResolveBaseBranch(ctx, dir, ""); err == nil {
		if ref := strings.TrimSpace(resolved); ref != "" {
			return ref
		}
	}
	for _, candidate := range []string{"main", "master"} {
		if _, _, err := runGit(ctx, dir, "rev-parse", "--verify", "--quiet", candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func collectBriefTouchedFiles(ctx context.Context, wtPath, baseBranch string, limit int) []string {
	gitCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	seen := make(map[string]struct{})
	add := func(raw string) {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw))), "./")
		if norm == "" || norm == "." || norm == ".." || strings.HasPrefix(norm, "../") || strings.HasPrefix(norm, "/") {
			return
		}
		for _, pref := range []string{"openspec/changes", ".ctx", ".context", ".agents", ".codex", ".pi-go", ".git", ".worktrees"} {
			if norm == pref || strings.HasPrefix(norm, pref+"/") {
				return
			}
		}
		seen[norm] = struct{}{}
	}

	if status, err := GitStatus(gitCtx, wtPath); err == nil {
		for _, entry := range status {
			add(entry.Path)
			if entry.OrigPath != "" {
				add(entry.OrigPath)
			}
		}
	}
	if baseBranch != "" {
		if diffOut, _, err := runGit(gitCtx, wtPath, "diff", "--name-only", "-z", baseBranch+"...HEAD"); err == nil && diffOut != "" {
			for p := range strings.SplitSeq(diffOut, "\x00") {
				if p != "" {
					add(p)
				}
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	files := make([]string, 0, len(seen))
	for f := range seen {
		files = append(files, f)
	}
	sort.Strings(files)
	if limit > 0 && len(files) > limit {
		files = files[:limit]
	}
	return files
}

func listBriefMaterialFiles(worktreeRoot string, limit int) []string {
	entries, err := os.ReadDir(harness.StateFilePath(worktreeRoot, "materials"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Strings(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
