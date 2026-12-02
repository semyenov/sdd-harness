package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

var proposalFilterCycle = []contracts.ProposalStatus{
	contracts.ProposalPending,
	contracts.ProposalApproved,
	contracts.ProposalRejected,
	"all",
}

func (a *App) currentProposalStatusFilter() contracts.ProposalStatus {
	return proposalFilterCycle[a.proposalFilter%len(proposalFilterCycle)]
}

func (a *App) handleProposalsKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(km, a.keys.Up):
		if a.proposalCursor > 0 {
			a.proposalCursor--
			a.syncDetailContent()
		}
		return nil
	case key.Matches(km, a.keys.Down):
		if a.proposalCursor < len(a.proposals)-1 {
			a.proposalCursor++
			a.syncDetailContent()
		}
		return nil
	case key.Matches(km, a.keys.Filter):
		a.proposalFilter = (a.proposalFilter + 1) % len(proposalFilterCycle)
		a.proposalCursor = 0
		return a.cmdLoadProposals()
	case key.Matches(km, a.keys.NewItem):
		if !a.canMutate() {
			a.setToast(ToastKindError, "Creating proposals requires online member or admin role")
			return nil
		}
		return a.openCreateProposalModal()
	case key.Matches(km, a.keys.Approve):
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
	case key.Matches(km, a.keys.Reject):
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
}

func (a *App) renderProposalsTab(bodyH int) string {
	filterLabel := string(a.currentProposalStatusFilter())
	rbacNote := "read-only"
	if a.isAdmin() {
		rbacNote = "n new | A approve | X reject"
	} else if a.canMutate() {
		rbacNote = "n new (approve/reject: admin only)"
	}
	masterTitle := fmt.Sprintf("Proposals [%s] (%d) | %s", filterLabel, len(a.proposals), rbacNote)

	var masterBody string
	if !a.online {
		masterBody = a.theme.BadgeWarn.Render("Control-plane offline") + "\n" +
			a.theme.MutedText.Render("Proposals require control-plane connectivity. Press r to retry.")
	} else if len(a.proposals) == 0 {
		masterBody = a.theme.MutedText.Render(fmt.Sprintf("No %s proposals found.\nPress f to cycle filter or n to create one.", filterLabel))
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
				rows = append(rows, a.theme.SelectedRow.Render("> "+line))
			} else {
				rows = append(rows, a.theme.Row.Render("  "+line))
			}
		}
		masterBody = renderWindowedRows(rows, a.proposalCursor, max(2, bodyH-4))
	}
	return a.renderSplitPanes(masterTitle, masterBody, "Proposal Detail & SHA-256", bodyH)
}

func (a *App) proposalsDetailContent() string {
	w := a.detailWidth()
	if !a.online {
		return a.theme.MutedText.Render("Control-plane is offline.")
	}
	if len(a.proposals) == 0 {
		return a.theme.MutedText.Render("Select a proposal to preview its sanitized Markdown body and SHA-256.")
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
}
