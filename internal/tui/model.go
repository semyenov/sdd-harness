package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// Tab identifies the active top-level TUI view.
type Tab int

const (
	TabSpecs Tab = iota
	TabProposals
	TabSearch
	TabLive
)

var tabNames = []string{"1 Specs", "2 Proposals", "3 Search", "4 Live"}
var agentCycle = []string{"agy", "codex", "pigo"}

// Options configures the Bubble Tea TUI session.
type Options struct {
	Client       *Client
	RepoDir      string
	WorktreesDir string
	SockPath     string
	DefaultAgent string
	// BuildChatCmd builds the *exec.Cmd handed to tea.ExecProcess for interactive agent chat.
	BuildChatCmd func(agent, worktreeDir string) *exec.Cmd
}

// Messages emitted by async Bubble Tea commands.
type snapshotMsg struct {
	health       *HealthInfo
	actor        *ActorInfo
	specs        []store.SpecRecord
	localSpecs   []SpecListItem
	proposals    []store.ProposalRecord
	worktrees    []WorktreeInfo
	specIssues   []openspec.Issue
	harnessdLive bool
	err          error
}

type specDetailMsg struct {
	spec *store.SpecRecord
	err  error
}

type searchResultsMsg struct {
	query string
	hits  []store.SearchHit
	err   error
}

type actionToastMsg struct {
	text  string
	isErr bool
}

type sseEventMsg struct {
	event contracts.Event
}

type chatFinishedMsg struct {
	err error
}

// Model is the root Bubble Tea tea.Model for ctx tui.
type Model struct {
	opts       Options
	ctx        context.Context
	cancel     context.CancelFunc
	sseCh      chan contracts.Event
	width      int
	height     int
	activeTab  Tab
	agentIdx   int

	health       *HealthInfo
	actor        *ActorInfo
	harnessdLive bool
	specIssues   []openspec.Issue

	specs          []store.SpecRecord
	specItems      []SpecListItem
	specCursor     int
	specFileCursor int
	previewScroll  int
	specBodies     map[string]string

	proposals      []store.ProposalRecord
	proposalCursor int

	searchInput  textinput.Model
	searchFocus  bool
	searchHits   []store.SearchHit
	searchCursor int
	lastQuery    string

	worktrees      []WorktreeInfo
	worktreeCursor int
	events         []contracts.Event

	// Inline new-proposal modal
	modalOpen  bool
	modalFocus int // 0=title, 1=body
	titleInput textinput.Model
	bodyInput  textinput.Model

	toast      string
	toastIsErr bool
}

// NewModel initializes the Bubble Tea TUI state.
func NewModel(opts Options) Model {
	if opts.WorktreesDir == "" && opts.RepoDir != "" {
		opts.WorktreesDir = filepath.Join(opts.RepoDir, ".worktrees")
	}
	if opts.SockPath == "" {
		opts.SockPath = "/tmp/sdd-harnessd.sock"
	}
	agentIdx := 0
	for i, a := range agentCycle {
		if a == opts.DefaultAgent {
			agentIdx = i
			break
		}
	}

	si := textinput.New()
	si.Placeholder = "Search specs, decisions, RISKINT-168, Russian FTS..."
	si.CharLimit = 200
	si.Width = 50

	ti := textinput.New()
	ti.Placeholder = "Proposal title (e.g. ADR-012 Cache key format)"
	ti.CharLimit = 140
	ti.Width = 56

	bi := textinput.New()
	bi.Placeholder = "Proposal body (Markdown)"
	bi.CharLimit = 2000
	bi.Width = 56

	ctx, cancel := context.WithCancel(context.Background())
	return Model{
		opts:        opts,
		ctx:         ctx,
		cancel:      cancel,
		sseCh:       make(chan contracts.Event, 64),
		width:       110,
		height:      32,
		agentIdx:    agentIdx,
		specBodies:  make(map[string]string),
		searchInput: si,
		titleInput:  ti,
		bodyInput:   bi,
		toast:       "Connecting to control-plane...",
	}
}

// Run starts the full-screen Bubble Tea TUI program.
func Run(opts Options) error {
	m := NewModel(opts)
	defer m.cancel()
	go m.opts.Client.StreamEvents(m.ctx, m.sseCh)

	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.refreshCmd(), waitSSECmd(m.sseCh))
}

// ActiveAgent returns the currently selected agent CLI name.
func (m Model) ActiveAgent() string {
	return agentCycle[m.agentIdx%len(agentCycle)]
}

// ActiveTab returns the currently visible tab.
func (m Model) ActiveTab() Tab {
	return m.activeTab
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if w := m.width - 10; w > 20 {
			m.searchInput.Width = min(w, 70)
		}
		return m, nil

	case snapshotMsg:
		if msg.health != nil {
			m.health = msg.health
		}
		if msg.actor != nil {
			m.actor = msg.actor
		}
		m.harnessdLive = msg.harnessdLive
		m.specIssues = msg.specIssues
		if msg.specs != nil {
			m.specs = msg.specs
		}
		m.specItems = mergeSpecItems(m.specs, msg.localSpecs)
		m.specCursor = clamp(m.specCursor, len(m.specItems))
		if len(m.specItems) > 0 {
			m.specFileCursor = clamp(m.specFileCursor, len(m.specItems[m.specCursor].Files))
		} else {
			m.specFileCursor = 0
		}
		if msg.proposals != nil {
			m.proposals = msg.proposals
			m.proposalCursor = clamp(m.proposalCursor, len(m.proposals))
		}
		if msg.worktrees != nil {
			m.worktrees = msg.worktrees
			m.worktreeCursor = clamp(m.worktreeCursor, len(m.worktrees))
		}
		if msg.err != nil {
			m.toast = "Sync error: " + msg.err.Error()
			m.toastIsErr = true
		} else {
			m.toast = fmt.Sprintf("Synced (%d specs/changes, %d proposals, %d worktrees)", len(m.specItems), len(m.proposals), len(m.worktrees))
			m.toastIsErr = false
		}
		if len(m.specItems) > 0 && m.specItems[m.specCursor].Kind == "hub" {
			slug := m.specItems[m.specCursor].Slug
			if _, ok := m.specBodies[slug]; !ok {
				return m, m.fetchSpecDetailCmd(slug)
			}
		}
		return m, nil

	case specDetailMsg:
		if msg.err == nil && msg.spec != nil {
			m.specBodies[msg.spec.Slug] = msg.spec.BodyText
		}
		return m, nil

	case searchResultsMsg:
		if msg.err != nil {
			m.toast = "Search failed: " + msg.err.Error()
			m.toastIsErr = true
			return m, nil
		}
		m.lastQuery = msg.query
		m.searchHits = msg.hits
		m.searchCursor = 0
		m.toast = fmt.Sprintf("Search %q: %d hit(s)", msg.query, len(msg.hits))
		m.toastIsErr = false
		return m, nil

	case actionToastMsg:
		m.toast = msg.text
		m.toastIsErr = msg.isErr
		if !msg.isErr {
			return m, m.refreshCmd()
		}
		return m, nil

	case sseEventMsg:
		m.events = append([]contracts.Event{msg.event}, m.events...)
		if len(m.events) > 50 {
			m.events = m.events[:50]
		}
		m.toast = fmt.Sprintf("Live #%d [%s] %s", msg.event.Seq, msg.event.Kind, msg.event.Summary)
		m.toastIsErr = false
		return m, tea.Batch(waitSSECmd(m.sseCh), m.refreshCmd())

	case chatFinishedMsg:
		if msg.err != nil {
			m.toast = "Agent exited: " + msg.err.Error()
			m.toastIsErr = true
		} else {
			m.toast = "Returned from interactive agent session"
			m.toastIsErr = false
		}
		return m, m.refreshCmd()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		m.cancel()
		return m, tea.Quit
	}

	// Modal mode for new proposal entry.
	if m.modalOpen {
		switch msg.String() {
		case "esc":
			m.modalOpen = false
			m.titleInput.Blur()
			m.bodyInput.Blur()
			return m, nil
		case "tab", "shift+tab":
			if m.modalFocus == 0 {
				m.modalFocus = 1
				m.titleInput.Blur()
				m.bodyInput.Focus()
			} else {
				m.modalFocus = 0
				m.bodyInput.Blur()
				m.titleInput.Focus()
			}
			return m, nil
		case "enter":
			title := strings.TrimSpace(m.titleInput.Value())
			body := strings.TrimSpace(m.bodyInput.Value())
			if title == "" || body == "" {
				m.toast = "Both title and body are required"
				m.toastIsErr = true
				return m, nil
			}
			m.modalOpen = false
			m.titleInput.SetValue("")
			m.bodyInput.SetValue("")
			m.titleInput.Blur()
			m.bodyInput.Blur()
			return m, m.createProposalCmd(title, body)
		}
		var cmd tea.Cmd
		if m.modalFocus == 0 {
			m.titleInput, cmd = m.titleInput.Update(msg)
		} else {
			m.bodyInput, cmd = m.bodyInput.Update(msg)
		}
		return m, cmd
	}

	// Search input focus mode.
	if m.activeTab == TabSearch && m.searchFocus {
		switch msg.String() {
		case "esc":
			m.searchFocus = false
			m.searchInput.Blur()
			return m, nil
		case "enter":
			q := strings.TrimSpace(m.searchInput.Value())
			m.searchFocus = false
			m.searchInput.Blur()
			if q == "" {
				return m, nil
			}
			return m, m.searchCmd(q)
		}
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		return m, cmd
	}

	switch msg.String() {
	case "q":
		m.cancel()
		return m, tea.Quit
	case "1":
		m.activeTab = TabSpecs
		return m, nil
	case "2":
		m.activeTab = TabProposals
		return m, nil
	case "3":
		m.activeTab = TabSearch
		m.searchFocus = true
		m.searchInput.Focus()
		return m, textinput.Blink
	case "4":
		m.activeTab = TabLive
		return m, nil
	case "tab":
		m.activeTab = Tab((int(m.activeTab) + 1) % len(tabNames))
		return m, nil
	case "shift+tab":
		m.activeTab = Tab((int(m.activeTab) + len(tabNames) - 1) % len(tabNames))
		return m, nil
	case "g":
		m.agentIdx = (m.agentIdx + 1) % len(agentCycle)
		m.toast = "Active agent switched to: " + m.ActiveAgent()
		m.toastIsErr = false
		return m, nil
	case "r":
		m.toast = "Refreshing..."
		m.toastIsErr = false
		return m, m.refreshCmd()
	case "s":
		m.toast = "Triggering Git/Confluence sync..."
		m.toastIsErr = false
		return m, m.triggerSyncCmd()
	case "/":
		if m.activeTab == TabSearch {
			m.searchFocus = true
			m.searchInput.Focus()
			return m, textinput.Blink
		}
	case "n":
		if m.activeTab == TabProposals {
			m.modalOpen = true
			m.modalFocus = 0
			m.titleInput.Focus()
			m.bodyInput.Blur()
			return m, textinput.Blink
		}
	case "a":
		if m.activeTab == TabSpecs && len(m.specItems) > 0 {
			item := m.specItems[m.specCursor]
			if item.Kind == "hub" && item.HubSpec != nil {
				return m, m.approveSpecCmd(*item.HubSpec)
			}
			m.toast = "Local spec: press 'p' to submit as proposal to control-plane first"
			m.toastIsErr = false
			return m, nil
		}
		if m.activeTab == TabProposals && len(m.proposals) > 0 {
			pr := m.proposals[m.proposalCursor]
			return m, m.approveProposalCmd(pr)
		}
	case "p":
		if m.activeTab == TabSpecs && len(m.specItems) > 0 {
			item := m.specItems[m.specCursor]
			if item.Kind != "hub" && len(item.Files) > 0 {
				f := item.Files[clamp(m.specFileCursor, len(item.Files))]
				title := fmt.Sprintf("Spec %s (%s)", item.Slug, f.RelPath)
				return m, m.submitSpecProposalCmd(title, f.Body)
			}
		}
	case "left", "h", "[":
		if m.activeTab == TabSpecs && len(m.specItems) > 0 {
			item := m.specItems[m.specCursor]
			if len(item.Files) > 1 {
				m.specFileCursor = clamp(m.specFileCursor-1, len(item.Files))
				m.previewScroll = 0
			}
		}
		return m, nil
	case "right", "l", "]":
		if m.activeTab == TabSpecs && len(m.specItems) > 0 {
			item := m.specItems[m.specCursor]
			if len(item.Files) > 1 {
				m.specFileCursor = clamp(m.specFileCursor+1, len(item.Files))
				m.previewScroll = 0
			}
		}
		return m, nil
	case "pgdown", "ctrl+d":
		m.previewScroll += 10
		return m, nil
	case "pgup", "ctrl+u":
		m.previewScroll = max(m.previewScroll-10, 0)
		return m, nil
	case "c", "enter":
		if m.activeTab == TabLive || m.activeTab == TabSpecs {
			targetDir := m.selectedWorktreePath()
			if m.opts.BuildChatCmd != nil {
				cmd := m.opts.BuildChatCmd(m.ActiveAgent(), targetDir)
				if cmd != nil {
					return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
						return chatFinishedMsg{err: err}
					})
				}
			}
		}
	case "up", "k":
		return m.moveCursor(-1)
	case "down", "j":
		return m.moveCursor(1)
	}
	return m, nil
}

func (m Model) moveCursor(delta int) (tea.Model, tea.Cmd) {
	switch m.activeTab {
	case TabSpecs:
		m.specCursor = clamp(m.specCursor+delta, len(m.specItems))
		m.specFileCursor = 0
		m.previewScroll = 0
		if len(m.specItems) > 0 && m.specItems[m.specCursor].Kind == "hub" {
			slug := m.specItems[m.specCursor].Slug
			if _, ok := m.specBodies[slug]; !ok {
				return m, m.fetchSpecDetailCmd(slug)
			}
		}
	case TabProposals:
		m.proposalCursor = clamp(m.proposalCursor+delta, len(m.proposals))
	case TabSearch:
		m.searchCursor = clamp(m.searchCursor+delta, len(m.searchHits))
	case TabLive:
		m.worktreeCursor = clamp(m.worktreeCursor+delta, len(m.worktrees))
	}
	return m, nil
}

func (m Model) selectedWorktreePath() string {
	if m.activeTab == TabSpecs && len(m.specItems) > 0 && m.specItems[m.specCursor].WorktreePath != "" {
		return m.specItems[m.specCursor].WorktreePath
	}
	if m.activeTab == TabLive && len(m.worktrees) > 0 {
		return m.worktrees[m.worktreeCursor].Path
	}
	if len(m.worktrees) > 0 {
		return m.worktrees[0].Path
	}
	if m.opts.RepoDir != "" {
		return m.opts.RepoDir
	}
	wd, _ := os.Getwd()
	return wd
}

func mergeSpecItems(hubSpecs []store.SpecRecord, localSpecs []SpecListItem) []SpecListItem {
	out := make([]SpecListItem, 0, len(hubSpecs)+len(localSpecs))
	for i := range hubSpecs {
		sp := hubSpecs[i]
		out = append(out, SpecListItem{
			Kind:        "hub",
			Slug:        sp.Slug,
			Title:       sp.Title,
			SourceLabel: "hub",
			Status:      string(sp.Status),
			SHA256:      sp.CurrentSHA256,
			Revision:    sp.Revision,
			HubSpec:     &sp,
		})
	}
	out = append(out, localSpecs...)
	return out
}

// SpecItems returns the currently merged list of Hub and local/worktree specs (for testing).
func (m Model) SpecItems() []SpecListItem {
	return m.specItems
}

// --- Async Commands ---

func (m Model) refreshCmd() tea.Cmd {
	client := m.opts.Client
	repoDir := m.opts.RepoDir
	wtDir := m.opts.WorktreesDir
	sockPath := m.opts.SockPath
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		msg := snapshotMsg{
			worktrees:  DiscoverWorktrees(wtDir, repoDir),
			localSpecs: DiscoverLocalSpecs(repoDir, wtDir),
		}
		if _, err := os.Stat(sockPath); err == nil {
			msg.harnessdLive = true
		}
		if repoDir != "" {
			msg.specIssues = openspec.ValidateAllActive(repoDir)
		}
		if client == nil {
			return msg
		}
		h, err := client.Health(ctx)
		if err != nil {
			msg.err = err
			return msg
		}
		msg.health = h
		if a, err := client.Me(ctx); err == nil {
			msg.actor = a
		}
		if specs, err := client.ListSpecs(ctx); err == nil {
			msg.specs = specs
		}
		if props, err := client.ListProposals(ctx); err == nil {
			msg.proposals = props
		}
		return msg
	}
}

func (m Model) fetchSpecDetailCmd(slug string) tea.Cmd {
	client := m.opts.Client
	return func() tea.Msg {
		if client == nil {
			return specDetailMsg{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		sp, err := client.GetSpec(ctx, slug)
		return specDetailMsg{spec: sp, err: err}
	}
}

func (m Model) searchCmd(query string) tea.Cmd {
	client := m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hits, err := client.Search(ctx, query)
		return searchResultsMsg{query: query, hits: hits, err: err}
	}
}

func (m Model) approveSpecCmd(sp store.SpecRecord) tea.Cmd {
	client := m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := client.ApproveSpec(ctx, sp.Slug, sp.CurrentSHA256, sp.Revision)
		if err != nil {
			return actionToastMsg{text: "Approve spec failed: " + err.Error(), isErr: true}
		}
		return actionToastMsg{text: fmt.Sprintf("Approved spec %q (sha %s)", sp.Slug, short(sp.CurrentSHA256))}
	}
}

func (m Model) approveProposalCmd(pr store.ProposalRecord) tea.Cmd {
	client := m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := client.ApproveProposal(ctx, pr.ID, pr.BlobSHA256)
		if err != nil {
			return actionToastMsg{text: "Approve proposal failed: " + err.Error(), isErr: true}
		}
		return actionToastMsg{text: fmt.Sprintf("Approved proposal %q -> published to team context", pr.Title)}
	}
}

func (m Model) createProposalCmd(title, body string) tea.Cmd {
	client := m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		pr, err := client.CreateProposal(ctx, title, body)
		if err != nil {
			return actionToastMsg{text: "Create proposal failed: " + err.Error(), isErr: true}
		}
		return actionToastMsg{text: fmt.Sprintf("Created pending proposal %q (%s)", pr.Title, short(pr.BlobSHA256))}
	}
}

func (m Model) submitSpecProposalCmd(title, body string) tea.Cmd {
	client := m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		pr, err := client.CreateProposalWithKind(ctx, contracts.ProposalSpecDelta, title, body)
		if err != nil {
			return actionToastMsg{text: "Submit spec proposal failed: " + err.Error(), isErr: true}
		}
		return actionToastMsg{text: fmt.Sprintf("Submitted spec proposal %q (%s)", pr.Title, short(pr.BlobSHA256))}
	}
}

func (m Model) triggerSyncCmd() tea.Cmd {
	client := m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := client.TriggerSync(ctx); err != nil {
			return actionToastMsg{text: "Sync failed: " + err.Error(), isErr: true}
		}
		return actionToastMsg{text: "Source sync triggered"}
	}
}

func waitSSECmd(ch <-chan contracts.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return nil
		}
		return sseEventMsg{event: ev}
	}
}

// --- View Rendering (Lip Gloss) ---

var (
	styleHeader    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("62")).Padding(0, 1)
	styleTabActive = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("33")).Padding(0, 1)
	styleTabIdle   = lipgloss.NewStyle().Foreground(lipgloss.Color("248")).Padding(0, 1)
	styleBadgeOK   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	styleBadgeWarn = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
	styleBadgeErr  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196"))
	stylePane      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240")).Padding(0, 1)
	styleSelected  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("24"))
	styleMuted     = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleFooter    = lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Background(lipgloss.Color("236")).Padding(0, 1)
)

func (m Model) View() string {
	w := max(m.width, 72)
	bodyH := max(m.height-7, 12)

	// Header bar (keep consistent background across all segments to prevent ANSI resets).
	actorLabel := "anonymous"
	if m.actor != nil {
		actorLabel = fmt.Sprintf("%s (%s)", m.actor.Name, m.actor.Role)
	}
	pgLabel := "PG:?"
	if m.health != nil {
		if m.health.PostgresOK {
			pgLabel = "PG:OK"
		} else {
			pgLabel = "PG:DOWN"
		}
	}
	hdLabel := "harnessd:idle"
	if m.harnessdLive {
		hdLabel = "harnessd:live"
	}
	header := styleHeader.Width(w).Render(
		fmt.Sprintf("SDD-HARNESS  |  %s  |  %s  |  %s  |  agent:%s", actorLabel, pgLabel, hdLabel, m.ActiveAgent()),
	)

	// Tabs bar.
	var tabs []string
	for i, name := range tabNames {
		if Tab(i) == m.activeTab {
			tabs = append(tabs, styleTabActive.Render(name))
		} else {
			tabs = append(tabs, styleTabIdle.Render(name))
		}
	}
	tabBar := lipgloss.JoinHorizontal(lipgloss.Top, tabs...)

	// Main content.
	var content string
	if m.modalOpen {
		content = m.renderProposalModal(w, bodyH)
	} else {
		switch m.activeTab {
		case TabSpecs:
			content = m.renderSpecsTab(w, bodyH)
		case TabProposals:
			content = m.renderProposalsTab(w, bodyH)
		case TabSearch:
			content = m.renderSearchTab(w, bodyH)
		case TabLive:
			content = m.renderLiveTab(w, bodyH)
		}
	}

	// Toast + shortcuts footer.
	toastLine := styleBadgeOK.Render(m.toast)
	if m.toastIsErr {
		toastLine = styleBadgeErr.Render(m.toast)
	}
	footer := styleFooter.Width(w).Render(
		"1-4/Tab: views | j/k: move | h/l: files | PgUp/Dn: scroll | c/Enter: chat | g: agent | p: propose | a: approve | n: new | r: refresh | q: quit",
	)

	return lipgloss.NewStyle().MaxHeight(max(m.height, 10)).Render(
		lipgloss.JoinVertical(lipgloss.Left, header, tabBar, content, toastLine, footer),
	)
}

func (m Model) splitWidths(totalW int) (int, int) {
	// Account for 2 border columns on each pane (4 total).
	usable := max(totalW-4, 40)
	left := max(usable*36/100, 24)
	right := max(usable-left, 24)
	return left, right
}

func (m Model) renderSpecsTab(totalW, bodyH int) string {
	leftW, rightW := m.splitWidths(totalW)
	innerLeftW := max(leftW-2, 16)
	innerRightW := max(rightW-2, 20)
	innerH := max(bodyH-2, 6)

	var leftLines []string
	if len(m.specIssues) == 0 {
		leftLines = append(leftLines, styleBadgeOK.Render("Local openspec: VALID"))
	} else {
		leftLines = append(leftLines, styleBadgeErr.Render(fmt.Sprintf("Local openspec: %d issue(s)", len(m.specIssues))))
	}
	leftLines = append(leftLines, "")
	if len(m.specItems) == 0 {
		leftLines = append(leftLines, styleMuted.Render("No specs found locally or in control-plane."))
		leftLines = append(leftLines, styleMuted.Render("Press 's' to sync Git sources."))
	} else {
		for i, item := range m.specItems {
			titleLine := truncateRunes(fmt.Sprintf("%s [%s]", item.Slug, item.Status), innerLeftW)
			metaLine := truncateRunes("  "+item.SourceLabel, innerLeftW)
			if i == m.specCursor {
				titleLine = styleSelected.Render(titleLine)
				metaLine = styleSelected.Render(metaLine)
			} else {
				metaLine = styleMuted.Render(metaLine)
			}
			leftLines = append(leftLines, titleLine, metaLine)
		}
	}
	if len(leftLines) > innerH {
		leftLines = leftLines[:innerH]
	}

	var rightLines []string
	if len(m.specItems) > 0 {
		item := m.specItems[m.specCursor]
		rightLines = append(rightLines,
			truncateRunes(fmt.Sprintf("%s  [%s | %s]", item.Title, item.SourceLabel, item.Status), innerRightW),
		)
		if item.Kind == "hub" {
			rightLines = append(rightLines,
				truncateRunes(fmt.Sprintf("Rev: %d | SHA: %s (a: approve, c: chat)", item.Revision, short(item.SHA256)), innerRightW),
				"",
			)
			avail := max(innerH-len(rightLines), 3)
			if body, ok := m.specBodies[item.Slug]; ok && body != "" {
				rightLines = append(rightLines, wrapAndScroll(body, innerRightW, m.previewScroll, avail))
			} else {
				rightLines = append(rightLines, styleMuted.Render("(loading spec body...)"))
			}
		} else {
			fileIdx := clamp(m.specFileCursor, len(item.Files))
			var fileTabs []string
			for fi, f := range item.Files {
				label := filepath.Base(f.RelPath)
				if strings.HasPrefix(f.RelPath, "specs/") {
					label = strings.TrimPrefix(f.RelPath, "specs/")
				}
				if fi == fileIdx {
					fileTabs = append(fileTabs, styleTabActive.Render(label))
				} else {
					fileTabs = append(fileTabs, styleMuted.Render(label))
				}
			}
			tabRow := strings.Join(fileTabs, " ")
			rightLines = append(rightLines,
				truncateRunes(fmt.Sprintf("SHA: %s | h/l: files | PgUp/Dn: scroll | p: propose | c: chat", short(item.SHA256)), innerRightW),
				lipgloss.NewStyle().MaxWidth(innerRightW).MaxHeight(1).Render(tabRow),
				"",
			)
			if len(item.Issues) > 0 {
				for i, is := range item.Issues {
					if i >= 3 {
						break
					}
					rightLines = append(rightLines, styleBadgeErr.Render(truncateRunes("ERR: "+is.String(), innerRightW)))
				}
				rightLines = append(rightLines, "")
			}
			avail := max(innerH-len(rightLines), 3)
			if len(item.Files) > 0 {
				rightLines = append(rightLines, wrapAndScroll(item.Files[fileIdx].Body, innerRightW, m.previewScroll, avail))
			}
		}
	} else {
		rightLines = append(rightLines, styleMuted.Render("Press 'c' to start interactive "+m.ActiveAgent()+" chat in current worktree."))
	}

	leftPane := stylePane.Width(leftW).Height(innerH).MaxHeight(bodyH).Render(strings.Join(leftLines, "\n"))
	rightPane := stylePane.Width(rightW).Height(innerH).MaxHeight(bodyH).Render(strings.Join(rightLines, "\n"))
	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
}

func (m Model) renderProposalsTab(totalW, bodyH int) string {
	leftW, rightW := m.splitWidths(totalW)
	innerLeftW := max(leftW-2, 16)
	innerRightW := max(rightW-2, 20)
	innerH := max(bodyH-2, 6)

	var leftLines []string
	if len(m.proposals) == 0 {
		leftLines = append(leftLines, styleMuted.Render("No proposals yet.\nPress 'n' to create one."))
	} else {
		for i, pr := range m.proposals {
			line := truncateRunes(fmt.Sprintf("[%s] %s", pr.Status, pr.Title), innerLeftW)
			if i == m.proposalCursor {
				line = styleSelected.Render(line)
			}
			leftLines = append(leftLines, line)
		}
	}
	if len(leftLines) > innerH {
		leftLines = leftLines[:innerH]
	}

	var rightLines []string
	if len(m.proposals) > 0 {
		pr := m.proposals[m.proposalCursor]
		rightLines = append(rightLines,
			truncateRunes("Title:  "+pr.Title, innerRightW),
			truncateRunes(fmt.Sprintf("Status: %s | Kind: %s | Author: %s", pr.Status, pr.Kind, pr.AuthorActorID), innerRightW),
			truncateRunes("SHA256: "+pr.BlobSHA256, innerRightW),
			"",
			wrapAndScroll(pr.BodyText, innerRightW, m.previewScroll, max(innerH-4, 3)),
		)
	} else {
		rightLines = append(rightLines, styleMuted.Render("Proposals require admin SHA-256 approval ('a') before publishing to shared team context."))
	}

	leftPane := stylePane.Width(leftW).Height(innerH).MaxHeight(bodyH).Render(strings.Join(leftLines, "\n"))
	rightPane := stylePane.Width(rightW).Height(innerH).MaxHeight(bodyH).Render(strings.Join(rightLines, "\n"))
	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
}

func (m Model) renderSearchTab(totalW, bodyH int) string {
	bar := stylePane.Width(totalW - 2).MaxHeight(3).Render("Query (/ to focus, Enter to search): " + m.searchInput.View())
	paneH := max(bodyH-3, 8)
	innerH := max(paneH-2, 5)
	leftW, rightW := m.splitWidths(totalW)
	innerLeftW := max(leftW-2, 16)
	innerRightW := max(rightW-2, 20)

	var leftLines []string
	if len(m.searchHits) == 0 {
		if m.lastQuery == "" {
			leftLines = append(leftLines, styleMuted.Render("Type a query (e.g. RISKINT-168 or Russian term) and press Enter."))
		} else {
			leftLines = append(leftLines, styleMuted.Render("No hits for "+m.lastQuery))
		}
	} else {
		for i, h := range m.searchHits {
			line := truncateRunes(fmt.Sprintf("%.1f %s", h.Score, h.Title), innerLeftW)
			if i == m.searchCursor {
				line = styleSelected.Render(line)
			}
			leftLines = append(leftLines, line)
		}
	}
	if len(leftLines) > innerH {
		leftLines = leftLines[:innerH]
	}

	var rightLines []string
	if len(m.searchHits) > 0 {
		h := m.searchHits[m.searchCursor]
		rightLines = append(rightLines,
			truncateRunes("Title: "+h.Title, innerRightW),
			truncateRunes(fmt.Sprintf("Zone:  %s | URI: %s", h.Zone, h.VikingURI), innerRightW),
			truncateRunes(fmt.Sprintf("SHA:   %s | Ver: %s", short(h.BlobSHA256), h.SourceVersion), innerRightW),
			"",
			wrapAndScroll(h.Snippet, innerRightW, m.previewScroll, max(innerH-4, 3)),
		)
	}

	leftPane := stylePane.Width(leftW).Height(innerH).MaxHeight(paneH).Render(strings.Join(leftLines, "\n"))
	rightPane := stylePane.Width(rightW).Height(innerH).MaxHeight(paneH).Render(strings.Join(rightLines, "\n"))
	return lipgloss.JoinVertical(lipgloss.Left, bar, lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane))
}

func (m Model) renderLiveTab(totalW, bodyH int) string {
	leftW, rightW := m.splitWidths(totalW)
	innerLeftW := max(leftW-2, 16)
	innerRightW := max(rightW-2, 20)
	innerH := max(bodyH-2, 6)

	var leftLines []string
	leftLines = append(leftLines, styleBadgeOK.Render(truncateRunes("Worktrees (c -> "+m.ActiveAgent()+")", innerLeftW)), "")
	for i, wt := range m.worktrees {
		drift := ""
		if wt.SpecDrifted {
			drift = " !DRIFT"
		}
		line := truncateRunes(fmt.Sprintf("%s [%s]%s", wt.Name, wt.Phase, drift), innerLeftW)
		if i == m.worktreeCursor {
			line = styleSelected.Render(line)
		}
		leftLines = append(leftLines, line)
	}
	if len(leftLines) > innerH {
		leftLines = leftLines[:innerH]
	}

	var rightLines []string
	rightLines = append(rightLines, styleBadgeOK.Render("Live SSE Stream (/api/v1/events)"), "")
	if len(m.events) == 0 {
		rightLines = append(rightLines, styleMuted.Render("Waiting for real-time team events..."))
	} else {
		for i, ev := range m.events {
			if i >= innerH-2 {
				break
			}
			rightLines = append(rightLines, truncateRunes(fmt.Sprintf("#%d [%s] %s", ev.Seq, ev.Kind, ev.Summary), innerRightW))
		}
	}

	leftPane := stylePane.Width(leftW).Height(innerH).MaxHeight(bodyH).Render(strings.Join(leftLines, "\n"))
	rightPane := stylePane.Width(rightW).Height(innerH).MaxHeight(bodyH).Render(strings.Join(rightLines, "\n"))
	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
}

func (m Model) renderProposalModal(totalW, bodyH int) string {
	box := strings.Join([]string{
		"New Team Proposal (Tab: switch field | Enter: submit | Esc: cancel)",
		"",
		"Title:",
		m.titleInput.View(),
		"",
		"Body:",
		m.bodyInput.View(),
	}, "\n")
	return stylePane.Width(totalW - 2).Height(bodyH).Render(box)
}

func clamp(v, n int) int {
	if n <= 0 || v < 0 {
		return 0
	}
	if v >= n {
		return n - 1
	}
	return v
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if maxRunes <= 3 || len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-3]) + "..."
}

// wrapAndScroll soft-wraps text to maxWidth visual columns BEFORE applying vertical offset
// and maxLines clamping so long Markdown paragraphs can never overflow the terminal height.
func wrapAndScroll(s string, maxWidth, offset, maxLines int) string {
	if maxLines <= 1 {
		return ""
	}
	if maxWidth < 10 {
		maxWidth = 10
	}
	var visual []string
	for _, rawLine := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if rawLine == "" {
			visual = append(visual, "")
			continue
		}
		runes := []rune(rawLine)
		for len(runes) > maxWidth {
			cut := maxWidth
			// Prefer breaking on whitespace near the right margin.
			for i := maxWidth; i > maxWidth/2; i-- {
				if runes[i-1] == ' ' {
					cut = i
					break
				}
			}
			visual = append(visual, strings.TrimRight(string(runes[:cut]), " "))
			runes = runes[cut:]
		}
		visual = append(visual, string(runes))
	}

	if offset < 0 {
		offset = 0
	}
	if len(visual) == 0 {
		return ""
	}
	if offset >= len(visual) {
		offset = len(visual) - 1
	}
	visual = visual[offset:]
	if len(visual) > maxLines {
		visual = append(visual[:maxLines-1], styleMuted.Render(fmt.Sprintf("... (%d more lines, PgDn/Ctrl+D to scroll)", len(visual)-(maxLines-1))))
	}
	return strings.Join(visual, "\n")
}
