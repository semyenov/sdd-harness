package openspec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const (
	C3StatusPassed       = "passed"
	C3StatusFailed       = "failed"
	C3StatusSkippedNonGo = "skipped_non_go"
	C3StatusMissing      = "missing"
)

// ArchitectureViolation описывает одно нарушение архитектурной фитнес-функции C3.
type ArchitectureViolation struct {
	Rule            string `json:"rule"` // forbidden_import | stdlib_only | uncovered_package | overlapping_component | manifest_error | go_list_error
	Component       string `json:"component,omitempty"`
	Package         string `json:"package,omitempty"`
	ForbiddenImport string `json:"forbidden_import,omitempty"`
	Message         string `json:"message"`
}

// ArchitectureCheckReport отражает раздельно валидность манифеста и результат C3-проверки.
type ArchitectureCheckReport struct {
	RepoID             string                  `json:"repo_id,omitempty"`
	Stack              string                  `json:"stack,omitempty"`
	ManifestPath       string                  `json:"manifest_path"`
	ManifestValid      bool                    `json:"manifest_valid"`
	ArchitectureSHA256 string                  `json:"architecture_sha256,omitempty"`
	C3Status           string                  `json:"c3_status"`
	CheckedPackages    int                     `json:"checked_packages"`
	Violations         []ArchitectureViolation `json:"violations,omitempty"`
	Warnings           []ArchitectureWarning   `json:"warnings,omitempty"`
	Legibility         *LegibilityReport       `json:"legibility,omitempty"`
	AgentsMD           *AgentsMDReport         `json:"agents_md,omitempty"`
}

type goListPackage struct {
	ImportPath string   `json:"ImportPath"`
	Standard   bool     `json:"Standard"`
	Imports    []string `json:"Imports"`
	Module     *struct {
		Path string `json:"Path"`
	} `json:"Module"`
}

// CheckArchitecture проверяет openspec/architecture.yaml и (для stack=go) запускает
// детерминированную C3 фитнес-функцию границ компонентов и stdlib_only.
func CheckArchitecture(ctx context.Context, repoRoot string) (*ArchitectureCheckReport, error) {
	rep := &ArchitectureCheckReport{
		ManifestPath: ArchitectureManifestRelPath,
	}
	fullPath := filepath.Join(repoRoot, ArchitectureManifestRelPath)
	if _, err := os.Stat(fullPath); errors.Is(err, os.ErrNotExist) {
		rep.C3Status = C3StatusMissing
		return rep, nil
	}
	m, err := LoadArchitecture(repoRoot)
	if err != nil {
		rep.ManifestValid = false
		rep.C3Status = C3StatusFailed
		rep.Violations = []ArchitectureViolation{{
			Rule:    "manifest_error",
			Message: err.Error(),
		}}
		return rep, nil //nolint:nilerr // manifest failure is reported in ArchitectureReport.Violations
	}
	sha, err := CanonicalArchitectureSHA256(m)
	if err != nil {
		return nil, err
	}
	rep.RepoID = m.RepoID
	rep.Stack = m.Stack
	rep.ManifestValid = true
	rep.ArchitectureSHA256 = sha

	orphanMode, maxFileLines, agentsMaxLines, agentsMaxTokens := resolveFitnessConfig(m.Fitness)

	agentsRep, agentsWarnings, err := checkAgentsMDDiet(repoRoot, agentsMaxLines, agentsMaxTokens)
	if err != nil {
		return nil, err
	}
	rep.AgentsMD = agentsRep
	rep.Warnings = append(rep.Warnings, agentsWarnings...)

	if isSupportedMultilangStack(m.Stack) {
		violations, mlWarnings, checked, legRep, err := checkMultilangC3Boundaries(repoRoot, m, orphanMode, maxFileLines)
		if err != nil {
			return nil, err
		}
		rep.CheckedPackages = checked
		rep.Violations = violations
		rep.Legibility = legRep
		rep.Warnings = append(rep.Warnings, mlWarnings...)
		sortArchitectureWarnings(rep.Warnings)
		if len(violations) > 0 {
			rep.C3Status = C3StatusFailed
		} else {
			rep.C3Status = C3StatusPassed
		}
		return rep, nil
	}

	if m.Stack != "go" {
		rep.C3Status = C3StatusSkippedNonGo
		sortArchitectureWarnings(rep.Warnings)
		return rep, nil
	}

	violations, boundaryWarnings, checked, err := checkGoC3Boundaries(ctx, repoRoot, m, orphanMode)
	if err != nil {
		rep.C3Status = C3StatusFailed
		rep.Violations = []ArchitectureViolation{{
			Rule:    "go_list_error",
			Message: err.Error(),
		}}
		sortArchitectureWarnings(rep.Warnings)
		return rep, nil //nolint:nilerr // go list failure is reported in ArchitectureReport.Violations
	}
	rep.CheckedPackages = checked
	rep.Violations = violations
	rep.Warnings = append(rep.Warnings, boundaryWarnings...)

	legRep, legWarnings, err := checkAgentLegibility(repoRoot, maxFileLines)
	if err != nil {
		return nil, err
	}
	rep.Legibility = legRep
	rep.Warnings = append(rep.Warnings, legWarnings...)
	sortArchitectureWarnings(rep.Warnings)

	if len(violations) > 0 {
		rep.C3Status = C3StatusFailed
	} else {
		rep.C3Status = C3StatusPassed
	}
	return rep, nil
}

func sortArchitectureWarnings(ws []ArchitectureWarning) {
	sort.Slice(ws, func(i, j int) bool {
		if ws[i].Rule != ws[j].Rule {
			return ws[i].Rule < ws[j].Rule
		}
		if ws[i].Path != ws[j].Path {
			return ws[i].Path < ws[j].Path
		}
		return ws[i].Package < ws[j].Package
	})
}

func checkGoC3Boundaries(ctx context.Context, repoRoot string, m *ArchitectureManifest, orphanMode string) ([]ArchitectureViolation, []ArchitectureWarning, int, error) {
	pkgs, modPath, err := loadGoPackages(ctx, repoRoot, false, "./...")
	if err != nil {
		return nil, nil, 0, err
	}
	if modPath == "" {
		return nil, nil, 0, errors.New("go list did not report module path")
	}

	compByID := make(map[string]C3Component, len(m.Components))
	for _, c := range m.Components {
		compByID[c.ID] = c
	}

	pkgToComp := make(map[string]C3Component, len(pkgs))
	var violations []ArchitectureViolation
	var warnings []ArchitectureWarning
	stdlibTargets := make(map[string][]string) // compID -> []importPath

	for _, pkg := range pkgs {
		rel := relPkgPath(pkg.ImportPath, modPath)
		var matched []C3Component
		for _, comp := range m.Components {
			if componentMatchesPkg(comp, rel) {
				matched = append(matched, comp)
			}
		}
		if len(matched) == 0 {
			msg := fmt.Sprintf("package %q is not covered by any C3 component in %s", rel, ArchitectureManifestRelPath)
			switch orphanMode {
			case OrphanModeOff:
			case OrphanModeWarning:
				if isCmdOrInternalPkg(rel) {
					warnings = append(warnings, ArchitectureWarning{
						Rule:    "uncovered_package",
						Package: rel,
						Message: msg,
					})
				}
			default:
				violations = append(violations, ArchitectureViolation{
					Rule:    "uncovered_package",
					Package: rel,
					Message: msg,
				})
			}
			continue
		}
		if len(matched) > 1 {
			ids := make([]string, 0, len(matched))
			for _, mc := range matched {
				ids = append(ids, mc.ID)
			}
			sort.Strings(ids)
			msg := fmt.Sprintf("package %q matches multiple C3 components: %s", rel, strings.Join(ids, ", "))
			switch orphanMode {
			case OrphanModeOff:
			case OrphanModeWarning:
				if isCmdOrInternalPkg(rel) {
					warnings = append(warnings, ArchitectureWarning{
						Rule:    "overlapping_component",
						Package: rel,
						Message: msg,
					})
				}
			default:
				violations = append(violations, ArchitectureViolation{
					Rule:    "overlapping_component",
					Package: rel,
					Message: msg,
				})
			}
			continue
		}
		comp := matched[0]
		pkgToComp[pkg.ImportPath] = comp
		if comp.StdlibOnly {
			stdlibTargets[comp.ID] = append(stdlibTargets[comp.ID], pkg.ImportPath)
		}
	}

	// 1. Прямые межкомпонентные импорты (allowed_imports).
	for _, pkg := range pkgs {
		srcComp, ok := pkgToComp[pkg.ImportPath]
		if !ok {
			continue
		}
		srcRel := relPkgPath(pkg.ImportPath, modPath)
		allowed := make(map[string]bool, len(srcComp.AllowedImports)+1)
		allowed[srcComp.ID] = true
		for _, a := range srcComp.AllowedImports {
			allowed[strings.TrimSpace(a)] = true
		}
		for _, imp := range pkg.Imports {
			if imp != modPath && !strings.HasPrefix(imp, modPath+"/") {
				continue
			}
			dstComp, ok := pkgToComp[imp]
			if !ok {
				continue
			}
			dstRel := relPkgPath(imp, modPath)
			if !allowed[dstComp.ID] && !allowed[dstRel] {
				violations = append(violations, ArchitectureViolation{
					Rule:            "forbidden_import",
					Component:       srcComp.ID,
					Package:         srcRel,
					ForbiddenImport: dstRel,
					Message:         fmt.Sprintf("component %q (%s) must not import component %q (%s)", srcComp.ID, srcRel, dstComp.ID, dstRel),
				})
			}
		}
	}

	// 2. Транзитивное замыкание для stdlib_only: true (go list -deps -json).
	compIDs := make([]string, 0, len(stdlibTargets))
	for id := range stdlibTargets {
		compIDs = append(compIDs, id)
	}
	sort.Strings(compIDs)
	for _, compID := range compIDs {
		comp := compByID[compID]
		allowed := make(map[string]bool, len(comp.AllowedImports)+1)
		allowed[comp.ID] = true
		for _, a := range comp.AllowedImports {
			allowed[strings.TrimSpace(a)] = true
		}
		deps, _, err := loadGoPackages(ctx, repoRoot, true, stdlibTargets[compID]...)
		if err != nil {
			return nil, nil, len(pkgs), fmt.Errorf("stdlib_only deps for %s: %w", compID, err)
		}
		for _, dep := range deps {
			if dep.Standard {
				continue
			}
			if dep.ImportPath == modPath || strings.HasPrefix(dep.ImportPath, modPath+"/") {
				if dstComp, ok := pkgToComp[dep.ImportPath]; ok && allowed[dstComp.ID] {
					continue
				}
				if allowed[relPkgPath(dep.ImportPath, modPath)] {
					continue
				}
			}
			violations = append(violations, ArchitectureViolation{
				Rule:            "stdlib_only",
				Component:       compID,
				Package:         strings.Join(stdlibTargets[compID], ","),
				ForbiddenImport: dep.ImportPath,
				Message:         fmt.Sprintf("stdlib_only component %q transitively depends on non-stdlib package %q", compID, dep.ImportPath),
			})
		}
	}

	sort.Slice(violations, func(i, j int) bool {
		if violations[i].Rule != violations[j].Rule {
			return violations[i].Rule < violations[j].Rule
		}
		if violations[i].Package != violations[j].Package {
			return violations[i].Package < violations[j].Package
		}
		return violations[i].ForbiddenImport < violations[j].ForbiddenImport
	})
	return violations, warnings, len(pkgs), nil
}

func loadGoPackages(ctx context.Context, dir string, withDeps bool, patterns ...string) ([]goListPackage, string, error) {
	args := []string{"list", "-json"}
	if withDeps {
		args = append(args, "-deps")
	}
	args = append(args, patterns...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, "", fmt.Errorf("go %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	dec := json.NewDecoder(&stdout)
	var pkgs []goListPackage
	var modPath string
	for {
		var p goListPackage
		if err := dec.Decode(&p); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, "", fmt.Errorf("decode go list output: %w", err)
		}
		if modPath == "" && p.Module != nil && p.Module.Path != "" {
			modPath = p.Module.Path
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, modPath, nil
}

func relPkgPath(importPath, modPath string) string {
	if importPath == modPath {
		return "."
	}
	return strings.TrimPrefix(importPath, modPath+"/")
}

func componentMatchesPkg(comp C3Component, relPkg string) bool {
	for _, pat := range comp.Packages {
		p := strings.TrimSpace(pat)
		if p == "" {
			continue
		}
		if before, ok := strings.CutSuffix(p, "/..."); ok {
			base := before
			if base == "." {
				return relPkg != ""
			}
			if relPkg == base || strings.HasPrefix(relPkg, base+"/") {
				return true
			}
			continue
		}
		if relPkg == p {
			return true
		}
	}
	return false
}
