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

func (a *App) handleSpecsKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(km, a.keys.ModeToggle):
		a.specMode = 1 - a.specMode
		a.syncDetailContent()
		if a.specMode == 1 && a.online && len(a.remoteSpecs) == 0 {
			return a.cmdLoadRemoteSpecs()
		}
		return nil
	case key.Matches(km, a.keys.Up):
		if a.specMode == 0 {
			if a.localSpecCursor > 0 {
				a.localSpecCursor--
				a.localDocIdx = 0
				a.syncDetailContent()
			}
		} else if a.remoteSpecCursor > 0 {
			a.remoteSpecCursor--
			if len(a.remoteSpecs) > 0 {
				return a.cmdLoadRemoteSpecDetail(a.remoteSpecs[a.remoteSpecCursor].Slug)
			}
		}
		return nil
	case key.Matches(km, a.keys.Down):
		if a.specMode == 0 {
			if a.localSpecCursor < len(a.localChanges)-1 {
				a.localSpecCursor++
				a.localDocIdx = 0
				a.syncDetailContent()
			}
		} else if a.remoteSpecCursor < len(a.remoteSpecs)-1 {
			a.remoteSpecCursor++
			return a.cmdLoadRemoteSpecDetail(a.remoteSpecs[a.remoteSpecCursor].Slug)
		}
		return nil
	case key.Matches(km, a.keys.SubPrev):
		if a.specMode == 0 && len(a.localChanges) > 0 {
			ch := a.localChanges[clampIdx(a.localSpecCursor, len(a.localChanges))]
			if len(ch.Files) > 0 {
				a.localDocIdx = (a.localDocIdx - 1 + len(ch.Files)) % len(ch.Files)
				a.syncDetailContent()
			}
		}
		return nil
	case key.Matches(km, a.keys.SubNext):
		if a.specMode == 0 && len(a.localChanges) > 0 {
			ch := a.localChanges[clampIdx(a.localSpecCursor, len(a.localChanges))]
			if len(ch.Files) > 0 {
				a.localDocIdx = (a.localDocIdx + 1) % len(ch.Files)
				a.syncDetailContent()
			}
		}
		return nil
	case key.Matches(km, a.keys.NewItem):
		if a.specMode == 0 {
			return a.openScaffoldSpecModal()
		}
		return nil
	case key.Matches(km, a.keys.Validate):
		if a.specMode == 0 {
			target := ""
			if len(a.localChanges) > 0 {
				target = a.localChanges[clampIdx(a.localSpecCursor, len(a.localChanges))].Name
			}
			return a.cmdValidateOpenSpec(target)
		}
		return nil
	case key.Matches(km, a.keys.Archive):
		if a.specMode == 0 {
			if len(a.localChanges) == 0 {
				a.setToast(ToastKindError, "No active OpenSpec change selected")
				return nil
			}
			name := a.localChanges[clampIdx(a.localSpecCursor, len(a.localChanges))].Name
			return a.openArchiveSpecModal(name)
		}
		return nil
	case key.Matches(km, a.keys.Approve):
		if a.specMode == 1 {
			return a.triggerApproveSelectedSpec()
		}
		return nil
	case key.Matches(km, a.keys.Pin):
		if a.specMode == 1 {
			if len(a.remoteSpecs) == 0 {
				a.setToast(ToastKindError, "No remote spec selected")
				return nil
			}
			sp := a.remoteSpecs[clampIdx(a.remoteSpecCursor, len(a.remoteSpecs))]
			return a.cmdSyncWorktreeContext(a.activeWorktree, sp.Slug)
		}
		return nil
	}
	return nil
}

func (a *App) triggerApproveSelectedSpec() tea.Cmd {
	if !a.isAdmin() {
		a.setToast(ToastKindError, "Admin role required to approve remote specifications")
		return nil
	}
	if len(a.remoteSpecs) == 0 {
		a.setToast(ToastKindError, "No remote specification selected")
		return nil
	}
	sp := a.remoteSpecs[clampIdx(a.remoteSpecCursor, len(a.remoteSpecs))]
	return a.openApproveSpecModal(sp.Slug, sp.Revision, sp.CurrentSHA256)
}

func (a *App) renderSpecsTab(bodyH int) string {
	var masterTitle, masterBody, detailTitle string
	if a.specMode == 0 {
		masterTitle = fmt.Sprintf("Local OpenSpec Changes (%d) [m: Remote]", len(a.localChanges))
		if len(a.localChanges) == 0 {
			masterBody = a.theme.MutedText.Render("No active changes under openspec/changes/.\nPress n to scaffold a new OpenSpec change.")
		} else {
			var rows []string
			for i, ch := range a.localChanges {
				badge := a.theme.BadgeOK.Render("OK")
				if len(ch.Issues) > 0 {
					badge = a.theme.BadgeDanger.Render(fmt.Sprintf("%d err", len(ch.Issues)))
				}
				line := fmt.Sprintf("%-20s %d files %s", truncateStr(ch.Name, 20), len(ch.Files), badge)
				if i == a.localSpecCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.localSpecCursor, max(2, bodyH-4))
		}
		detailTitle = "Local Markdown Preview ([/] cycle file)"
	} else {
		roleHint := "read-only"
		if a.isAdmin() {
			roleHint = "A approve | P pin"
		} else if a.online {
			roleHint = "P pin (approve: admin only)"
		}
		masterTitle = fmt.Sprintf("Remote Specs (%d) [m: Local | %s]", len(a.remoteSpecs), roleHint)
		if !a.online {
			masterBody = a.theme.BadgeWarn.Render("Control-plane offline") + "\n" +
				a.theme.MutedText.Render("Press m for Local OpenSpec mode or r to reconnect.")
		} else if len(a.remoteSpecs) == 0 {
			masterBody = a.theme.MutedText.Render("No remote specifications synced yet.")
		} else {
			var rows []string
			for i, sp := range a.remoteSpecs {
				st := string(sp.Status)
				if sp.Status == contracts.SpecApproved && sp.ApprovedSHA256 != "" && sp.ApprovedSHA256 != sp.CurrentSHA256 {
					st = "drifted"
				}
				line := fmt.Sprintf("%-18s %-8s r%-2d %s", truncateStr(sp.Slug, 18), st, sp.Revision, shortID(sp.CurrentSHA256))
				if i == a.remoteSpecCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.remoteSpecCursor, max(2, bodyH-4))
		}
		detailTitle = "Remote Specification Preview"
	}

	return a.renderSplitPanes(masterTitle, masterBody, detailTitle, bodyH)
}

func (a *App) specsDetailContent() string {
	w := a.detailWidth()
	if a.specMode == 0 {
		var b strings.Builder
		if a.localValidation != "" {
			b.WriteString(a.theme.SectionTitle.Render("Validation Status") + "\n")
			b.WriteString(a.localValidation + "\n")
			b.WriteString(strings.Repeat("-", min(60, w)) + "\n")
		}
		if len(a.localChanges) == 0 {
			b.WriteString(a.theme.MutedText.Render("Press n to scaffold a new OpenSpec change."))
			return b.String()
		}
		ch := a.localChanges[clampIdx(a.localSpecCursor, len(a.localChanges))]
		if len(ch.Files) == 0 {
			b.WriteString(a.theme.MutedText.Render("Change directory has no files."))
			return b.String()
		}
		docIdx := clampIdx(a.localDocIdx, len(ch.Files))
		relFile := ch.Files[docIdx]
		fmt.Fprintf(&b, "File (%d/%d): %s\n\n", docIdx+1, len(ch.Files), relFile)
		raw, err := os.ReadFile(filepath.Join(ch.Dir, filepath.FromSlash(relFile)))
		if err != nil {
			b.WriteString("Error reading file: " + err.Error())
			return b.String()
		}
		b.WriteString(a.md.Render(string(raw), w))
		return b.String()
	}

	// Remote specs detail.
	if !a.online {
		return a.theme.MutedText.Render("Control-plane is offline. Press m to switch to Local OpenSpec mode.")
	}
	sp := a.remoteSpecDetail
	if sp == nil && len(a.remoteSpecs) > 0 {
		cp := a.remoteSpecs[clampIdx(a.remoteSpecCursor, len(a.remoteSpecs))]
		sp = &cp
	}
	if sp == nil {
		return a.theme.MutedText.Render("Select a remote specification to inspect its Markdown body and SHA-256.")
	}
	var meta strings.Builder
	fmt.Fprintf(&meta, "Slug: %s | Revision: %d | Status: %s\n", sp.Slug, sp.Revision, sp.Status)
	fmt.Fprintf(&meta, "Current SHA-256:  %s\n", sp.CurrentSHA256)
	if sp.ApprovedSHA256 != "" {
		fmt.Fprintf(&meta, "Approved SHA-256: %s (by %s)\n", sp.ApprovedSHA256, sp.ApprovedBy)
	}
	if !a.isAdmin() {
		meta.WriteString(a.theme.MutedText.Render("Approval action unavailable: admin role required.\n"))
	}
	meta.WriteString(strings.Repeat("-", min(60, w)) + "\n")
	if strings.TrimSpace(sp.BodyText) != "" {
		meta.WriteString(a.md.Render(sp.BodyText, w))
	} else {
		meta.WriteString(a.theme.MutedText.Render("(no spec body loaded)"))
	}
	return meta.String()
}
