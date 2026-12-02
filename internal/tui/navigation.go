package tui

import (
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

type page struct {
	title   string
	focus   string
	scroll  int
	notice  string
	doc     *document
	form    *form
	palette *palette
	section section
}

type document struct {
	content string
	style   string
	loading bool
	actions []control
}

type openedDocument struct {
	doc   *document
	value string
	err   error
}

func (a *App) showDocument(title, content, style string, actions ...control) {
	a.push(&page{title: title, focus: firstAction(actions), doc: &document{
		content: content, style: style, actions: actions,
	}})
}

func firstAction(controls []control) string {
	for _, control := range controls {
		if control.run != nil {
			return control.id
		}
	}
	return "back"
}

func (a *App) loadDocument(title, style string, read func() (string, error)) tea.Cmd {
	a.showDocument(title, "", style)
	doc := a.currentPage().doc
	doc.loading = true
	return func() tea.Msg {
		text, err := read()
		return openedDocument{doc: doc, value: text, err: err}
	}
}

func (a *App) receiveDocument(msg openedDocument) {
	msg.doc.loading = false
	msg.doc.content = msg.value
	if msg.err != nil {
		msg.doc.content = a.safe(msg.err.Error())
		msg.doc.style = ""
	}
}

type form struct {
	fields  []field
	confirm string
	submit  func([]string) tea.Cmd
	preview func([]string) string
	pending bool
}

type field struct {
	label   string
	input   textinput.Model
	area    *textarea.Model
	options []option
	index   int
}

type option struct {
	label string
	value string
}

func textField(label, value string) field {
	input := textinput.New()
	input.CharLimit = 1024
	input.SetValue(value)
	return field{label: label, input: input}
}

func multilineField(label string) field {
	area := textarea.New()
	area.Prompt = ""
	area.ShowLineNumbers = false
	area.SetHeight(4)
	area.CharLimit = 20000
	return field{label: label, area: &area}
}

func selectField(label string, options []option, selected string) field {
	f := field{label: label, options: options}
	for i, o := range options {
		if o.value == selected {
			f.index = i
			break
		}
	}
	return f
}

func choices(values ...string) []option {
	out := make([]option, 0, len(values))
	for _, v := range values {
		out = append(out, option{label: v, value: v})
	}
	return out
}

func (f *field) value() string {
	switch {
	case len(f.options) > 0:
		return f.options[f.index].value
	case f.area != nil:
		return f.area.Value()
	default:
		return f.input.Value()
	}
}

func (f *form) values() []string {
	out := make([]string, len(f.fields))
	for i := range f.fields {
		out[i] = f.fields[i].value()
	}
	return out
}

func (a *App) showForm(title string, f *form) tea.Cmd {
	p := &page{title: title, form: f, focus: "submit"}
	if len(f.fields) > 0 {
		p.focus = "field:0"
	}
	a.push(p)
	return a.focus(p.focus)
}

func (a *App) activeField() *field {
	p := a.currentPage()
	if p == nil || p.form == nil || p.form.pending {
		return nil
	}
	id, ok := strings.CutPrefix(p.focus, "field:")
	if !ok {
		return nil
	}
	index, err := strconv.Atoi(id)
	if err != nil || index < 0 || index >= len(p.form.fields) {
		return nil
	}
	return &p.form.fields[index]
}

func (a *App) editing() bool {
	if p := a.currentPage(); p != nil {
		if p.palette != nil {
			return p.focus != "back"
		}
		f := a.activeField()
		return f != nil && len(f.options) == 0
	}
	return a.rootFocus == "composer" && a.activeTask() != nil && a.activeTask().chat.turn == nil
}

func (a *App) blur() {
	if p := a.currentPage(); p != nil {
		if f := a.activeField(); f != nil {
			f.input.Blur()
			if f.area != nil {
				f.area.Blur()
			}
		}
		return
	}
	if task := a.activeTask(); task != nil {
		task.chat.composer.Blur()
	}
}

func (a *App) focus(id string) tea.Cmd {
	a.blur()
	a.setFocus(id)
	a.ensureFocusVisible()
	if p := a.currentPage(); p != nil {
		if f := a.activeField(); f != nil && len(f.options) == 0 {
			f.input.SetWidth(max(8, a.width-6))
			if f.area != nil {
				f.area.SetWidth(max(8, a.width-6))
				return f.area.Focus()
			}
			return f.input.Focus()
		}
		return nil
	}
	if task := a.activeTask(); task != nil && id == "composer" && task.chat.turn == nil {
		return task.chat.composer.Focus()
	}
	return nil
}

func (a *App) edit(msg tea.Msg) tea.Cmd {
	if p := a.currentPage(); p != nil {
		if p.palette != nil {
			return a.editPalette(p.palette, msg)
		}
		if f := a.activeField(); f != nil && len(f.options) == 0 {
			if f.area != nil {
				m, cmd := f.area.Update(msg)
				*f.area = m
				return cmd
			}
			if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "enter" {
				return a.moveFocus(false)
			}
			m, cmd := f.input.Update(msg)
			f.input = m
			return cmd
		}
		return nil
	}
	if task := a.activeTask(); task != nil && a.rootFocus == "composer" && task.chat.turn == nil {
		m, cmd := task.chat.composer.Update(msg)
		task.chat.composer = m
		return cmd
	}
	return nil
}

func (a *App) moveWithin(key string) tea.Cmd {
	if f := a.activeField(); f != nil && len(f.options) > 0 {
		step := 1
		if key == "left" || key == "up" {
			step = -1
		}
		f.index = (f.index + step + len(f.options)) % len(f.options)
		return nil
	}
	scene := a.scene()
	c, ok := scene.control(a.focusID())
	if !ok || c.group == "" {
		if key == "up" || key == "down" {
			a.scrollKey(key)
		}
		return nil
	}
	group := scene.group(c.group)
	for i, other := range group {
		if other.id == c.id {
			next := i + 1
			if key == "up" || key == "left" {
				next = i - 1
			}
			return a.focus(group[min(max(0, next), len(group)-1)].id)
		}
	}
	return nil
}

func (a *App) moveFocus(reverse bool) tea.Cmd {
	if p := a.currentPage(); p != nil && p.palette != nil {
		if p.focus == "back" {
			return a.focus("command:" + strconv.Itoa(p.palette.cursor))
		}
		return a.focus("back")
	}
	scene := a.scene()
	controls := scene.focusOrder()
	if len(controls) == 0 {
		return nil
	}
	step := 1
	start := -1
	if reverse {
		step, start = -1, 0
	}
	for i, c := range controls {
		if c.id == a.focusID() || (c.group != "" && scene.inGroup(a.focusID(), c.group)) {
			start = i
			break
		}
	}
	index := (start + step + len(controls)) % len(controls)
	next := controls[index]
	if next.group == "tasks" && scene.inGroup("task:"+a.cursor, "tasks") {
		return a.focus("task:" + a.cursor)
	}
	if next.group == "views" && a.activeTask() != nil {
		return a.focus(viewID(a.activeTask().view))
	}
	return a.focus(next.id)
}
