// Package tui implements the full-lifecycle interactive Operator TUI (ctx tui)
// on the Charm v2 (charm.land) ecosystem.
package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme holds Crush/Glow-inspired adaptive Lip Gloss v2 styles calibrated for dark or light terminals.
type Theme struct {
	IsDark bool

	// Semantic color tokens
	Accent     color.Color
	AccentSoft color.Color
	Success    color.Color
	Warn       color.Color
	Danger     color.Color
	Info       color.Color
	Fg         color.Color
	Muted      color.Color
	Border     color.Color
	Surface    color.Color
	Highlight  color.Color

	// Precomposed styles
	HeaderBar     lipgloss.Style
	Brand         lipgloss.Style
	TabActive     lipgloss.Style
	TabInactive   lipgloss.Style
	TabBar        lipgloss.Style
	Panel         lipgloss.Style
	PanelActive   lipgloss.Style
	SectionTitle  lipgloss.Style
	MutedText     lipgloss.Style
	SelectedRow   lipgloss.Style
	Row           lipgloss.Style
	BadgeOK       lipgloss.Style
	BadgeWarn     lipgloss.Style
	BadgeDanger   lipgloss.Style
	BadgeInfo     lipgloss.Style
	BadgeMuted    lipgloss.Style
	StepDone      lipgloss.Style
	StepActive    lipgloss.Style
	StepPending   lipgloss.Style
	FooterBar     lipgloss.Style
	KeyHint       lipgloss.Style
	ToastInfo     lipgloss.Style
	ToastSuccess  lipgloss.Style
	ToastError    lipgloss.Style
	ModalBox      lipgloss.Style
	ModalTitle    lipgloss.Style
	DiffAdd       lipgloss.Style
	DiffDel       lipgloss.Style
	DiffHunk      lipgloss.Style
}

// NewTheme constructs an adaptive dark or light theme matching terminal background luminance.
func NewTheme(isDark bool) Theme {
	t := Theme{IsDark: isDark}
	if isDark {
		t.Accent = lipgloss.Color("#8B7CF6")
		t.AccentSoft = lipgloss.Color("#C4B5FD")
		t.Success = lipgloss.Color("#34D399")
		t.Warn = lipgloss.Color("#FBBF24")
		t.Danger = lipgloss.Color("#F87171")
		t.Info = lipgloss.Color("#60A5FA")
		t.Fg = lipgloss.Color("#E5E7EB")
		t.Muted = lipgloss.Color("#9CA3AF")
		t.Border = lipgloss.Color("#374151")
		t.Surface = lipgloss.Color("#1F2937")
		t.Highlight = lipgloss.Color("#312E81")
	} else {
		t.Accent = lipgloss.Color("#5B21B6")
		t.AccentSoft = lipgloss.Color("#6D28D9")
		t.Success = lipgloss.Color("#047857")
		t.Warn = lipgloss.Color("#B45309")
		t.Danger = lipgloss.Color("#B91C1C")
		t.Info = lipgloss.Color("#1D4ED8")
		t.Fg = lipgloss.Color("#111827")
		t.Muted = lipgloss.Color("#4B5563")
		t.Border = lipgloss.Color("#D1D5DB")
		t.Surface = lipgloss.Color("#F3F4F6")
		t.Highlight = lipgloss.Color("#EDE9FE")
	}

	t.HeaderBar = lipgloss.NewStyle().
		Foreground(t.Fg).
		Background(t.Surface).
		Padding(0, 1)

	t.Brand = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.AccentSoft)

	t.TabActive = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Fg).
		Background(t.Highlight).
		Padding(0, 1)

	t.TabInactive = lipgloss.NewStyle().
		Foreground(t.Muted).
		Padding(0, 1)

	t.TabBar = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), false, false, true, false).
		BorderForeground(t.Border)

	t.Panel = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Border).
		Padding(0, 1)

	t.PanelActive = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Accent).
		Padding(0, 1)

	t.SectionTitle = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.AccentSoft)

	t.MutedText = lipgloss.NewStyle().
		Foreground(t.Muted)

	t.SelectedRow = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Fg).
		Background(t.Highlight)

	t.Row = lipgloss.NewStyle().
		Foreground(t.Fg)

	t.BadgeOK = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Success)

	t.BadgeWarn = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Warn)

	t.BadgeDanger = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Danger)

	t.BadgeInfo = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Info)

	t.BadgeMuted = lipgloss.NewStyle().
		Foreground(t.Muted)

	t.StepDone = lipgloss.NewStyle().Bold(true).Foreground(t.Success)
	t.StepActive = lipgloss.NewStyle().Bold(true).Foreground(t.AccentSoft)
	t.StepPending = lipgloss.NewStyle().Foreground(t.Muted)

	t.FooterBar = lipgloss.NewStyle().
		Foreground(t.Muted).
		Background(t.Surface).
		Padding(0, 1)

	t.KeyHint = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.AccentSoft)

	t.ToastInfo = lipgloss.NewStyle().
		Foreground(t.Info).
		Bold(true).
		Padding(0, 1)

	t.ToastSuccess = lipgloss.NewStyle().
		Foreground(t.Success).
		Bold(true).
		Padding(0, 1)

	t.ToastError = lipgloss.NewStyle().
		Foreground(t.Danger).
		Bold(true).
		Padding(0, 1)

	t.ModalBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Accent).
		Background(t.Surface).
		Foreground(t.Fg).
		Padding(1, 2)

	t.ModalTitle = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.AccentSoft)

	t.DiffAdd = lipgloss.NewStyle().Foreground(t.Success)
	t.DiffDel = lipgloss.NewStyle().Foreground(t.Danger)
	t.DiffHunk = lipgloss.NewStyle().Foreground(t.Info).Bold(true)

	return t
}

// GlamourStyle returns the standard Glamour v2 stylesheet matching the active theme.
func (t Theme) GlamourStyle() string {
	if t.IsDark {
		return "dark"
	}
	return "light"
}
