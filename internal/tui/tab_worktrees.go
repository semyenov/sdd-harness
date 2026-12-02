package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

func (a *App) handleWorktreesKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(km, a.keys.Up):
		if a.wtCursor > 0 {
			a.wtCursor--
			a.syncDetailContent()
		}
		return nil
	case key.Matches(km, a.keys.Down):
		if a.wtCursor < len(a.worktrees)-1 {
			a.wtCursor++
			a.syncDetailContent()
		}
		return nil
	case key.Matches(km, a.keys.Select):
		if len(a.worktrees) == 0 {
			return nil
		}
		wt := a.worktrees[clampIdx(a.wtCursor, len(a.worktrees))]
		a.activeWorktree = wt.Path
		a.tab = TabWorkbench
		a.setToast(ToastKindInfo, "Active workbench set to "+filepath.Base(wt.Path))
		return tea.Batch(
			a.cmdLoadLocalChanges(),
			a.cmdLoadGitStatus(),
			a.cmdLoadChecksPlan(),
		)
	case key.Matches(km, a.keys.NewItem):
		return a.openPrepareWorktreeModal()
	case key.Matches(km, a.keys.Phase):
		if len(a.worktrees) == 0 {
			return nil
		}
		wt := a.worktrees[clampIdx(a.wtCursor, len(a.worktrees))]
		return a.openPhaseSwitchModal(wt.Path)
	case key.Matches(km, a.keys.Agent):
		if len(a.worktrees) == 0 {
			return nil
		}
		wt := a.worktrees[clampIdx(a.wtCursor, len(a.worktrees))]
		return a.openLaunchAgentModal(wt.Path)
	case key.Matches(km, a.keys.Delete):
		if len(a.worktrees) == 0 {
			return nil
		}
		wt := a.worktrees[clampIdx(a.wtCursor, len(a.worktrees))]
		if wt.IsMain {
			a.setToast(ToastKindError, "Cannot remove main git worktree")
			return nil
		}
		return a.openRemoveWorktreeModal(wt.Path, wt.DirtyCount)
	}
	return nil
}

func (a *App) renderWorktreesTab(bodyH int) string {
	masterTitle := fmt.Sprintf("Git Worktrees (%d) [Enter use | n new | p phase | c agent | D rm]", len(a.worktrees))
	var masterBody string
	if len(a.worktrees) == 0 {
		masterBody = a.theme.MutedText.Render("No git worktrees discovered.")
	} else {
		var rows []string
		for i, wt := range a.worktrees {
			phase := "-"
			spec := "-"
			if wt.Session != nil {
				if wt.Session.Phase != "" {
					phase = string(wt.Session.Phase)
				}
				if wt.Session.SpecSlug != "" {
					spec = wt.Session.SpecSlug
				}
			}
			flags := ""
			if wt.IsMain {
				flags += " [main]"
			}
			if wt.DirtyCount > 0 {
				flags += fmt.Sprintf(" dirty:%d", wt.DirtyCount)
			}
			if wt.Drifted {
				flags += " [DRIFT]"
			}
			line := fmt.Sprintf("%-16s [%-9s] spec:%-12s%s",
				truncateStr(wt.Branch, 16),
				phase,
				truncateStr(spec, 12),
				flags,
			)
			if i == a.wtCursor {
				rows = append(rows, a.theme.SelectedRow.Render("> "+line))
			} else {
				rows = append(rows, a.theme.Row.Render("  "+line))
			}
		}
		masterBody = renderWindowedRows(rows, a.wtCursor, max(2, bodyH-4))
	}
	return a.renderSplitPanes(masterTitle, masterBody, "Worktree Session & Context Brief", bodyH)
}

func (a *App) worktreesDetailContent() string {
	w := a.detailWidth()
	if len(a.worktrees) == 0 {
		return a.theme.MutedText.Render("No worktrees discovered in this repository.")
	}
	wt := a.worktrees[clampIdx(a.wtCursor, len(a.worktrees))]
	var b strings.Builder
	fmt.Fprintf(&b, "Path:     %s\n", wt.Path)
	fmt.Fprintf(&b, "Branch:   %s (HEAD %s)\n", wt.Branch, shortID(wt.HeadSHA))
	fmt.Fprintf(&b, "Main:     %v | Dirty files: %d | Drift: %v\n", wt.IsMain, wt.DirtyCount, wt.Drifted)
	fmt.Fprintf(&b, "harnessd: ok=%v (%s)\n", wt.HarnessdOK, a.cfg.SockPath)
	if wt.Session != nil {
		fmt.Fprintf(&b, "Session:  %s | Phase: %s | Actor: %s\n", wt.Session.SessionID, wt.Session.Phase, wt.Session.ActorID)
		if wt.Session.SpecSlug != "" {
			fmt.Fprintf(&b, "Spec:     %s (approved=%v, sha=%s)\n", wt.Session.SpecSlug, wt.Session.SpecApproved, shortID(wt.Session.SpecSHA256))
		}
	} else {
		b.WriteString("Session:  (none -- press p to initialize .context/)\n")
	}
	b.WriteString(strings.Repeat("-", min(60, w)) + "\n")
	if raw, err := os.ReadFile(filepath.Join(wt.Path, ".context", "brief.md")); err == nil && len(raw) > 0 {
		b.WriteString(a.md.Render(string(raw), w))
	} else {
		b.WriteString(a.theme.MutedText.Render("No .context/brief.md present in this worktree."))
	}
	return b.String()
}
