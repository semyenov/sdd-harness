package openspec

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// C4DriftStatusPassed indicates no C1/C2 drift findings.
	C4DriftStatusPassed = "passed"
	// C4DriftStatusWarning indicates only warning-severity C1/C2 findings.
	C4DriftStatusWarning = "warning"
	// C4DriftStatusDetected indicates at least one error-severity C1/C2 drift finding.
	C4DriftStatusDetected = "drift_detected"

	// DriftSeverityError blocks CHECKPOINT 2 / arch check.
	DriftSeverityError = "error"
	// DriftSeverityWarning is reported without failing the gate.
	DriftSeverityWarning = "warning"
)

// C4DriftFinding describes a single C1/C2 drift discrepancy between the repo and architecture.yaml.
type C4DriftFinding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Message  string `json:"message"`
}

// C4DriftReport summarizes C1/C2 drift checks for a repository.
type C4DriftReport struct {
	Status             string           `json:"status"`
	CheckedEntrypoints int              `json:"checked_entrypoints"`
	CheckedExposes     int              `json:"checked_exposes"`
	Findings           []C4DriftFinding `json:"findings,omitempty"`
}

// CheckC4Drift compares actual repository entrypoints (cmd/*) and openspec/specs/<slug>/spec.md
// files against the declared ArchitectureManifest.
func CheckC4Drift(repoRoot string, m *ArchitectureManifest) (*C4DriftReport, error) {
	if m == nil {
		return nil, errors.New("architecture manifest is nil")
	}

	rep := &C4DriftReport{
		Status: C4DriftStatusPassed,
	}

	// 1. Check actual cmd/* package main entrypoints against C2 containers and C3 component packages.
	entrypoints, err := discoverMainEntrypoints(repoRoot)
	if err != nil {
		return nil, err
	}
	rep.CheckedEntrypoints = len(entrypoints)

	declaredContainers := make(map[string]bool, len(m.Containers))
	for _, c2 := range m.Containers {
		id := strings.ToLower(strings.TrimSpace(c2.ID))
		if id != "" {
			declaredContainers[id] = true
		}
	}
	declaredPackages := make(map[string]bool)
	for _, c3 := range m.Components {
		for _, pkg := range c3.Packages {
			p := strings.TrimSuffix(strings.TrimSpace(pkg), "/...")
			if p != "" {
				declaredPackages[p] = true
			}
		}
	}

	for _, ep := range entrypoints {
		name := strings.ToLower(strings.TrimPrefix(ep, "cmd/"))
		covered := declaredContainers[name] ||
			declaredContainers["cmd-"+name] ||
			declaredPackages[ep] ||
			declaredPackages["cmd"]
		if !covered {
			rep.Findings = append(rep.Findings, C4DriftFinding{
				Rule:     "undeclared_entrypoint",
				Severity: DriftSeverityError,
				Subject:  ep,
				Message:  fmt.Sprintf("entrypoint %s (package main) is not declared in openspec/architecture.yaml containers or components", ep),
			})
		}
	}

	// 2. Check declared exposes slugs against openspec/specs/<slug>/spec.md.
	exposedSlugs := collectUniqueExposedSlugs(m)
	rep.CheckedExposes = len(exposedSlugs)
	for _, slug := range exposedSlugs {
		specPath := filepath.Join(repoRoot, "openspec", "specs", slug, "spec.md")
		info, statErr := os.Stat(specPath)
		if statErr != nil || info.IsDir() {
			rep.Findings = append(rep.Findings, C4DriftFinding{
				Rule:     "missing_exposed_spec",
				Severity: DriftSeverityError,
				Subject:  slug,
				Message:  fmt.Sprintf("exposed contract %q has no specification at openspec/specs/%s/spec.md", slug, slug),
			})
		}
	}

	// 3. Check C1 system completeness.
	if len(m.Containers) > 0 && strings.TrimSpace(m.C1.System) == "" {
		rep.Findings = append(rep.Findings, C4DriftFinding{
			Rule:     "missing_c1_system",
			Severity: DriftSeverityWarning,
			Subject:  "c1.system",
			Message:  "c1.system is empty while C2 containers are declared",
		})
	}

	sort.Slice(rep.Findings, func(i, j int) bool {
		if rep.Findings[i].Severity != rep.Findings[j].Severity {
			return rep.Findings[i].Severity < rep.Findings[j].Severity
		}
		if rep.Findings[i].Rule != rep.Findings[j].Rule {
			return rep.Findings[i].Rule < rep.Findings[j].Rule
		}
		return rep.Findings[i].Subject < rep.Findings[j].Subject
	})

	for _, f := range rep.Findings {
		if f.Severity == DriftSeverityError {
			rep.Status = C4DriftStatusDetected
			break
		}
		if f.Severity == DriftSeverityWarning {
			rep.Status = C4DriftStatusWarning
		}
	}

	return rep, nil
}

func discoverMainEntrypoints(repoRoot string) ([]string, error) {
	cmdDir := filepath.Join(repoRoot, "cmd")
	entries, err := os.ReadDir(cmdDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read cmd directory: %w", err)
	}

	var out []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		subDir := filepath.Join(cmdDir, entry.Name())
		hasMain, err := dirHasPackageMain(subDir)
		if err != nil {
			return nil, err
		}
		if hasMain {
			out = append(out, "cmd/"+entry.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

func dirHasPackageMain(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		ok, err := fileDeclaresPackageMain(filepath.Join(dir, name))
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func fileDeclaresPackageMain(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") || strings.HasPrefix(line, "*") {
			continue
		}
		return line == "package main" || strings.HasPrefix(line, "package main "), nil
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("scan %s: %w", path, err)
	}
	return false, nil
}

func collectUniqueExposedSlugs(m *ArchitectureManifest) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(exposes []ContractExpose) {
		for _, e := range exposes {
			slug := strings.TrimSpace(e.Slug)
			if slug == "" || seen[slug] {
				continue
			}
			seen[slug] = true
			out = append(out, slug)
		}
	}
	add(m.Exposes)
	for _, c2 := range m.Containers {
		add(c2.Exposes)
	}
	sort.Strings(out)
	return out
}
