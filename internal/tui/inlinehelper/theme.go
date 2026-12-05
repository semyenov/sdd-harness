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

// NewTheme строит палитру с использованием lipgloss.LightDark без блокирующего I/O.
func NewTheme(hasDark bool) Theme {
	ld := lipgloss.LightDark(hasDark)
	return Theme{
		HasDark: hasDark,
		Brand:   lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#1D4ED8"), lipgloss.Color("#60A5FA"))),
		Strong:  lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#111827"), lipgloss.Color("#F3F4F6"))),
		Muted:   lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#6B7280"), lipgloss.Color("#9CA3AF"))),
		OK:      lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#15803D"), lipgloss.Color("#4ADE80"))),
		Warn:    lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#B45309"), lipgloss.Color("#FBBF24"))),
		Err:     lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#B91C1C"), lipgloss.Color("#F87171"))),
		Cursor:  lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#0E7490"), lipgloss.Color("#22D3EE"))),
		Section: lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#1F2937"), lipgloss.Color("#E5E7EB"))),
		Spinner: lipgloss.NewStyle().Bold(true).Foreground(ld(lipgloss.Color("#0E7490"), lipgloss.Color("#38BDF8"))),
		Border:  lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#D1D5DB"), lipgloss.Color("#374151"))),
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
		back := kb("esc", "назад")
		return modeKeyMap{
			short: []key.Binding{nav, open, back},
			full:  [][]key.Binding{{nav, open, back}},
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
