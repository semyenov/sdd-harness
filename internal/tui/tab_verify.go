package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

var (
	verifySubNames      = []string{"Checks", "Admissions", "Live Events", "Audit"}
	auditDecisionCycles = []string{"all", "deny", "block", "allow"}
)

func (a *App) currentAuditDecisionFilter() string {
	return auditDecisionCycles[a.auditFilter%len(auditDecisionCycles)]
}

func (a *App) handleVerifyKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(km, a.keys.SubPrev):
		a.verifySub = (a.verifySub - 1 + len(verifySubNames)) % len(verifySubNames)
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.SubNext):
		a.verifySub = (a.verifySub + 1) % len(verifySubNames)
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Up):
		switch a.verifySub {
		case 0:
			if a.checksCursor > 0 {
				a.checksCursor--
			}
		case 1:
			if a.admissionCursor > 0 {
				a.admissionCursor--
			}
		case 2:
			if a.eventCursor > 0 {
				a.eventCursor--
			}
		case 3:
			if a.auditCursor > 0 {
				a.auditCursor--
			}
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Down):
		switch a.verifySub {
		case 0:
			if a.checksPlan != nil && a.checksCursor < len(a.checksPlan.Steps)-1 {
				a.checksCursor++
			}
		case 1:
			if a.admissionCursor < len(a.admissions)-1 {
				a.admissionCursor++
			}
		case 2:
			if a.eventCursor < len(a.sseBuf)-1 {
				a.eventCursor++
			}
		case 3:
			if a.auditCursor < len(a.auditEvents)-1 {
				a.auditCursor++
			}
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.RunChecks):
		a.verifySub = 0
		return a.cmdRunChecks(-1)
	case key.Matches(km, a.keys.Select):
		if a.verifySub == 0 && a.checksPlan != nil && len(a.checksPlan.Steps) > 0 {
			return a.cmdRunChecks(clampIdx(a.checksCursor, len(a.checksPlan.Steps)))
		}
		return nil
	case key.Matches(km, a.keys.Record):
		if a.verifySub == 0 {
			return a.cmdRecordAdmission()
		}
		return nil
	case km.String() == "a":
		if a.verifySub == 3 {
			a.auditFilter = (a.auditFilter + 1) % len(auditDecisionCycles)
			a.auditCursor = 0
			return a.cmdLoadAudit()
		}
		return nil
	}
	return nil
}

func (a *App) renderVerifyTab(bodyH int) string {
	subBar := make([]string, len(verifySubNames))
	for i, name := range verifySubNames {
		if i == a.verifySub {
			subBar[i] = a.theme.TabActive.Render(name)
		} else {
			subBar[i] = a.theme.TabInactive.Render(name)
		}
	}
	header := a.theme.HeaderBar.Width(a.width).Render("Verify & Live ([/]): " + strings.Join(subBar, " "))
	innerH := max(5, bodyH-2)

	var masterTitle, masterBody, detailTitle string
	switch a.verifySub {
	case 0:
		status := ""
		if a.checksRunning {
			status = " " + a.spinner.View() + " running..."
		}
		masterTitle = fmt.Sprintf(".harness/checks.json%s [t all | Enter step | R record]", status)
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
				line := fmt.Sprintf("%-14s %-18s %s", truncateStr(st.Name, 14), truncateStr(strings.Join(st.Command, " "), 18), badge)
				if i == a.checksCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.checksCursor, max(2, innerH-4))
		}
		detailTitle = "Check Step Output"

	case 1:
		masterTitle = fmt.Sprintf("Stop-Gate Admissions (%d)", len(a.admissions))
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
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.admissionCursor, max(2, innerH-4))
		}
		detailTitle = "Admission Checks Breakdown"

	case 2:
		masterTitle = fmt.Sprintf("Live SSE Events (%d) [%s]", len(a.sseBuf), a.sseState)
		if len(a.sseBuf) == 0 {
			masterBody = a.theme.MutedText.Render("Waiting for control-plane SSE events...")
		} else {
			var rows []string
			for i, ev := range a.sseBuf {
				line := fmt.Sprintf("#%-4d %-18s %s", ev.Seq, truncateStr(string(ev.Kind), 18), truncateStr(ev.Summary, 24))
				if i == a.eventCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.eventCursor, max(2, innerH-4))
		}
		detailTitle = "SSE Event Detail"

	case 3:
		masterTitle = fmt.Sprintf("Redacted Hook Audit [%s] (%d) [a filter]", a.currentAuditDecisionFilter(), len(a.auditEvents))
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
					truncateStr(ev.FilePath, 18),
				)
				if i == a.auditCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.auditCursor, max(2, innerH-4))
		}
		detailTitle = "Redacted Audit Telemetry (Hashes & Paths Only)"
	}

	return header + "\n" + a.renderSplitPanes(masterTitle, masterBody, detailTitle, innerH)
}

func (a *App) verifyDetailContent() string {
	switch a.verifySub {
	case 0:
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

	case 1:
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

	case 2:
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

	case 3:
		if len(a.auditEvents) == 0 {
			return a.theme.MutedText.Render("Select an audit event to view redacted hook telemetry.")
		}
		ev := a.auditEvents[clampIdx(a.auditCursor, len(a.auditEvents))]
		var b strings.Builder
		fmt.Fprintf(&b, "Occurred At:    %s\n", ev.OccurredAt.Format("2006-01-02 15:04:05Z"))
		fmt.Fprintf(&b, "Actor / Agent:  %s / %s\n", ev.ActorID, ev.AgentKind)
		fmt.Fprintf(&b, "Session / Phase:%s / %s\n", ev.SessionID, ev.Phase)
		fmt.Fprintf(&b, "Hook / Tool:    %s / %s\n", ev.HookEvent, ev.ToolName)
		fmt.Fprintf(&b, "Decision:       %s\n", ev.Decision)
		if ev.Reason != "" {
			fmt.Fprintf(&b, "Reason:         %s\n", ev.Reason)
		}
		if ev.FilePath != "" {
			fmt.Fprintf(&b, "File Path:      %s\n", ev.FilePath)
		}
		if ev.FileSHA256 != "" {
			fmt.Fprintf(&b, "File SHA-256:   %s\n", ev.FileSHA256)
		}
		if ev.CommandSHA256 != "" {
			fmt.Fprintf(&b, "Command SHA-256:%s\n", ev.CommandSHA256)
		}
		fmt.Fprintf(&b, "Duration:       %dms\n", ev.DurationMS)
		return b.String()
	}
	return ""
}
