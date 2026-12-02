package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

const (
	taskViewChat        = 0
	taskViewSpecTasks   = 1
	taskViewFilesChecks = 2
)

var taskViewNames = []string{"Chat", "Spec & Tasks", "Files & Checks"}

type stageAction struct {
	ID      string
	Label   string
	Primary bool
	Run     func(*App) tea.Cmd
}

type specRowKind int

const (
	specRowTask specRowKind = iota
	specRowDoc
	specRowLinkedDoc
)

type specListRow struct {
	Kind      specRowKind
	Label     string
	TaskIndex int
	Checked   bool
	DocPath   string // absolute path
	RelLabel  string
}

type fileCheckKind int

const (
	fileCheckGitFile fileCheckKind = iota
	fileCheckStep
)

type fileCheckRow struct {
	Kind      fileCheckKind
	Label     string
	FilePath  string
	StepIndex int
}

// buildSpecRows builds the unified navigable list for the Spec & Tasks view
// (interactive tasks.md checklist + OpenSpec documents + linked analytics/arch doc).
func (a *App) buildSpecRows() []specListRow {
	var rows []specListRow
	ch := a.activeLocalChange()
	if ch != nil {
		for i, t := range ch.Tasks {
			box := "[ ]"
			if t.Checked {
				box = "[x]"
			}
			rows = append(rows, specListRow{
				Kind:      specRowTask,
				Label:     fmt.Sprintf("%s %s", box, t.Text),
				TaskIndex: i,
				Checked:   t.Checked,
				DocPath:   filepath.Join(ch.Dir, "tasks.md"),
				RelLabel:  "tasks.md",
			})
		}
		for _, rel := range ch.Files {
			rows = append(rows, specListRow{
				Kind:     specRowDoc,
				Label:    rel,
				DocPath:  filepath.Join(ch.Dir, filepath.FromSlash(rel)),
				RelLabel: rel,
			})
		}
	}
	if task := a.activeWorkspaceTask(); task != nil && task.Session != nil {
		if task.Session.TaskRepoPath != "" && task.Session.TaskDocPath != "" && !samePath(task.Session.TaskRepoPath, task.WorkDir) {
			absLinked := filepath.Join(task.Session.TaskRepoPath, filepath.FromSlash(task.Session.TaskDocPath))
			if _, err := os.Stat(absLinked); err == nil {
				rows = append(rows, specListRow{
					Kind:     specRowLinkedDoc,
					Label:    fmt.Sprintf("linked:%s (%s)", filepath.Base(task.Session.TaskDocPath), task.Session.TaskRepoRole),
					DocPath:  absLinked,
					RelLabel: fmt.Sprintf("%s:%s", task.Session.TaskRepoName, task.Session.TaskDocPath),
				})
			}
		}
	}
	return rows
}

// buildFileCheckRows builds the unified navigable list for the Files & Checks view.
func (a *App) buildFileCheckRows() []fileCheckRow {
	var rows []fileCheckRow
	for _, f := range a.gitFiles {
		rows = append(rows, fileCheckRow{
			Kind:     fileCheckGitFile,
			Label:    fmt.Sprintf("%-2s %s", f.Code, f.Path),
			FilePath: f.Path,
		})
	}
	if a.checksPlan != nil {
		for i, st := range a.checksPlan.Steps {
			status := "IDLE"
			for _, res := range a.lastChecksRun {
				if res.Name == st.Name {
					if res.Passed {
						status = fmt.Sprintf("PASS %dms", res.DurationMS)
					} else {
						status = fmt.Sprintf("FAIL(%d)", res.ExitCode)
					}
				}
			}
			rows = append(rows, fileCheckRow{
				Kind:      fileCheckStep,
				Label:     fmt.Sprintf("[%s] %s", status, st.Name),
				StepIndex: i,
			})
		}
	}
	return rows
}

func (a *App) activeTaskStage() ctxclient.TaskStage {
	task := a.activeWorkspaceTask()
	role := ctxclient.RepoRoleCode
	phase := contracts.PhaseSpec
	dirty := len(a.gitFiles)
	if task != nil {
		role = task.RepoRole
		phase = task.Phase
		if dirty == 0 {
			dirty = task.DirtyCount
		}
	} else if wt := a.findWorktree(a.activeWorktree); wt != nil && wt.Session != nil && wt.Session.Phase != "" {
		phase = wt.Session.Phase
	}
	checksPassed := len(a.lastChecksRun) > 0 && a.lastChecksOK
	return ctxclient.ComputeTaskStage(role, phase, a.activeLocalChange(), dirty, checksPassed)
}

func (a *App) stageActionsForActiveTask() []stageAction {
	task := a.activeWorkspaceTask()
	stage := a.activeTaskStage()
	ch := a.activeLocalChange()

	var actions []stageAction
	if task != nil && task.Drifted {
		actions = append(actions, stageAction{
			ID:      "sync_drift",
			Label:   "Sync Drift",
			Primary: true,
			Run: func(app *App) tea.Cmd {
				return app.cmdSyncWorktreeContext(app.activeWorktree, "")
			},
		})
	}

	if task != nil && (task.RepoRole == ctxclient.RepoRoleAnalytics || task.RepoRole == ctxclient.RepoRoleArchitecture) {
		tCopy := *task
		actions = append(actions, stageAction{
			ID:      "start_dev",
			Label:   "Start Development",
			Primary: len(actions) == 0,
			Run: func(app *App) tea.Cmd {
				return app.openTransitionToCodeModal(tCopy)
			},
		})
		return actions
	}

	switch stage {
	case ctxclient.StageTask, ctxclient.StageSpec:
		changeName := ""
		if ch != nil {
			changeName = ch.Name
		}
		actions = append(actions, stageAction{
			ID:      "move_implement",
			Label:   "Move to Implement",
			Primary: len(actions) == 0,
			Run: func(app *App) tea.Cmd {
				return app.cmdTransitionToImplement(ctxclient.TransitionTaskOptions{
					SourceDir:     app.activeWorktree,
					ChangeName:    changeName,
					TargetPhase:   contracts.PhaseImplement,
					ValidateFirst: true,
				})
			},
		})
	case ctxclient.StageImpl:
		actions = append(actions, stageAction{
			ID:      "run_checks",
			Label:   "Run Checks",
			Primary: len(actions) == 0,
			Run: func(app *App) tea.Cmd {
				app.setTaskView(taskViewFilesChecks)
				return app.cmdRunChecks(-1)
			},
		})
		if len(a.gitFiles) > 0 {
			actions = append(actions, stageAction{
				ID:    "commit",
				Label: "Commit",
				Run: func(app *App) tea.Cmd {
					return app.openGitCommitModal()
				},
			})
		}
	case ctxclient.StageVerify:
		actions = append(actions, stageAction{
			ID:      "run_checks",
			Label:   "Run Checks",
			Primary: len(a.gitFiles) == 0 && len(actions) == 0,
			Run: func(app *App) tea.Cmd {
				app.setTaskView(taskViewFilesChecks)
				return app.cmdRunChecks(-1)
			},
		})
		if len(a.gitFiles) > 0 {
			actions = append(actions, stageAction{
				ID:      "commit",
				Label:   "Commit",
				Primary: len(actions) == 1 && !actions[0].Primary,
				Run: func(app *App) tea.Cmd {
					return app.openGitCommitModal()
				},
			})
		}
		if ch != nil && len(a.gitFiles) == 0 && a.lastChecksOK {
			name := ch.Name
			actions = append(actions, stageAction{
				ID:    "archive",
				Label: "Archive",
				Run: func(app *App) tea.Cmd {
					return app.openArchiveSpecModal(name)
				},
			})
		}
	case ctxclient.StageDone:
		if ch != nil {
			name := ch.Name
			actions = append(actions, stageAction{
				ID:      "archive",
				Label:   "Archive",
				Primary: len(actions) == 0,
				Run: func(app *App) tea.Cmd {
					return app.openArchiveSpecModal(name)
				},
			})
		}
	}
	return actions
}

func (a *App) triggerPrimaryStageTransition() tea.Cmd {
	actions := a.stageActionsForActiveTask()
	for _, act := range actions {
		if act.Primary && act.Run != nil {
			return act.Run(a)
		}
	}
	if len(actions) > 0 && actions[0].Run != nil {
		return actions[0].Run(a)
	}
	return nil
}

func (a *App) setTaskView(view int) {
	if view < 0 || view >= len(taskViewNames) {
		return
	}
	a.taskView = view
	if view == taskViewChat {
		a.syncChatViewport(false)
	} else {
		a.chatInput.Blur()
		a.syncDetailContent()
	}
}

func (a *App) focusChatComposer() tea.Cmd {
	a.tab = TabWork
	a.taskView = taskViewChat
	a.focus = focusMain
	return a.chatInput.Focus()
}

func (a *App) handleWorkKey(km tea.KeyPressMsg) tea.Cmd {
	// Predictable focus-aware navigation on the Tasks workspace (NO `[` / `]` sub-tabs).
	switch {
	case key.Matches(km, a.keys.ViewChat):
		return a.focusChatComposer()
	case key.Matches(km, a.keys.ViewSpec):
		a.setTaskView(taskViewSpecTasks)
		a.focus = focusMain
		return nil
	case key.Matches(km, a.keys.ViewFiles):
		a.setTaskView(taskViewFilesChecks)
		a.focus = focusMain
		return nil
	case key.Matches(km, a.keys.Transition):
		return a.triggerPrimaryStageTransition()
	case key.Matches(km, a.keys.AddTask):
		if a.taskView == taskViewSpecTasks {
			return a.openAddTaskItemModal()
		}
	case key.Matches(km, a.keys.Commit):
		return a.openGitCommitModal()
	case key.Matches(km, a.keys.RunChecks):
		a.setTaskView(taskViewFilesChecks)
		return a.cmdRunChecks(-1)
	case key.Matches(km, a.keys.Validate):
		target := ""
		if ch := a.activeLocalChange(); ch != nil {
			target = ch.Name
		}
		a.setTaskView(taskViewSpecTasks)
		return a.cmdValidateOpenSpec(target)
	}

	// Left Rail focus: arrow keys move across active tasks, Enter activates selected task cleanly.
	if a.focus == focusLeftRail {
		switch {
		case key.Matches(km, a.keys.Up):
			if a.workspaceTaskCursor > 0 {
				a.workspaceTaskCursor--
			}
			return nil
		case key.Matches(km, a.keys.Down):
			if a.workspaceTaskCursor < len(a.workspaceTasks)-1 {
				a.workspaceTaskCursor++
			}
			return nil
		case key.Matches(km, a.keys.Select):
			if len(a.workspaceTasks) > 0 {
				idx := clampIdx(a.workspaceTaskCursor, len(a.workspaceTasks))
				cmd := a.activateWorkspaceTaskByIndex(idx)
				if a.taskView == taskViewChat {
					a.focus = focusMain
					return tea.Batch(cmd, a.chatInput.Focus())
				}
				a.focus = focusMain
				return cmd
			}
			return nil
		}
		return nil
	}

	// Main workspace focus: predictable Enter & Up/Down per single-level view.
	switch a.taskView {
	case taskViewChat:
		switch {
		case key.Matches(km, a.keys.Select):
			return a.focusChatComposer()
		case key.Matches(km, a.keys.Up), key.Matches(km, a.keys.Down):
			var cmd tea.Cmd
			a.chatVP, cmd = a.chatVP.Update(km)
			return cmd
		}

	case taskViewSpecTasks:
		rows := a.buildSpecRows()
		switch {
		case key.Matches(km, a.keys.Up):
			if a.specListCursor > 0 {
				a.specListCursor--
				a.syncDetailContent()
			}
			return nil
		case key.Matches(km, a.keys.Down):
			if a.specListCursor < len(rows)-1 {
				a.specListCursor++
				a.syncDetailContent()
			}
			return nil
		case key.Matches(km, a.keys.Space), key.Matches(km, a.keys.Select):
			if len(rows) == 0 {
				return nil
			}
			row := rows[clampIdx(a.specListCursor, len(rows))]
			if row.Kind == specRowTask {
				return a.cmdToggleTask(row.DocPath, row.TaskIndex)
			}
			a.focus = focusDetail
			a.syncDetailContent()
			return nil
		}

	case taskViewFilesChecks:
		rows := a.buildFileCheckRows()
		switch {
		case key.Matches(km, a.keys.Up):
			if a.fileCheckCursor > 0 {
				a.fileCheckCursor--
				return a.onFileCheckCursorChanged()
			}
			return nil
		case key.Matches(km, a.keys.Down):
			if a.fileCheckCursor < len(rows)-1 {
				a.fileCheckCursor++
				return a.onFileCheckCursorChanged()
			}
			return nil
		case key.Matches(km, a.keys.Select):
			if len(rows) == 0 {
				return nil
			}
			row := rows[clampIdx(a.fileCheckCursor, len(rows))]
			if row.Kind == fileCheckStep {
				return a.cmdRunChecks(row.StepIndex)
			}
			a.focus = focusDetail
			return a.cmdLoadGitDiff(row.FilePath)
		}
	}
	return nil
}

func (a *App) onFileCheckCursorChanged() tea.Cmd {
	rows := a.buildFileCheckRows()
	if len(rows) == 0 {
		a.syncDetailContent()
		return nil
	}
	row := rows[clampIdx(a.fileCheckCursor, len(rows))]
	if row.Kind == fileCheckGitFile {
		return a.cmdLoadGitDiff(row.FilePath)
	}
	a.syncDetailContent()
	return nil
}

func (a *App) leftRailWidth() int {
	return max(26, min(42, (a.width*32)/100))
}

func (a *App) renderWorkTab(bodyY, bodyH int) string {
	leftW := a.leftRailWidth()
	rightX := leftW + 1
	rightW := max(30, a.width-leftW-1)
	h := max(6, bodyH)

	leftPane := a.renderTasksLeftRail(bodyY, leftW, h)
	dividerLines := make([]string, h)
	for i := range dividerLines {
		dividerLines[i] = "|"
	}
	divider := a.theme.Divider.Render(strings.Join(dividerLines, "\n"))
	rightPane := a.renderTaskRightWorkspace(rightX, bodyY, rightW, h)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, divider, rightPane)
}

func (a *App) renderTasksLeftRail(bodyY, leftW, h int) string {
	innerW := max(18, leftW-3)
	repoCount := len(a.effectiveManagedRepos())
	header := a.theme.SectionTitle.Render(fmt.Sprintf("Tasks (%d)", len(a.workspaceTasks))) +
		"  " + a.theme.MutedText.Render(fmt.Sprintf("%d repo(s)", repoCount))

	var body string
	if len(a.workspaceTasks) == 0 {
		body = a.theme.MutedText.Render("No tasks discovered yet.\nClick [+ New Task] or press n.")
	} else {
		maxCards := max(1, (h-2)/2)
		start := 0
		if a.workspaceTaskCursor >= maxCards {
			start = a.workspaceTaskCursor - maxCards + 1
		}
		end := min(len(a.workspaceTasks), start+maxCards)
		var cards []string
		for i := start; i < end; i++ {
			item := a.workspaceTasks[i]
			slot := i - start
			y1 := bodyY + 2 + slot*2
			y2 := y1 + 1
			idx := i
			a.addRegion("rail-task:"+item.ID, 0, y1, leftW-1, y2, func(app *App) tea.Cmd {
				cmd := app.activateWorkspaceTaskByIndex(idx)
				app.focus = focusMain
				if app.taskView == taskViewChat {
					return tea.Batch(cmd, app.chatInput.Focus())
				}
				return cmd
			})
			cards = append(cards, a.renderTaskCard(item, i == a.workspaceTaskCursor, innerW))
		}
		body = strings.Join(cards, "\n")
	}

	return a.paneStyle(a.focus == focusLeftRail).Width(leftW).Height(h).
		Render(header + "\n\n" + body)
}

func (a *App) renderTaskCard(item ctxclient.WorkspaceTaskItem, selected bool, innerW int) string {
	marker := " "
	if a.isTaskRunning(item.WorkDir) {
		marker = a.spinner.View()
	} else if a.isTaskActive(item) {
		marker = "*"
	}

	stageBadge := a.renderStagePill(item.Stage)
	stageW := lipgloss.Width(stageBadge)
	titleAvail := max(8, innerW-stageW-4)
	titleText := truncateStr(item.Title, titleAvail)
	line1 := fmt.Sprintf("%s %-*s %s", marker, titleAvail, titleText, stageBadge)

	roleTag := a.renderRoleTag(item.RepoRole)
	var metaParts []string
	if item.TaskKey != "" && item.TaskKey != item.Slug {
		metaParts = append(metaParts, a.theme.BadgeInfo.Render(item.TaskKey))
	} else if item.TaskKey != "" {
		metaParts = append(metaParts, a.theme.MutedText.Render(item.TaskKey))
	}
	metaParts = append(metaParts, roleTag, a.theme.MutedText.Render(truncateStr(item.RepoName, 14)))
	if item.TotalTasks > 0 {
		metaParts = append(metaParts, a.theme.MutedText.Render(fmt.Sprintf("%d/%d", item.DoneTasks, item.TotalTasks)))
	}
	if item.DirtyCount > 0 {
		metaParts = append(metaParts, a.theme.BadgeWarn.Render(fmt.Sprintf("%dm", item.DirtyCount)))
	}
	if item.Drifted {
		metaParts = append(metaParts, a.theme.BadgeDanger.Render("DRIFT"))
	}
	line2 := "  " + strings.Join(metaParts, " ")

	if selected {
		return a.theme.SelectedRow.Width(innerW).Render(line1) + "\n" +
			a.theme.SelectedRow.Width(innerW).Render(line2)
	}
	return a.theme.Row.Render(line1) + "\n" + line2
}

func (a *App) renderStagePill(stage ctxclient.TaskStage) string {
	switch stage {
	case ctxclient.StageTask:
		return a.theme.BadgeMuted.Render("TASK")
	case ctxclient.StageSpec:
		return a.theme.BadgeInfo.Render("SPEC")
	case ctxclient.StageImpl:
		return a.theme.BadgeWarn.Render("IMPL")
	case ctxclient.StageVerify:
		return a.theme.BadgeInfo.Render("VERIFY")
	case ctxclient.StageDone:
		return a.theme.BadgeOK.Render("DONE")
	default:
		return a.theme.BadgeMuted.Render(string(stage))
	}
}

func (a *App) renderRoleTag(role string) string {
	switch role {
	case ctxclient.RepoRoleAnalytics:
		return a.theme.RoleAnalytics.Render("analytics")
	case ctxclient.RepoRoleArchitecture:
		return a.theme.RoleArch.Render("arch")
	default:
		return a.theme.RoleCode.Render("code")
	}
}

func (a *App) renderTaskRightWorkspace(rightX, bodyY, rightW, h int) string {
	innerW := max(26, rightW-2)

	// Row 0 (Y = bodyY): Explicit 5-stage pipeline bar.
	stageLine := a.renderStagePipelineLine(innerW)

	// Row 1 (Y = bodyY + 1): Linked task summary + clickable transition buttons.
	actionLine := a.renderStageActionLine(rightX+1, bodyY+1, innerW)

	// Row 2 (Y = bodyY + 2): Single-level view switcher (Chat | Spec & Tasks | Files & Checks) + view actions.
	viewTabLine := a.renderTaskViewSwitcherLine(rightX+1, bodyY+2, innerW)

	// Row 3 (Y = bodyY + 3): Horizontal divider.
	divLine := a.theme.Divider.Render(strings.Repeat("-", innerW))

	// Rows 4..h-1 (Y = bodyY + 4): Active view content.
	viewY := bodyY + 4
	viewH := max(4, h-4)
	var viewBody string
	switch a.taskView {
	case taskViewChat:
		viewBody = a.renderChatWorkspaceView(rightX+1, viewY, innerW, viewH)
	case taskViewSpecTasks:
		viewBody = a.renderSpecTasksWorkspaceView(rightX+1, viewY, innerW, viewH)
	case taskViewFilesChecks:
		viewBody = a.renderFilesChecksWorkspaceView(rightX+1, viewY, innerW, viewH)
	}

	content := strings.Join([]string{stageLine, actionLine, viewTabLine, divLine, viewBody}, "\n")
	return lipgloss.NewStyle().Padding(0, 1).Width(rightW).Height(h).Render(content)
}

func (a *App) renderStagePipelineLine(width int) string {
	curStage := a.activeTaskStage()
	stages := []struct {
		stage ctxclient.TaskStage
		label string
	}{
		{ctxclient.StageTask, "1. Task"},
		{ctxclient.StageSpec, "2. Spec"},
		{ctxclient.StageImpl, "3. Implement"},
		{ctxclient.StageVerify, "4. Verify"},
		{ctxclient.StageDone, "5. Done"},
	}
	curIdx := 0
	for i, s := range stages {
		if s.stage == curStage {
			curIdx = i
			break
		}
	}
	parts := make([]string, 0, len(stages))
	for i, s := range stages {
		switch {
		case i == curIdx:
			parts = append(parts, a.theme.StageActive.Render(s.label))
		case i < curIdx:
			parts = append(parts, a.theme.StageDone.Render(s.label))
		default:
			parts = append(parts, a.theme.StagePending.Render(s.label))
		}
	}
	arrow := a.theme.MutedText.Render(" -> ")
	return strings.Join(parts, arrow)
}

func (a *App) renderStageActionLine(startX, y, width int) string {
	task := a.activeWorkspaceTask()
	var metaParts []string
	if task != nil {
		if task.TaskKey != "" {
			metaParts = append(metaParts, a.theme.BadgeInfo.Render(task.TaskKey))
		}
		metaParts = append(metaParts, a.renderRoleTag(task.RepoRole))
		metaParts = append(metaParts, a.theme.MutedText.Render(truncateStr(task.RepoName, 16)))
		if task.Branch != "" && task.Branch != "HEAD" {
			metaParts = append(metaParts, a.theme.MutedText.Render(truncateStr(task.Branch, 20)))
		}
	} else {
		metaParts = append(metaParts, a.theme.MutedText.Render(filepath.Base(a.activeWorktree)))
	}
	left := strings.Join(metaParts, " ")

	actions := a.stageActionsForActiveTask()
	var btnStrings []string
	curX := startX + lipgloss.Width(left) + 2
	for _, act := range actions {
		style := a.theme.ButtonSubtle
		if act.Primary {
			style = a.theme.ButtonPrimary
		}
		rendered := style.Render(act.Label)
		w := lipgloss.Width(rendered)
		runFn := act.Run
		a.addRegion("stage-action:"+act.ID, curX, y, curX+w-1, y, runFn)
		btnStrings = append(btnStrings, rendered)
		curX += w + 1
	}
	if len(btnStrings) == 0 {
		return left
	}
	return left + "  " + strings.Join(btnStrings, " ")
}

func (a *App) renderTaskViewSwitcherLine(startX, y, width int) string {
	tabIDs := []string{"chat", "spec", "files"}
	curX := startX
	var tabs []string
	for i, name := range taskViewNames {
		var rendered string
		if i == a.taskView {
			rendered = a.theme.TabActive.Render(name)
		} else {
			rendered = a.theme.TabInactive.Render(name)
		}
		w := lipgloss.Width(rendered)
		viewIdx := i
		a.addRegion("view-tab:"+tabIDs[i], curX, y, curX+w-1, y, func(app *App) tea.Cmd {
			app.setTaskView(viewIdx)
			app.focus = focusMain
			if viewIdx == taskViewChat {
				return app.chatInput.Focus()
			}
			return nil
		})
		tabs = append(tabs, rendered)
		curX += w + 1
	}
	left := strings.Join(tabs, " ")

	// Contextual view actions on the same bar.
	curX += 1
	var extras []string
	switch a.taskView {
	case taskViewChat:
		agentBtn := a.theme.ButtonSubtle.Render("Agent: " + a.defaultAgent())
		aw := lipgloss.Width(agentBtn)
		a.addRegion("chat-agent", curX, y, curX+aw-1, y, func(app *App) tea.Cmd {
			return app.openDefaultAgentModal()
		})
		extras = append(extras, agentBtn)
		curX += aw + 1

		if st := a.activeChatState(); st != nil && st.Running {
			cancelBtn := a.theme.BadgeDanger.Render("[Cancel]")
			cw := lipgloss.Width(cancelBtn)
			a.addRegion("chat-cancel", curX, y, curX+cw-1, y, func(app *App) tea.Cmd {
				app.cancelActiveChatTurn()
				return nil
			})
			extras = append(extras, cancelBtn)
		}

	case taskViewSpecTasks:
		addBtn := a.theme.ButtonSubtle.Render("+ Add Task Item")
		aw := lipgloss.Width(addBtn)
		a.addRegion("spec-add-item", curX, y, curX+aw-1, y, func(app *App) tea.Cmd {
			return app.openAddTaskItemModal()
		})
		extras = append(extras, addBtn)
		curX += aw + 1

		valBtn := a.theme.ButtonSubtle.Render("Validate")
		vw := lipgloss.Width(valBtn)
		a.addRegion("spec-validate", curX, y, curX+vw-1, y, func(app *App) tea.Cmd {
			target := ""
			if ch := app.activeLocalChange(); ch != nil {
				target = ch.Name
			}
			return app.cmdValidateOpenSpec(target)
		})
		extras = append(extras, valBtn)

	case taskViewFilesChecks:
		chkBtn := a.theme.ButtonSubtle.Render("Run Checks")
		cw := lipgloss.Width(chkBtn)
		a.addRegion("files-run-checks", curX, y, curX+cw-1, y, func(app *App) tea.Cmd {
			return app.cmdRunChecks(-1)
		})
		extras = append(extras, chkBtn)
		curX += cw + 1

		comBtn := a.theme.ButtonSubtle.Render("Commit")
		cmw := lipgloss.Width(comBtn)
		a.addRegion("files-commit", curX, y, curX+cmw-1, y, func(app *App) tea.Cmd {
			return app.openGitCommitModal()
		})
		extras = append(extras, comBtn)
		curX += cmw + 1

		mrgBtn := a.theme.ButtonSubtle.Render("Merge Preview")
		mw := lipgloss.Width(mrgBtn)
		a.addRegion("files-merge", curX, y, curX+mw-1, y, func(app *App) tea.Cmd {
			return app.cmdMergeTreeCheck("")
		})
		extras = append(extras, mrgBtn)
	}

	if len(extras) == 0 {
		return left
	}
	return left + "  " + strings.Join(extras, " ")
}

func (a *App) renderChatWorkspaceView(startX, viewY, width, viewH int) string {
	vpH := max(3, viewH-3)
	a.chatVP.SetWidth(width)
	a.chatVP.SetHeight(vpH)

	// Clicking inside chat transcript focuses viewport for scrolling.
	a.addRegion("chat-transcript", startX, viewY, startX+width-1, viewY+vpH-1, func(app *App) tea.Cmd {
		app.chatInput.Blur()
		app.focus = focusDetail
		return nil
	})

	div := a.theme.Divider.Render(strings.Repeat("-", width))

	st := a.activeChatState()
	sendLabel := "Send"
	if st != nil && st.Running {
		sendLabel = "Running"
	}
	sendBtn := a.theme.ButtonPrimary.Render(sendLabel)
	sendW := lipgloss.Width(sendBtn)

	promptPrefix := "> "
	if a.focus == focusMain {
		promptPrefix = a.theme.NextStepKey.Render("> ")
	}
	inputW := max(14, width-sendW-4)
	a.chatInput.SetWidth(inputW)
	composerLine := promptPrefix + a.chatInput.View() + " " + sendBtn

	composerY := viewY + vpH + 1
	sendX := startX + width - sendW
	a.addRegion("chat-composer", startX, composerY, max(startX, sendX-1), composerY, func(app *App) tea.Cmd {
		return app.focusChatComposer()
	})
	a.addRegion("chat-send", sendX, composerY, startX+width-1, composerY, func(app *App) tea.Cmd {
		return app.submitChatPrompt(app.chatInput.Value())
	})

	statusMeta := ""
	if st != nil {
		var parts []string
		if st.ConversationID != "" {
			parts = append(parts, "conv:"+shortID(st.ConversationID))
		}
		if st.Running {
			parts = append(parts, st.StatusText+" (Esc/Ctrl+X cancel)")
		} else {
			parts = append(parts, "Enter send | Esc rail")
		}
		statusMeta = a.theme.MutedText.Render(strings.Join(parts, "  "))
	}

	return strings.Join([]string{a.chatVP.View(), div, composerLine, statusMeta}, "\n")
}

func (a *App) renderSpecTasksWorkspaceView(startX, viewY, width, viewH int) string {
	rows := a.buildSpecRows()
	ch := a.activeLocalChange()

	var header string
	if ch == nil {
		header = a.theme.MutedText.Render("No active OpenSpec change. Press n to create a task.")
	} else {
		ratio := 0.0
		if ch.TotalTasks > 0 {
			ratio = float64(ch.DoneTasks) / float64(ch.TotalTasks)
		}
		a.progress.SetWidth(max(12, min(24, width/3)))
		bar := a.progress.ViewAs(ratio)
		valBadge := a.theme.BadgeOK.Render("valid")
		if len(ch.Issues) > 0 {
			valBadge = a.theme.BadgeDanger.Render(fmt.Sprintf("%d issue(s)", len(ch.Issues)))
		}
		header = fmt.Sprintf("%s  %d/%d  %s\n%s",
			a.theme.SectionTitle.Render(ch.Name),
			ch.DoneTasks, ch.TotalTasks, valBadge, bar)
	}

	listW := max(22, (width*42)/100)
	if width < 64 {
		listW = width
	}
	maxListRows := max(2, viewH-4)
	if width < 64 {
		maxListRows = max(2, (viewH/2)-3)
	}

	var listBody string
	if len(rows) == 0 {
		listBody = a.theme.MutedText.Render("No checklist items or spec docs yet.\nClick [+ Add Task Item] or press +.")
	} else {
		start := 0
		if a.specListCursor >= maxListRows {
			start = a.specListCursor - maxListRows + 1
		}
		end := min(len(rows), start+maxListRows)
		var renderedRows []string
		for i := start; i < end; i++ {
			r := rows[i]
			rowY := viewY + 3 + (i - start)
			idx := i
			a.addRegion(fmt.Sprintf("spec-row:%d", i), startX, rowY, startX+listW-1, rowY, func(app *App) tea.Cmd {
				app.specListCursor = idx
				app.focus = focusMain
				curRows := app.buildSpecRows()
				if idx < len(curRows) && curRows[idx].Kind == specRowTask {
					return app.cmdToggleTask(curRows[idx].DocPath, curRows[idx].TaskIndex)
				}
				app.syncDetailContent()
				return nil
			})
			prefix := "  "
			if i == a.specListCursor {
				prefix = "| "
			}
			line := truncateStr(r.Label, max(12, listW-5))
			if i == a.specListCursor {
				renderedRows = append(renderedRows, a.theme.SelectedRow.Render(prefix+line))
			} else {
				renderedRows = append(renderedRows, a.theme.Row.Render(prefix+line))
			}
		}
		listBody = strings.Join(renderedRows, "\n")
	}

	detailTitle := "Document Preview"
	if len(rows) > 0 {
		sel := rows[clampIdx(a.specListCursor, len(rows))]
		if sel.RelLabel != "" {
			detailTitle = sel.RelLabel
		}
	}

	return a.renderInnerSplit(startX, viewY, width, viewH, header+"\n\n"+listBody, a.theme.SectionTitle.Render(detailTitle))
}

func (a *App) renderFilesChecksWorkspaceView(startX, viewY, width, viewH int) string {
	rows := a.buildFileCheckRows()
	statusText := fmt.Sprintf("Files (%d)", len(a.gitFiles))
	if a.checksRunning {
		statusText += "  " + a.spinner.View() + " checks..."
	} else if len(a.lastChecksRun) > 0 {
		if a.lastChecksOK {
			statusText += "  " + a.theme.BadgeOK.Render("CHECKS PASS")
		} else {
			statusText += "  " + a.theme.BadgeDanger.Render("CHECKS FAIL")
		}
	}
	header := a.theme.SectionTitle.Render(statusText)

	listW := max(22, (width*42)/100)
	if width < 64 {
		listW = width
	}
	maxListRows := max(2, viewH-3)
	if width < 64 {
		maxListRows = max(2, (viewH/2)-2)
	}

	var listBody string
	if len(rows) == 0 {
		listBody = a.theme.BadgeOK.Render("Working tree clean") + "\n" +
			a.theme.MutedText.Render("No changed files or .harness/checks.json steps.")
	} else {
		start := 0
		if a.fileCheckCursor >= maxListRows {
			start = a.fileCheckCursor - maxListRows + 1
		}
		end := min(len(rows), start+maxListRows)
		var renderedRows []string
		for i := start; i < end; i++ {
			r := rows[i]
			rowY := viewY + 2 + (i - start)
			idx := i
			a.addRegion(fmt.Sprintf("filecheck-row:%d", i), startX, rowY, startX+listW-1, rowY, func(app *App) tea.Cmd {
				app.fileCheckCursor = idx
				app.focus = focusMain
				curRows := app.buildFileCheckRows()
				if idx < len(curRows) {
					if curRows[idx].Kind == fileCheckStep {
						return app.cmdRunChecks(curRows[idx].StepIndex)
					}
					return app.cmdLoadGitDiff(curRows[idx].FilePath)
				}
				return nil
			})
			prefix := "  "
			if i == a.fileCheckCursor {
				prefix = "| "
			}
			line := truncateStr(r.Label, max(12, listW-5))
			if i == a.fileCheckCursor {
				renderedRows = append(renderedRows, a.theme.SelectedRow.Render(prefix+line))
			} else {
				renderedRows = append(renderedRows, a.theme.Row.Render(prefix+line))
			}
		}
		listBody = strings.Join(renderedRows, "\n")
	}

	return a.renderInnerSplit(startX, viewY, width, viewH, header+"\n\n"+listBody, a.theme.SectionTitle.Render("Diff & Check Output"))
}

func (a *App) renderInnerSplit(startX, viewY, width, viewH int, leftContent, rightHeader string) string {
	if width >= 64 {
		leftW := max(22, (width*42)/100)
		rightW := max(20, width-leftW-1)
		a.detailVP.SetWidth(max(16, rightW-3))
		a.detailVP.SetHeight(max(3, viewH-2))

		a.addRegion("detail-viewport", startX+leftW+1, viewY, startX+width-1, viewY+viewH-1, func(app *App) tea.Cmd {
			app.focus = focusDetail
			return nil
		})

		leftPane := a.paneStyle(a.focus == focusMain).Width(leftW).Height(viewH).Render(leftContent)
		divLines := make([]string, viewH)
		for i := range divLines {
			divLines[i] = "|"
		}
		div := a.theme.Divider.Render(strings.Join(divLines, "\n"))
		rightPane := a.paneStyle(a.focus == focusDetail).Width(rightW).Height(viewH).
			Render(rightHeader + "\n\n" + a.detailVP.View())
		return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, div, rightPane)
	}

	topH := max(3, viewH/2)
	botH := max(3, viewH-topH-1)
	a.detailVP.SetWidth(max(16, width-3))
	a.detailVP.SetHeight(max(2, botH-2))

	topPane := a.paneStyle(a.focus == focusMain).Width(width).Height(topH).Render(leftContent)
	hDiv := a.theme.Divider.Render(strings.Repeat("-", max(10, width)))
	botPane := a.paneStyle(a.focus == focusDetail).Width(width).Height(botH).
		Render(rightHeader + "\n\n" + a.detailVP.View())
	return lipgloss.JoinVertical(lipgloss.Left, topPane, hDiv, botPane)
}

func (a *App) workDetailContent() string {
	w := a.detailWidth()
	switch a.taskView {
	case taskViewFilesChecks:
		var b strings.Builder
		rows := a.buildFileCheckRows()
		if len(rows) > 0 {
			sel := rows[clampIdx(a.fileCheckCursor, len(rows))]
			if sel.Kind == fileCheckStep && len(a.lastChecksRun) > 0 {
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
			}
		}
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
		if strings.TrimSpace(a.gitDiffText) != "" {
			b.WriteString(a.colorizeDiff(a.gitDiffText))
			return b.String()
		}
		if len(a.lastChecksRun) > 0 {
			for _, r := range a.lastChecksRun {
				state := "PASS"
				if !r.Passed {
					state = "FAIL"
				}
				fmt.Fprintf(&b, "=== %s [%s] exit=%d (%dms) ===\n", r.Name, state, r.ExitCode, r.DurationMS)
				if r.Output != "" {
					b.WriteString(r.Output + "\n")
				}
			}
			return b.String()
		}
		b.WriteString(a.theme.MutedText.Render("Select a changed file to inspect native git diff, or run checks (t)."))
		return b.String()

	case taskViewSpecTasks:
		var b strings.Builder
		if a.localValidation != "" {
			b.WriteString(a.theme.SectionTitle.Render("Validation") + "\n")
			b.WriteString(a.localValidation + "\n")
			b.WriteString(strings.Repeat("-", min(60, w)) + "\n")
		}
		rows := a.buildSpecRows()
		if len(rows) > 0 {
			sel := rows[clampIdx(a.specListCursor, len(rows))]
			if raw, err := os.ReadFile(sel.DocPath); err == nil && len(raw) > 0 {
				b.WriteString(a.md.Render(string(raw), w))
				return b.String()
			}
		}
		if raw, err := os.ReadFile(filepath.Join(a.activeWorktree, ".context", "brief.md")); err == nil && len(raw) > 0 {
			b.WriteString(a.md.Render(string(raw), w))
			return b.String()
		}
		b.WriteString(a.theme.MutedText.Render("Press n to create a new task with OpenSpec documents."))
		return b.String()

	default:
		return ""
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
