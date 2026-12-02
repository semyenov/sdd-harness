package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

const (
	sysSubWorktrees  = 0
	sysSubChecks     = 1
	sysSubAdmissions = 2
	sysSubEvents     = 3
	sysSubAudit      = 4
	sysSubSources    = 5
)

var (
	systemSubNames      = []string{"Worktrees", "Checks", "Admissions", "Live Events", "Audit", "Sources"}
	auditDecisionCycles = []string{"all", "deny", "block", "allow"}
)

func (a *App) currentAuditDecisionFilter() string {
	return auditDecisionCycles[a.auditFilter%len(auditDecisionCycles)]
}

func (a *App) handleSystemKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(km, a.keys.SubPrev):
		a.systemSub = (a.systemSub - 1 + len(systemSubNames)) % len(systemSubNames)
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.SubNext):
		a.systemSub = (a.systemSub + 1) % len(systemSubNames)
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Up):
		switch a.systemSub {
		case sysSubWorktrees:
			if a.wtCursor > 0 {
				a.wtCursor--
			}
		case sysSubChecks:
			if a.checksCursor > 0 {
				a.checksCursor--
			}
		case sysSubAdmissions:
			if a.admissionCursor > 0 {
				a.admissionCursor--
			}
		case sysSubEvents:
			if a.eventCursor > 0 {
				a.eventCursor--
			}
		case sysSubAudit:
			if a.auditCursor > 0 {
				a.auditCursor--
			}
		case sysSubSources:
			if a.sourceCursor > 0 {
				a.sourceCursor--
			}
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Down):
		switch a.systemSub {
		case sysSubWorktrees:
			if a.wtCursor < len(a.worktrees)-1 {
				a.wtCursor++
			}
		case sysSubChecks:
			if a.checksPlan != nil && a.checksCursor < len(a.checksPlan.Steps)-1 {
				a.checksCursor++
			}
		case sysSubAdmissions:
			if a.admissionCursor < len(a.admissions)-1 {
				a.admissionCursor++
			}
		case sysSubEvents:
			if a.eventCursor < len(a.sseBuf)-1 {
				a.eventCursor++
			}
		case sysSubAudit:
			if a.auditCursor < len(a.auditEvents)-1 {
				a.auditCursor++
			}
		case sysSubSources:
			if a.sourceCursor < len(a.sources)-1 {
				a.sourceCursor++
			}
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Select):
		switch a.systemSub {
		case sysSubWorktrees:
			if len(a.worktrees) == 0 {
				return nil
			}
			wt := a.worktrees[clampIdx(a.wtCursor, len(a.worktrees))]
			a.tab = TabWork
			return a.activateWorktree(wt.Path)
		case sysSubChecks:
			if a.checksPlan != nil && len(a.checksPlan.Steps) > 0 {
				return a.cmdRunChecks(clampIdx(a.checksCursor, len(a.checksPlan.Steps)))
			}
		}
		return nil
	case key.Matches(km, a.keys.Phase):
		if a.systemSub == sysSubWorktrees && len(a.worktrees) > 0 {
			wt := a.worktrees[clampIdx(a.wtCursor, len(a.worktrees))]
			return a.openPhaseSwitchModal(wt.Path)
		}
		return a.openPhaseSwitchModal(a.activeWorktree)
	case key.Matches(km, a.keys.Delete):
		if a.systemSub == sysSubWorktrees && len(a.worktrees) > 0 {
			wt := a.worktrees[clampIdx(a.wtCursor, len(a.worktrees))]
			if wt.IsMain {
				a.setToast(ToastKindError, "Cannot remove main git worktree")
				return nil
			}
			return a.openRemoveWorktreeModal(wt.Path, wt.DirtyCount)
		}
		return nil
	case key.Matches(km, a.keys.RunChecks):
		a.systemSub = sysSubChecks
		return a.cmdRunChecks(-1)
	case key.Matches(km, a.keys.Record):
		switch a.systemSub {
		case sysSubChecks:
			return a.cmdRecordAdmission()
		case sysSubSources:
			if !a.canMutate() {
				a.setToast(ToastKindError, "OpenViking republish unavailable for viewer or offline mode")
				return nil
			}
			return a.openRepublishOVModal()
		}
		return nil
	case key.Matches(km, a.keys.Filter):
		if a.systemSub == sysSubAudit {
			a.auditFilter = (a.auditFilter + 1) % len(auditDecisionCycles)
			a.auditCursor = 0
			return a.cmdLoadAudit()
		}
		return nil
	case key.Matches(km, a.keys.SyncOne):
		if a.systemSub == sysSubSources {
			if !a.canMutate() {
				a.setToast(ToastKindError, "Source sync unavailable for viewer or offline mode")
				return nil
			}
			if len(a.sources) == 0 {
				a.setToast(ToastKindError, "No source selected")
				return nil
			}
			src := a.sources[clampIdx(a.sourceCursor, len(a.sources))]
			return a.cmdSyncSources(src.Name, false)
		}
		return nil
	case key.Matches(km, a.keys.Approve):
		if a.systemSub == sysSubSources {
			if !a.canMutate() {
				a.setToast(ToastKindError, "Source sync unavailable for viewer or offline mode")
				return nil
			}
			return a.cmdSyncSources("", false)
		}
		return nil
	}
	return nil
}

func (a *App) renderSystemTab(bodyH int) string {
	subBar := a.renderSubTabs(systemSubNames, a.systemSub)
	innerH := max(5, bodyH-1)
	headerLine := " " + subBar

	var masterHeader, masterBody, detailHeader string
	switch a.systemSub {
	case sysSubWorktrees:
		masterHeader = a.theme.SectionTitle.Render(fmt.Sprintf("Worktrees (%d)", len(a.worktrees))) +
			"  " + a.theme.MutedText.Render("Enter use | p phase | D rm")
		if len(a.worktrees) == 0 {
			masterBody = a.theme.MutedText.Render("No git worktrees discovered.")
		} else {
			var rows []string
			for i, wt := range a.worktrees {
				phase := "-"
				if wt.Session != nil && wt.Session.Phase != "" {
					phase = string(wt.Session.Phase)
				}
				flags := ""
				if wt.IsMain {
					flags += " main"
				}
				if wt.DirtyCount > 0 {
					flags += fmt.Sprintf(" %d mod", wt.DirtyCount)
				}
				if wt.Drifted {
					flags += " DRIFT"
				}
				line := fmt.Sprintf("%-18s [%-9s]%s", truncateStr(wt.Branch, 18), phase, flags)
				if i == a.wtCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.wtCursor, max(2, innerH-4))
		}
		detailHeader = a.theme.SectionTitle.Render("Worktree Session & Brief")

	case sysSubChecks:
		status := ""
		if a.checksRunning {
			status = " " + a.spinner.View() + " running..."
		}
		masterHeader = a.theme.SectionTitle.Render("Checks"+status) +
			"  " + a.theme.MutedText.Render("t all | Enter step | R record")
		if a.checksPlan == nil || len(a.checksPlan.Steps) == 0 {
			masterBody = a.theme.MutedText.Render("No .harness/checks.json steps configured in active worktree.")
		} else {
			var rows []string
			for i, st := range a.checksPlan.Steps {
				badge := a.theme.BadgeMuted.Render("IDLE")
				for _, res := range a.lastChecksRun {
					if res.Name == st.Name {
						if res.Passed {
							badge = a.theme.BadgeOK.Render(fmt.Sprintf("PASS %dms", res.DurationMS))
						} else {
							badge = a.theme.BadgeDanger.Render(fmt.Sprintf("FAIL(%d)", res.ExitCode))
						}
					}
				}
				line := fmt.Sprintf("%-14s %-16s %s", truncateStr(st.Name, 14), truncateStr(strings.Join(st.Command, " "), 16), badge)
				if i == a.checksCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.checksCursor, max(2, innerH-4))
		}
		detailHeader = a.theme.SectionTitle.Render("Check Output")

	case sysSubAdmissions:
		masterHeader = a.theme.SectionTitle.Render(fmt.Sprintf("Admissions (%d)", len(a.admissions)))
		if !a.online {
			masterBody = a.theme.BadgeWarn.Render("Control-plane offline")
		} else if len(a.admissions) == 0 {
			masterBody = a.theme.MutedText.Render("No admissions recorded yet.")
		} else {
			var rows []string
			for i, adm := range a.admissions {
				badge := a.theme.BadgeOK.Render("PASS")
				if !adm.ChecksPassed {
					badge = a.theme.BadgeDanger.Render("FAIL")
				}
				line := fmt.Sprintf("%s %s@%s %s %s",
					adm.CreatedAt.Format("15:04"),
					truncateStr(adm.RepoName, 10),
					truncateStr(adm.BranchName, 10),
					shortID(adm.CommitSHA),
					badge,
				)
				if i == a.admissionCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.admissionCursor, max(2, innerH-4))
		}
		detailHeader = a.theme.SectionTitle.Render("Admission Breakdown")

	case sysSubEvents:
		masterHeader = a.theme.SectionTitle.Render(fmt.Sprintf("Live Events (%d)", len(a.sseBuf))) +
			"  " + a.theme.MutedText.Render(fmt.Sprintf("SSE:%s #%d", a.sseState, a.sseSeq))
		if len(a.sseBuf) == 0 {
			masterBody = a.theme.MutedText.Render("Waiting for control-plane SSE events...")
		} else {
			var rows []string
			for i, ev := range a.sseBuf {
				line := fmt.Sprintf("#%-4d %-18s %s", ev.Seq, truncateStr(string(ev.Kind), 18), truncateStr(ev.Summary, 22))
				if i == a.eventCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.eventCursor, max(2, innerH-4))
		}
		detailHeader = a.theme.SectionTitle.Render("SSE Event Detail")

	case sysSubAudit:
		masterHeader = a.theme.SectionTitle.Render(fmt.Sprintf("Audit [%s] (%d)", a.currentAuditDecisionFilter(), len(a.auditEvents))) +
			"  " + a.theme.MutedText.Render("f filter")
		if !a.online {
			masterBody = a.theme.BadgeWarn.Render("Control-plane offline")
		} else if len(a.auditEvents) == 0 {
			masterBody = a.theme.MutedText.Render("No redacted audit events matching filter.")
		} else {
			var rows []string
			for i, ev := range a.auditEvents {
				line := fmt.Sprintf("%-6s %-8s %-10s %s",
					truncateStr(ev.Decision, 6),
					truncateStr(ev.AgentKind, 8),
					truncateStr(ev.ToolName, 10),
					truncateStr(ev.FilePath, 16),
				)
				if i == a.auditCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.auditCursor, max(2, innerH-4))
		}
		detailHeader = a.theme.SectionTitle.Render("Redacted Audit Telemetry")

	case sysSubSources:
		syncHint := "S sync | A all | R republish"
		if !a.canMutate() {
			syncHint = "read-only"
		}
		masterHeader = a.theme.SectionTitle.Render(fmt.Sprintf("Sources (%d)", len(a.sources))) +
			"  " + a.theme.MutedText.Render(syncHint)
		if !a.online {
			masterBody = a.theme.BadgeWarn.Render("Control-plane offline")
		} else if len(a.sources) == 0 {
			masterBody = a.theme.MutedText.Render("No Git or Confluence sources registered.")
		} else {
			var rows []string
			for i, s := range a.sources {
				st := "ON"
				if !s.Enabled {
					st = "OFF"
				}
				if s.LastError != "" {
					st = "ERR"
				}
				line := fmt.Sprintf("%-16s %-13s %-3s", truncateStr(s.Name, 16), truncateStr(s.Kind, 13), st)
				if i == a.sourceCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.sourceCursor, max(2, innerH-4))
		}
		detailHeader = a.theme.SectionTitle.Render("Source Status")
	}

	return headerLine + "\n" + a.renderSplitPanes(masterHeader, masterBody, detailHeader, innerH)
}

func (a *App) systemDetailContent() string {
	w := a.detailWidth()
	switch a.systemSub {
	case sysSubWorktrees:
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

	case sysSubChecks:
		if len(a.lastChecksRun) == 0 {
			return a.theme.MutedText.Render("Press t to run all .harness/checks.json steps or Enter to run the selected step.")
		}
		var b strings.Builder
		for _, r := range a.lastChecksRun {
			state := "PASS"
			if !r.Passed {
				state = "FAIL"
			}
			fmt.Fprintf(&b, "=== %s [%s] exit=%d (%dms) ===\n", r.Name, state, r.ExitCode, r.DurationMS)
			if r.Output != "" {
				b.WriteString(r.Output + "\n")
			}
			b.WriteByte('\n')
		}
		return b.String()

	case sysSubAdmissions:
		if len(a.admissions) == 0 {
			return a.theme.MutedText.Render("Select an admission to inspect per-step check results.")
		}
		adm := a.admissions[clampIdx(a.admissionCursor, len(a.admissions))]
		var b strings.Builder
		fmt.Fprintf(&b, "Admission ID: %s\n", adm.ID)
		fmt.Fprintf(&b, "Repo/Branch:  %s @ %s\n", adm.RepoName, adm.BranchName)
		fmt.Fprintf(&b, "Commit SHA:   %s\n", adm.CommitSHA)
		fmt.Fprintf(&b, "Spec ID:      %s\n", adm.SpecID)
		fmt.Fprintf(&b, "Spec SHA-256: %s\n", adm.SpecSHA256)
		fmt.Fprintf(&b, "Actor:        %s | Passed: %v\n\n", adm.ActorID, adm.ChecksPassed)
		for _, ch := range adm.Checks {
			st := "PASS"
			if !ch.Passed {
				st = "FAIL"
			}
			fmt.Fprintf(&b, "- [%s] %s (exit=%d, %dms)\n", st, ch.Name, ch.ExitCode, ch.DurationMS)
			if ch.Output != "" {
				b.WriteString("  " + strings.ReplaceAll(ch.Output, "\n", "\n  ") + "\n")
			}
		}
		return b.String()

	case sysSubEvents:
		if len(a.sseBuf) == 0 {
			return a.theme.MutedText.Render("No live SSE events received yet.")
		}
		ev := a.sseBuf[clampIdx(a.eventCursor, len(a.sseBuf))]
		var b strings.Builder
		fmt.Fprintf(&b, "Seq:       %d\n", ev.Seq)
		fmt.Fprintf(&b, "Kind:      %s\n", ev.Kind)
		fmt.Fprintf(&b, "Entity ID: %s\n", ev.EntityID)
		if ev.SpecID != "" {
			fmt.Fprintf(&b, "Spec ID:   %s\n", ev.SpecID)
		}
		fmt.Fprintf(&b, "Revision:  %d\n", ev.Revision)
		fmt.Fprintf(&b, "Created:   %s\n", ev.CreatedAt.Format("2006-01-02 15:04:05Z"))
		fmt.Fprintf(&b, "Summary:   %s\n", ev.Summary)
		return b.String()

	case sysSubAudit:
		if len(a.auditEvents) == 0 {
			return a.theme.MutedText.Render("Select an audit event to view redacted hook telemetry.")
		}
		ev := a.auditEvents[clampIdx(a.auditCursor, len(a.auditEvents))]
		var b strings.Builder
		fmt.Fprintf(&b, "Occurred At:     %s\n", ev.OccurredAt.Format("2006-01-02 15:04:05Z"))
		fmt.Fprintf(&b, "Actor / Agent:   %s / %s\n", ev.ActorID, ev.AgentKind)
		fmt.Fprintf(&b, "Session / Phase: %s / %s\n", ev.SessionID, ev.Phase)
		fmt.Fprintf(&b, "Hook / Tool:     %s / %s\n", ev.HookEvent, ev.ToolName)
		fmt.Fprintf(&b, "Decision:        %s\n", ev.Decision)
		if ev.Reason != "" {
			fmt.Fprintf(&b, "Reason:          %s\n", ev.Reason)
		}
		if ev.FilePath != "" {
			fmt.Fprintf(&b, "File Path:       %s\n", ev.FilePath)
		}
		if ev.FileSHA256 != "" {
			fmt.Fprintf(&b, "File SHA-256:    %s\n", ev.FileSHA256)
		}
		if ev.CommandSHA256 != "" {
			fmt.Fprintf(&b, "Command SHA-256: %s\n", ev.CommandSHA256)
		}
		fmt.Fprintf(&b, "Duration:        %dms\n", ev.DurationMS)
		return b.String()

	case sysSubSources:
		if len(a.sources) == 0 {
			return a.theme.MutedText.Render("No sources loaded.")
		}
		s := a.sources[clampIdx(a.sourceCursor, len(a.sources))]
		var b strings.Builder
		fmt.Fprintf(&b, "Name:    %s\n", s.Name)
		fmt.Fprintf(&b, "Kind:    %s\n", s.Kind)
		fmt.Fprintf(&b, "Enabled: %v\n", s.Enabled)
		if s.LastSyncedAt != nil {
			fmt.Fprintf(&b, "Synced:  %s\n", s.LastSyncedAt.Format("2006-01-02 15:04:05Z"))
		} else {
			b.WriteString("Synced:  never\n")
		}
		if s.LastError != "" {
			fmt.Fprintf(&b, "Error:   %s\n", s.LastError)
		}
		return b.String()
	}
	return ""
}
