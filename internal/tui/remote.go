package tui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type section string

const (
	proposalsSection  section = "Proposals"
	specsSection      section = "Remote Specs"
	searchSection     section = "Context Search"
	worktreesSection  section = "Worktrees"
	checksSection     section = "Checks"
	admissionsSection section = "Admissions"
	eventsSection     section = "Live Events"
	auditSection      section = "Audit"
	sourcesSection    section = "Sources"
)

type remoteState struct {
	gen     uint64
	loading bool
	loaded  bool
	value   any
	err     error
	filter  string
	query   string
}

type healthResult struct {
	generation uint64
	health     *ctxclient.HealthStatus
	actor      *ctxclient.ActorInfo
}

func (a *App) refreshHealth() tea.Cmd {
	if a.client == nil {
		return nil
	}
	a.healthGen++
	a.connecting = true
	gen, cl := a.healthGen, a.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		health, err := cl.Health(ctx)
		result := healthResult{generation: gen}
		if err == nil {
			result.health = health
			if cl.Token != "" {
				result.actor, _ = cl.Me(ctx)
			}
		}
		return result
	}
}

func (a *App) receiveHealth(m healthResult) tea.Cmd {
	if a.healthGen != m.generation {
		return nil
	}
	wasOnline := a.online()
	a.health, a.actor, a.connecting = m.health, m.actor, false
	if !wasOnline && a.online() {
		var cmds []tea.Cmd
		for _, p := range a.pages {
			if p.section != "" {
				cmds = append(cmds, a.refreshSection(p.section))
			}
		}
		return tea.Batch(cmds...)
	}
	return nil
}

func (a *App) online() bool { return a.health != nil }

func (a *App) roleAllowed(admin bool) bool {
	if !a.online() || a.actor == nil {
		return false
	}
	return a.actor.Role == contracts.RoleAdmin || !admin && a.actor.Role == contracts.RoleMember
}

func (a *App) requireRole(admin bool) bool {
	if a.roleAllowed(admin) {
		return true
	}
	if !a.online() {
		a.inform("This action requires a control-plane connection.")
	} else if admin {
		a.inform("This action requires the admin role.")
	} else {
		a.inform("This action requires the member or admin role.")
	}
	return false
}

func (a *App) remoteStateFor(section section) *remoteState {
	s := a.remote[section]
	if s == nil {
		s = &remoteState{}
		if section == proposalsSection {
			s.filter = string(contracts.ProposalPending)
		}
		a.remote[section] = s
	}
	return s
}

func (a *App) showSection(section section) tea.Cmd {
	focus := "back"
	switch section {
	case switchSection:
		if s := a.activeTask(); s != nil {
			focus = "worktree:" + s.item.WorkDir
		} else if len(a.tasks) > 0 {
			focus = "worktree:" + a.tasks[0].WorkDir
		}
	case worktreesSection:
		focus = "prepare"
	case checksSection:
		if s := a.activeTask(); s != nil && s.snapshot.plan != nil {
			focus = "run-checks"
		}
	case searchSection:
		focus = "search"
	case proposalsSection:
		focus = "proposal-filter"
	}
	a.push(&page{title: string(section), section: section, focus: focus})
	a.ensureFocusVisible()
	return a.refreshSection(section)
}

type remoteResult struct {
	section    section
	generation uint64
	value      any
	err        error
}

func (a *App) refreshSection(section section) tea.Cmd {
	if !a.online() {
		return nil
	}
	switch section {
	case worktreesSection, switchSection, checksSection, eventsSection:
		return nil
	}
	s := a.remoteStateFor(section)
	s.gen++
	s.loading = true
	gen, filter, query, cl := s.gen, s.filter, s.query, a.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		var value any
		var err error
		switch section {
		case specsSection:
			value, err = cl.ListSpecs(ctx)
		case proposalsSection:
			value, err = cl.ListProposals(ctx, contracts.ProposalStatus(filter))
		case searchSection:
			if query != "" {
				value, err = cl.Search(ctx, query, filter, "", 30)
			}
		case admissionsSection:
			value, err = cl.ListAdmissions(ctx, "", 50)
		case auditSection:
			value, err = cl.ListAuditEvents(ctx, "", filter, 100)
		case sourcesSection:
			value, err = cl.ListSources(ctx)
		}
		return remoteResult{section, gen, value, err}
	}
}

func (a *App) receiveRemote(m remoteResult) {
	s := a.remoteStateFor(m.section)
	if s.gen == m.generation {
		s.value, s.err, s.loading, s.loaded = m.value, m.err, false, true
	}
}

type eventUpdate struct {
	event *contracts.Event
	state ctxclient.SSEState
}

func (a *App) startEvents() tea.Cmd {
	if a.client == nil || a.cfg.DisableSSE || a.sse != nil {
		return nil
	}
	ch := make(chan tea.Msg, 64)
	a.sse = ch
	ctx, cl := a.ctx, a.client
	deliver := func(msg tea.Msg) {
		select {
		case ch <- msg:
		case <-ctx.Done():
		}
	}
	go func() {
		defer close(ch)
		cl.StreamEvents(ctx, ctxclient.SSEOptions{
			OnState: func(state ctxclient.SSEState, _ error) { deliver(eventUpdate{state: state}) },
			OnEvent: func(event contracts.Event) { deliver(eventUpdate{event: &event}) },
		})
	}()
	return a.waitEvent()
}

func (a *App) waitEvent() tea.Cmd {
	ch := a.sse
	return func() tea.Msg {
		select {
		case msg := <-ch:
			return msg
		case <-a.ctx.Done():
			return nil
		}
	}
}

func (a *App) receiveEvent(m eventUpdate) tea.Cmd {
	wait := a.waitEvent()
	if m.event == nil {
		previous := a.sseState
		a.sseState = m.state
		if m.state == ctxclient.SSEConnected && previous == ctxclient.SSEReconnecting {
			return tea.Batch(wait, a.refreshHealth())
		}
		return wait
	}
	event := *m.event
	if event.Seq > 0 && event.Seq <= a.lastEvent {
		return wait
	}
	a.lastEvent = max(a.lastEvent, event.Seq)
	s := a.remoteStateFor(eventsSection)
	events, _ := s.value.([]contracts.Event)
	if len(events) >= 500 {
		events = events[1:]
	}
	s.value = append(events, event)
	kind := string(event.Kind)
	var section section
	switch {
	case strings.HasPrefix(kind, "spec."):
		section = specsSection
	case strings.HasPrefix(kind, "proposal."):
		section = proposalsSection
	case strings.HasPrefix(kind, "admission."):
		section = admissionsSection
	case strings.HasPrefix(kind, "context."):
		section = searchSection
	}
	if state := a.remote[section]; state != nil && (state.loaded || state.loading) {
		return tea.Batch(wait, a.refreshSection(section))
	}
	return wait
}

func (a *App) filterSection(target section, options []option) tea.Cmd {
	s := a.remoteStateFor(target)
	return a.showForm("Filter "+string(target), &form{
		fields: []field{selectField("Show", options, s.filter)}, confirm: "Apply filter",
		submit: func(v []string) tea.Cmd {
			s.filter = v[0]
			a.back()
			return a.refreshSection(target)
		},
	})
}

func (a *App) searchForm() tea.Cmd {
	if !a.online() {
		a.inform("Context search requires a control-plane connection.")
		return nil
	}
	s := a.remoteStateFor(searchSection)
	return a.showForm("Search context", &form{
		fields: []field{
			textField("Query", s.query),
			selectField("Zone", []option{{"All", ""}, {"Confirmed", "confirmed"}, {"Team", "team"}}, s.filter),
		},
		confirm: "Search",
		submit: func(v []string) tea.Cmd {
			query := strings.TrimSpace(v[0])
			if query == "" {
				a.inform("Enter a search query.")
				return nil
			}
			s.query, s.filter = query, v[1]
			a.back()
			return a.refreshSection(searchSection)
		},
	})
}

func (a *App) openSpec(slug string) tea.Cmd {
	cl, origin := a.client, a.currentPage()
	return a.operate("read-spec:"+slug, "Load specification", 10*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
		spec, err := cl.GetSpec(ctx, slug)
		if err != nil {
			return nil, err
		}
		return func(a *App) tea.Cmd {
			if a.currentPage() != origin {
				return nil
			}
			var actions []control
			if spec.Status != contracts.SpecApproved {
				if a.roleAllowed(true) {
					actions = append(actions, action("approve", "Approve spec", "", func() tea.Cmd {
						return a.approveSpec(*spec)
					}))
				} else {
					actions = append(actions, action("approval-unavailable", "Approval requires admin", "", nil))
				}
			}
			if task := a.activeTask(); task != nil {
				actions = append(actions, action("pin", "Pin to "+task.item.Branch, "", func() tea.Cmd {
					return a.confirm("Pin specification", "Spec: "+slug+"\nWorktree: "+task.item.WorkDir, "Pin spec", func() tea.Cmd {
						return a.syncContext(task, slug)
					})
				}))
			}
			content := fmt.Sprintf("Status: %s\n\nRevision: %d\n\nSHA-256: %s\n\n%s", spec.Status, spec.Revision, spec.CurrentSHA256, spec.BodyText)
			a.showDocument(spec.Title, content, "markdown", actions...)
			return nil
		}, nil
	})
}

func (a *App) approveSpec(spec store.SpecRecord) tea.Cmd {
	if !a.requireRole(true) {
		return nil
	}
	target := fmt.Sprintf("Spec: %s\nRevision: %d\nSHA-256: %s", spec.Slug, spec.Revision, spec.CurrentSHA256)
	return a.confirm("Approve specification", target, "Approve", func() tea.Cmd {
		if !a.requireRole(true) {
			return nil
		}
		cl := a.client
		return a.review("spec:"+spec.Slug, specsSection, "Approve specification", func(ctx context.Context) error {
			_, err := cl.ApproveSpec(ctx, spec.Slug, spec.CurrentSHA256, spec.Revision)
			return err
		})
	})
}

func (a *App) openProposal(proposal store.ProposalRecord) tea.Cmd {
	var actions []control
	if a.roleAllowed(true) && proposal.Status == contracts.ProposalPending {
		actions = []control{
			action("approve", "Approve", "", func() tea.Cmd { return a.proposalDecision(proposal, true) }),
			action("reject", "Reject", "", func() tea.Cmd { return a.proposalDecision(proposal, false) }),
		}
	} else if proposal.Status == contracts.ProposalPending {
		actions = []control{action("review-unavailable", "Review requires admin", "", nil)}
	}
	content := fmt.Sprintf("Status: %s\n\nSHA-256: %s\n\n%s", proposal.Status, proposal.BlobSHA256, proposal.BodyText)
	a.showDocument(proposal.Title, content, "markdown", actions...)
	return nil
}

func (a *App) proposalDecision(proposal store.ProposalRecord, approve bool) tea.Cmd {
	if !a.requireRole(true) {
		return nil
	}
	verb := "Approve"
	var fields []field
	if !approve {
		verb = "Reject"
		fields = []field{textField("Reason (optional)", "")}
	}
	return a.showForm(verb+" proposal", &form{
		fields: fields, confirm: verb,
		preview: func([]string) string {
			return fmt.Sprintf("Proposal: %s (%s)\nSHA-256: %s", proposal.Title, proposal.ID, proposal.BlobSHA256)
		},
		submit: func(v []string) tea.Cmd {
			if !a.requireRole(true) {
				return nil
			}
			cl := a.client
			return a.review("proposal:"+proposal.ID, proposalsSection, verb+" proposal", func(ctx context.Context) error {
				if approve {
					_, err := cl.ApproveProposal(ctx, proposal.ID, proposal.BlobSHA256)
					return err
				}
				_, err := cl.RejectProposal(ctx, proposal.ID, proposal.BlobSHA256, v[0])
				return err
			})
		},
	})
}

func (a *App) review(key string, target section, title string, send func(context.Context) error) tea.Cmd {
	parent := a.currentPage()
	return a.operate(key, title, 12*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
		err := send(ctx)
		if err != nil {
			var apiError *ctxclient.APIError
			if errors.As(err, &apiError) && apiError.StatusCode < 500 && apiError.StatusCode != http.StatusConflict {
				return nil, err
			}
		}
		return func(a *App) tea.Cmd {
			if a.currentPage() == parent {
				a.back()
			}
			if p := a.currentPage(); p != nil && p.doc != nil {
				a.back()
			}
			if err != nil {
				a.remoteStateFor(target).value = nil
				a.inform("The reviewed state may have changed. Reloading; review it again before submitting.")
			} else {
				a.inform(title + " complete.")
			}
			return a.refreshSection(target)
		}, err
	})
}

func (a *App) newProposal() tea.Cmd {
	if !a.requireRole(false) {
		return nil
	}
	specID := ""
	if s := a.activeTask(); s != nil && s.snapshot.session != nil {
		specID = s.snapshot.session.SpecID
	}
	return a.showForm("New proposal", &form{
		fields: []field{
			selectField("Kind", choices("note", "decision", "spec_delta"), "note"),
			textField("Title", ""), multilineField("Body"),
		},
		confirm: "Submit proposal",
		submit: func(v []string) tea.Cmd {
			if !a.requireRole(false) {
				return nil
			}
			if a.remoteStateFor(proposalsSection).loading {
				a.inform("Wait for the proposal queue to refresh.")
				return nil
			}
			cl := a.client
			request := ctxclient.CreateProposalRequest{
				SpecID: specID, Kind: contracts.ProposalKind(v[0]), Title: strings.TrimSpace(v[1]), Body: strings.TrimSpace(v[2]),
			}
			if request.Title == "" || request.Body == "" {
				a.inform("Enter a title and body.")
				return nil
			}
			formPage := a.currentPage()
			return a.operate("new-proposal", "Submit proposal", 12*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
				_, err := cl.CreateProposal(ctx, request)
				if ctxclient.IsStatus(err, http.StatusUnprocessableEntity) {
					return nil, errors.New("HTTP 422: control-plane rejected the proposal. Review the draft for secret-scan or validation issues")
				}
				return func(a *App) tea.Cmd {
					if err != nil && a.currentPage() == formPage {
						a.inform("Submission failed or was interrupted. Check the proposal queue before retrying.")
					}
					return a.refreshSection(proposalsSection)
				}, err
			})
		},
	})
}

func (a *App) syncSources(name string, republish bool) tea.Cmd {
	if !a.requireRole(false) {
		return nil
	}
	title, target := "Sync sources", "All registered sources"
	if name != "" {
		title, target = "Sync source", name
	}
	if republish {
		title, target = "Republish confirmed materials", "OpenViking confirmed zone"
	}
	return a.confirm(title, "Target: "+target, title, func() tea.Cmd {
		if !a.requireRole(false) {
			return nil
		}
		cl := a.client
		return a.operate("sources", title, 30*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
			result, err := cl.SyncSources(ctx, ctxclient.SyncSourcesRequest{
				SourceName: name, RepublishOpenViking: republish,
			})
			return func(a *App) tea.Cmd {
				if err == nil && result != nil {
					switch {
					case republish:
						a.inform(fmt.Sprintf("Republished %d confirmed material(s).", result.Republished))
					case result.Queued:
						a.inform("Source synchronization queued.")
					}
				}
				return a.refreshSection(sourcesSection)
			}, err
		})
	})
}
