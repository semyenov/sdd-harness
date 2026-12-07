package ctxclient

import (
	"context"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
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

// BriefWorktreeSummary описывает связанный worktree в сводке ctx brief.
type BriefWorktreeSummary struct {
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	Phase      string `json:"phase"`
	ChangeName string `json:"change_name,omitempty"`
	DoneTasks  int    `json:"done_tasks,omitempty"`
	TotalTasks int    `json:"total_tasks,omitempty"`
	DirtyCount int    `json:"dirty_count"`
	BehindMain int    `json:"behind_main,omitempty"`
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

// BriefSummary объединяет read-only состояние текущего worktree, связанных задач,
// материализованных материалов и control-plane без секретов и сырого session.json.
type BriefSummary struct {
	WorktreeRoot     string                   `json:"worktree_root"`
	Branch           string                   `json:"branch"`
	DirtyCount       int                      `json:"dirty_count"`
	Phase            string                   `json:"phase"`
	SpecSlug         string                   `json:"spec_slug,omitempty"`
	SpecApproved     bool                     `json:"spec_approved"`
	SpecSHA256Short  string                   `json:"spec_sha256_short,omitempty"`
	SpecDrifted      bool                     `json:"spec_drifted"`
	LocalSpecDrifted bool                     `json:"local_spec_drifted"`
	ActiveChanges    []BriefChangeSummary     `json:"active_changes,omitempty"`
	LinkedWorktrees  []BriefWorktreeSummary   `json:"linked_worktrees,omitempty"`
	Materials        []string                 `json:"materials,omitempty"`
	SkillStep        string                   `json:"skill_step"`
	NextStep         NextStep                 `json:"next_step"`
	ControlPlane     BriefControlPlaneSummary `json:"control_plane"`
}

// BuildBrief собирает полную read-only сводку для команды ctx brief.
func BuildBrief(ctx context.Context, client *Client, worktreeDir string) (*BriefSummary, error) {
	if strings.TrimSpace(worktreeDir) == "" {
		worktreeDir = "."
	}
	absDir := canonicalPath(worktreeDir)
	branch, _ := GitCurrentBranch(ctx, absDir)
	if branch == "" {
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
		if session.Phase == contracts.PhaseImplement && session.SpecID == "" && specSlug != "" && session.SpecSHA256 != "" {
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

	linkedSummaries := collectLinkedWorktreeBriefs(ctx, absDir)
	materials := listBriefMaterialFiles(absDir, 16)

	cpSummary := BriefControlPlaneSummary{}
	if client != nil {
		cpSummary.URL = client.BaseURL
		healthCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		h, healthErr := client.Health(healthCtx)
		cancel()
		if healthErr != nil {
			cpSummary.Error = healthErr.Error()
		} else if h != nil {
			cpSummary.Reachable = true
			cpSummary.Status = h.Status
			cpSummary.PostgresOK = h.PostgresOK
			cpSummary.OpenVikingOK = h.OpenVikingOK
			propCtx, propCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			if props, propErr := client.ListProposals(propCtx, contracts.ProposalPending); propErr == nil {
				cpSummary.PendingProposals = len(props)
			}
			propCancel()
			inboxCtx, inboxCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			if rawInbox, inboxErr := client.DoJSON(inboxCtx, "GET", "/api/v1/inbox?scope=mine", nil); inboxErr == nil {
				var inboxResp struct {
					Items []json.RawMessage `json:"items"`
				}
				if json.Unmarshal(rawInbox, &inboxResp) == nil {
					cpSummary.OpenInboxCount = len(inboxResp.Items)
				}
			}
			inboxCancel()
		}
	}

	return &BriefSummary{
		WorktreeRoot:     absDir,
		Branch:           branch,
		DirtyCount:       len(gitFiles),
		Phase:            phase,
		SpecSlug:         specSlug,
		SpecApproved:     specApproved,
		SpecSHA256Short:  specSHAShort,
		SpecDrifted:      specDrifted,
		LocalSpecDrifted: localDrifted,
		ActiveChanges:    activeSummaries,
		LinkedWorktrees:  linkedSummaries,
		Materials:        materials,
		SkillStep:        deriveBriefSkillStep(phase, len(changes), openTasksCount, specSlug, localDrifted),
		NextStep:         step,
		ControlPlane:     cpSummary,
	}, nil
}

func deriveBriefSkillStep(phase string, activeChangesCount, openTasksCount int, specSlug string, localDrifted bool) string {
	switch contracts.SDDPhase(phase) {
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
	default:
		return "step-01-brief-and-route.md"
	}
}

func collectLinkedWorktreeBriefs(ctx context.Context, currentRoot string) []BriefWorktreeSummary {
	wts, err := ListWorktrees(ctx, currentRoot, "")
	if err != nil {
		return nil
	}
	var out []BriefWorktreeSummary
	for _, wt := range wts {
		if wt.Bare || canonicalPath(wt.Path) == currentRoot {
			continue
		}
		phase := string(contracts.PhaseReview)
		changeName := ""
		if wt.Session != nil {
			if strings.TrimSpace(string(wt.Session.Phase)) != "" {
				phase = string(wt.Session.Phase)
			}
			changeName = strings.TrimSpace(wt.Session.SpecSlug)
		}
		var doneTasks, totalTasks int
		if changes, err := ListOpenSpecChanges(wt.Path); err == nil && len(changes) > 0 {
			if active := ResolveActiveChange(wt.Path, wt.Branch, wt.Session, changes); active != nil {
				changeName = active.Name
				doneTasks = active.DoneTasks
				totalTasks = active.TotalTasks
			}
		}
		out = append(out, BriefWorktreeSummary{
			Path:       canonicalPath(wt.Path),
			Branch:     wt.Branch,
			Phase:      phase,
			ChangeName: changeName,
			DoneTasks:  doneTasks,
			TotalTasks: totalTasks,
			DirtyCount: wt.DirtyCount,
			BehindMain: countCommitsBehindMain(ctx, wt.Path),
		})
	}
	return out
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
