// Package tui implements the streamlined 3-workspace interactive Operator TUI (ctx tui)
// on the Charm v2 (charm.land) ecosystem.
package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme holds an adaptive 4-tier dark/light Lip Gloss v2 palette calibrated for terminal luminance.
// Full rounded borders are reserved exclusively for floating overlays; workspace panes rely on
// negative space, subtle structural dividers, and left-rail focus accents.
type Theme struct {
	IsDark bool

	// 4-tier semantic color tokens
	Canvas     color.Color // Tier 1: calm terminal canvas
	Surface    color.Color // Tier 1: elevated surface (callout, modal, footer)
	Border     color.Color // Tier 2: subtle structural divider
	Fg         color.Color // Tier 3: high-contrast primary foreground
	Muted      color.Color // Tier 3: muted secondary metadata
	Accent     color.Color // Tier 4: single focus accent
	AccentSoft color.Color
	Highlight  color.Color

	// Semantic status tokens (used strictly for statuses/alerts)
	Success color.Color
	Warn    color.Color
	Danger  color.Color
	Info    color.Color

	// Precomposed styles
	TopBar         lipgloss.Style
	Brand          lipgloss.Style
	TabActive      lipgloss.Style
	TabInactive    lipgloss.Style
	SubTabActive   lipgloss.Style
	SubTabInactive lipgloss.Style
	PaneActive     lipgloss.Style
	PaneInactive   lipgloss.Style
	Divider        lipgloss.Style
	NextStepBar    lipgloss.Style
	NextStepKey    lipgloss.Style
	SectionTitle   lipgloss.Style
	MutedText      lipgloss.Style
	SelectedRow    lipgloss.Style
	Row            lipgloss.Style
	BadgeOK        lipgloss.Style
	BadgeWarn      lipgloss.Style
	BadgeDanger    lipgloss.Style
	BadgeInfo      lipgloss.Style
	BadgeMuted     lipgloss.Style
	FooterBar      lipgloss.Style
	KeyHint        lipgloss.Style
	ToastInfo      lipgloss.Style
	ToastSuccess   lipgloss.Style
	ToastError     lipgloss.Style
	ModalBox       lipgloss.Style
	ModalTitle     lipgloss.Style
	DiffAdd        lipgloss.Style
	DiffDel        lipgloss.Style
	DiffHunk       lipgloss.Style
	ButtonPrimary  lipgloss.Style
	ButtonSubtle   lipgloss.Style
	StageActive    lipgloss.Style
	StageDone      lipgloss.Style
	StagePending   lipgloss.Style
	RoleAnalytics  lipgloss.Style
	RoleArch       lipgloss.Style
	RoleCode       lipgloss.Style
}

// NewTheme constructs an adaptive 4-tier dark or light theme matching terminal background luminance.
func NewTheme(isDark bool) Theme {
	t := Theme{IsDark: isDark}
	if isDark {
		t.Canvas = lipgloss.Color("#0E1116")
		t.Surface = lipgloss.Color("#161B22")
		t.Border = lipgloss.Color("#2A2E37")
		t.Fg = lipgloss.Color("#E5E7EB")
		t.Muted = lipgloss.Color("#9CA3AF")
		t.Accent = lipgloss.Color("#8B7CF6")
		t.AccentSoft = lipgloss.Color("#C4B5FD")
		t.Highlight = lipgloss.Color("#1E1B4B")
		t.Success = lipgloss.Color("#34D399")
		t.Warn = lipgloss.Color("#FBBF24")
		t.Danger = lipgloss.Color("#F87171")
		t.Info = lipgloss.Color("#60A5FA")
	} else {
		t.Canvas = lipgloss.Color("#FFFFFF")
		t.Surface = lipgloss.Color("#F3F4F6")
		t.Border = lipgloss.Color("#D1D5DB")
		t.Fg = lipgloss.Color("#111827")
		t.Muted = lipgloss.Color("#4B5563")
		t.Accent = lipgloss.Color("#5B21B6")
		t.AccentSoft = lipgloss.Color("#6D28D9")
		t.Highlight = lipgloss.Color("#EDE9FE")
		t.Success = lipgloss.Color("#047857")
		t.Warn = lipgloss.Color("#B45309")
		t.Danger = lipgloss.Color("#B91C1C")
		t.Info = lipgloss.Color("#1D4ED8")
	}

	leftRailActive := lipgloss.Border{Left: "|"}
	leftRailInactive := lipgloss.Border{Left: " "}

	t.TopBar = lipgloss.NewStyle().
		Foreground(t.Fg).
		Padding(0, 1).
		Border(lipgloss.NormalBorder(), false, false, true, false).
		BorderForeground(t.Border)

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

	t.SubTabActive = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.AccentSoft).
		Underline(true)

	t.SubTabInactive = lipgloss.NewStyle().
		Foreground(t.Muted)

	t.PaneActive = lipgloss.NewStyle().
		Border(leftRailActive, false, false, false, true).
		BorderForeground(t.Accent).
		Padding(0, 1)

	t.PaneInactive = lipgloss.NewStyle().
		Border(leftRailInactive, false, false, false, true).
		Padding(0, 1)

	t.Divider = lipgloss.NewStyle().
		Foreground(t.Border)

	t.NextStepBar = lipgloss.NewStyle().
		Foreground(t.Fg).
		Background(t.Surface).
		Border(leftRailActive, false, false, false, true).
		BorderForeground(t.Accent).
		Padding(0, 1)

	t.NextStepKey = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.AccentSoft)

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

	t.BadgeOK = lipgloss.NewStyle().Bold(true).Foreground(t.Success)
	t.BadgeWarn = lipgloss.NewStyle().Bold(true).Foreground(t.Warn)
	t.BadgeDanger = lipgloss.NewStyle().Bold(true).Foreground(t.Danger)
	t.BadgeInfo = lipgloss.NewStyle().Bold(true).Foreground(t.Info)
	t.BadgeMuted = lipgloss.NewStyle().Foreground(t.Muted)

	t.FooterBar = lipgloss.NewStyle().
		Foreground(t.Muted).
		Background(t.Surface).
		Padding(0, 1)

	t.KeyHint = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.AccentSoft)

	t.ToastInfo = lipgloss.NewStyle().Foreground(t.Info).Bold(true).Padding(0, 1)
	t.ToastSuccess = lipgloss.NewStyle().Foreground(t.Success).Bold(true).Padding(0, 1)
	t.ToastError = lipgloss.NewStyle().Foreground(t.Danger).Bold(true).Padding(0, 1)

	// Full rounded border reserved strictly for floating overlays.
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

	t.ButtonPrimary = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Fg).
		Background(t.Accent).
		Padding(0, 1)

	t.ButtonSubtle = lipgloss.NewStyle().
		Foreground(t.AccentSoft).
		Background(t.Surface).
		Padding(0, 1)

	t.StageActive = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Fg).
		Background(t.Highlight).
		Padding(0, 1)

	t.StageDone = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Success)

	t.StagePending = lipgloss.NewStyle().
		Foreground(t.Muted)

	t.RoleAnalytics = lipgloss.NewStyle().Bold(true).Foreground(t.Warn)
	t.RoleArch = lipgloss.NewStyle().Bold(true).Foreground(t.Info)
	t.RoleCode = lipgloss.NewStyle().Bold(true).Foreground(t.Success)

	return t
}

// GlamourStyle returns the standard Glamour v2 stylesheet matching the active theme.
func (t Theme) GlamourStyle() string {
	if t.IsDark {
		return "dark"
	}
	return "light"
}
