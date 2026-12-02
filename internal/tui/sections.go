package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const switchSection section = "Switch Worktree"

func (a *App) sectionRows(section section) []row {
	switch section {
	case worktreesSection, switchSection:
		return a.worktreeRows(section == switchSection)
	case checksSection:
		if task := a.activeTask(); task != nil {
			return append([]row{words(taskHeading(task.item), "title")}, a.checkRows(task)...)
		}
		return []row{words("Select a task to inspect its checks.", "secondary")}
	case eventsSection:
		return a.eventRows()
	}
	if !a.online() {
		return []row{words("This screen requires a control-plane connection.", "secondary")}
	}
	s := a.remote[section]
	if s == nil {
		return nil
	}
	var out []row
	switch section {
	case proposalsSection:
		out = a.proposalRows(s)
	case specsSection:
		out = a.remoteSpecRows(s)
	case searchSection:
		out = a.searchRows(s)
	case admissionsSection:
		out = a.admissionRows(s)
	case auditSection:
		out = a.auditRows(s)
	case sourcesSection:
		out = a.sourceRows(s)
	}
	switch {
	case s.loading:
		out = append(out, words("Loading...", "secondary"))
	case s.err != nil:
		out = append(out, words(s.err.Error(), "notice"))
	case s.loaded && len(out) == 1:
		out = append(out, words("No records to display.", "secondary"))
	}
	return out
}

func (a *App) worktreeRows(switchOnly bool) []row {
	var out []row
	if !switchOnly {
		out = append(out, actions(action("prepare", "Prepare worktree", "", a.prepareForm)))
	}
	seen := make(map[string]bool)
	for _, item := range a.tasks {
		if seen[item.WorkDir] {
			continue
		}
		seen[item.WorkDir] = true
		label := item.RepoName + " - " + item.Branch
		if item.Drifted {
			label += " - Drift"
		}
		if item.DirtyCount > 0 {
			label += fmt.Sprintf(" - %d changed", item.DirtyCount)
		}
		out = append(out, actions(action("worktree:"+item.WorkDir, label, "worktrees", func() tea.Cmd {
			open := func() tea.Cmd {
				a.pages = nil
				return a.activate(item, nil)
			}
			if switchOnly {
				return open()
			}
			controls := []control{action("open", "Open task", "", open)}
			if !item.IsMain {
				controls = append(controls, action("remove", "Remove worktree", "", func() tea.Cmd { return a.removeForm(item) }))
			}
			phase, pinned := string(item.Phase), item.ChangeName
			if item.Session != nil {
				pinned = item.Session.SpecSlug
			}
			content := fmt.Sprintf("Path: %s\nBranch: %s\nPhase: %s\nSpec: %s\nChanged files: %d\nDrift: %t", item.WorkDir, item.Branch, phase, pinned, item.DirtyCount, item.Drifted)
			a.showDocument(item.Branch, content, "", controls...)
			return nil
		})))
	}
	if len(seen) == 0 {
		out = append(out, words("No worktrees discovered.", "secondary"))
	}
	return out
}

func (a *App) remoteSpecRows(s *remoteState) []row {
	out := []row{actions(action("refresh", "Refresh specs", "", func() tea.Cmd { return a.refreshSection(specsSection) }))}
	specs, _ := s.value.([]store.SpecRecord)
	for _, spec := range specs {
		label := fmt.Sprintf("%s - %s - r%d", spec.Title, spec.Status, spec.Revision)
		out = append(out, actions(action("spec:"+spec.Slug, label, "specs", func() tea.Cmd { return a.openSpec(spec.Slug) })))
	}
	return out
}

func (a *App) proposalRows(s *remoteState) []row {
	filter := s.filter
	if filter == "" {
		filter = "all"
	}
	controls := []control{action("proposal-filter", "Filter: "+filter, "", func() tea.Cmd {
		return a.filterSection(proposalsSection, []option{{"Pending", "pending"}, {"Approved", "approved"}, {"Rejected", "rejected"}, {"All", ""}})
	})}
	if a.roleAllowed(false) {
		controls = append(controls, action("new-proposal", "New proposal", "", a.newProposal))
	}
	items, _ := s.value.([]store.ProposalRecord)
	out := []row{actions(controls...)}
	if filter == "pending" && s.loaded && s.err == nil {
		out = append(out, words(fmt.Sprintf("%d pending", len(items)), "secondary"))
	}
	for _, item := range items {
		out = append(out, actions(action("proposal:"+item.ID, item.Title+" - "+string(item.Status), "proposals", func() tea.Cmd { return a.openProposal(item) })))
	}
	return out
}

func (a *App) searchRows(s *remoteState) []row {
	out := []row{actions(action("search", "Search context", "", a.searchForm))}
	if s.query != "" {
		out = append(out, words(s.query+" - "+filterLabel(s.filter), "secondary"))
	}
	hits, _ := s.value.([]store.SearchHit)
	if s.query != "" && s.loaded && !s.loading && s.err == nil && len(hits) == 0 {
		out = append(out, words("No matching materials.", "secondary"))
	}
	for _, hit := range hits {
		out = append(out, actions(action("hit:"+hit.MaterialID, hit.Title+" - "+string(hit.Zone), "hits", func() tea.Cmd {
			content := fmt.Sprintf("Zone: %s\n\nURI: %s\n\nVersion: %s\n\n%s", hit.Zone, hit.VikingURI, hit.SourceVersion, hit.Snippet)
			a.showDocument(hit.Title, content, "markdown")
			return nil
		})))
	}
	return out
}

func filterLabel(value string) string {
	if value == "" {
		return "all"
	}
	return value
}

func (a *App) admissionRows(s *remoteState) []row {
	out := []row{actions(action("refresh", "Refresh admissions", "", func() tea.Cmd { return a.refreshSection(admissionsSection) }))}
	items, _ := s.value.([]contracts.Admission)
	for _, item := range items {
		label := item.RepoName + " / " + item.BranchName + " - " + item.CreatedAt.Format("Jan 02 15:04")
		out = append(out, actions(action("admission:"+item.ID, label, "admissions", func() tea.Cmd {
			info := []string{
				"Commit: " + item.CommitSHA, "Spec SHA-256: " + item.SpecSHA256,
				fmt.Sprintf("Checks passed: %t", item.ChecksPassed),
			}
			for _, check := range item.Checks {
				info = append(info, checkLabel(check))
			}
			a.showDocument("Admission "+item.ID, strings.Join(info, "\n"), "")
			return nil
		})))
	}
	return out
}

func (a *App) eventRows() []row {
	out := []row{words("Stream: "+string(a.sseState), "secondary")}
	s := a.remote[eventsSection]
	if s == nil {
		return append(out, words("Waiting for live events.", "secondary"))
	}
	events, _ := s.value.([]contracts.Event)
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		out = append(out, actions(action(fmt.Sprintf("event:%d", ev.Seq), fmt.Sprintf("#%d - %s - %s", ev.Seq, ev.Kind, ev.Summary), "events", func() tea.Cmd {
			a.showDocument(string(ev.Kind), fmt.Sprintf("Sequence: %d\nEntity: %s\nRevision: %d\n\n%s", ev.Seq, ev.EntityID, ev.Revision, ev.Summary), "")
			return nil
		})))
	}
	return out
}

func (a *App) auditRows(s *remoteState) []row {
	out := []row{actions(action("filter", "Decision: "+filterLabel(s.filter), "", func() tea.Cmd {
		return a.filterSection(auditSection, []option{{"All", ""}, {"Allow", "allow"}, {"Deny", "deny"}, {"Ask", "ask"}})
	}))}
	events, _ := s.value.([]contracts.AuditEvent)
	for i, ev := range events {
		label := fmt.Sprintf("%s - %s - %s", ev.OccurredAt.Format("Jan 02 15:04"), ev.HookEvent, ev.Decision)
		out = append(out, actions(action(fmt.Sprintf("audit:%d", i), label, "audit", func() tea.Cmd {
			content := fmt.Sprintf("Actor: %s\nSession: %s\nPhase: %s\nHook: %s\nDecision: %s\nFile: %s\nFile SHA-256: %s\nCommand SHA-256: %s\nDuration: %dms",
				ev.ActorID, ev.SessionID, ev.Phase, ev.HookEvent, ev.Decision, ev.FilePath, ev.FileSHA256, ev.CommandSHA256, ev.DurationMS)
			a.showDocument("Audit event", content, "")
			return nil
		})))
	}
	return out
}

func (a *App) sourceRows(s *remoteState) []row {
	out := []row{actions(action("refresh", "Refresh sources", "", func() tea.Cmd { return a.refreshSection(sourcesSection) }))}
	if a.roleAllowed(false) {
		out = append(out, actions(
			action("sync-all", "Sync all sources", "", func() tea.Cmd { return a.syncSources("", false) }),
			action("republish", "Republish confirmed materials", "", func() tea.Cmd { return a.syncSources("", true) }),
		))
	}
	items, _ := s.value.([]store.Source)
	for _, source := range items {
		out = append(out, actions(action("source:"+source.ID, source.Name+" - "+source.Kind, "sources", func() tea.Cmd {
			var controls []control
			if a.roleAllowed(false) {
				controls = append(controls, action("sync", "Sync source", "", func() tea.Cmd { return a.syncSources(source.Name, false) }))
			}
			content := fmt.Sprintf("Kind: %s\nEnabled: %t", source.Kind, source.Enabled)
			if source.LastSyncedAt != nil {
				content += "\nLast sync: " + source.LastSyncedAt.Format("2006-01-02 15:04:05")
			}
			if source.LastError != "" {
				content += "\nLast sync reported an error."
			}
			a.showDocument(source.Name, content, "", controls...)
			return nil
		})))
	}
	return out
}
