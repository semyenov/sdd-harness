package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const (
	teamSubQueue       = 0
	teamSubSearch      = 1
	teamSubRemoteSpecs = 2
)

var (
	teamSubNames        = []string{"Queue", "Search", "Remote Specs"}
	proposalFilterCycle = []contracts.ProposalStatus{
		contracts.ProposalPending,
		contracts.ProposalApproved,
		contracts.ProposalRejected,
		"all",
	}
	searchZones = []string{"all", "confirmed", "team"}
)

func (a *App) currentProposalStatusFilter() contracts.ProposalStatus {
	return proposalFilterCycle[a.proposalFilter%len(proposalFilterCycle)]
}

func (a *App) currentSearchZone() string {
	return searchZones[a.searchZone%len(searchZones)]
}

func (a *App) updateSearchInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "esc":
			a.searchFocused = false
			a.searchInput.Blur()
			return a, nil
		case "enter":
			a.searchFocused = false
			a.searchInput.Blur()
			q := strings.TrimSpace(a.searchInput.Value())
			if q == "" {
				return a, nil
			}
			return a, a.cmdSearch(q)
		}
	}
	var cmd tea.Cmd
	a.searchInput, cmd = a.searchInput.Update(msg)
	return a, cmd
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

func (a *App) handleTeamKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(km, a.keys.SubPrev):
		a.teamSub = (a.teamSub - 1 + len(teamSubNames)) % len(teamSubNames)
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.SubNext):
		a.teamSub = (a.teamSub + 1) % len(teamSubNames)
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.SearchBar):
		a.teamSub = teamSubSearch
		a.searchFocused = true
		return a.searchInput.Focus()
	case key.Matches(km, a.keys.Up):
		switch a.teamSub {
		case teamSubQueue:
			if a.proposalCursor > 0 {
				a.proposalCursor--
				a.syncDetailContent()
			}
		case teamSubSearch:
			if a.searchCursor > 0 {
				a.searchCursor--
				a.syncDetailContent()
			}
		case teamSubRemoteSpecs:
			if a.remoteSpecCursor > 0 {
				a.remoteSpecCursor--
				if len(a.remoteSpecs) > 0 {
					return a.cmdLoadRemoteSpecDetail(a.remoteSpecs[a.remoteSpecCursor].Slug)
				}
			}
		}
		return nil
	case key.Matches(km, a.keys.Down):
		switch a.teamSub {
		case teamSubQueue:
			if a.proposalCursor < len(a.proposals)-1 {
				a.proposalCursor++
				a.syncDetailContent()
			}
		case teamSubSearch:
			if a.searchCursor < len(a.searchHits)-1 {
				a.searchCursor++
				a.syncDetailContent()
			}
		case teamSubRemoteSpecs:
			if a.remoteSpecCursor < len(a.remoteSpecs)-1 {
				a.remoteSpecCursor++
				return a.cmdLoadRemoteSpecDetail(a.remoteSpecs[a.remoteSpecCursor].Slug)
			}
		}
		return nil
	case key.Matches(km, a.keys.Filter):
		if a.teamSub == teamSubQueue {
			a.proposalFilter = (a.proposalFilter + 1) % len(proposalFilterCycle)
			a.proposalCursor = 0
			return a.cmdLoadProposals()
		}
		return nil
	case key.Matches(km, a.keys.ZoneCycle):
		if a.teamSub == teamSubSearch {
			a.searchZone = (a.searchZone + 1) % len(searchZones)
			if q := strings.TrimSpace(a.searchInput.Value()); q != "" && a.online {
				return a.cmdSearch(q)
			}
		}
		return nil
	case key.Matches(km, a.keys.Select):
		if a.teamSub == teamSubSearch {
			q := strings.TrimSpace(a.searchInput.Value())
			if q != "" {
				return a.cmdSearch(q)
			}
			a.searchFocused = true
			return a.searchInput.Focus()
		}
		return nil
	case key.Matches(km, a.keys.Approve):
		switch a.teamSub {
		case teamSubQueue:
			if !a.isAdmin() {
				a.setToast(ToastKindError, "Admin role required to approve proposals")
				return nil
			}
			if len(a.proposals) == 0 {
				a.setToast(ToastKindError, "No proposal selected")
				return nil
			}
			pr := a.proposals[clampIdx(a.proposalCursor, len(a.proposals))]
			if pr.Status != contracts.ProposalPending {
				a.setToast(ToastKindError, fmt.Sprintf("Proposal is already %s", pr.Status))
				return nil
			}
			return a.openApproveProposalModal(pr.ID, pr.Title, pr.BlobSHA256)
		case teamSubRemoteSpecs:
			return a.triggerApproveSelectedSpec()
		}
		return nil
	case key.Matches(km, a.keys.Reject):
		if a.teamSub == teamSubQueue {
			if !a.isAdmin() {
				a.setToast(ToastKindError, "Admin role required to reject proposals")
				return nil
			}
			if len(a.proposals) == 0 {
				a.setToast(ToastKindError, "No proposal selected")
				return nil
			}
			pr := a.proposals[clampIdx(a.proposalCursor, len(a.proposals))]
			if pr.Status != contracts.ProposalPending {
				a.setToast(ToastKindError, fmt.Sprintf("Proposal is already %s", pr.Status))
				return nil
			}
			return a.openRejectProposalModal(pr.ID, pr.Title, pr.BlobSHA256)
		}
		return nil
	case key.Matches(km, a.keys.Pin):
		if a.teamSub == teamSubRemoteSpecs {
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

func (a *App) renderTeamTab(bodyH int) string {
	masterHeader := a.renderSubTabs(teamSubNames, a.teamSub)
	innerH := max(5, bodyH)

	var masterBody, detailHeader string
	switch a.teamSub {
	case teamSubQueue:
		filterLabel := string(a.currentProposalStatusFilter())
		metaLine := a.theme.MutedText.Render(fmt.Sprintf("status:%s (%d)  f filter", filterLabel, len(a.proposals)))
		if !a.online {
			masterBody = metaLine + "\n\n" + a.theme.BadgeWarn.Render("Control-plane offline") + "\n" +
				a.theme.MutedText.Render("Press r to retry.")
		} else if len(a.proposals) == 0 {
			masterBody = metaLine + "\n\n" + a.theme.MutedText.Render(fmt.Sprintf("No %s proposals.\nPress f to cycle filter or n to create one.", filterLabel))
		} else {
			var rows []string
			for i, pr := range a.proposals {
				line := fmt.Sprintf("%-10s %-18s %-8s %s",
					truncateStr(string(pr.Kind), 10),
					truncateStr(pr.Title, 18),
					pr.Status,
					shortID(pr.BlobSHA256),
				)
				if i == a.proposalCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = metaLine + "\n" + renderWindowedRows(rows, a.proposalCursor, max(2, innerH-5))
		}
		detailHeader = a.theme.SectionTitle.Render("Proposal Detail & SHA-256")

	case teamSubSearch:
		a.searchInput.SetWidth(max(18, a.width/3-10))
		searchBar := fmt.Sprintf("%s %s\n%s",
			a.theme.BadgeInfo.Render("zone:"+a.currentSearchZone()),
			a.theme.MutedText.Render("z zone  / edit"),
			"/ "+a.searchInput.View(),
		)
		if !a.online {
			masterBody = searchBar + "\n\n" + a.theme.BadgeWarn.Render("Control-plane offline")
		} else if len(a.searchHits) == 0 {
			masterBody = searchBar + "\n\n" + a.theme.MutedText.Render("Press / to type a query and Enter to search.")
		} else {
			var rows []string
			for i, h := range a.searchHits {
				line := fmt.Sprintf("[%-9s] %s (%.1f)", h.Zone, truncateStr(h.Title, 22), h.Score)
				if i == a.searchCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = searchBar + "\n\n" + renderWindowedRows(rows, a.searchCursor, max(2, innerH-7))
		}
		detailHeader = a.theme.SectionTitle.Render("Snippet & Provenance")

	case teamSubRemoteSpecs:
		roleHint := "read-only"
		if a.isAdmin() {
			roleHint = "A approve | P pin"
		} else if a.online {
			roleHint = "P pin (approve: admin)"
		}
		metaLine := a.theme.MutedText.Render(fmt.Sprintf("%d remote spec(s)  %s", len(a.remoteSpecs), roleHint))
		if !a.online {
			masterBody = metaLine + "\n\n" + a.theme.BadgeWarn.Render("Control-plane offline")
		} else if len(a.remoteSpecs) == 0 {
			masterBody = metaLine + "\n\n" + a.theme.MutedText.Render("No remote specifications synced yet.")
		} else {
			var rows []string
			for i, sp := range a.remoteSpecs {
				st := string(sp.Status)
				if sp.Status == contracts.SpecApproved && sp.ApprovedSHA256 != "" && sp.ApprovedSHA256 != sp.CurrentSHA256 {
					st = "drifted"
				}
				line := fmt.Sprintf("%-18s %-8s r%-2d %s", truncateStr(sp.Slug, 18), st, sp.Revision, shortID(sp.CurrentSHA256))
				if i == a.remoteSpecCursor {
					rows = append(rows, a.theme.SelectedRow.Render("| "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = metaLine + "\n" + renderWindowedRows(rows, a.remoteSpecCursor, max(2, innerH-5))
		}
		detailHeader = a.theme.SectionTitle.Render("Remote Specification")
	}

	return a.renderSplitPanes(masterHeader, masterBody, detailHeader, innerH)
}

func (a *App) teamDetailContent() string {
	w := a.detailWidth()
	switch a.teamSub {
	case teamSubQueue:
		if !a.online {
			return a.theme.MutedText.Render("Control-plane is offline.")
		}
		if len(a.proposals) == 0 {
			return a.theme.MutedText.Render("Select a proposal to inspect its sanitized Markdown body and SHA-256.")
		}
		pr := a.proposals[clampIdx(a.proposalCursor, len(a.proposals))]
		var b strings.Builder
		fmt.Fprintf(&b, "ID: %s | Kind: %s | Status: %s\n", pr.ID, pr.Kind, pr.Status)
		fmt.Fprintf(&b, "Author: %s | Created: %s\n", pr.AuthorActorID, pr.CreatedAt.Format("2006-01-02 15:04:05Z"))
		fmt.Fprintf(&b, "Blob SHA-256: %s\n", pr.BlobSHA256)
		if pr.SpecID != "" {
			fmt.Fprintf(&b, "Spec ID: %s\n", pr.SpecID)
		}
		if pr.ReviewedBy != "" {
			fmt.Fprintf(&b, "Reviewed by: %s\n", pr.ReviewedBy)
		}
		if !a.isAdmin() {
			b.WriteString(a.theme.MutedText.Render("Approve/Reject actions unavailable: admin role required.\n"))
		}
		b.WriteString(strings.Repeat("-", min(60, w)) + "\n")
		b.WriteString(a.md.Render(pr.BodyText, w))
		return b.String()

	case teamSubSearch:
		if len(a.searchHits) == 0 {
			return a.theme.MutedText.Render("Run a search to inspect ranked hits and Glamour-rendered snippets.")
		}
		h := a.searchHits[clampIdx(a.searchCursor, len(a.searchHits))]
		var b strings.Builder
		fmt.Fprintf(&b, "Title:          %s\n", h.Title)
		fmt.Fprintf(&b, "Zone:           %s | Score: %.2f\n", h.Zone, h.Score)
		fmt.Fprintf(&b, "Viking URI:     %s\n", h.VikingURI)
		fmt.Fprintf(&b, "External Key:   %s\n", h.ExternalKey)
		fmt.Fprintf(&b, "Source Version: %s\n", h.SourceVersion)
		fmt.Fprintf(&b, "Blob SHA-256:   %s\n", h.BlobSHA256)
		b.WriteString(strings.Repeat("-", min(60, w)) + "\n")
		b.WriteString(a.md.Render(h.Snippet, w))
		return b.String()

	case teamSubRemoteSpecs:
		if !a.online {
			return a.theme.MutedText.Render("Control-plane is offline.")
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
	return ""
}
