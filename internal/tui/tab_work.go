package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

const (
	workSubTasks = 0
	workSubFiles = 1
	workSubSpec  = 2
)

var workSubNames = []string{"Tasks", "Files", "Spec"}

func (a *App) executeNextStep() tea.Cmd {
	step := a.computeNextStep()
	switch step.ID {
	case ctxclient.NextStepSyncDrift:
		return a.cmdSyncWorktreeContext(a.activeWorktree, "")
	case ctxclient.NextStepStartFeature:
		return a.openStartFeatureModal()
	case ctxclient.NextStepWriteSpec:
		return a.cmdLaunchAgent(a.defaultAgent(), a.activeWorktree)
	case ctxclient.NextStepFixSpec:
		a.workSub = workSubSpec
		return a.cmdValidateOpenSpec(step.ChangeName)
	case ctxclient.NextStepAdvanceImpl:
		return a.cmdAdvanceToImplement(a.activeWorktree, step.ChangeName)
	case ctxclient.NextStepLaunchAgent:
		return a.cmdLaunchAgent(a.defaultAgent(), a.activeWorktree)
	case ctxclient.NextStepRunChecks:
		return a.cmdRunChecks(-1)
	case ctxclient.NextStepCommitChanges:
		return a.openGitCommitModal()
	case ctxclient.NextStepArchiveChange:
		if step.ChangeName != "" {
			return a.openArchiveSpecModal(step.ChangeName)
		}
		return nil
	default:
		return nil
	}
}

func (a *App) handleWorkKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(km, a.keys.SubPrev):
		a.workSub = (a.workSub - 1 + len(workSubNames)) % len(workSubNames)
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.SubNext):
		a.workSub = (a.workSub + 1) % len(workSubNames)
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Up):
		switch a.workSub {
		case workSubTasks:
			if a.taskCursor > 0 {
				a.taskCursor--
			}
		case workSubFiles:
			if a.gitCursor > 0 {
				a.gitCursor--
				if len(a.gitFiles) > 0 {
					return a.cmdLoadGitDiff(a.gitFiles[a.gitCursor].Path)
				}
			}
		case workSubSpec:
			if a.specDocCursor > 0 {
				a.specDocCursor--
			}
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Down):
		switch a.workSub {
		case workSubTasks:
			if ch := a.activeLocalChange(); ch != nil && a.taskCursor < len(ch.Tasks)-1 {
				a.taskCursor++
			}
		case workSubFiles:
			if a.gitCursor < len(a.gitFiles)-1 {
				a.gitCursor++
				return a.cmdLoadGitDiff(a.gitFiles[a.gitCursor].Path)
			}
		case workSubSpec:
			if ch := a.activeLocalChange(); ch != nil && a.specDocCursor < len(ch.Files)-1 {
				a.specDocCursor++
			}
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Space):
		if a.workSub == workSubTasks {
			if ch := a.activeLocalChange(); ch != nil && len(ch.Tasks) > 0 {
				idx := clampIdx(a.taskCursor, len(ch.Tasks))
				return a.cmdToggleTask(filepath.Join(ch.Dir, "tasks.md"), idx)
			}
		}
		return nil
	case key.Matches(km, a.keys.Select):
		return a.executeNextStep()
	case key.Matches(km, a.keys.Commit):
		return a.openGitCommitModal()
	case key.Matches(km, a.keys.Validate):
		target := ""
		if ch := a.activeLocalChange(); ch != nil {
			target = ch.Name
		}
		return a.cmdValidateOpenSpec(target)
	}
	return nil
}

func (a *App) renderNextStepBar() string {
	step := a.computeNextStep()
	label := fmt.Sprintf("Next: %s %s",
		a.theme.NextStepKey.Render("[Enter]"),
		step.Title,
	)
	if step.Reason != "" && a.width >= 88 {
		maxReason := max(16, a.width-len(step.Title)-24)
		label += "  " + a.theme.MutedText.Render("("+truncateStr(step.Reason, maxReason)+")")
	}
	return a.theme.NextStepBar.Width(a.width).Render(label)
}

func (a *App) renderWorkTab(bodyH int) string {
	nextBar := a.renderNextStepBar()
	innerH := max(5, bodyH-2)
	masterHeader := a.renderSubTabs(workSubNames, a.workSub)

	var masterBody, detailHeader string
	switch a.workSub {
	case workSubTasks:
		ch := a.activeLocalChange()
		if ch == nil {
			masterBody = a.theme.MutedText.Render("No active OpenSpec change in this worktree.\nPress n to start a new feature (worktree + OpenSpec).")
			detailHeader = a.theme.SectionTitle.Render("Context Brief")
		} else {
			ratio := 0.0
			if ch.TotalTasks > 0 {
				ratio = float64(ch.DoneTasks) / float64(ch.TotalTasks)
			}
			a.progress.SetWidth(max(16, min(30, a.width/4)))
			bar := a.progress.ViewAs(ratio)
			summary := a.theme.MutedText.Render(fmt.Sprintf("%s  %d/%d", ch.Name, ch.DoneTasks, ch.TotalTasks))

			var rows []string
			for i, t := range ch.Tasks {
				box := "[ ]"
				if t.Checked {
					box = "[x]"
				}
				line := fmt.Sprintf("%s %s", box, truncateStr(t.Text, max(16, a.width/3-10)))
				if i == a.taskCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			head := summary + "\n" + bar + "\n"
			if len(rows) == 0 {
				masterBody = head + a.theme.MutedText.Render("No checkbox items in tasks.md.")
			} else {
				masterBody = head + renderWindowedRows(rows, a.taskCursor, max(2, innerH-6))
			}
			detailHeader = a.theme.SectionTitle.Render("Design: " + ch.Name)
		}

	case workSubFiles:
		if len(a.gitFiles) == 0 {
			masterBody = a.theme.BadgeOK.Render("Working tree clean") + "\n\n" +
				a.theme.MutedText.Render("Press a to launch agent or Ctrl+K for merge preview.")
		} else {
			var rows []string
			for i, f := range a.gitFiles {
				line := fmt.Sprintf("%-2s %s", f.Code, truncateStr(f.Path, max(16, a.width/3-8)))
				if i == a.gitCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.gitCursor, max(2, innerH-4))
		}
		detailHeader = a.theme.SectionTitle.Render("Diff Preview") + "  " + a.theme.MutedText.Render("c commit")

	case workSubSpec:
		ch := a.activeLocalChange()
		if ch == nil {
			masterBody = a.theme.MutedText.Render("No active OpenSpec change.\nPress n to start a new feature.")
			detailHeader = a.theme.SectionTitle.Render("Specification")
		} else {
			badge := a.theme.BadgeOK.Render("valid")
			if len(ch.Issues) > 0 {
				badge = a.theme.BadgeDanger.Render(fmt.Sprintf("%d err", len(ch.Issues)))
			}
			head := fmt.Sprintf("%s  %s\n", a.theme.SectionTitle.Render(ch.Name), badge)
			var rows []string
			for i, f := range ch.Files {
				line := truncateStr(f, max(18, a.width/3-6))
				if i == a.specDocCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			if len(rows) == 0 {
				masterBody = head + a.theme.MutedText.Render("No files in change directory.")
			} else {
				masterBody = head + renderWindowedRows(rows, a.specDocCursor, max(2, innerH-5))
			}
			docName := "Spec Preview"
			if len(ch.Files) > 0 {
				docName = ch.Files[clampIdx(a.specDocCursor, len(ch.Files))]
			}
			detailHeader = a.theme.SectionTitle.Render(docName) + "  " + a.theme.MutedText.Render("v validate")
		}
	}

	return nextBar + "\n" + a.renderSplitPanes(masterHeader, masterBody, detailHeader, innerH)
}

func (a *App) workDetailContent() string {
	w := a.detailWidth()
	switch a.workSub {
	case workSubFiles:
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
			b.WriteString(a.theme.MutedText.Render("Select a changed file to inspect native git diff."))
			return b.String()
		}
		b.WriteString(a.colorizeDiff(a.gitDiffText))
		return b.String()

	case workSubSpec:
		var b strings.Builder
		if a.localValidation != "" {
			b.WriteString(a.theme.SectionTitle.Render("Validation") + "\n")
			b.WriteString(a.localValidation + "\n")
			b.WriteString(strings.Repeat("-", min(60, w)) + "\n")
		}
		ch := a.activeLocalChange()
		if ch == nil || len(ch.Files) == 0 {
			b.WriteString(a.theme.MutedText.Render("Press n to start a new feature with a valid OpenSpec change."))
			return b.String()
		}
		rel := ch.Files[clampIdx(a.specDocCursor, len(ch.Files))]
		raw, err := os.ReadFile(filepath.Join(ch.Dir, filepath.FromSlash(rel)))
		if err != nil {
			b.WriteString("Error reading file: " + err.Error())
			return b.String()
		}
		b.WriteString(a.md.Render(string(raw), w))
		return b.String()

	default:
		// Tasks view: render design.md / proposal.md / .context/brief.md with Glamour v2.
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
			md.WriteString("# Work\n\nNo active OpenSpec change or `.context/brief.md` yet.\n")
		}
		out := a.md.Render(md.String(), w)
		if len(a.lastChecksRun) > 0 {
			var chk strings.Builder
			chk.WriteString("\n\n")
			chk.WriteString(a.theme.SectionTitle.Render("Latest Checks"))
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
