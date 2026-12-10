package openspec

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func init() {
	validStacks["rust"] = true
}

var multilangSkipDirs = map[string]bool{
	".git":         true,
	".worktrees":   true,
	"node_modules": true,
	"vendor":       true,
	"target":       true,
	"build":        true,
	"dist":         true,
	".venv":        true,
	"venv":         true,
	"__pycache__":  true,
	".gradle":      true,
	".idea":        true,
	".next":        true,
	"testdata":     true,
}

func isSupportedMultilangStack(stack string) bool {
	switch stack {
	case "jvm", "ts", "python", "rust":
		return true
	default:
		return false
	}
}

func multilangStackExtensions(stack string) map[string]bool {
	switch stack {
	case "jvm":
		return map[string]bool{".java": true, ".kt": true, ".kts": true}
	case "ts":
		return map[string]bool{".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true}
	case "python":
		return map[string]bool{".py": true}
	case "rust":
		return map[string]bool{".rs": true}
	default:
		return nil
	}
}

type multilangPkgInfo struct {
	dir     string
	lang    string
	imports []string
}

func checkMultilangC3Boundaries(
	repoRoot string,
	m *ArchitectureManifest,
	orphanMode string,
	thresholdLines int,
) ([]ArchitectureViolation, []ArchitectureWarning, int, *LegibilityReport, error) {
	exts := multilangStackExtensions(m.Stack)
	if len(exts) == 0 {
		return nil, nil, 0, nil, nil
	}

	ctxIgnore := LoadCtxIgnore(repoRoot)
	collector := newTreeSitterCollector()

	knownDirs := make(map[string]bool)
	knownFiles := make(map[string]bool)
	jvmPkgToDir := make(map[string]string)
	pkgMap := make(map[string]*multilangPkgInfo)

	legRep := &LegibilityReport{
		ThresholdLines: thresholdLines,
	}
	var warnings []ArchitectureWarning

	crateRoot := "."
	if m.Stack == "rust" {
		if info, err := os.Stat(filepath.Join(repoRoot, "src")); err == nil && info.IsDir() {
			crateRoot = "src"
		}
	}

	root, openErr := os.OpenRoot(repoRoot)
	if openErr != nil {
		return nil, nil, 0, nil, fmt.Errorf("open repo root %s: %w", repoRoot, openErr)
	}
	defer root.Close()

	walkErr := filepath.WalkDir(repoRoot, func(absPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if absPath == repoRoot {
			return nil
		}
		relPath, relErr := filepath.Rel(repoRoot, absPath)
		if relErr != nil {
			return nil //nolint:nilerr // best-effort: skip entries outside repoRoot
		}
		relSlash := filepath.ToSlash(relPath)

		if d.IsDir() {
			name := d.Name()
			if strings.HasPrefix(name, ".") || multilangSkipDirs[name] {
				return filepath.SkipDir
			}
			if ctxIgnore != nil && ctxIgnore.Match(relSlash, true) {
				return filepath.SkipDir
			}
			return nil
		}

		if ctxIgnore != nil && ctxIgnore.Match(relSlash, false) {
			return nil
		}

		name := d.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if !exts[ext] {
			return nil
		}
		if isTestFilename(name) {
			return nil
		}

		info, statErr := d.Info()
		if statErr != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxASTFileBytes {
			return nil //nolint:nilerr // best-effort: skip unreadable or oversized files
		}
		src, readErr := root.ReadFile(relPath)
		if readErr != nil || len(src) == 0 || len(src) > maxASTFileBytes {
			return nil //nolint:nilerr // best-effort: skip unreadable, symlink-escaped, or oversized files
		}

		// Agent Legibility: count lines.
		lines := countSourceLines(src)
		legRep.CheckedFiles++
		if lines > legRep.MaxFileLines {
			legRep.MaxFileLines = lines
		}
		if lines > thresholdLines {
			legRep.OversizedFiles = append(legRep.OversizedFiles, FileLineMetric{
				Path:  relSlash,
				Lines: lines,
			})
			warnings = append(warnings, ArchitectureWarning{
				Rule:    "file_line_budget",
				Path:    relSlash,
				Message: fmt.Sprintf("source file %q has %d lines, exceeding Agent Legibility budget of %d lines", relSlash, lines, thresholdLines),
			})
		}

		entry, ok := tsGrammarByExt[ext]
		if !ok {
			return nil
		}
		pkgName, _, imports := collector.parseAndExtract(entry, src)

		relDir := filepath.ToSlash(filepath.Dir(relSlash))
		knownDirs[relDir] = true
		knownFiles[relSlash] = true
		if pkgName != "" && (entry.info.Language == "java" || entry.info.Language == "kotlin") {
			if _, exists := jvmPkgToDir[pkgName]; !exists {
				jvmPkgToDir[pkgName] = relDir
			}
		}

		key := relDir + "\x00" + entry.info.Language
		pinfo, exists := pkgMap[key]
		if !exists {
			pinfo = &multilangPkgInfo{
				dir:  relDir,
				lang: entry.info.Language,
			}
			pkgMap[key] = pinfo
		}
		pinfo.imports = append(pinfo.imports, imports...)
		return nil
	})
	if walkErr != nil {
		return nil, nil, 0, nil, walkErr
	}

	sort.Slice(legRep.OversizedFiles, func(i, j int) bool {
		return legRep.OversizedFiles[i].Path < legRep.OversizedFiles[j].Path
	})

	// Collect sorted unique package directories.
	dirs := make([]string, 0, len(knownDirs))
	for d := range knownDirs {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)

	dirToComp := make(map[string]C3Component, len(dirs))
	var violations []ArchitectureViolation

	for _, relDir := range dirs {
		var matched []C3Component
		for _, comp := range m.Components {
			if componentMatchesPkg(comp, relDir) {
				matched = append(matched, comp)
			}
		}
		if len(matched) == 0 {
			msg := fmt.Sprintf("package %q is not covered by any C3 component in %s", relDir, ArchitectureManifestRelPath)
			switch orphanMode {
			case OrphanModeOff:
			case OrphanModeWarning:
				warnings = append(warnings, ArchitectureWarning{
					Rule:    "uncovered_package",
					Package: relDir,
					Message: msg,
				})
			default:
				violations = append(violations, ArchitectureViolation{
					Rule:    "uncovered_package",
					Package: relDir,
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
			msg := fmt.Sprintf("package %q matches multiple C3 components: %s", relDir, strings.Join(ids, ", "))
			switch orphanMode {
			case OrphanModeOff:
			case OrphanModeWarning:
				warnings = append(warnings, ArchitectureWarning{
					Rule:    "overlapping_component",
					Package: relDir,
					Message: msg,
				})
			default:
				violations = append(violations, ArchitectureViolation{
					Rule:    "overlapping_component",
					Package: relDir,
					Message: msg,
				})
			}
			continue
		}
		dirToComp[relDir] = matched[0]
	}

	// Check cross-component imports.
	seenViolation := make(map[string]bool)
	for _, pinfo := range pkgMap {
		srcComp, ok := dirToComp[pinfo.dir]
		if !ok {
			continue
		}
		allowed := make(map[string]bool, len(srcComp.AllowedImports)+1)
		allowed[srcComp.ID] = true
		for _, a := range srcComp.AllowedImports {
			allowed[strings.TrimSpace(a)] = true
		}
		for _, rawImp := range pinfo.imports {
			targets := resolveMultilangImport(pinfo.lang, pinfo.dir, rawImp, crateRoot, knownDirs, knownFiles, jvmPkgToDir)
			for _, dstDir := range targets {
				dstComp, dstOK := dirToComp[dstDir]
				if !dstOK {
					continue
				}
				if !allowed[dstComp.ID] && !allowed[dstDir] {
					vKey := pinfo.dir + "\x00" + dstDir
					if seenViolation[vKey] {
						continue
					}
					seenViolation[vKey] = true
					violations = append(violations, ArchitectureViolation{
						Rule:            "forbidden_import",
						Component:       srcComp.ID,
						Package:         pinfo.dir,
						ForbiddenImport: dstDir,
						Message:         fmt.Sprintf("component %q (%s) must not import component %q (%s)", srcComp.ID, pinfo.dir, dstComp.ID, dstDir),
					})
				}
			}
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

	return violations, warnings, len(dirs), legRep, nil
}

func countSourceLines(src []byte) int {
	if len(src) == 0 {
		return 0
	}
	n := bytes.Count(src, []byte{'\n'})
	if src[len(src)-1] != '\n' {
		n++
	}
	return n
}
