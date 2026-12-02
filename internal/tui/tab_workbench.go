package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

type pipelineStage struct {
	Name   string
	Status string // "done" | "active" | "pending"
}

func (a *App) computePipelineStages() []pipelineStage {
	wt := a.findWorktree(a.activeWorktree)
	ch := a.activeLocalChange()

	specOK := ch != nil && len(ch.Issues) == 0
	approved := wt != nil && wt.Session != nil && wt.Session.SpecApproved && !wt.Drifted
	tasksDone := ch != nil && ch.TotalTasks > 0 && ch.DoneTasks == ch.TotalTasks
	inImplement := wt != nil && wt.Session != nil && (wt.Session.Phase == contracts.PhaseImplement || wt.Session.Phase == contracts.PhaseReview)
	verified := len(a.lastChecksRun) > 0 && a.lastChecksOK
	inReview := wt != nil && wt.Session != nil && wt.Session.Phase == contracts.PhaseReview
	archived := ch == nil && len(a.gitFiles) == 0 && approved

	doneFlags := []bool{
		specOK,
		approved,
		tasksDone,
		verified,
		inReview && verified,
		archived,
	}
	names := []string{"Spec", "Approve", "Implement", "Verify", "Review", "Archive"}
	stages := make([]pipelineStage, len(names))
	activeSet := false
	for i, name := range names {
		if doneFlags[i] {
			stages[i] = pipelineStage{Name: name, Status: "done"}
			continue
		}
		if !activeSet {
			if i == 2 && inImplement || i == 4 && inReview || true {
				stages[i] = pipelineStage{Name: name, Status: "active"}
				activeSet = true
				continue
			}
		}
		stages[i] = pipelineStage{Name: name, Status: "pending"}
	}
	return stages
}

func (a *App) renderPipelineBar() string {
	stages := a.computePipelineStages()
	parts := make([]string, len(stages))
	for i, st := range stages {
		switch st.Status {
		case "done":
			parts[i] = a.theme.StepDone.Render("(ok) " + st.Name)
		case "active":
			parts[i] = a.theme.StepActive.Render("(*) " + st.Name)
		default:
			parts[i] = a.theme.StepPending.Render("( ) " + st.Name)
		}
	}
	return a.theme.HeaderBar.Width(a.width).Render("Pipeline: " + strings.Join(parts, " -> "))
}

func (a *App) handleWorkbenchKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(km, a.keys.SubPrev), key.Matches(km, a.keys.SubNext):
		a.wbSub = 1 - a.wbSub
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Up):
		if a.wbSub == 0 {
			if a.taskCursor > 0 {
				a.taskCursor--
			}
		} else if a.gitCursor > 0 {
			a.gitCursor--
			if len(a.gitFiles) > 0 {
				return a.cmdLoadGitDiff(a.gitFiles[a.gitCursor].Path)
			}
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Down):
		if a.wbSub == 0 {
			if ch := a.activeLocalChange(); ch != nil && a.taskCursor < len(ch.Tasks)-1 {
				a.taskCursor++
			}
		} else if a.gitCursor < len(a.gitFiles)-1 {
			a.gitCursor++
			return a.cmdLoadGitDiff(a.gitFiles[a.gitCursor].Path)
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Space), key.Matches(km, a.keys.Select):
		if a.wbSub == 0 {
			if ch := a.activeLocalChange(); ch != nil && len(ch.Tasks) > 0 {
				idx := clampIdx(a.taskCursor, len(ch.Tasks))
				return a.cmdToggleTask(filepath.Join(ch.Dir, "tasks.md"), idx)
			}
		} else if len(a.gitFiles) > 0 {
			return a.cmdLoadGitDiff(a.gitFiles[clampIdx(a.gitCursor, len(a.gitFiles))].Path)
		}
		return nil
	case key.Matches(km, a.keys.Phase):
		return a.openPhaseSwitchModal(a.activeWorktree)
	case key.Matches(km, a.keys.SyncDrift):
		return a.cmdSyncWorktreeContext(a.activeWorktree, "")
	case key.Matches(km, a.keys.Agent):
		return a.openLaunchAgentModal(a.activeWorktree)
	case key.Matches(km, a.keys.RunChecks):
		return a.cmdRunChecks(-1)
	case key.Matches(km, a.keys.Commit):
		return a.openGitCommitModal()
	case key.Matches(km, a.keys.MergeCheck):
		return a.cmdMergeTreeCheck("")
	}
	return nil
}

func (a *App) renderWorkbenchTab(bodyH int) string {
	pipeline := a.renderPipelineBar()
	innerH := max(5, bodyH-2)

	var masterTitle, masterBody, detailTitle string
	if a.wbSub == 0 {
		ch := a.activeLocalChange()
		if ch == nil {
			masterTitle = "Tasks [1/2] (no active OpenSpec change)"
			masterBody = a.theme.MutedText.Render("No active change under openspec/changes/.\nPress [2] Specs then n to scaffold a new OpenSpec change.")
			detailTitle = "Design / Brief"
		} else {
			ratio := 0.0
			if ch.TotalTasks > 0 {
				ratio = float64(ch.DoneTasks) / float64(ch.TotalTasks)
			}
			a.progress.SetWidth(max(16, min(32, a.width/4)))
			bar := a.progress.ViewAs(ratio)
			masterTitle = fmt.Sprintf("Tasks: %s (%d/%d) [%s]", ch.Name, ch.DoneTasks, ch.TotalTasks, "[/] Git")

			var rows []string
			for i, t := range ch.Tasks {
				box := "[ ]"
				if t.Checked {
					box = "[x]"
				}
				line := fmt.Sprintf("%s %s", box, truncateStr(t.Text, max(16, a.width/3-8)))
				if i == a.taskCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			header := bar + "\n"
			if len(rows) == 0 {
				masterBody = header + a.theme.MutedText.Render("No checkbox items in tasks.md.")
			} else {
				masterBody = header + renderWindowedRows(rows, a.taskCursor, max(2, innerH-5))
			}
			detailTitle = fmt.Sprintf("Change Preview: %s", ch.Name)
		}
	} else {
		masterTitle = fmt.Sprintf("Git Status (%d files) [[/] Tasks]", len(a.gitFiles))
		if len(a.gitFiles) == 0 {
			masterBody = a.theme.BadgeOK.Render("Working tree clean") + "\n" +
				a.theme.MutedText.Render("Press m for merge-tree check or c to launch agent.")
		} else {
			var rows []string
			for i, f := range a.gitFiles {
				line := fmt.Sprintf("%-2s %s", f.Code, truncateStr(f.Path, max(16, a.width/3-8)))
				if i == a.gitCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.gitCursor, max(2, innerH-4))
		}
		detailTitle = "Git Diff & Merge Preview"
	}

	return pipeline + "\n" + a.renderSplitPanes(masterTitle, masterBody, detailTitle, innerH)
}

func (a *App) workbenchDetailContent() string {
	w := a.detailWidth()
	if a.wbSub == 1 {
		var b strings.Builder
		if a.mergeTreeRes != nil {
			status := a.theme.BadgeOK.Render("CLEAN")
			if !a.mergeTreeRes.Clean {
				status = a.theme.BadgeDanger.Render("CONFLICTS")
			}
			fmt.Fprintf(&b, "Merge-Tree vs %s: %s\n", a.mergeTreeRes.BaseRef, status)
			if a.mergeTreeRes.Output != "" {
				b.WriteString(a.mergeTreeRes.Output + "\n")
			}
			b.WriteString(strings.Repeat("-", min(60, w)) + "\n")
		}
		if strings.TrimSpace(a.gitDiffText) == "" {
			b.WriteString(a.theme.MutedText.Render("Select a changed file to inspect native git diff, or press m for merge-tree preview."))
			return b.String()
		}
		b.WriteString(a.colorizeDiff(a.gitDiffText))
		return b.String()
	}

	// Tasks sub-panel right side: Glamour v2 preview of design.md / proposal.md + checks summary.
	var md strings.Builder
	if ch := a.activeLocalChange(); ch != nil {
		for _, fname := range []string{"design.md", "proposal.md"} {
			if raw, err := os.ReadFile(filepath.Join(ch.Dir, fname)); err == nil && len(raw) > 0 {
				md.WriteString(string(raw))
				break
			}
		}
	} else if raw, err := os.ReadFile(filepath.Join(a.activeWorktree, ".context", "brief.md")); err == nil {
		md.WriteString(string(raw))
	} else {
		md.WriteString("# SDD Workbench\n\nNo active OpenSpec change or `.context/brief.md` yet.\n")
	}

	out := a.md.Render(md.String(), w)
	if len(a.lastChecksRun) > 0 {
		var chk strings.Builder
		chk.WriteString("\n\n")
		chk.WriteString(a.theme.SectionTitle.Render("Latest Verification Checks"))
		chk.WriteByte('\n')
		for _, r := range a.lastChecksRun {
			badge := a.theme.BadgeOK.Render("PASS")
			if !r.Passed {
				badge = a.theme.BadgeDanger.Render("FAIL")
			}
			fmt.Fprintf(&chk, "- %s %s (%dms, exit=%d)\n", badge, r.Name, r.DurationMS, r.ExitCode)
		}
		out += chk.String()
	}
	return out
}

func (a *App) colorizeDiff(diff string) string {
	lines := strings.Split(strings.ReplaceAll(diff, "\r\n", "\n"), "\n")
	out := make([]string, len(lines))
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "@@"):
			out[i] = a.theme.DiffHunk.Render(line)
		case strings.HasPrefix(line, "+"):
			out[i] = a.theme.DiffAdd.Render(line)
		case strings.HasPrefix(line, "-"):
			out[i] = a.theme.DiffDel.Render(line)
		default:
			out[i] = line
		}
	}
	return strings.Join(out, "\n")
}
