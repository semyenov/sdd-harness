package openspec

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	SpecAuditClassCanonical    = "canonical"
	SpecAuditClassNonCanonical = "non_canonical"
)

// SpecAuditEntry описывает результат аудита одного каталога в openspec/specs/.
type SpecAuditEntry struct {
	Capability     string `json:"capability"`
	Classification string `json:"classification"`
	SpecPath       string `json:"spec_path"`
	HasSpecFile    bool   `json:"has_spec_file"`
	Requirements   int    `json:"requirements"`
	Scenarios      int    `json:"scenarios"`
}

// SpecAuditSummary содержит агрегированную статистику аудита openspec/specs/.
type SpecAuditSummary struct {
	Total             int `json:"total"`
	Canonical         int `json:"canonical"`
	NonCanonical      int `json:"non_canonical"`
	TotalRequirements int `json:"total_requirements"`
	TotalScenarios    int `json:"total_scenarios"`
}

// SpecAuditReport представляет структурированный отчет аудита openspec/specs/.
type SpecAuditReport struct {
	Root                string           `json:"root"`
	CanonicalConfigured int              `json:"canonical_configured"`
	Summary             SpecAuditSummary `json:"summary"`
	Entries             []SpecAuditEntry `json:"entries"`
}

// AuditSpecs читает openspec/config.yaml (CanonicalCapabilities) и сканирует директории
// в openspec/specs/, классифицируя каждую как canonical или non_canonical и подсчитывая
// количество требований (### Requirement:) и сценариев (#### Scenario:).
func AuditSpecs(root string) (*SpecAuditReport, error) {
	dir := strings.TrimSpace(root)
	if dir == "" {
		dir = "."
	}

	cfg, err := LoadConfig(dir)
	if err != nil {
		return nil, err
	}

	canonicalSet := make(map[string]bool, len(cfg.CanonicalCapabilities))
	for _, c := range cfg.CanonicalCapabilities {
		canonicalSet[c] = true
	}

	report := &SpecAuditReport{
		Root:                dir,
		CanonicalConfigured: len(canonicalSet),
		Entries:             make([]SpecAuditEntry, 0),
	}

	specsRoot := filepath.Join(dir, "openspec", "specs")
	dirEntries, err := os.ReadDir(specsRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return report, nil
		}
		return nil, fmt.Errorf("read openspec/specs: %w", err)
	}

	var capNames []string
	for _, de := range dirEntries {
		if !de.IsDir() {
			continue
		}
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		capNames = append(capNames, name)
	}
	sort.Strings(capNames)

	for _, capName := range capNames {
		specPath := filepath.Join(specsRoot, capName, "spec.md")
		class := SpecAuditClassNonCanonical
		if canonicalSet[capName] {
			class = SpecAuditClassCanonical
		}

		entry := SpecAuditEntry{
			Capability:     capName,
			Classification: class,
			SpecPath:       relOr(dir, specPath),
		}

		raw, readErr := os.ReadFile(specPath)
		if readErr == nil {
			entry.HasSpecFile = true
			entry.Requirements, entry.Scenarios = countRequirementsAndScenarios(string(raw))
		} else if !errors.Is(readErr, os.ErrNotExist) {
			return nil, fmt.Errorf("read %s: %w", relOr(dir, specPath), readErr)
		}

		report.Entries = append(report.Entries, entry)
		report.Summary.Total++
		if class == SpecAuditClassCanonical {
			report.Summary.Canonical++
		} else {
			report.Summary.NonCanonical++
		}
		report.Summary.TotalRequirements += entry.Requirements
		report.Summary.TotalScenarios += entry.Scenarios
	}

	return report, nil
}

// countRequirementsAndScenarios подсчитывает заголовки ### Requirement: и #### Scenario:,
// игнорируя строки внутри fenced code blocks (``` и ~~~).
func countRequirementsAndScenarios(markdown string) (requirements int, scenarios int) {
	normalized := strings.TrimPrefix(strings.ReplaceAll(markdown, "\r\n", "\n"), "\uFEFF")
	inFence := false
	fenceChar := byte(0)

	for line := range strings.SplitSeq(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
				fenceChar = 0
			}
			continue
		}
		if inFence {
			continue
		}
		if reReqHeading.MatchString(trimmed) {
			requirements++
		} else if reScenario.MatchString(trimmed) {
			scenarios++
		}
	}
	return requirements, scenarios
}

// FormatMarkdown формирует читаемый Markdown/текстовый отчет аудита openspec/specs/.
func (r *SpecAuditReport) FormatMarkdown() string {
	var b strings.Builder
	b.WriteString("# OpenSpec Specs Audit\n\n")
	fmt.Fprintf(&b, "- Total capabilities: %d (canonical: %d, non_canonical: %d)\n",
		r.Summary.Total, r.Summary.Canonical, r.Summary.NonCanonical)
	fmt.Fprintf(&b, "- Configured canonical_capabilities: %d\n", r.CanonicalConfigured)
	fmt.Fprintf(&b, "- Total requirements: %d, scenarios: %d\n",
		r.Summary.TotalRequirements, r.Summary.TotalScenarios)

	if len(r.Entries) == 0 {
		b.WriteString("\nNo capability directories found in `openspec/specs/`.\n")
		return b.String()
	}

	b.WriteString("\n## Canonical Capabilities\n\n")
	canonicalCount := 0
	for _, e := range r.Entries {
		if e.Classification != SpecAuditClassCanonical {
			continue
		}
		canonicalCount++
		fmt.Fprintf(&b, "- `%s`: requirements=%d, scenarios=%d", e.Capability, e.Requirements, e.Scenarios)
		if !e.HasSpecFile {
			b.WriteString(" (missing spec.md)")
		}
		b.WriteByte('\n')
	}
	if canonicalCount == 0 {
		b.WriteString("- (none)\n")
	}

	b.WriteString("\n## Non-Canonical Capabilities (Consolidation Candidates)\n\n")
	nonCanonicalCount := 0
	for _, e := range r.Entries {
		if e.Classification != SpecAuditClassNonCanonical {
			continue
		}
		nonCanonicalCount++
		fmt.Fprintf(&b, "- `%s`: requirements=%d, scenarios=%d", e.Capability, e.Requirements, e.Scenarios)
		if !e.HasSpecFile {
			b.WriteString(" (missing spec.md)")
		}
		b.WriteByte('\n')
	}
	if nonCanonicalCount == 0 {
		b.WriteString("- (none)\n")
	}

	return b.String()
}
