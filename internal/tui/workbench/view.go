package workbench

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type control struct {
	id       string
	label    string
	group    string
	selected bool
	disabled bool
	raw      bool
	run      func() tea.Cmd
}

type viewRow struct {
	toolbar  bool
	text     string
	style    string
	controls []control
}

type pane struct {
	width  int
	head   []viewRow
	body   []viewRow
	scroll *int
}

type sceneLayout struct {
	header []viewRow
	panes  []pane
	notice string
	footer string
}

type hitBox struct {
	ctrl control
	x    int
	end  int
	y    int
}

func (l sceneLayout) allControls() []control {
	var out []control
	collect := func(rows []viewRow) {
		for _, r := range rows {
			out = append(out, r.controls...)
		}
	}
	collect(l.header)
	for _, p := range l.panes {
		collect(p.head)
		collect(p.body)
	}
	return out
}

func (l sceneLayout) findControl(id string) (control, bool) {
	for _, c := range l.allControls() {
		if c.id == id {
			return c, true
		}
	}
	return control{}, false
}

func textRow(text, style string) viewRow {
	return viewRow{text: text, style: style}
}

func actionRow(ctrls ...control) viewRow {
	return viewRow{controls: ctrls}
}

func (m *Model) styleFor(name string) lipgloss.Style {
	if m.dark {
		switch name {
		case "title":
			return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
		case "secondary":
			return lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
		case "notice":
			return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
		case "ok":
			return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
		case "err":
			return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("203"))
		case "focus":
			return lipgloss.NewStyle().Bold(true).Reverse(true)
		case "selected":
			return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("117"))
		case "disabled":
			return lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
		case "added":
			return lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
		case "removed":
			return lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
		default:
			return lipgloss.NewStyle()
		}
	}
	switch name {
	case "title":
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("16"))
	case "secondary":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	case "notice":
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("130"))
	case "ok":
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("28"))
	case "err":
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("160"))
	case "focus":
		return lipgloss.NewStyle().Bold(true).Reverse(true)
	case "selected":
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("25"))
	case "disabled":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	case "added":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("28"))
	case "removed":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("160"))
	default:
		return lipgloss.NewStyle()
	}
}

func (m *Model) connectionBadge() string {
	if m.connecting {
		return "[ПОДКЛЮЧЕНИЕ]"
	}
	if !m.online() {
		return "[ОФЛАЙН]"
	}
	var alerts []string
	if !m.health.PostgresOK {
		alerts = append(alerts, "db-down")
	}
	if !m.health.OpenVikingOK {
		alerts = append(alerts, "ov-down")
	}
	role := ""
	if m.actor != nil && m.actor.Role != "" {
		role = ":" + string(m.actor.Role)
	}
	if len(alerts) > 0 {
		return "[ДЕГРАДАЦИЯ " + strings.Join(alerts, ",") + role + "]"
	}
	return "[ОНЛАЙН" + role + "]"
}

func (m *Model) buildScene() sceneLayout {
	f := m.top()
	l := sceneLayout{
		notice: m.activeNotice(),
	}

	toolbarControls := []control{
		{id: "nav-team", label: "Команда", run: func() tea.Cmd { return m.openTeam(TeamSpecs) }},
		{id: "nav-system", label: "Система", run: func() tea.Cmd { return m.openSystem(SystemHealth) }},
		{id: "nav-commands", label: "Команды Ctrl+K", run: m.openPalette},
	}
	if len(m.stack) > 1 {
		toolbarControls = append([]control{
			{id: "back", label: "Назад Esc", run: m.pop},
		}, toolbarControls...)
	}

	prefix := "ctx  " + m.connectionBadge()
	if m.nativeSelect {
		prefix += "  [ВЫДЕЛЕНИЕ]"
	}
	l.header = []viewRow{
		{
			toolbar:  true,
			text:     prefix,
			controls: toolbarControls,
		},
	}

	switch f.Kind {
	case ScreenHome:
		l.panes = m.homePanes()
		l.footer = "Up/Down предпросмотр   Enter открыть   Tab фокус   Ctrl+K команды   F9 выделение   q выход"
	case ScreenTask:
		l.panes = []pane{m.taskPane(f)}
		l.footer = "Tab фокус   Left/Right вкладки   Enter выбрать   Esc главная   Ctrl+K команды   F9 выделение"
	case ScreenChooser:
		l.panes = []pane{m.chooserPane(f)}
		l.footer = "Up/Down клиент   Enter запустить   Esc назад   Ctrl+K команды"
	case ScreenTeam:
		l.panes = []pane{m.teamPane(f)}
		l.footer = "Left/Right вкладки   Tab фокус   Enter открыть   Esc назад   Ctrl+K команды"
	case ScreenSystem:
		l.panes = []pane{m.systemPane(f)}
		l.footer = "Left/Right вкладки   Tab фокус   Enter открыть   Esc назад   Ctrl+K команды"
	case ScreenPalette:
		l.panes = []pane{m.palettePane(f)}
		l.footer = "Ввод фильтр   Up/Down выбор   Enter выполнить   Esc назад"
	case ScreenDocument:
		l.panes = []pane{m.documentPane(f)}
		l.footer = "Up/Down или PgUp/PgDn прокрутка   Tab действия   Esc назад"
	case ScreenForm:
		l.panes = []pane{m.formPane(f)}
		l.footer = "Tab след. поле   Up/Down варианты   Enter отправить   Esc отмена"
	}
	return l
}

func (m *Model) homePanes() []pane {
	leftWidth := m.width
	if m.wide() {
		leftWidth = min(46, max(34, m.width/3))
	}
	listPane := pane{
		width:  leftWidth,
		scroll: &m.homeScroll,
		head: []viewRow{
			{
				toolbar: true,
				text:    fmt.Sprintf("Задачи (%d)  Репо (%d)", len(m.tasks), len(m.repos)),
				controls: []control{
					{id: "new-task", label: "Новая задача", run: m.openNewTaskForm},
					{id: "add-repo", label: "+ Репо", run: m.openAddRepoForm},
				},
			},
		},
	}

	switch {
	case m.discovering && !m.discovered:
		listPane.body = []viewRow{textRow("Поиск репозиториев и задач...", "secondary")}
	case len(m.tasks) == 0:
		listPane.body = []viewRow{
			textRow("В настроенных репозиториях активных задач не найдено.", "secondary"),
			textRow("Используйте [Новая задача] для старта или [+ Репо] для добавления репозитория.", "secondary"),
		}
	default:
		for _, item := range m.tasks {
			it := item
			e := m.entries[it.ID]
			stage := PipelineSpec
			if e != nil {
				stage = ComputePipelineStage(e.Item, e.Snapshot, e.Checks, e.Archived)
			}
			prog := ""
			if it.TotalTasks > 0 {
				prog = fmt.Sprintf(" %d/%d", it.DoneTasks, it.TotalTasks)
			}
			flags := ""
			if it.Drifted {
				flags += " [ДРЕЙФ]"
			}
			if it.DirtyCount > 0 {
				flags += fmt.Sprintf(" [%d изм.]", it.DirtyCount)
			}
			label := fmt.Sprintf("%s  (%s%s)%s", taskHeading(it), pipelineStageLabel(stage), prog, flags)
			sub := fmt.Sprintf("  %s / %s", it.RepoName, it.Branch)
			listPane.body = append(listPane.body,
				actionRow(control{
					id:       "task:" + it.ID,
					label:    label,
					group:    "tasks",
					selected: m.previewTaskID == it.ID,
					run:      func() tea.Cmd { return m.openTaskScreen(it.ID, "") },
				}),
				textRow(sub, "secondary"),
			)
		}
	}

	if !m.wide() {
		return []pane{listPane}
	}

	previewWidth := max(24, m.width-leftWidth-3)
	previewPane := pane{width: previewWidth}
	e := m.previewEntry()
	if e == nil {
		previewPane.head = []viewRow{textRow("Предпросмотр задачи", "title")}
		previewPane.body = []viewRow{
			textRow("Выберите задачу слева для предпросмотра или нажмите Enter для открытия.", "secondary"),
		}
		return []pane{listPane, previewPane}
	}

	stage := ComputePipelineStage(e.Item, e.Snapshot, e.Checks, e.Archived)
	previewPane.head = []viewRow{
		textRow("Предпросмотр: "+taskHeading(e.Item), "title"),
		textRow(renderPipeline(stage), "selected"),
	}
	origin := OriginFromItem(e.Item)
	previewPane.body = []viewRow{
		textRow("Репозиторий: "+origin.RepoName+" ("+origin.RepoRole+")", ""),
		textRow("Worktree:    "+origin.WorkDir, "secondary"),
		textRow("Ветка:       "+origin.Branch, ""),
		textRow("Изменение:   "+nonEmpty(origin.ChangeName, "(нет)"), ""),
	}
	if e.Item.TotalTasks > 0 {
		previewPane.body = append(previewPane.body, textRow(fmt.Sprintf("Чек-лист:    %d/%d выполнено", e.Item.DoneTasks, e.Item.TotalTasks), ""))
	}
	if e.StatusNote != "" {
		previewPane.body = append(previewPane.body, textRow("Последний статус: "+e.StatusNote, "notice"))
	}
	nextLabel, nextReason, _ := nextActionFor(e)
	previewPane.body = append(previewPane.body,
		textRow("Следующее действие: "+nextLabel, "ok"),
		textRow(nextReason, "secondary"),
		textRow("Нажмите Enter на списке задач, чтобы открыть карточку задачи.", "secondary"),
	)
	return []pane{listPane, previewPane}
}

func (m *Model) taskPane(f *RouteFrame) pane {
	p := pane{width: m.width, scroll: &f.Scroll}
	e := m.entries[f.TaskID]
	if e == nil {
		p.head = []viewRow{textRow("Задача больше недоступна.", "notice")}
		return p
	}
	origin := OriginFromItem(e.Item)
	stage := ComputePipelineStage(e.Item, e.Snapshot, e.Checks, e.Archived)
	branch := nonEmpty(e.Snapshot.Branch, origin.Branch)

	p.head = []viewRow{
		textRow(taskHeading(e.Item), "title"),
		textRow(fmt.Sprintf("Репо: %s (%s) | Ветка: %s | Изменение: %s", origin.RepoName, origin.RepoRole, branch, nonEmpty(origin.ChangeName, "(нет)")), "secondary"),
		textRow("Worktree: "+origin.WorkDir, "secondary"),
		textRow(renderPipeline(stage), "selected"),
	}

	var blockers []string
	if e.Snapshot.Drifted {
		blockers = append(blockers, "[ДРЕЙФ] требуется синхронизация контекста")
	}
	if e.Snapshot.Change != nil && len(e.Snapshot.Change.Issues) > 0 {
		blockers = append(blockers, fmt.Sprintf("[ОШИБКА СПЕЦ.] проблем: %d", len(e.Snapshot.Change.Issues)))
	}
	if e.Checks != nil && !e.Checks.Running && !e.Checks.Passed {
		blockers = append(blockers, "[ПРОВЕРКИ НЕ ПРОЙДЕНЫ]")
	}
	if e.Snapshot.Err != nil {
		blockers = append(blockers, "[ОШИБКА WORKTREE] "+e.Snapshot.Err.Error())
	}
	if len(blockers) > 0 {
		p.head = append(p.head, textRow("Блокеры: "+strings.Join(blockers, " | "), "err"))
	}
	if e.StatusNote != "" {
		p.head = append(p.head, textRow("Статус: "+e.StatusNote, "notice"))
	}
	if busy, ok := m.pending[origin.WorkDir]; ok {
		p.head = append(p.head, textRow("[В РАБОТЕ] "+busy+"...", "notice"))
	}

	nextLabel, nextReason, nextRun := nextActionFor(e)
	primaryRow := []control{
		{id: "next-action", label: nextLabel, run: func() tea.Cmd { return nextRun(m) }},
	}
	if !strings.HasPrefix(nextLabel, "Запустить локальный клиент") {
		primaryRow = append(primaryRow, control{id: "launch-client", label: "Запустить локальный клиент", run: func() tea.Cmd { return m.openChooser(origin) }})
	}
	primaryRow = append(primaryRow, control{id: "sync-context", label: "Синхронизировать контекст", run: func() tea.Cmd { return m.syncContext(origin) }})
	p.head = append(p.head,
		actionRow(primaryRow...),
		textRow(nextReason, "secondary"),
		actionRow(
			control{
				id:       "tab:spec",
				label:    "Спецификация и задачи",
				group:    "tabs",
				selected: f.TaskTab == TabSpec,
				run:      func() tea.Cmd { f.TaskTab = TabSpec; f.FocusID = "tab:spec"; return nil },
			},
			control{
				id:       "tab:files",
				label:    "Файлы и проверки",
				group:    "tabs",
				selected: f.TaskTab == TabFiles,
				run:      func() tea.Cmd { f.TaskTab = TabFiles; f.FocusID = "tab:files"; return nil },
			},
		),
	)

	if f.TaskTab == TabFiles {
		p.body = m.taskFilesRows(origin, e)
	} else {
		p.body = m.taskSpecRows(origin, e)
	}
	return p
}

func (m *Model) taskSpecRows(origin TaskOrigin, e *taskEntry) []viewRow {
	var rows []viewRow
	ch := e.Snapshot.Change
	if ch == nil || e.Archived {
		if e.Archived {
			rows = append(rows, textRow("[OK] Изменение OpenSpec архивировано.", "ok"))
		} else {
			rows = append(rows, textRow("В этом worktree нет активного изменения OpenSpec.", "secondary"))
		}
		rows = append(rows, actionRow(
			control{id: "scaffold", label: "Создать шаблон", run: func() tea.Cmd { return m.openScaffoldForm(origin) }},
			control{id: "baseline", label: "Базовые спецификации", run: func() tea.Cmd { return m.browseBaselineSpecs(origin) }},
			control{id: "switch-phase", label: "Сменить фазу", run: func() tea.Cmd { return m.openSwitchPhaseForm(origin) }},
		))
		return rows
	}

	var docCtrls []control
	for _, file := range ch.Files {
		rel, err := filepath.Rel(origin.WorkDir, filepath.Join(ch.Dir, filepath.FromSlash(file)))
		if err != nil {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		docCtrls = append(docCtrls, control{
			id:    "doc:" + relSlash,
			label: file,
			group: "docs",
			run:   func() tea.Cmd { return m.openLocalDocument(origin, relSlash) },
		})
	}
	if len(docCtrls) > 0 {
		rows = append(rows, textRow("Документы:", "title"))
		rows = append(rows, actionRow(docCtrls...))
	}

	rows = append(rows, actionRow(
		control{id: "validate-one", label: "Проверить изменение", run: func() tea.Cmd { return m.validateChange(origin, false) }},
		control{id: "validate-all", label: "Проверить все", run: func() tea.Cmd { return m.validateChange(origin, true) }},
		control{id: "baseline", label: "Базовые спецификации", run: func() tea.Cmd { return m.browseBaselineSpecs(origin) }},
		control{id: "switch-phase", label: "Сменить фазу", run: func() tea.Cmd { return m.openSwitchPhaseForm(origin) }},
		control{id: "archive-change", label: "Архивировать изменение", run: func() tea.Cmd { return m.openArchiveConfirm(origin) }},
	))

	tasksPath := filepath.Join(ch.Dir, "tasks.md")
	rows = append(rows,
		textRow(fmt.Sprintf("Чек-лист (%d/%d выполнено):", ch.DoneTasks, ch.TotalTasks), "title"),
		actionRow(control{id: "add-checklist", label: "Добавить пункт чек-листа", run: func() tea.Cmd { return m.openAddChecklistForm(origin, tasksPath) }}),
	)
	for i, t := range ch.Tasks {
		idx := i
		mark := "[ ] "
		if t.Checked {
			mark = "[x] "
		}
		rows = append(rows, actionRow(control{
			id:    fmt.Sprintf("checkitem:%d", idx),
			label: mark + t.Text,
			group: "checklist",
			run:   func() tea.Cmd { return m.toggleChecklist(origin, tasksPath, idx) },
		}))
	}
	return rows
}

func (m *Model) taskFilesRows(origin TaskOrigin, e *taskEntry) []viewRow {
	var rows []viewRow
	rows = append(rows, actionRow(
		control{id: "git-diff-all", label: "Полный diff", run: func() tea.Cmd { return m.openDiff(origin, "") }},
		control{id: "git-commit", label: "Зафиксировать изменения", run: func() tea.Cmd { return m.openCommitForm(origin) }},
		control{id: "git-merge", label: "Предпросмотр слияния", run: func() tea.Cmd { return m.openMergePreviewForm(origin) }},
	))

	rows = append(rows, textRow(fmt.Sprintf("Git status (файлов: %d):", len(e.Snapshot.Files)), "title"))
	if len(e.Snapshot.Files) == 0 {
		rows = append(rows, textRow("Рабочее дерево чистое.", "secondary"))
	} else {
		for i, f := range e.Snapshot.Files {
			path := f.Path
			rows = append(rows, actionRow(control{
				id:    fmt.Sprintf("file:%d", i),
				label: f.Code + " " + path,
				group: "files",
				run:   func() tea.Cmd { return m.openDiff(origin, path) },
			}))
		}
	}

	rows = append(rows, textRow("Проверки и верификация:", "title"))
	if e.Snapshot.Plan == nil || len(e.Snapshot.Plan.Steps) == 0 {
		rows = append(rows, textRow("План проверок не настроен (.harness/checks.json).", "secondary"))
		return rows
	}

	checkCtrls := []control{
		{id: "run-checks-all", label: "Запустить все проверки", run: func() tea.Cmd { return m.runChecks(origin, -1) }},
	}
	if e.Checks != nil && !e.Checks.Running && e.Checks.Full && e.Checks.Passed && e.Checks.Fingerprint == e.Snapshot.Fingerprint {
		checkCtrls = append(checkCtrls, control{
			id:       "record-admission",
			label:    "Записать допуск",
			disabled: !m.roleAllowed(false),
			run:      func() tea.Cmd { return m.recordAdmission(origin) },
		})
	}
	rows = append(rows, actionRow(checkCtrls...))

	for i, step := range e.Snapshot.Plan.Steps {
		idx := i
		rows = append(rows, actionRow(control{
			id:    fmt.Sprintf("run-step:%d", idx),
			label: "Запуск: " + step.Name,
			group: "steps",
			run:   func() tea.Cmd { return m.runChecks(origin, idx) },
		}))
	}

	if e.Checks != nil {
		if e.Checks.Running {
			rows = append(rows, textRow("[В РАБОТЕ] Выполнение проверок для "+origin.WorkDir+"...", "notice"))
		} else {
			summary := "[OK] Проверки пройдены"
			style := "ok"
			if !e.Checks.Passed {
				summary = "[ОШИБКА] Проверки не пройдены"
				style = "err"
			}
			if e.Checks.Fingerprint != e.Snapshot.Fingerprint {
				summary += " (устарели для текущих файлов)"
			}
			rows = append(rows, textRow(summary, style))
			for i, res := range e.Checks.Results {
				r := res
				badge := "[OK]"
				if r.ExitCode != 0 {
					badge = fmt.Sprintf("[ОШИБКА exit=%d]", r.ExitCode)
				}
				rows = append(rows, actionRow(control{
					id:    fmt.Sprintf("evidence:%d", i),
					label: fmt.Sprintf("%s %s (%d мс)", badge, r.Name, r.DurationMS),
					group: "evidence",
					run: func() tea.Cmd {
						body := fmt.Sprintf("Шаг: %s\nКод возврата: %d\nДлительность: %d мс\n\nВывод:\n%s", r.Name, r.ExitCode, r.DurationMS, r.Output)
						m.openDocument("Вывод проверки: "+r.Name, body, "")
						return nil
					},
				}))
			}
		}
	}
	return rows
}

func (m *Model) chooserPane(f *RouteFrame) pane {
	p := pane{width: m.width, scroll: &f.Scroll}
	ch := f.Chooser
	if ch == nil {
		return p
	}
	rep := ch.Report
	p.head = []viewRow{
		textRow("Запуск локального интерактивного клиента", "title"),
		textRow(fmt.Sprintf("Задача: %s | Репо: %s", rep.Origin.TaskID, rep.Origin.RepoName), "secondary"),
		textRow("Worktree: "+rep.Origin.WorkDir, "secondary"),
		textRow("Точное изменение: "+nonEmpty(rep.Origin.ChangeName, "(нет)"), ""),
		textRow("Выбранный локальный клиент берет на себя интерактивную работу агента в этом worktree. После выхода терминал вернется сюда.", "secondary"),
	}

	sessionLine := "[OK] Явная привязка сессии соответствует выбранному worktree и изменению."
	sessionStyle := "ok"
	if !rep.SessionOK {
		sessionLine = "[БЛОК] " + rep.SessionReason
		sessionStyle = "err"
	}
	ctxLine := "[OK] Материализованный контекст (.context/brief.md) актуален."
	ctxStyle := "ok"
	if !rep.ContextFresh {
		ctxLine = "[БЛОК] " + rep.ContextReason
		ctxStyle = "err"
	}
	p.body = append(p.body, textRow(sessionLine, sessionStyle), textRow(ctxLine, ctxStyle))

	if rep.Remediation != "" {
		p.body = append(p.body,
			textRow("Исправление: "+rep.Remediation, "notice"),
			actionRow(
				control{id: "repair-sync", label: "Синхронизировать контекст", run: func() tea.Cmd { return m.syncContext(ch.Origin) }},
				control{id: "repair-phase", label: "Сменить фазу / привязать сессию", run: func() tea.Cmd { return m.openSwitchPhaseForm(ch.Origin) }},
			),
		)
	}

	if ch.Outcome != "" {
		p.body = append(p.body, textRow("Последний результат запуска: "+ch.Outcome, "notice"))
	}

	p.body = append(p.body, textRow("Поддерживаемые локальные клиенты:", "title"))
	for _, c := range rep.Clients {
		cl := c
		tag := "[БЛОК]"
		if cl.Eligible {
			tag = "[ГОТОВ]"
		} else if !cl.Installed {
			tag = "[НЕ УСТАНОВЛЕН]"
		}
		def := ""
		if cl.IsDefault {
			def = " (по умолчанию)"
		}
		p.body = append(p.body,
			actionRow(control{
				id:       "client:" + cl.Client,
				label:    fmt.Sprintf("%s %s%s", tag, cl.Label, def),
				group:    "clients",
				disabled: !cl.Eligible,
				run:      func() tea.Cmd { return m.launchSelectedClient(ch.Origin, cl.Client) },
			}),
			textRow("  "+cl.Reason, "secondary"),
		)
		if !cl.Eligible && cl.Remediation != "" {
			p.body = append(p.body, textRow("  Решение: "+cl.Remediation, "secondary"))
		}
	}
	return p
}

func (m *Model) teamPane(f *RouteFrame) pane {
	p := pane{width: m.width, scroll: &f.Scroll}
	p.head = []viewRow{
		textRow("Командный контекст и согласование", "title"),
		actionRow(
			control{id: "team-tab:specs", label: "Спецификации", group: "team-tabs", selected: f.TeamTab == TeamSpecs, run: func() tea.Cmd { return m.openTeam(TeamSpecs) }},
			control{id: "team-tab:proposals", label: "Предложения", group: "team-tabs", selected: f.TeamTab == TeamProposals, run: func() tea.Cmd { return m.openTeam(TeamProposals) }},
			control{id: "team-tab:search", label: "Поиск", group: "team-tabs", selected: f.TeamTab == TeamSearch, run: func() tea.Cmd { return m.openTeam(TeamSearch) }},
			control{id: "team-tab:sources", label: "Источники", group: "team-tabs", selected: f.TeamTab == TeamSources, run: func() tea.Cmd { return m.openTeam(TeamSources) }},
		),
	}
	if !m.online() {
		p.body = []viewRow{
			textRow("[ОФЛАЙН] Для экранов команды требуется подключение к control-plane.", "notice"),
			textRow("Локальный просмотр задач, спецификаций, файлов, проверок и запуск доступных локальных клиентов остаются доступны.", "secondary"),
			actionRow(control{id: "retry-health", label: "Переподключиться", run: m.refreshHealth}),
		}
		return p
	}
	b := m.bucket(string(f.TeamTab))
	switch f.TeamTab {
	case TeamSpecs:
		p.body = append(p.body, actionRow(control{id: "refresh-specs", label: "Обновить спецификации", run: func() tea.Cmd { return m.refreshTeamTab(TeamSpecs) }}))
		if list, ok := b.Value.([]store.SpecRecord); ok {
			for _, sp := range list {
				rec := sp
				p.body = append(p.body, actionRow(control{
					id:    "spec:" + rec.Slug,
					label: fmt.Sprintf("%s  [%s r%d %s]", rec.Title, rec.Status, rec.Revision, shortHash(rec.CurrentSHA256)),
					group: "specs",
					run:   func() tea.Cmd { return m.openRemoteSpec(rec) },
				}))
			}
		}
	case TeamProposals:
		p.body = append(p.body, actionRow(
			control{id: "new-proposal", label: "Новое предложение", disabled: !m.roleAllowed(false), run: m.openCreateProposalForm},
			control{id: "filter-pending", label: "На рассмотрении", group: "pfilter", selected: b.Filter == string(contracts.ProposalPending), run: func() tea.Cmd { b.Filter = string(contracts.ProposalPending); return m.refreshTeamTab(TeamProposals) }},
			control{id: "filter-approved", label: "Утвержденные", group: "pfilter", selected: b.Filter == string(contracts.ProposalApproved), run: func() tea.Cmd { b.Filter = string(contracts.ProposalApproved); return m.refreshTeamTab(TeamProposals) }},
			control{id: "filter-all", label: "Все", group: "pfilter", selected: b.Filter == "", run: func() tea.Cmd { b.Filter = ""; return m.refreshTeamTab(TeamProposals) }},
		), textRow("Фильтр: "+proposalFilterLabel(b.Filter), "secondary"))
		if list, ok := b.Value.([]store.ProposalRecord); ok {
			for _, prop := range list {
				rec := prop
				p.body = append(p.body, actionRow(control{
					id:    "proposal:" + rec.ID,
					label: fmt.Sprintf("[%s] %s (%s)", rec.Status, rec.Title, shortHash(rec.BlobSHA256)),
					group: "proposals",
					run:   func() tea.Cmd { return m.openProposalDetail(rec) },
				}))
			}
		}
	case TeamSearch:
		p.body = append(p.body, actionRow(control{id: "run-search", label: "Поисковый запрос...", run: m.openSearchForm}))
		if b.Query != "" {
			p.body = append(p.body, textRow("Запрос: "+b.Query, "secondary"))
		}
		if hits, ok := b.Value.([]store.SearchHit); ok {
			for i, h := range hits {
				hit := h
				p.body = append(p.body, actionRow(control{
					id:    fmt.Sprintf("hit:%d", i),
					label: fmt.Sprintf("%s  [%s]", hit.Title, hit.VikingURI),
					group: "hits",
					run: func() tea.Cmd {
						m.openDocument(hit.Title, fmt.Sprintf("URI: %s\nЗона: %s\n\n%s", hit.VikingURI, hit.Zone, hit.Snippet), "markdown")
						return nil
					},
				}))
			}
		}
	case TeamSources:
		p.body = append(p.body, actionRow(
			control{id: "sync-sources", label: "Синхронизировать источники", disabled: !m.roleAllowed(true), run: m.syncSources},
			control{id: "refresh-sources", label: "Обновить", run: func() tea.Cmd { return m.refreshTeamTab(TeamSources) }},
		))
		if list, ok := b.Value.([]store.Source); ok {
			for _, src := range list {
				status := "включен"
				if !src.Enabled {
					status = "отключен"
				}
				if src.LastError != "" {
					status = "ошибка: " + src.LastError
				}
				p.body = append(p.body, textRow(fmt.Sprintf("- %s (%s) %s", src.Name, src.Kind, status), ""))
			}
		}
	}
	if b.Loading {
		p.body = append(p.body, textRow("Загрузка...", "secondary"))
	} else if b.Err != nil {
		p.body = append(p.body, textRow("Ошибка: "+m.safe(b.Err.Error()), "err"))
	}
	return p
}

func (m *Model) systemPane(f *RouteFrame) pane {
	p := pane{width: m.width, scroll: &f.Scroll}
	p.head = []viewRow{
		textRow("Диагностика системы и worktree", "title"),
		actionRow(
			control{id: "sys-tab:health", label: "Состояние", group: "sys-tabs", selected: f.SystemTab == SystemHealth, run: func() tea.Cmd { return m.openSystem(SystemHealth) }},
			control{id: "sys-tab:worktrees", label: "Worktree", group: "sys-tabs", selected: f.SystemTab == SystemWorktrees, run: func() tea.Cmd { return m.openSystem(SystemWorktrees) }},
			control{id: "sys-tab:admissions", label: "Допуски", group: "sys-tabs", selected: f.SystemTab == SystemAdmissions, run: func() tea.Cmd { return m.openSystem(SystemAdmissions) }},
			control{id: "sys-tab:events", label: "События", group: "sys-tabs", selected: f.SystemTab == SystemEvents, run: func() tea.Cmd { return m.openSystem(SystemEvents) }},
			control{id: "sys-tab:audit", label: "Аудит", group: "sys-tabs", selected: f.SystemTab == SystemAudit, run: func() tea.Cmd { return m.openSystem(SystemAudit) }},
		),
	}
	switch f.SystemTab {
	case SystemHealth:
		p.body = append(p.body,
			actionRow(control{id: "refresh-health", label: "Обновить состояние", run: m.refreshHealth}),
			textRow("Статус: "+m.connectionBadge(), ""),
		)
		if m.health != nil {
			p.body = append(p.body,
				textRow(fmt.Sprintf("PostgreSQL: %t", m.health.PostgresOK), ""),
				textRow(fmt.Sprintf("OpenViking: %t", m.health.OpenVikingOK), ""),
			)
		}
		if m.actor != nil {
			p.body = append(p.body, textRow(fmt.Sprintf("Актор: %s (роль: %s)", m.actor.ID, m.actor.Role), ""))
		}
	case SystemWorktrees:
		p.body = append(p.body, actionRow(control{id: "prepare-wt", label: "Подготовить worktree", run: m.openPrepareWorktreeForm}))
		seen := make(map[string]bool)
		for _, item := range m.tasks {
			if seen[item.WorkDir] {
				continue
			}
			seen[item.WorkDir] = true
			it := item
			tag := ""
			if it.IsMain {
				tag = " [ОСНОВНОЙ]"
			}
			if it.Drifted {
				tag += " [ДРЕЙФ]"
			}
			ctrls := []control{
				{id: "wt-open:" + it.WorkDir, label: fmt.Sprintf("Открыть %s/%s%s", it.RepoName, it.Branch, tag), group: "worktrees", run: func() tea.Cmd {
					m.stack = m.stack[:1]
					return m.openTaskScreen(it.ID, "")
				}},
			}
			if !it.IsMain {
				ctrls = append(ctrls, control{
					id:    "wt-remove:" + it.WorkDir,
					label: "Удалить",
					run:   func() tea.Cmd { return m.openRemoveWorktreeForm(it) },
				})
			}
			p.body = append(p.body, actionRow(ctrls...))
		}
	case SystemEvents:
		p.body = append(p.body, textRow(fmt.Sprintf("Состояние SSE: %s | Событий: %d", nonEmpty(string(m.sseState), "idle"), len(m.events)), "secondary"))
		for _, ev := range m.events {
			p.body = append(p.body, textRow(fmt.Sprintf("#%d  %s  entity=%s  %s", ev.Seq, ev.Kind, ev.EntityID, ev.Summary), ""))
		}
	case SystemAdmissions:
		if !m.online() {
			p.body = append(p.body, textRow("[ОФЛАЙН] Для просмотра допусков требуется подключение к control-plane.", "notice"))
			return p
		}
		b := m.bucket(string(SystemAdmissions))
		if list, ok := b.Value.([]contracts.Admission); ok {
			for _, adm := range list {
				p.body = append(p.body, textRow(fmt.Sprintf("[%t] spec=%s actor=%s sha=%s", adm.ChecksPassed, adm.SpecID, adm.ActorID, shortHash(adm.CommitSHA)), ""))
			}
		}
	case SystemAudit:
		if !m.online() {
			p.body = append(p.body, textRow("[ОФЛАЙН] Для просмотра обезличенного журнала аудита требуется подключение к control-plane.", "notice"))
			return p
		}
		b := m.bucket(string(SystemAudit))
		if list, ok := b.Value.([]contracts.AuditEvent); ok {
			for _, ev := range list {
				// Только обезличенная сводка: никогда не показываем сырые промпты, PII или учетные данные.
				p.body = append(p.body, textRow(fmt.Sprintf("%s  [%s] tool=%s actor=%s path=%s", ev.OccurredAt.Format("15:04:05"), ev.Decision, ev.ToolName, ev.ActorID, ev.FilePath), ""))
			}
		}
	}
	return p
}

func (m *Model) palettePane(f *RouteFrame) pane {
	p := pane{width: m.width, scroll: &f.Scroll}
	if f.Palette == nil {
		return p
	}
	p.head = []viewRow{
		textRow("Палитра команд", "title"),
		textRow(f.Palette.Input.View(), "raw"),
	}
	cmds := m.matchingCommands(f.Palette.Input.Value())
	if len(cmds) == 0 {
		p.body = []viewRow{textRow("Подходящих команд не найдено.", "secondary")}
		return p
	}
	for i, c := range cmds {
		cmd := c
		p.body = append(p.body, actionRow(control{
			id:       fmt.Sprintf("cmd:%d", i),
			label:    cmd.label,
			group:    "commands",
			selected: i == f.Palette.Cursor,
			run: func() tea.Cmd {
				_ = m.pop()
				return cmd.run()
			},
		}))
	}
	return p
}

func (m *Model) documentPane(f *RouteFrame) pane {
	p := pane{width: m.width, scroll: &f.Scroll}
	p.head = []viewRow{textRow(f.Title, "title")}
	if f.Document == nil {
		return p
	}
	if len(f.Document.Actions) > 0 {
		p.head = append(p.head, actionRow(f.Document.Actions...))
	}
	for _, line := range strings.Split(sanitizeText(m.safe(f.Document.Body)), "\n") {
		style := "raw"
		if f.Document.Format == "diff" {
			switch {
			case strings.HasPrefix(line, "+"):
				style = "added"
			case strings.HasPrefix(line, "-"):
				style = "removed"
			}
		}
		p.body = append(p.body, textRow(line, style))
	}
	return p
}

func (m *Model) formPane(f *RouteFrame) pane {
	p := pane{width: m.width, scroll: &f.Scroll}
	p.head = []viewRow{textRow(f.Title, "title")}
	if f.Form == nil {
		return p
	}
	for i := range f.Form.Fields {
		idx := i
		fld := &f.Form.Fields[idx]
		id := fmt.Sprintf("field:%d", idx)
		switch {
		case len(fld.Options) > 0:
			label := fld.Label + ": " + fld.Options[fld.Index].Label
			if len(fld.Options) > 1 {
				label += "  (Up/Down)"
			}
			p.body = append(p.body, actionRow(control{
				id:    id,
				label: label,
				run: func() tea.Cmd {
					f.FocusID = id
					return m.focusFormField(f.Form, id)
				},
			}))
		case fld.Area != nil:
			p.body = append(p.body, textRow(fld.Label, "secondary"))
			for lineIdx, line := range strings.Split(fld.Area.View(), "\n") {
				if lineIdx == 0 {
					p.body = append(p.body, actionRow(control{
						id:    id,
						label: line,
						raw:   true,
						run: func() tea.Cmd {
							f.FocusID = id
							return m.focusFormField(f.Form, id)
						},
					}))
				} else {
					p.body = append(p.body, textRow(line, "raw"))
				}
			}
		default:
			p.body = append(p.body, textRow(fld.Label, "secondary"))
			p.body = append(p.body, actionRow(control{
				id:    id,
				label: fld.Input.View(),
				raw:   true,
				run: func() tea.Cmd {
					f.FocusID = id
					return m.focusFormField(f.Form, id)
				},
			}))
		}
	}
	if f.Form.Preview != nil {
		if prev := strings.TrimSpace(f.Form.Preview(f.Form.Values())); prev != "" {
			for _, line := range strings.Split(sanitizeText(m.safe(prev)), "\n") {
				p.body = append(p.body, textRow(line, "secondary"))
			}
		}
	}
	if f.Form.Pending {
		p.body = append(p.body, textRow("[В РАБОТЕ] Отправка...", "notice"))
	} else {
		p.body = append(p.body, actionRow(control{
			id:    "submit",
			label: f.Form.Confirm,
			run:   func() tea.Cmd { return f.Form.Submit(f.Form.Values()) },
		}))
	}
	return p
}

// View отрисовывает полное представление терминала Bubble Tea v2.
func (m *Model) View() tea.View {
	screen, hits := m.RenderScreen()
	m.lastHits = hits
	v := tea.NewView(screen)
	v.AltScreen = true
	if m.nativeSelect {
		v.MouseMode = tea.MouseModeNone
	} else {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

// RenderScreen формирует отрендеренный текст терминала и кликабельные области управления.
func (m *Model) RenderScreen() (string, []hitBox) {
	l := m.buildScene()
	width := max(40, m.width)
	height := max(8, m.height)

	var lines []string
	var hits []hitBox

	for _, r := range l.header {
		line, rowHits := m.renderRow(r, width, 0, len(lines))
		lines = append(lines, line)
		hits = append(hits, rowHits...)
	}

	footerLines := 1
	if l.notice != "" {
		footerLines++
	}
	bodyHeight := max(1, height-len(lines)-footerLines)

	if len(l.panes) == 1 {
		pLines, pHits := m.renderPane(l.panes[0], width, bodyHeight, 0, len(lines))
		lines = append(lines, pLines...)
		hits = append(hits, pHits...)
	} else if len(l.panes) == 2 {
		leftW := l.panes[0].width
		rightW := max(10, width-leftW-3)
		lLines, lHits := m.renderPane(l.panes[0], leftW, bodyHeight, 0, len(lines))
		rLines, rHits := m.renderPane(l.panes[1], rightW, bodyHeight, leftW+3, len(lines))
		hits = append(hits, lHits...)
		hits = append(hits, rHits...)
		for i := 0; i < bodyHeight; i++ {
			left := padToWidth(lLines[i], leftW)
			right := padToWidth(rLines[i], rightW)
			lines = append(lines, left+" | "+right)
		}
	}

	if l.notice != "" {
		lines = append(lines, m.styleFor("notice").Render(ansi.Truncate(sanitizeText(l.notice), width, "")))
	}
	lines = append(lines, m.styleFor("secondary").Render(ansi.Truncate(l.footer, width, "")))
	return strings.Join(lines, "\n"), hits
}

func (m *Model) renderPane(p pane, width, height, xOffset, yOffset int) ([]string, []hitBox) {
	var out []string
	var hits []hitBox
	for _, r := range p.head {
		if len(out) >= height {
			break
		}
		line, rHits := m.renderRow(r, width, xOffset, yOffset+len(out))
		out = append(out, line)
		hits = append(hits, rHits...)
	}

	rem := max(0, height-len(out))
	start := 0
	if p.scroll != nil {
		maxScroll := max(0, len(p.body)-rem)
		if *p.scroll > maxScroll {
			*p.scroll = maxScroll
		}
		if *p.scroll < 0 {
			*p.scroll = 0
		}
		start = *p.scroll
	}
	for i := start; i < len(p.body) && len(out) < height; i++ {
		line, rHits := m.renderRow(p.body[i], width, xOffset, yOffset+len(out))
		out = append(out, line)
		hits = append(hits, rHits...)
	}
	for len(out) < height {
		out = append(out, "")
	}
	return out, hits
}

func (m *Model) renderRow(r viewRow, width, xOffset, y int) (string, []hitBox) {
	focusID := m.top().FocusID
	if len(r.controls) == 0 {
		txt := ansi.Truncate(sanitizeText(m.safe(r.text)), width, "")
		if r.style == "raw" || r.style == "" {
			return txt, nil
		}
		return m.styleFor(r.style).Render(txt), nil
	}

	var b strings.Builder
	var hits []hitBox
	left := xOffset

	if r.toolbar {
		reserved := max(0, len(r.controls)-1)
		for _, c := range r.controls {
			reserved += ansi.StringWidth(c.label) + 2
			if c.id == focusID {
				reserved += 2
			}
		}
		prefixW := max(0, width-reserved)
		prefix := ansi.Truncate(sanitizeText(r.text), max(0, prefixW-1), "")
		b.WriteString(m.styleFor("title").Render(prefix))
		if gap := prefixW - ansi.StringWidth(prefix); gap > 0 {
			b.WriteString(strings.Repeat(" ", gap))
		}
		left += prefixW
	}

	for i, c := range r.controls {
		space := width - (left - xOffset)
		if space <= 0 {
			break
		}
		if i > 0 {
			b.WriteString(" ")
			left++
			space--
		}
		label := c.label
		if !c.raw {
			label = strings.ReplaceAll(sanitizeText(m.safe(label)), "\n", " ")
			if c.group == "" || c.selected {
				label = "[" + label + "]"
			}
			if c.id == focusID {
				label = "> " + label
			}
		}
		label = ansi.Truncate(label, space, "")
		styleName := ""
		switch {
		case c.id == focusID && !c.raw:
			styleName = "focus"
		case c.disabled:
			styleName = "disabled"
		case c.selected:
			styleName = "selected"
		}
		if styleName != "" {
			b.WriteString(m.styleFor(styleName).Render(label))
		} else {
			b.WriteString(label)
		}
		end := left + ansi.StringWidth(label)
		if c.run != nil {
			hits = append(hits, hitBox{ctrl: c, x: left, end: end, y: y})
		}
		left = end
	}
	return b.String(), hits
}

func padToWidth(s string, width int) string {
	w := ansi.StringWidth(s)
	if w >= width {
		return ansi.Truncate(s, width, "")
	}
	return s + strings.Repeat(" ", width-w)
}

func sanitizeText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, ansi.Strip(s))
}

func renderPipeline(active PipelineStage) string {
	parts := make([]string, 0, len(PipelineOrder))
	for _, st := range PipelineOrder {
		label := pipelineStageLabel(st)
		if st == active {
			parts = append(parts, "["+label+"]")
		} else {
			parts = append(parts, label)
		}
	}
	return strings.Join(parts, " -> ")
}

func proposalFilterLabel(filter string) string {
	switch filter {
	case string(contracts.ProposalPending):
		return "на рассмотрении"
	case string(contracts.ProposalApproved):
		return "утвержденные"
	case "":
		return "все"
	default:
		return filter
	}
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}
