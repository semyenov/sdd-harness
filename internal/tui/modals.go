package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// ModalKind identifies the active floating modal dialog or Huh v2 wizard.
type ModalKind string

const (
	ModalNone             ModalKind = ""
	ModalHelp             ModalKind = "help"
	ModalStartFeature     ModalKind = "start_feature"
	ModalNewTask          ModalKind = "new_task"
	ModalAddTaskItem      ModalKind = "add_task_item"
	ModalTransitionToCode ModalKind = "transition_to_code"
	ModalManageRepos      ModalKind = "manage_repos"
	ModalDefaultAgent     ModalKind = "default_agent"
	ModalPhaseSwitch      ModalKind = "phase_switch"
	ModalGitCommit        ModalKind = "git_commit"
	ModalScaffoldSpec     ModalKind = "scaffold_spec"
	ModalArchiveSpec      ModalKind = "archive_spec"
	ModalApproveSpec      ModalKind = "approve_spec"
	ModalCreateProposal   ModalKind = "create_proposal"
	ModalApproveProposal  ModalKind = "approve_proposal"
	ModalRejectProposal   ModalKind = "reject_proposal"
	ModalRepublishOV      ModalKind = "republish_ov"
	ModalPrepareWorktree  ModalKind = "prepare_worktree"
	ModalRemoveWorktree   ModalKind = "remove_worktree"
)

// ActiveModal holds the currently displayed modal form or confirmation dialog.
type ActiveModal struct {
	Kind     ModalKind
	Title    string
	Subtitle string
	Form     *huh.Form
	OnSubmit func() tea.Cmd
}

// ToastKind controls toast banner styling.
type ToastKind string

const (
	ToastKindInfo    ToastKind = "info"
	ToastKindSuccess ToastKind = "success"
	ToastKindError   ToastKind = "error"
)

// Toast holds transient operator status feedback.
type Toast struct {
	Kind ToastKind
	Text string
}

// ProposalDraft preserves user input across HTTP 422 secret-scan rejections.
type ProposalDraft struct {
	Kind  string
	Title string
	Body  string
}

func (a *App) openHelpModal() {
	a.modal = &ActiveModal{
		Kind:  ModalHelp,
		Title: "Keyboard Shortcuts",
	}
}

func (a *App) closeModal() {
	a.modal = nil
}

// openNewTaskModal opens the multi-repo New Task modal supporting Cyrillic titles,
// external ticket keys (e.g. RISKINT-168), and analytics/architecture/code repositories.
func (a *App) openNewTaskModal() tea.Cmd {
	repos := a.effectiveManagedRepos()
	selectedRepoPath := a.mainRepoPath()
	if task := a.activeWorkspaceTask(); task != nil && task.RepoPath != "" {
		selectedRepoPath = task.RepoPath
	}

	repoOpts := make([]huh.Option[string], 0, len(repos))
	for _, r := range repos {
		label := fmt.Sprintf("%s [%s] (%s)", r.Name, r.Role, truncateStr(r.Path, 28))
		repoOpts = append(repoOpts, huh.NewOption(label, r.Path))
	}
	if len(repoOpts) == 0 {
		repoOpts = append(repoOpts, huh.NewOption(a.mainRepoPath()+" [code]", a.mainRepoPath()))
	}

	targetOpts := []huh.Option[string]{huh.NewOption("(none / same repo)", "")}
	for _, r := range repos {
		if r.Role == ctxclient.RepoRoleCode {
			targetOpts = append(targetOpts, huh.NewOption(fmt.Sprintf("%s (%s)", r.Name, truncateStr(r.Path, 28)), r.Path))
		}
	}

	title := ""
	taskKey := ""
	why := ""
	targetRepoPath := ""
	taskURI := ""

	fields := []huh.Field{
		huh.NewSelect[string]().
			Title("Owner Repository (analytics / architecture / code)").
			Options(repoOpts...).
			Value(&selectedRepoPath),
		huh.NewInput().
			Title("Task Title (Latin or Cyrillic)").
			Placeholder("Привязка к задаче / simplify-ux").
			Value(&title),
		huh.NewInput().
			Title("External Task / Ticket Key (optional)").
			Placeholder("RISKINT-168").
			Value(&taskKey),
		huh.NewInput().
			Title("Summary / Why (optional)").
			Placeholder("Goal and business context").
			Value(&why),
	}
	if len(targetOpts) > 1 {
		fields = append(fields,
			huh.NewSelect[string]().
				Title("Target Code Repository (for analytics/architecture tasks)").
				Options(targetOpts...).
				Value(&targetRepoPath),
		)
	}
	fields = append(fields,
		huh.NewInput().
			Title("Task URI / Remote Spec Reference (optional)").
			Placeholder("viking://resources/specs/...").
			Value(&taskURI),
	)

	form := huh.NewForm(huh.NewGroup(fields...)).WithWidth(66).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalNewTask,
		Title:    "New Task",
		Subtitle: "Creates OpenSpec task (and feat/<slug> worktree for code repos) with Cyrillic-safe slug & task linkage",
		Form:     form,
		OnSubmit: func() tea.Cmd {
			repo := a.findManagedRepo(selectedRepoPath)
			return a.cmdCreateRepoTask(ctxclient.CreateRepoTaskOptions{
				Repo:           repo,
				Title:          title,
				TaskKey:        taskKey,
				Why:            why,
				TaskURI:        taskURI,
				TargetRepoPath: targetRepoPath,
			})
		},
	}
	return form.Init()
}

// openAddTaskItemModal appends a new `- [ ]` checklist entry directly to active tasks.md.
func (a *App) openAddTaskItemModal() tea.Cmd {
	ch := a.activeLocalChange()
	if ch == nil {
		a.setToast(ToastKindError, "No active OpenSpec change -- create a task first (n)")
		return nil
	}
	description := ""
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Checklist Item Description").
				Placeholder("Add unit tests for Cyrillic transliteration").
				Value(&description),
		),
	).WithWidth(64).WithShowHelp(false)

	tasksPath := ch.Dir + "/tasks.md"
	a.modal = &ActiveModal{
		Kind:     ModalAddTaskItem,
		Title:    "Add Task Checklist Item",
		Subtitle: ch.Name + " -> tasks.md",
		Form:     form,
		OnSubmit: func() tea.Cmd {
			return a.cmdAddTaskItem(tasksPath, description)
		},
	}
	return form.Init()
}

// openTransitionToCodeModal guides transitioning an analytics/architecture task into a code worktree.
func (a *App) openTransitionToCodeModal(task ctxclient.WorkspaceTaskItem) tea.Cmd {
	repos := a.effectiveManagedRepos()
	var codeOpts []huh.Option[string]
	selectedTarget := task.TargetRepoPath
	for _, r := range repos {
		if r.Role == ctxclient.RepoRoleCode {
			label := fmt.Sprintf("%s (%s)", r.Name, truncateStr(r.Path, 30))
			codeOpts = append(codeOpts, huh.NewOption(label, r.Path))
			if selectedTarget == "" {
				selectedTarget = r.Path
			}
		}
	}
	if len(codeOpts) == 0 {
		a.setToast(ToastKindError, "No code repository configured -- add one via Repos (g)")
		return nil
	}

	targetPhase := string(contracts.PhaseImplement)
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Target Code Repository").
				Description("Creates or activates feat/<slug> worktree and materializes linked task docs into .context/materials/").
				Options(codeOpts...).
				Value(&selectedTarget),
			huh.NewSelect[string]().
				Title("Initial Code Phase").
				Options(
					huh.NewOption("implement (ready for code implementation in Chat)", string(contracts.PhaseImplement)),
					huh.NewOption("spec (author code-level OpenSpec first)", string(contracts.PhaseSpec)),
				).
				Value(&targetPhase),
		),
	).WithWidth(68).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalTransitionToCode,
		Title:    "Start Development in Code Repository",
		Subtitle: fmt.Sprintf("From %s [%s]: %s", task.RepoName, task.RepoRole, task.Title),
		Form:     form,
		OnSubmit: func() tea.Cmd {
			targetRepo := a.findManagedRepo(selectedTarget)
			return a.cmdTransitionToImplement(ctxclient.TransitionTaskOptions{
				SourceDir:     task.WorkDir,
				ChangeName:    task.ChangeName,
				TargetRepo:    targetRepo,
				TargetPhase:   contracts.SDDPhase(targetPhase),
				ValidateFirst: false,
			})
		},
	}
	return form.Init()
}

// openManageReposModal lets operators register a managed repository (analytics, architecture, or code).
func (a *App) openManageReposModal() tea.Cmd {
	name := ""
	path := ""
	role := ctxclient.RepoRoleAnalytics
	baseRef := ""

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Repository Path").
				Placeholder("/path/to/analytics-or-service-repo").
				Value(&path),
			huh.NewSelect[string]().
				Title("Repository Role").
				Options(
					huh.NewOption("analytics (business / requirements tasks)", ctxclient.RepoRoleAnalytics),
					huh.NewOption("architecture (ADRs / system design tasks)", ctxclient.RepoRoleArchitecture),
					huh.NewOption("code (service / application implementation)", ctxclient.RepoRoleCode),
				).
				Value(&role),
			huh.NewInput().
				Title("Logical Name (optional, defaults to folder name)").
				Placeholder("analytics").
				Value(&name),
			huh.NewInput().
				Title("Default Base Ref (optional, e.g. main)").
				Placeholder("main").
				Value(&baseRef),
		),
	).WithWidth(68).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalManageRepos,
		Title:    "Manage Portfolio Repositories",
		Subtitle: fmt.Sprintf("%d managed repo(s) configured (saved to UserConfig; never stores secrets)", len(a.effectiveManagedRepos())),
		Form:     form,
		OnSubmit: func() tea.Cmd {
			return a.cmdAddManagedRepo(ctxclient.ManagedRepo{
				Name:           name,
				Path:           path,
				Role:           role,
				DefaultBaseRef: baseRef,
			})
		},
	}
	return form.Init()
}

// openStartFeatureModal opens the New Task modal (kept as alias for compatibility).
func (a *App) openStartFeatureModal() tea.Cmd {
	return a.openNewTaskModal()
}

// openDefaultAgentModal lets the developer switch and persist their default agent CLI.
func (a *App) openDefaultAgentModal() tea.Cmd {
	agent := a.defaultAgent()
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Default Interactive Agent").
				Description("Saved to local UX config (never stores tokens). Press 'a' anytime to launch immediately.").
				Options(
					huh.NewOption("agy (Antigravity CLI)", "agy"),
					huh.NewOption("codex (OpenAI Codex CLI)", "codex"),
					huh.NewOption("pigo (pi-go CLI)", "pigo"),
				).
				Value(&agent),
		),
	).WithWidth(62).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalDefaultAgent,
		Title:    "Change Default Agent",
		Subtitle: "Current default: " + agent,
		Form:     form,
		OnSubmit: func() tea.Cmd {
			return a.cmdSaveDefaultAgent(agent)
		},
	}
	return form.Init()
}

func (a *App) openPhaseSwitchModal(targetWorktree string) tea.Cmd {
	selected := "implement"
	if wt := a.findWorktree(targetWorktree); wt != nil && wt.Session != nil && wt.Session.Phase != "" {
		selected = string(wt.Session.Phase)
	}
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Select SDD Phase").
				Description("Updates .context/session.json and re-materializes .context/brief.md").
				Options(
					huh.NewOption("spec (author OpenSpec only)", "spec"),
					huh.NewOption("implement (code + freeze approved specs)", "implement"),
					huh.NewOption("review (strictly read-only)", "review"),
				).
				Value(&selected),
		),
	).WithWidth(58).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalPhaseSwitch,
		Title:    "Switch Worktree SDD Phase",
		Subtitle: targetWorktree,
		Form:     form,
		OnSubmit: func() tea.Cmd {
			return a.cmdSwitchPhase(targetWorktree, selected)
		},
	}
	return form.Init()
}

func (a *App) openGitCommitModal() tea.Cmd {
	stageAll := true
	message := ""
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Stage all modified and untracked files (git add -A)?").
				Value(&stageAll),
			huh.NewInput().
				Title("Commit message").
				Placeholder("feat: implement capability").
				Value(&message),
		),
	).WithWidth(62).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalGitCommit,
		Title:    "Git Commit",
		Subtitle: a.activeWorktree,
		Form:     form,
		OnSubmit: func() tea.Cmd {
			return a.cmdGitCommit(stageAll, message)
		},
	}
	return form.Init()
}

func (a *App) openScaffoldSpecModal() tea.Cmd {
	slug := ""
	capability := ""
	title := ""
	why := ""
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().Title("Change slug").Placeholder("my-new-capability").Value(&slug),
			huh.NewInput().Title("Capability name").Placeholder("my-capability").Value(&capability),
			huh.NewInput().Title("Title").Placeholder("Short capability title").Value(&title),
			huh.NewInput().Title("Why").Placeholder("Problem statement").Value(&why),
		),
	).WithWidth(64).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalScaffoldSpec,
		Title:    "Scaffold OpenSpec Change",
		Subtitle: a.activeWorktree,
		Form:     form,
		OnSubmit: func() tea.Cmd {
			return a.cmdScaffoldSpec(slug, capability, title, why)
		},
	}
	return form.Init()
}

func (a *App) openArchiveSpecModal(changeName string) tea.Cmd {
	confirm := false
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title(fmt.Sprintf("Validate and archive OpenSpec change %q?", changeName)).
				Description("Merges delta specs into openspec/specs/ and moves change to openspec/changes/archive/.").
				Value(&confirm),
		),
	).WithWidth(62).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalArchiveSpec,
		Title:    "Archive OpenSpec Change",
		Subtitle: changeName,
		Form:     form,
		OnSubmit: func() tea.Cmd {
			if !confirm {
				return nil
			}
			return a.cmdArchiveSpec(changeName)
		},
	}
	return form.Init()
}

func (a *App) openApproveSpecModal(slug string, rev int64, sha256Hex string) tea.Cmd {
	confirm := false
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Approve Specification at Exact SHA-256?").
				Description(fmt.Sprintf("Slug: %s\nRevision: %d\nSHA-256: %s", slug, rev, sha256Hex)).
				Value(&confirm),
		),
	).WithWidth(72).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalApproveSpec,
		Title:    "Admin SHA-256 Spec Approval",
		Subtitle: fmt.Sprintf("slug=%s rev=%d sha256=%s", slug, rev, sha256Hex),
		Form:     form,
		OnSubmit: func() tea.Cmd {
			if !confirm {
				return nil
			}
			return a.cmdApproveSpec(slug, sha256Hex, rev)
		},
	}
	return form.Init()
}

func (a *App) openCreateProposalModal() tea.Cmd {
	if a.proposalDraft.Kind == "" {
		a.proposalDraft.Kind = "decision"
	}
	kind := a.proposalDraft.Kind
	title := a.proposalDraft.Title
	body := a.proposalDraft.Body

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Proposal Kind").
				Options(
					huh.NewOption("decision", "decision"),
					huh.NewOption("note", "note"),
					huh.NewOption("spec_delta", "spec_delta"),
				).
				Value(&kind),
			huh.NewInput().Title("Title").Placeholder("Architecture or team decision title").Value(&title),
			huh.NewText().Title("Markdown Body").Placeholder("Write proposal details (fail-closed secret scan applies)...").Lines(5).Value(&body),
		),
	).WithWidth(68).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalCreateProposal,
		Title:    "Create Team Proposal",
		Subtitle: "Submits to POST /api/v1/proposals (PII redacted, fail-closed secret scan)",
		Form:     form,
		OnSubmit: func() tea.Cmd {
			a.proposalDraft = ProposalDraft{Kind: kind, Title: title, Body: body}
			return a.cmdCreateProposal(kind, title, body)
		},
	}
	return form.Init()
}

func (a *App) openApproveProposalModal(id, title, sha256Hex string) tea.Cmd {
	confirm := false
	uri := fmt.Sprintf("viking://resources/team/decisions/%s.md", id)
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Approve Proposal and Publish to Team Context?").
				Description(fmt.Sprintf("Title: %s\nTarget: %s\nSHA-256: %s", title, uri, sha256Hex)).
				Value(&confirm),
		),
	).WithWidth(74).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalApproveProposal,
		Title:    "Admin SHA-256 Proposal Approval",
		Subtitle: fmt.Sprintf("id=%s sha256=%s", id, sha256Hex),
		Form:     form,
		OnSubmit: func() tea.Cmd {
			if !confirm {
				return nil
			}
			return a.cmdApproveProposal(id, sha256Hex)
		},
	}
	return form.Init()
}

func (a *App) openRejectProposalModal(id, title, sha256Hex string) tea.Cmd {
	reason := ""
	confirm := false
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Rejection reason (optional)").
				Placeholder("Why is this proposal rejected?").
				Value(&reason),
			huh.NewConfirm().
				Title("Reject Proposal at Exact SHA-256?").
				Description(fmt.Sprintf("Title: %s\nSHA-256: %s\nWill NOT be published to OpenViking.", title, sha256Hex)).
				Value(&confirm),
		),
	).WithWidth(74).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalRejectProposal,
		Title:    "Admin SHA-256 Proposal Rejection",
		Subtitle: fmt.Sprintf("id=%s sha256=%s", id, sha256Hex),
		Form:     form,
		OnSubmit: func() tea.Cmd {
			if !confirm {
				return nil
			}
			return a.cmdRejectProposal(id, sha256Hex, reason)
		},
	}
	return form.Init()
}

func (a *App) openRepublishOVModal() tea.Cmd {
	confirm := false
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Republish all active confirmed and team materials to OpenViking?").
				Description("Sends POST /api/v1/sources/sync with republish_openviking=true.").
				Value(&confirm),
		),
	).WithWidth(66).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalRepublishOV,
		Title:    "Confirm OpenViking Republish",
		Subtitle: "Rebuilds viking://resources/ projections from PostgreSQL",
		Form:     form,
		OnSubmit: func() tea.Cmd {
			if !confirm {
				return nil
			}
			return a.cmdSyncSources("", true)
		},
	}
	return form.Init()
}

func (a *App) openPrepareWorktreeModal() tea.Cmd {
	branch := ""
	baseRef := "HEAD"
	phase := "spec"
	specSlug := ""
	parentDir := a.defaultWorktreeParent()

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().Title("Branch name").Placeholder("feat/my-change").Value(&branch),
			huh.NewInput().Title("Base ref").Placeholder("HEAD").Value(&baseRef),
			huh.NewSelect[string]().
				Title("Initial SDD Phase").
				Options(
					huh.NewOption("spec", "spec"),
					huh.NewOption("implement", "implement"),
					huh.NewOption("review", "review"),
				).
				Value(&phase),
			huh.NewInput().Title("Remote Spec Slug (optional)").Placeholder("auth").Value(&specSlug),
			huh.NewInput().Title("Worktrees Parent Dir").Value(&parentDir),
		),
	).WithWidth(68).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalPrepareWorktree,
		Title:    "Prepare SDD Worktree (Advanced)",
		Subtitle: "Creates linked git worktree + .context/{brief.md,spec.md,session.json}",
		Form:     form,
		OnSubmit: func() tea.Cmd {
			return a.cmdPrepareWorktree(branch, baseRef, phase, specSlug, parentDir)
		},
	}
	return form.Init()
}

func (a *App) openRemoveWorktreeModal(worktreePath string, dirtyCount int) tea.Cmd {
	confirm := false
	desc := fmt.Sprintf("Path: %s\nRuns native git worktree remove.", worktreePath)
	if dirtyCount > 0 {
		desc = fmt.Sprintf("WARNING: %d uncommitted/untracked files in %s!\nConfirming will force-remove this worktree.", dirtyCount, worktreePath)
	}
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Remove Linked Worktree?").
				Description(desc).
				Value(&confirm),
		),
	).WithWidth(68).WithShowHelp(false)

	a.modal = &ActiveModal{
		Kind:     ModalRemoveWorktree,
		Title:    "Safe Worktree Cleanup",
		Subtitle: worktreePath,
		Form:     form,
		OnSubmit: func() tea.Cmd {
			if !confirm {
				return nil
			}
			return a.cmdRemoveWorktree(worktreePath, dirtyCount > 0)
		},
	}
	return form.Init()
}

func (a *App) updateModal(msg tea.Msg) tea.Cmd {
	if a.modal == nil {
		return nil
	}
	if km, ok := msg.(tea.KeyPressMsg); ok {
		if km.String() == "esc" || (a.modal.Kind == ModalHelp && (km.String() == "?" || km.String() == "q" || km.String() == "enter")) {
			a.closeModal()
			return nil
		}
	}
	if a.modal.Kind == ModalHelp || a.modal.Form == nil {
		return nil
	}
	m, cmd := a.modal.Form.Update(msg)
	if f, ok := m.(*huh.Form); ok {
		a.modal.Form = f
	}
	switch a.modal.Form.State {
	case huh.StateCompleted:
		submit := a.modal.OnSubmit
		a.closeModal()
		if submit != nil {
			return tea.Batch(cmd, submit())
		}
		return cmd
	case huh.StateAborted:
		a.closeModal()
		return cmd
	}
	return cmd
}

func (a *App) renderModal() string {
	if a.modal == nil {
		return ""
	}
	w := min(max(50, a.width-8), 78)
	var b strings.Builder
	b.WriteString(a.theme.ModalTitle.Render(a.modal.Title))
	if a.modal.Subtitle != "" {
		b.WriteByte('\n')
		b.WriteString(a.theme.MutedText.Render(truncateStr(a.modal.Subtitle, w-6)))
	}
	b.WriteString("\n\n")

	if a.modal.Kind == ModalHelp {
		lines := []string{
			"Global:  1 Tasks | 2 Team | 3 System | n New Task | g Repos | Ctrl+K Commands | r Refresh | q Quit",
			"Mouse:   Click tasks in Left Rail, stage buttons, view tabs, and scroll viewports naturally",
			"",
			"[1] Tasks:  Tab cycle focus (Rail / Main / Detail) | Enter act on focused item",
			"            i/a Chat | s Spec & Tasks | f Files & Checks | m Stage Transition | Esc/Ctrl+X Cancel agent",
			"            Spec & Tasks: Space/Enter toggle item | + Add task item | v Validate spec",
			"            Files & Checks: t Run checks | c Commit | Enter run selected check / inspect diff",
			"[2] Team:   [/] Queue / Search / Remote Specs | / search | z zone | f filter | A approve | X reject",
			"[3] System: [/] Worktrees / Checks / Admissions / Events / Audit / Sources | p phase | D remove",
		}
		b.WriteString(strings.Join(lines, "\n"))
		b.WriteString("\n\n")
		b.WriteString(a.theme.MutedText.Render("Press Esc or ? to close"))
		return a.theme.ModalBox.Width(w).Render(b.String())
	}

	if a.modal.Form != nil {
		b.WriteString(a.modal.Form.View())
	}
	b.WriteString("\n")
	b.WriteString(a.theme.MutedText.Render("Enter confirm/next | Esc cancel"))
	return a.theme.ModalBox.Width(w).Render(b.String())
}
