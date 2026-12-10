package adrparser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestParseBytes_MADRFrontmatter(t *testing.T) {
	md := `---
title: Use PostgreSQL 17
status: accepted
scope: platform
affects_c4:
  - billing-api
  - orders-db
---
# ADR-0001: Use PostgreSQL 17

See [sequence](./flow.mmd) and [arch](../diagrams/c4.puml).
`
	got := ParseBytes("docs/adr/0001-use-pg17.md", []byte(md), Config{})
	if got.Status != contracts.ADRStatusAccepted {
		t.Fatalf("status = %q, want accepted", got.Status)
	}
	if got.Scope != contracts.ADRScopePlatform {
		t.Fatalf("scope = %q, want platform", got.Scope)
	}
	if got.Title != "Use PostgreSQL 17" {
		t.Fatalf("title = %q, want Use PostgreSQL 17", got.Title)
	}
	if len(got.AffectsC4) != 2 || got.AffectsC4[0] != "billing-api" {
		t.Fatalf("affects_c4 = %v", got.AffectsC4)
	}
	if len(got.DiagramRefs) != 2 {
		t.Fatalf("diagram_refs = %v, want 2", got.DiagramRefs)
	}
	if len(got.ParseWarnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", got.ParseWarnings)
	}
}

func TestParseBytes_MarkdownKeyValueHTMLAndRussianStatus(t *testing.T) {
	md := `# ADR-0002: Event Bus

| Поле | Значение |
| --- | --- |
| Статус | <span class="badge">Принято</span> |
| C4 | event-bus, worker |

Evidence: [Ticket](https://jira.example.local/browse/CORE-42) and [Spec](https://confluence.example.local/wiki/spaces/ARCH/pages/123).
`
	got := ParseBytes("docs/ADR/0002-event-bus.md", []byte(md), Config{})
	if got.Status != contracts.ADRStatusAccepted {
		t.Fatalf("status = %q, want accepted", got.Status)
	}
	if len(got.AffectsC4) != 2 {
		t.Fatalf("affects_c4 = %v, want 2", got.AffectsC4)
	}
	if len(got.EvidenceRefs) != 2 {
		t.Fatalf("evidence_refs = %+v, want 2", got.EvidenceRefs)
	}
	if got.EvidenceRefs[0].Kind != "jira" || got.EvidenceRefs[1].Kind != "confluence" {
		t.Fatalf("evidence kinds = %+v", got.EvidenceRefs)
	}
}

func TestParseBytes_H1OnlyFallbackAndNumberDrift(t *testing.T) {
	md := `# ADR-0007: Redis Cache

We will use Redis for caching.
`
	got := ParseBytes("PROJ-123/ADR/0005-cache.md", []byte(md), Config{})
	if got.TicketKey != "PROJ-123" {
		t.Fatalf("ticket_key = %q, want PROJ-123", got.TicketKey)
	}
	if got.Status != contracts.ADRStatusDraft {
		t.Fatalf("status = %q, want draft", got.Status)
	}
	if got.Title != "ADR-0007: Redis Cache" {
		t.Fatalf("title = %q", got.Title)
	}
	hasDrift := false
	for _, w := range got.ParseWarnings {
		if w.Code == "number_drift" {
			hasDrift = true
		}
	}
	if !hasDrift {
		t.Fatalf("expected number_drift warning, got %+v", got.ParseWarnings)
	}
}

func TestDiscover_ConfigurableGlobs(t *testing.T) {
	root := t.TempDir()
	files := []string{
		"docs/adr/0001-one.md",
		"PROJ-99/ADR/0002-two.md",
		"README.md",
		"custom/decisions/0003-three.md",
	}
	for _, f := range files {
		full := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("# Test\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gotDefault, err := Discover(root, Config{})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotDefault) != 2 {
		t.Fatalf("default discover = %v, want 2", gotDefault)
	}

	gotCustom, err := Discover(root, Config{Globs: []string{"**/decisions/**/*.md"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotCustom) != 1 || gotCustom[0] != "custom/decisions/0003-three.md" {
		t.Fatalf("custom discover = %v", gotCustom)
	}
}
