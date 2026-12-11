package adrparser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestParseBytes_FrontmatterEmptyAndDelimiterExactness(t *testing.T) {
	emptyFM := "---\n---\n# ADR-0001: Empty FM\n\n| Field | Value |\n| --- | --- |\n| Status | Accepted |\n"
	gotEmpty := ParseBytes("docs/adr/0001-empty.md", []byte(emptyFM), Config{})
	if gotEmpty.Title != "ADR-0001: Empty FM" {
		t.Fatalf("empty FM title = %q, want ADR-0001: Empty FM", gotEmpty.Title)
	}
	if gotEmpty.Status != contracts.ADRStatusAccepted {
		t.Fatalf("empty FM status = %q, want accepted via Tier 2 fallback", gotEmpty.Status)
	}
	for _, w := range gotEmpty.ParseWarnings {
		if w.Code == "malformed_frontmatter" {
			t.Fatalf("unexpected malformed_frontmatter warning for empty frontmatter: %+v", gotEmpty.ParseWarnings)
		}
	}

	// Flush-left "---foo" and "----" inside frontmatter plus trailing whitespace and "..." closing delimiter.
	nonDelim := "---  \t\ntitle: Keep Scanning\nnote: \"line1\n---foo\n----\nline4\"\nstatus: accepted\n...  \n# ADR-0002: Keep Scanning\n"
	gotNonDelim := ParseBytes("docs/adr/0002-keep.md", []byte(nonDelim), Config{})
	if gotNonDelim.Status != contracts.ADRStatusAccepted {
		t.Fatalf("non-delimiter FM status = %q, want accepted (warnings=%+v)", gotNonDelim.Status, gotNonDelim.ParseWarnings)
	}
	if gotNonDelim.Title != "Keep Scanning" {
		t.Fatalf("non-delimiter FM title = %q, want Keep Scanning", gotNonDelim.Title)
	}
	for _, w := range gotNonDelim.ParseWarnings {
		if w.Code == "malformed_frontmatter" {
			t.Fatalf("unexpected malformed_frontmatter warning: %+v", gotNonDelim.ParseWarnings)
		}
	}

	// BOM-prefixed ADR without frontmatter must still parse H1 and Tier 2 metadata.
	bomMD := "\ufeff# ADR-0008: BOM Heading\n\n| Status | Accepted |\n"
	gotBOM := ParseBytes("docs/adr/0008-bom.md", []byte(bomMD), Config{})
	if gotBOM.Title != "ADR-0008: BOM Heading" {
		t.Fatalf("BOM title = %q, want ADR-0008: BOM Heading", gotBOM.Title)
	}
	if gotBOM.Status != contracts.ADRStatusAccepted {
		t.Fatalf("BOM status = %q, want accepted", gotBOM.Status)
	}
}

func TestParseBytes_SkipsFencedMetadataAndLinks(t *testing.T) {
	md := "```markdown\n" +
		"# ADR-0999: Fake Fenced Heading\n" +
		"- Status: rejected\n" +
		"[Fake Jira](https://jira.example.local/browse/FAKE-1)\n" +
		"[Fake Diagram](./fake.mmd)\n" +
		"```\n\n" +
		"~~~markdown\n" +
		"- Status: deprecated\n" +
		"[Tilde Jira](https://jira.example.local/browse/TILDE-2)\n" +
		"[Tilde Diagram](./tilde.puml)\n" +
		"~~~\n\n" +
		"# ADR-0003: Fenced Examples\n\n" +
		"| Field | Value |\n" +
		"| --- | --- |\n" +
		"| Status | Accepted |\n\n" +
		"````markdown\n" +
		"```\n" +
		"- Status: rejected\n" +
		"[Nested Fake](https://confluence.example.local/wiki/FAKE)\n" +
		"[Nested Diag](./nested.puml)\n" +
		"```\n" +
		"````\n"
	got := ParseBytes("docs/adr/0003-fences.md", []byte(md), Config{})
	if got.Title != "ADR-0003: Fenced Examples" {
		t.Fatalf("title = %q, want ADR-0003: Fenced Examples", got.Title)
	}
	if got.Status != contracts.ADRStatusAccepted {
		t.Fatalf("status = %q, want accepted", got.Status)
	}
	if len(got.EvidenceRefs) != 0 {
		t.Fatalf("evidence_refs = %+v, want empty", got.EvidenceRefs)
	}
	if len(got.DiagramRefs) != 0 {
		t.Fatalf("diagram_refs = %+v, want empty", got.DiagramRefs)
	}
	for _, w := range got.ParseWarnings {
		if w.Code == "number_drift" {
			t.Fatalf("unexpected number_drift from fenced heading: %+v", got.ParseWarnings)
		}
	}
}

func TestParseBytes_Tier2FirstSeenPreserved(t *testing.T) {
	md := `# ADR-0004: First Seen Wins

| Scope | Details |
| --- | --- |
| Status | Accepted |
| Scope | platform |
| Ticket | CORE-10 |

## Alternatives Comparison

| Attribute | Option B |
| --- | --- |
| Status | Rejected |
| Scope | service |
| Ticket | OTHER-99 |

- Status: deprecated
`
	got := ParseBytes("docs/adr/0004-first-seen.md", []byte(md), Config{})
	if got.Status != contracts.ADRStatusAccepted {
		t.Fatalf("status = %q, want accepted", got.Status)
	}
	if got.Scope != contracts.ADRScopePlatform {
		t.Fatalf("scope = %q, want platform", got.Scope)
	}
	if got.TicketKey != "CORE-10" {
		t.Fatalf("ticket_key = %q, want CORE-10", got.TicketKey)
	}
}

func TestParseBytes_IncidentalH1NumbersNoFalseDrift(t *testing.T) {
	pgMD := `---
status: accepted
---
# Use PostgreSQL 17

Adopt Postgres 17 for main storage.
`
	gotPG := ParseBytes("docs/adr/0001-use-pg17.md", []byte(pgMD), Config{})
	if gotPG.ADRNumber == nil || *gotPG.ADRNumber != 1 {
		t.Fatalf("ADRNumber = %v, want 1", gotPG.ADRNumber)
	}
	for _, w := range gotPG.ParseWarnings {
		if w.Code == "number_drift" {
			t.Fatalf("unexpected number_drift warning for incidental H1 number: %+v", gotPG.ParseWarnings)
		}
	}

	driftMD := "# ADR-0007: Redis Cache\n\nBody.\n"
	gotDrift := ParseBytes("docs/adr/0005-cache.md", []byte(driftMD), Config{})
	hasDrift := false
	for _, w := range gotDrift.ParseWarnings {
		if w.Code == "number_drift" {
			hasDrift = true
		}
	}
	if !hasDrift {
		t.Fatalf("expected number_drift warning for ADR-0007 vs 0005-cache.md, got %+v", gotDrift.ParseWarnings)
	}
}

func TestParseBytes_RelativeLinksNotClassifiedAsEvidence(t *testing.T) {
	md := `---
status: accepted
---
# ADR-0006: Notifications

Docs:
- [Email Guide](./docs/email-notifications.md)
- [Core Team](./teams/core.md)
- [Confluence Setup](../confluence/guide.md)
- [Jira Workflow](jira-guide.md)

External:
- [Mail](mailto:adr-notice)
- [Ticket](https://jira.example.local/browse/ARCH-7)
`
	got := ParseBytes("docs/adr/0006-notifications.md", []byte(md), Config{})
	if len(got.EvidenceRefs) != 2 {
		t.Fatalf("evidence_refs = %+v, want exactly 2 external links", got.EvidenceRefs)
	}
	if got.EvidenceRefs[0].Kind != "email" || got.EvidenceRefs[0].Ref != "mailto:adr-notice" {
		t.Fatalf("evidence[0] = %+v, want mailto email", got.EvidenceRefs[0])
	}
	if got.EvidenceRefs[1].Kind != "jira" || got.EvidenceRefs[1].Ref != "https://jira.example.local/browse/ARCH-7" {
		t.Fatalf("evidence[1] = %+v, want https jira", got.EvidenceRefs[1])
	}
}

func TestMatchGlob_MultiDoubleStarMemoized(t *testing.T) {
	pattern := "**/**/**/**/**/**/**/**/adr/**/*.md"
	target := strings.Repeat("seg/", 29) + "leaf.go"

	done := make(chan bool, 1)
	go func() {
		done <- matchGlob(pattern, target)
	}()

	select {
	case matched := <-done:
		if matched {
			t.Fatal("expected false for non-matching deep path")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("matchGlob timed out due to exponential backtracking")
	}
}
