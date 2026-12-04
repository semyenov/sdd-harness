package workbench

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type paletteCmd struct {
	label    string
	keywords string
	run      func() tea.Cmd
}

func (m *Model) allCommands() []paletteCmd {
	cmds := []paletteCmd{
		{"Новая задача", "новая задача create feature openspec", m.openNewTaskForm},
		{"Добавить управляемый репозиторий", "добавить репозиторий register repo portfolio", m.openAddRepoForm},
		{"Обновить рабочее пространство", "обновить reload discover health", func() tea.Cmd { return tea.Batch(m.discover(nil), m.refreshHealth()) }},
		{"Локальный клиент по умолчанию", "клиент codex agy pigo preference default", m.openDefaultAgentForm},
		{"Подготовить worktree", "подготовить ветка create branch git worktree", m.openPrepareWorktreeForm},
		{"Команда: Спецификации", "команда спецификации remote specs approve", func() tea.Cmd { return m.openTeam(TeamSpecs) }},
		{"Команда: Предложения", "команда предложения proposals governance review", func() tea.Cmd { return m.openTeam(TeamProposals) }},
		{"Команда: Поиск контекста", "команда поиск search viking context", func() tea.Cmd { return m.openTeam(TeamSearch) }},
		{"Команда: Источники", "команда источники sources sync", func() tea.Cmd { return m.openTeam(TeamSources) }},
		{"Система: Состояние", "система состояние health control-plane postgres openviking", func() tea.Cmd { return m.openSystem(SystemHealth) }},
		{"Система: Worktree", "система worktrees switch remove worktree", func() tea.Cmd { return m.openSystem(SystemWorktrees) }},
		{"Система: Допуски", "система допуски admissions verification", func() tea.Cmd { return m.openSystem(SystemAdmissions) }},
		{"Система: События (SSE)", "система события sse events stream live", func() tea.Cmd { return m.openSystem(SystemEvents) }},
		{"Система: Обезличенный аудит", "система аудит audit log policy redacted", func() tea.Cmd { return m.openSystem(SystemAudit) }},
		{"Переключить нативное выделение текста", "выделение текст мышь mouse copy select f9", m.toggleNativeSelect},
	}

	if origin, ok := m.ActiveTaskOrigin(); ok {
		o := origin
		cmds = append(cmds,
			paletteCmd{"Запустить локальный клиент", "запустить клиент codex agy pigo handoff terminal", func() tea.Cmd { return m.openChooser(o) }},
			paletteCmd{"Спецификация и задачи", "спецификация задачи openspec checklist documents", func() tea.Cmd { return m.openTaskScreen(o.TaskID, TabSpec) }},
			paletteCmd{"Файлы и проверки", "файлы проверки git diff status checks verify", func() tea.Cmd { return m.openTaskScreen(o.TaskID, TabFiles) }},
			paletteCmd{"Создать шаблон изменения OpenSpec", "шаблон scaffold create spec", func() tea.Cmd { return m.openScaffoldForm(o) }},
			paletteCmd{"Проверить изменение OpenSpec", "проверить валидация validate spec", func() tea.Cmd { return m.validateChange(o, false) }},
			paletteCmd{"Проверить все изменения OpenSpec", "проверить все validate all", func() tea.Cmd { return m.validateChange(o, true) }},
			paletteCmd{"Базовые спецификации", "базовые openspec specs baseline", func() tea.Cmd { return m.browseBaselineSpecs(o) }},
			paletteCmd{"Начать реализацию", "реализация transition implement", func() tea.Cmd { return m.startImplementation(o) }},
			paletteCmd{"Сменить фазу SDD", "фаза phase spec implement review", func() tea.Cmd { return m.openSwitchPhaseForm(o) }},
			paletteCmd{"Синхронизировать контекст", "синхронизировать контекст drift brief materialize sync", func() tea.Cmd { return m.syncContext(o) }},
			paletteCmd{"Архивировать изменение OpenSpec", "архивировать archive finish", func() tea.Cmd { return m.openArchiveConfirm(o) }},
			paletteCmd{"Зафиксировать изменения (commit)", "коммит commit git stage", func() tea.Cmd { return m.openCommitForm(o) }},
			paletteCmd{"Предпросмотр конфликтов слияния", "слияние конфликты git merge tree preview", func() tea.Cmd { return m.openMergePreviewForm(o) }},
			paletteCmd{"Запустить проверки", "проверки verify test plan checks", func() tea.Cmd { return m.runChecks(o, -1) }},
			paletteCmd{"Записать допуск", "допуск admission verification", func() tea.Cmd { return m.recordAdmission(o) }},
		)
	}
	return cmds
}

func (m *Model) matchingCommands(query string) []paletteCmd {
	parts := strings.Fields(strings.ToLower(query))
	var out []paletteCmd
	for _, c := range m.allCommands() {
		hay := strings.ToLower(c.label + " " + c.keywords)
		ok := true
		for _, p := range parts {
			if !strings.Contains(hay, p) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, c)
		}
	}
	return out
}

func (m *Model) toggleNativeSelect() tea.Cmd {
	m.nativeSelect = !m.nativeSelect
	if m.nativeSelect {
		m.inform("Нативное выделение текста ВКЛ (захват мыши приостановлен; нажмите F9, чтобы вернуть клики).")
	} else {
		m.inform("Нативное выделение текста ВЫКЛ (клики мышью включены).")
	}
	return nil
}

// Update обрабатывает сообщения Bubble Tea v2, ввод с клавиатуры и мыши и асинхронные эффекты.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if f := m.top(); f.Palette != nil {
			f.Palette.Input.SetWidth(max(12, m.width-8))
		}
		return m, nil
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
		return m, nil
	case discoveredMsg:
		return m, m.handleDiscovered(msg)
	case originSnapshotMsg:
		return m, m.handleOriginSnapshot(msg)
	case checksResultMsg:
		return m, m.handleChecksResult(msg)
	case opResultMsg:
		return m, m.handleOpResult(msg)
	case clientPreparedMsg:
		return m, m.handleClientPrepared(msg)
	case clientExitedMsg:
		return m, m.handleClientExited(msg)
	case healthMsg:
		return m, m.handleHealth(msg)
	case remoteTabMsg:
		return m, m.handleRemoteTab(msg)
	case sseEventMsg:
		return m, m.handleSSEEvent(msg)
	case sseStateMsg:
		m.sseState = msg.state
		return m, m.waitNextEvent()
	case tea.MouseClickMsg:
		if m.nativeSelect {
			return m, nil
		}
		return m, m.handleMouseClick(msg)
	case tea.MouseWheelMsg:
		if m.nativeSelect {
			return m, nil
		}
		return m, m.handleMouseWheel(msg)
	case tea.KeyPressMsg:
		return m, m.handleKey(msg)
	}
	return m, nil
}

func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" {
		return tea.Quit
	}
	if key == "f9" {
		return m.toggleNativeSelect()
	}

	f := m.top()

	// Палитра команд полностью владеет текстовым вводом.
	if f.Kind == ScreenPalette && f.Palette != nil {
		return m.handlePaletteKey(f, msg)
	}

	// Форма полностью владеет текстовым вводом при фокусе на текстовом или многострочном поле.
	if f.Kind == ScreenForm && f.Form != nil {
		return m.handleFormKey(f, msg)
	}

	// Глобальные горячие клавиши вне редактирования текста.
	switch key {
	case "ctrl+k":
		return m.openPalette()
	case "esc":
		return m.pop()
	case "q":
		if len(m.stack) == 1 && f.Kind == ScreenHome {
			return tea.Quit
		}
		return nil
	case "pgup":
		m.scrollActive(-8)
		return nil
	case "pgdown":
		m.scrollActive(8)
		return nil
	case "home":
		m.setActiveScroll(0)
		return nil
	case "end":
		m.scrollActive(10000)
		return nil
	}

	scene := m.buildScene()
	ctrls := scene.allControls()
	if len(ctrls) == 0 {
		return nil
	}

	// Гарантируем, что текущий фокус указывает на существующий элемент управления.
	curIdx := -1
	for i, c := range ctrls {
		if c.id == f.FocusID {
			curIdx = i
			break
		}
	}
	if curIdx < 0 {
		curIdx = 0
		f.FocusID = ctrls[0].id
	}

	switch key {
	case "tab":
		next := (curIdx + 1) % len(ctrls)
		return m.moveFocus(f, ctrls[next])
	case "shift+tab":
		prev := (curIdx - 1 + len(ctrls)) % len(ctrls)
		return m.moveFocus(f, ctrls[prev])
	case "up", "down":
		delta := 1
		if key == "up" {
			delta = -1
		}
		if f.Kind == ScreenDocument {
			m.scrollActive(delta)
			return nil
		}
		cur := ctrls[curIdx]
		if cur.group != "" {
			if next, ok := m.stepInGroup(ctrls, curIdx, cur.group, delta); ok {
				return m.moveFocus(f, next)
			}
		}
		// На главном экране Up/Down сразу переключает предпросмотр задач, если список задач не пуст.
		if f.Kind == ScreenHome && len(m.tasks) > 0 {
			for _, c := range ctrls {
				if strings.HasPrefix(c.id, "task:") {
					return m.moveFocus(f, c)
				}
			}
		}
		next := (curIdx + delta + len(ctrls)) % len(ctrls)
		return m.moveFocus(f, ctrls[next])
	case "left", "right":
		delta := 1
		if key == "left" {
			delta = -1
		}
		cur := ctrls[curIdx]
		if cur.group == "tabs" || cur.group == "team-tabs" || cur.group == "sys-tabs" {
			if next, ok := m.stepInGroup(ctrls, curIdx, cur.group, delta); ok {
				f.FocusID = next.id
				if next.run != nil {
					return next.run()
				}
			}
		}
		return nil
	case "enter":
		cur := ctrls[curIdx]
		if cur.run != nil {
			return cur.run()
		}
		return nil
	}
	return nil
}

func (m *Model) moveFocus(f *RouteFrame, target control) tea.Cmd {
	f.FocusID = target.id
	// На главном экране перемещение фокуса на задачу показывает предпросмотр БЕЗ открытия ScreenTask.
	if f.Kind == ScreenHome && strings.HasPrefix(target.id, "task:") {
		taskID := strings.TrimPrefix(target.id, "task:")
		m.previewTaskID = taskID
		if e := m.entries[taskID]; e != nil && !e.Loaded && !e.Loading {
			return m.reloadOrigin(OriginFromItem(e.Item))
		}
	}
	return nil
}

func (m *Model) stepInGroup(ctrls []control, curIdx int, group string, delta int) (control, bool) {
	var indices []int
	pos := -1
	for i, c := range ctrls {
		if c.group == group {
			if i == curIdx {
				pos = len(indices)
			}
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 || pos < 0 {
		return control{}, false
	}
	nextPos := min(len(indices)-1, max(0, pos+delta))
	return ctrls[indices[nextPos]], true
}

func (m *Model) handlePaletteKey(f *RouteFrame, msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	p := f.Palette
	switch key {
	case "esc", "ctrl+k":
		return m.pop()
	case "up", "down":
		delta := 1
		if key == "up" {
			delta = -1
		}
		matches := m.matchingCommands(p.Input.Value())
		if len(matches) > 0 {
			p.Cursor = min(len(matches)-1, max(0, p.Cursor+delta))
			f.FocusID = fmt.Sprintf("cmd:%d", p.Cursor)
		}
		return nil
	case "enter":
		matches := m.matchingCommands(p.Input.Value())
		if p.Cursor >= 0 && p.Cursor < len(matches) {
			run := matches[p.Cursor].run
			_ = m.pop()
			return run()
		}
		return nil
	}
	old := p.Input.Value()
	var cmd tea.Cmd
	p.Input, cmd = p.Input.Update(msg)
	if p.Input.Value() != old {
		p.Cursor = 0
		f.FocusID = "cmd:0"
	}
	return cmd
}

func (m *Model) handleFormKey(f *RouteFrame, msg tea.KeyPressMsg) tea.Cmd {
	form := f.Form
	if form.Pending {
		return nil
	}
	key := msg.String()
	switch key {
	case "esc":
		return m.pop()
	case "tab", "shift+tab":
		order := make([]string, 0, len(form.Fields)+1)
		for i := range form.Fields {
			order = append(order, fmt.Sprintf("field:%d", i))
		}
		order = append(order, "submit")
		idx := 0
		for i, id := range order {
			if id == f.FocusID {
				idx = i
				break
			}
		}
		if key == "tab" {
			idx = (idx + 1) % len(order)
		} else {
			idx = (idx - 1 + len(order)) % len(order)
		}
		f.FocusID = order[idx]
		return m.focusFormField(form, f.FocusID)
	}

	if f.FocusID == "submit" {
		if key == "enter" {
			return form.Submit(form.Values())
		}
		return nil
	}

	var fieldIdx int
	if _, err := fmt.Sscanf(f.FocusID, "field:%d", &fieldIdx); err == nil && fieldIdx >= 0 && fieldIdx < len(form.Fields) {
		fld := &form.Fields[fieldIdx]
		if len(fld.Options) > 0 {
			switch key {
			case "up", "left":
				fld.Index = (fld.Index - 1 + len(fld.Options)) % len(fld.Options)
			case "down", "right":
				fld.Index = (fld.Index + 1) % len(fld.Options)
			case "enter":
				return form.Submit(form.Values())
			}
			return nil
		}
		if fld.Area != nil {
			updated, cmd := fld.Area.Update(msg)
			*fld.Area = updated
			return cmd
		}
		if key == "enter" {
			return form.Submit(form.Values())
		}
		var cmd tea.Cmd
		fld.Input, cmd = fld.Input.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) handleMouseClick(msg tea.MouseClickMsg) tea.Cmd {
	if msg.Button != tea.MouseLeft {
		return nil
	}
	_, hits := m.RenderScreen()
	for _, h := range hits {
		if msg.Y == h.y && msg.X >= h.x && msg.X < h.end {
			f := m.top()
			f.FocusID = h.ctrl.id
			if h.ctrl.run != nil {
				return h.ctrl.run()
			}
			return nil
		}
	}
	return nil
}

func (m *Model) handleMouseWheel(msg tea.MouseWheelMsg) tea.Cmd {
	switch msg.Button {
	case tea.MouseWheelUp:
		m.scrollActive(-3)
	case tea.MouseWheelDown:
		m.scrollActive(3)
	}
	return nil
}

func (m *Model) scrollActive(delta int) {
	f := m.top()
	if f.Kind == ScreenHome {
		m.homeScroll = max(0, m.homeScroll+delta)
		return
	}
	f.Scroll = max(0, f.Scroll+delta)
}

func (m *Model) setActiveScroll(pos int) {
	f := m.top()
	if f.Kind == ScreenHome {
		m.homeScroll = max(0, pos)
		return
	}
	f.Scroll = max(0, pos)
}
