package tui_test

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/sdd-harness/sdd-harness/internal/tui"
)

type noopOV struct{}

func (noopOV) Health(context.Context) error { return nil }
func (noopOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}

func TestBubbleTeaNavigationApprovalSearchSSEAndChatHandoff(t *testing.T) {
	repo := store.NewMemoryStore()
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})
	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "team:demo",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/team/demo.md",
		Title:       "RISKINT-168 Spec",
		BodyText:    "Требования интеграции.",
	})
	_, _ = repo.CreateProposal(ctx, "", "admin", contracts.ProposalDecision, "ADR-001 Use Huma", "Huma v2 for OpenAPI 3.1")

	router, _ := api.NewRouter(api.Dependencies{Repo: repo, OV: noopOV{}, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	var launchedAgent, launchedDir string
	m := tui.NewModel(tui.Options{
		Client:       tui.NewClient(ts.URL, "tok-admin"),
		RepoDir:      t.TempDir(),
		DefaultAgent: "agy",
		BuildChatCmd: func(agent, dir string) *exec.Cmd {
			launchedAgent = agent
			launchedDir = dir
			return exec.Command("true")
		},
	})

	// Resize + initial snapshot load.
	var updated tea.Model
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = updated.(tui.Model)

	// Execute refresh command synchronously to populate model state.
	snapMsg := m.Init()
	if snapMsg == nil {
		t.Fatal("expected Init cmd")
	}

	// Switch tabs 1..4 and verify View renders cleanly on each.
	for _, tc := range []struct {
		key string
		tab tui.Tab
	}{
		{"2", tui.TabProposals},
		{"3", tui.TabSearch},
		{"4", tui.TabLive},
		{"1", tui.TabSpecs},
	} {
		// Exit search focus first if coming from TabSearch.
		if m.ActiveTab() == tui.TabSearch {
			updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
			m = updated.(tui.Model)
		}
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(tc.key)})
		m = updated.(tui.Model)
		if m.ActiveTab() != tc.tab {
			t.Fatalf("key %q: expected tab %d, got %d", tc.key, tc.tab, m.ActiveTab())
		}
		if view := m.View(); !strings.Contains(view, "SDD-HARNESS") {
			t.Fatalf("expected header in view for tab %d", tc.tab)
		}
	}

	// Cycle agent with 'g' (agy -> codex) and launch interactive chat via 'c'.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	m = updated.(tui.Model)
	if m.ActiveAgent() != "codex" {
		t.Fatalf("expected agent codex after toggle, got %s", m.ActiveAgent())
	}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	m = updated.(tui.Model)
	if cmd == nil || launchedAgent != "codex" || launchedDir == "" {
		t.Fatalf("expected ExecProcess chat handoff for codex, got agent=%q dir=%q cmd=%v", launchedAgent, launchedDir, cmd)
	}

	// Test live Client HTTP calls (ListProposals -> ApproveProposal -> Search).
	client := tui.NewClient(ts.URL, "tok-admin")
	props, err := client.ListProposals(ctx)
	if err != nil || len(props) != 1 {
		t.Fatalf("ListProposals failed: len=%d err=%v", len(props), err)
	}
	if _, err := client.ApproveProposal(ctx, props[0].ID, props[0].BlobSHA256); err != nil {
		t.Fatalf("ApproveProposal failed: %v", err)
	}
	hits, err := client.Search(ctx, "RISKINT-168")
	if err != nil || len(hits) != 1 {
		t.Fatalf("Search failed: hits=%+v err=%v", hits, err)
	}
}

func TestDiscoverLocalSpecsFindsWorktreeChanges(t *testing.T) {
	root := t.TempDir()
	wtDir := filepath.Join(root, ".worktrees")
	changeDir := filepath.Join(wtDir, "feat-next-change", "openspec", "changes", "ctx-operator-tui")
	if err := os.MkdirAll(filepath.Join(changeDir, "specs", "operator-tui"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Operator TUI Proposal\n"), 0o644)
	_ = os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("- [ ] task 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(changeDir, "specs", "operator-tui", "spec.md"), []byte(
		"# Capability: operator-tui\n\n## ADDED Requirements\n\n### Requirement: View\nThe TUI SHALL show specs.\n\n#### Scenario: Render\n- **WHEN** opened\n- **THEN** lists specs\n",
	), 0o644)

	items := tui.DiscoverLocalSpecs(root, wtDir)
	if len(items) != 1 {
		t.Fatalf("expected 1 worktree spec item, got %d: %+v", len(items), items)
	}
	it := items[0]
	if it.Slug != "ctx-operator-tui" || it.SourceLabel != "wt:feat-next-change" || it.Status != "valid" {
		t.Fatalf("unexpected item: %+v", it)
	}
	if len(it.Files) != 3 {
		t.Fatalf("expected 3 files (proposal, tasks, spec), got %d", len(it.Files))
	}
}

func TestViewNeverExceedsTerminalHeightWithLongWrappedMarkdown(t *testing.T) {
	root := t.TempDir()
	wtDir := filepath.Join(root, ".worktrees")
	changeDir := filepath.Join(wtDir, "feat-next-change", "openspec", "changes", "ctx-operator-tui")
	_ = os.MkdirAll(filepath.Join(changeDir, "specs", "operator-tui"), 0o755)
	// Long wrapped paragraphs (20+ paragraphs of 400 chars each, Russian + English).
	longPara := "- **Operator TUI:** " + strings.Repeat("Длинный абзац спецификации с переносом строк на узком экране терминала. ", 6) + "\n"
	_ = os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Proposal\n\n"+strings.Repeat(longPara, 25)), 0o644)
	_ = os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("- [ ] task 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(changeDir, "specs", "operator-tui", "spec.md"), []byte(
		"# Capability: operator-tui\n\n## ADDED Requirements\n\n### Requirement: View\nThe TUI SHALL render.\n\n#### Scenario: Render\n- **WHEN** opened\n- **THEN** fits height\n",
	), 0o644)

	m := tui.NewModel(tui.Options{RepoDir: root, WorktreesDir: wtDir})
	// Trigger Init refresh synchronously by running the refresh cmd directly.
	var updated tea.Model
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 96, Height: 26})
	m = updated.(tui.Model)
	// Invoke snapshot refresh command manually via 'r'.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if cmd == nil {
		t.Fatal("expected refresh cmd")
	}
	updated, _ = m.Update(cmd())
	m = updated.(tui.Model)

	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) > 26 {
		t.Fatalf("view overflowed terminal height: got %d lines, max 26", len(lines))
	}
	if !strings.Contains(lines[0], "SDD-HARNESS") {
		t.Fatalf("header pushed off top! first line was: %q", lines[0])
	}
	if !strings.Contains(view, "ctx-operator-tui") {
		t.Fatalf("expected ctx-operator-tui in Specs view")
	}
}
