package inlinehelper

import (
	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
)

// Theme содержит адаптивную палитру стилей Lip Gloss v2 для светлых и темных терминалов.
type Theme struct {
	HasDark bool
	Brand   lipgloss.Style
	Strong  lipgloss.Style
	Muted   lipgloss.Style
	OK      lipgloss.Style
	Warn    lipgloss.Style
	Err     lipgloss.Style
	Cursor  lipgloss.Style
	Section lipgloss.Style
	Spinner lipgloss.Style
	Border  lipgloss.Style
}

// NewTheme строит 5-цветную семантическую палитру CTX (Warm Stone, Terracotta, Emerald, Amber, Crimson)
// с использованием lipgloss.LightDark без блокирующего I/O.
func NewTheme(hasDark bool) Theme {
	ld := lipgloss.LightDark(hasDark)
	return Theme{
		HasDark: hasDark,
		Brand:   lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#C2410C"), lipgloss.Color("#FB923C"))),
		Strong:  lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#1C1917"), lipgloss.Color("#F5F5F4"))),
		Muted:   lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#78716C"), lipgloss.Color("#A8A29E"))),
		OK:      lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#047857"), lipgloss.Color("#34D399"))),
		Warn:    lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#B45309"), lipgloss.Color("#FBBF24"))),
		Err:     lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#BE123C"), lipgloss.Color("#FB7185"))),
		Cursor:  lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#C2410C"), lipgloss.Color("#FB923C"))),
		Section: lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#292524"), lipgloss.Color("#E7E5E4"))),
		Spinner: lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#C2410C"), lipgloss.Color("#FB923C"))),
		Border:  lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#D6D3D1"), lipgloss.Color("#44403C"))),
	}
}

// modeKeyMap реализует help.KeyMap для текущего режима inline-помощника.
type modeKeyMap struct {
	short []key.Binding
	full  [][]key.Binding
}

func (k modeKeyMap) ShortHelp() []key.Binding  { return k.short }
func (k modeKeyMap) FullHelp() [][]key.Binding { return k.full }

func kb(keys, desc string) key.Binding {
	return key.NewBinding(key.WithKeys(keys), key.WithHelp(keys, desc))
}

func keyMapForMode(mode helperMode, agent string, canReject bool) modeKeyMap {
	switch mode {
	case modeWorktrees:
		nav := kb("up/down", "выбор")
		goKey := kb("enter", "запустить "+agent)
		focus := kb("f", "фокус")
		tab := kb("tab", "агент")
		back := kb("esc", "назад")
		return modeKeyMap{
			short: []key.Binding{nav, goKey, focus, tab, back},
			full:  [][]key.Binding{{nav, goKey, focus}, {tab, back}},
		}
	case modeStart:
		next := kb("enter", "далее")
		back := kb("esc", "отмена")
		return modeKeyMap{
			short: []key.Binding{next, back},
			full:  [][]key.Binding{{next, back}},
		}
	case modeStartDone:
		open := kb("enter", "открыть "+agent)
		tab := kb("tab", "агент")
		back := kb("esc", "в меню")
		return modeKeyMap{
			short: []key.Binding{open, tab, back},
			full:  [][]key.Binding{{open, tab, back}},
		}
	case modeApproveList:
		nav := kb("up/down", "выбор")
		open := kb("enter", "просмотр")
		approve := kb("a", "утвердить")
		back := kb("esc", "назад")
		if canReject {
			reject := kb("r", "отклонить")
			return modeKeyMap{
				short: []key.Binding{nav, open, approve, reject, back},
				full:  [][]key.Binding{{nav, open, approve}, {reject, back}},
			}
		}
		return modeKeyMap{
			short: []key.Binding{nav, open, approve, back},
			full:  [][]key.Binding{{nav, open, approve, back}},
		}
	case modeApproveDetail:
		scroll := kb("up/down", "прокрутка")
		approve := kb("a", "утвердить")
		back := kb("esc", "назад")
		if canReject {
			reject := kb("r", "отклонить")
			return modeKeyMap{
				short: []key.Binding{scroll, approve, reject, back},
				full:  [][]key.Binding{{scroll, approve}, {reject, back}},
			}
		}
		return modeKeyMap{
			short: []key.Binding{scroll, approve, back},
			full:  [][]key.Binding{{scroll, approve, back}},
		}
	case modeDone:
		nav := kb("up/down", "выбор")
		quick := kb("1-3", "быстро")
		run := kb("enter", "выполнить")
		back := kb("esc", "назад")
		return modeKeyMap{
			short: []key.Binding{nav, quick, run, back},
			full:  [][]key.Binding{{nav, quick}, {run, back}},
		}
	case modeSearch:
		run := kb("enter", "искать")
		back := kb("esc", "в меню")
		return modeKeyMap{
			short: []key.Binding{run, back},
			full:  [][]key.Binding{{run, back}},
		}
	case modeUnlock:
		unlock := kb("enter/u", "разблокировать")
		back := kb("esc", "назад")
		return modeKeyMap{
			short: []key.Binding{unlock, back},
			full:  [][]key.Binding{{unlock, back}},
		}
	default:
		nav := kb("up/down", "выбор")
		quick := kb("1-9", "быстро")
		run := kb("enter", "выполнить")
		tab := kb("tab", "агент")
		ref := kb("r", "обновить")
		more := kb("?", "справка")
		quit := kb("q", "выход")
		return modeKeyMap{
			short: []key.Binding{nav, quick, run, tab, more, quit},
			full:  [][]key.Binding{{nav, quick, run}, {tab, ref, more, quit}},
		}
	}
}
