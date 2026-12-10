package openspec

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// DiscoveryStatusNeedsDiscovery means the repository has code but none of the three baseline context artifacts.
	DiscoveryStatusNeedsDiscovery = "needs_discovery"
	// DiscoveryStatusPartial means the repository has code and some, but not all, baseline context artifacts.
	DiscoveryStatusPartial = "partial"
	// DiscoveryStatusComplete means all three baseline context artifacts exist.
	DiscoveryStatusComplete = "complete"
	// DiscoveryStatusGreenfield means no source code or build manifests were detected.
	DiscoveryStatusGreenfield = "greenfield"
)

// DiscoveryState describes the brownfield context readiness of a repository.
type DiscoveryState struct {
	Status                  string   `json:"status"`
	HasCode                 bool     `json:"has_code"`
	HasArchitectureManifest bool     `json:"has_architecture_manifest"`
	HasAgentsMD             bool     `json:"has_agents_md"`
	BaselineSpecCount       int      `json:"baseline_spec_count"`
	MissingArtifacts        []string `json:"missing_artifacts,omitempty"`
}

// LanguageStat holds file count for a detected programming language.
type LanguageStat struct {
	Language string `json:"language"`
	Files    int    `json:"files"`
}

// ModuleSummary holds file count for a top-level code module directory.
type ModuleSummary struct {
	Path  string `json:"path"`
	Files int    `json:"files"`
}

// TestSummary summarizes detected test files and verification commands.
type TestSummary struct {
	TestFiles int      `json:"test_files"`
	Commands  []string `json:"commands,omitempty"`
}

// DiscoverReport is the deterministic read-only structural summary of a repository.
type DiscoverReport struct {
	RootDir            string               `json:"root_dir"`
	State              DiscoveryState       `json:"state"`
	Languages          []LanguageStat       `json:"languages,omitempty"`
	BuildManifests     []string             `json:"build_manifests,omitempty"`
	Entrypoints        []string             `json:"entrypoints,omitempty"`
	Modules            []ModuleSummary      `json:"modules,omitempty"`
	DatabaseMigrations []string             `json:"database_migrations,omitempty"`
	Tests              TestSummary          `json:"tests"`
	CIConfigs          []string             `json:"ci_configs,omitempty"`
	Integrations       []string             `json:"integrations,omitempty"`
	SymbolGraph        []PackageSymbolIndex `json:"symbol_graph,omitempty"`
}

var discoveryIgnoredDirs = map[string]bool{
	".git":         true,
	".worktrees":   true,
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"target":       true,
	".venv":        true,
	"__pycache__":  true,
	".ctx":         true,
	".context":     true,
	".harness":     true,
}

var discoveryMetaDirs = map[string]bool{
	".agents":  true,
	".codex":   true,
	".pi-go":   true,
	"openspec": true,
}

var languageByExt = map[string]string{
	".go":    "go",
	".ts":    "typescript",
	".tsx":   "typescript",
	".js":    "javascript",
	".jsx":   "javascript",
	".mjs":   "javascript",
	".cjs":   "javascript",
	".py":    "python",
	".rs":    "rust",
	".java":  "java",
	".kt":    "kotlin",
	".kts":   "kotlin",
	".rb":    "ruby",
	".cs":    "csharp",
	".cpp":   "cpp",
	".cc":    "cpp",
	".cxx":   "cpp",
	".c":     "c",
	".h":     "c",
	".php":   "php",
	".swift": "swift",
	".scala": "scala",
	".sql":   "sql",
	".sh":    "shell",
}

var moduleParentRoots = map[string]bool{
	"internal": true,
	"pkg":      true,
	"src":      true,
	"app":      true,
	"services": true,
	"libs":     true,
}

const (
	maxSafeManifestBytes = 256 * 1024
	maxModulesInReport   = 25
)

func isSecretFilename(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == ".env" || strings.HasPrefix(lower, ".env.") {
		return true
	}
	if lower == "credentials.json" || lower == "session.json" {
		return true
	}
	if strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") ||
		strings.HasSuffix(lower, ".p12") || strings.HasSuffix(lower, ".pfx") {
		return true
	}
	return false
}

func isBuildManifestName(name string) bool {
	switch name {
	case "go.mod", "package.json", "pyproject.toml", "pom.xml",
		"build.gradle", "build.gradle.kts", "Cargo.toml",
		"Makefile", "Dockerfile",
		"docker-compose.yml", "docker-compose.yaml",
		"compose.yml", "compose.yaml":
		return true
	}
	if strings.HasPrefix(name, "docker-compose.") && (strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")) {
		return true
	}
	return false
}

func isTestFilename(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, "_test.go") ||
		strings.HasSuffix(lower, "_test.py") ||
		strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py") ||
		strings.HasSuffix(lower, "_test.rs") ||
		strings.HasSuffix(lower, "test.java") ||
		strings.HasSuffix(lower, "tests.cs") {
		return true
	}
	if strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") {
		return true
	}
	return false
}

func isEntrypointPath(rel string) bool {
	base := filepath.Base(rel)
	dir := filepath.Dir(rel)
	if strings.HasPrefix(rel, "cmd/") && strings.HasPrefix(base, "main.") {
		return true
	}
	if dir == "." {
		if strings.HasPrefix(base, "main.") || strings.HasPrefix(base, "index.") ||
			strings.HasPrefix(base, "app.") || base == "manage.py" {
			return true
		}
	}
	if dir == "src" {
		if strings.HasPrefix(base, "main.") || strings.HasPrefix(base, "index.") ||
			strings.HasPrefix(base, "app.") {
			return true
		}
	}
	return false
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func countBaselineSpecs(rootDir string) int {
	specsDir := filepath.Join(rootDir, "openspec", "specs")
	info, err := os.Stat(specsDir)
	if err != nil || !info.IsDir() {
		return 0
	}
	count := 0
	_ = filepath.WalkDir(specsDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil //nolint:nilerr // skip unreadable entry during best-effort spec count
		}
		if !d.IsDir() && d.Name() == "spec.md" {
			count++
		}
		return nil
	})
	return count
}

func detectHasCode(rootDir string) bool {
	found := false
	errFound := errors.New("found")
	ignorer := LoadCtxIgnore(rootDir)
	_ = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil //nolint:nilerr // skip unreadable entry during best-effort code detection
		}
		if path == rootDir {
			return nil
		}
		name := d.Name()
		rel, rErr := filepath.Rel(rootDir, path)
		if rErr != nil {
			return nil //nolint:nilerr // skip non-relative path during code detection
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if discoveryIgnoredDirs[name] || discoveryMetaDirs[name] {
				return filepath.SkipDir
			}
			if ignorer.Match(rel, true) {
				return filepath.SkipDir
			}
			return nil
		}
		if isSecretFilename(name) {
			return nil
		}
		if ignorer.Match(rel, false) {
			return nil
		}
		if isBuildManifestName(name) {
			found = true
			return errFound
		}
		ext := strings.ToLower(filepath.Ext(name))
		if _, ok := languageByExt[ext]; ok {
			found = true
			return errFound
		}
		return nil
	})
	return found
}

// InspectDiscoveryState performs a fast read-only check of brownfield context readiness.
func InspectDiscoveryState(rootDir string) (*DiscoveryState, error) {
	dir := strings.TrimSpace(rootDir)
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve root dir: %w", err)
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return nil, fmt.Errorf("stat root dir: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("root path is not a directory: %s", absDir)
	}

	hasArch := isRegularFile(filepath.Join(absDir, ArchitectureManifestRelPath))
	hasAgents := isRegularFile(filepath.Join(absDir, "AGENTS.md"))
	specCount := countBaselineSpecs(absDir)
	hasCode := detectHasCode(absDir)

	state := &DiscoveryState{
		HasCode:                 hasCode,
		HasArchitectureManifest: hasArch,
		HasAgentsMD:             hasAgents,
		BaselineSpecCount:       specCount,
	}

	if !hasCode {
		state.Status = DiscoveryStatusGreenfield
		return state, nil
	}

	var missing []string
	if !hasArch {
		missing = append(missing, ArchitectureManifestRelPath)
	}
	if !hasAgents {
		missing = append(missing, "AGENTS.md")
	}
	if specCount == 0 {
		missing = append(missing, "openspec/specs/")
	}
	state.MissingArtifacts = missing

	switch len(missing) {
	case 0:
		state.Status = DiscoveryStatusComplete
	case 3:
		state.Status = DiscoveryStatusNeedsDiscovery
	default:
		state.Status = DiscoveryStatusPartial
	}
	return state, nil
}

// DiscoverRepository performs a deterministic read-only structural scan of the repository.
func DiscoverRepository(ctx context.Context, rootDir string) (*DiscoverReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dir := strings.TrimSpace(rootDir)
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve root dir: %w", err)
	}
	state, err := InspectDiscoveryState(absDir)
	if err != nil {
		return nil, err
	}

	langCounts := make(map[string]int)
	manifestSet := make(map[string]bool)
	entrypointSet := make(map[string]bool)
	moduleCounts := make(map[string]int)
	migrationSet := make(map[string]bool)
	ciSet := make(map[string]bool)
	integrationSet := make(map[string]bool)
	cmdSet := make(map[string]bool)
	testFiles := 0
	astCollector := newSymbolCollector()
	ignorer := LoadCtxIgnore(absDir)

	// Explicitly check .harness/checks.json without walking .harness/.
	if isRegularFile(filepath.Join(absDir, ".harness", "checks.json")) {
		ciSet[".harness/checks.json"] = true
	}

	err = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil //nolint:nilerr // skip unreadable entry during best-effort discovery walk
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == absDir {
			return nil
		}
		name := d.Name()
		rel, rErr := filepath.Rel(absDir, path)
		if rErr != nil {
			return nil //nolint:nilerr // skip non-relative path during discovery walk
		}
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			if discoveryIgnoredDirs[name] || discoveryMetaDirs[name] {
				return filepath.SkipDir
			}
			if ignorer.Match(rel, true) {
				return filepath.SkipDir
			}
			lowerName := strings.ToLower(name)
			if lowerName == "migrations" || lowerName == "migration" {
				migrationSet[rel] = true
			}
			return nil
		}

		if isSecretFilename(name) {
			return nil
		}
		if ignorer.Match(rel, false) {
			return nil
		}

		// CI configs.
		if strings.HasPrefix(rel, ".github/workflows/") && (strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")) {
			ciSet[rel] = true
		} else if rel == ".gitlab-ci.yml" || rel == "Jenkinsfile" {
			ciSet[rel] = true
		}

		// Database / schema configs.
		switch rel {
		case "sqlc.yaml", "sqlc.yml", "prisma/schema.prisma", "alembic.ini":
			migrationSet[rel] = true
		}

		// Build manifests.
		if isBuildManifestName(name) {
			manifestSet[rel] = true
			if name == "Dockerfile" || strings.HasPrefix(name, "docker-compose") || strings.HasPrefix(name, "compose.") {
				integrationSet["docker"] = true
			}
			inspectSafeManifest(path, name, cmdSet, integrationSet)
		}

		// Kubernetes hints by filename.
		if name == "Chart.yaml" || name == "kustomization.yaml" {
			integrationSet["kubernetes"] = true
		}

		// Languages and test files.
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".proto" {
			integrationSet["grpc"] = true
		}
		if lang, ok := languageByExt[ext]; ok {
			langCounts[lang]++
			if !isTestFilename(name) {
				astCollector.collectFile(path, rel, lang)
			}
		}
		if isTestFilename(name) {
			testFiles++
		}

		// Entrypoints.
		if isEntrypointPath(rel) {
			entrypointSet[rel] = true
		}

		// Top-level code modules (e.g. internal/<pkg>, src/<mod>).
		parts := strings.Split(rel, "/")
		if len(parts) >= 3 && moduleParentRoots[parts[0]] {
			modKey := parts[0] + "/" + parts[1]
			moduleCounts[modKey]++
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk repository: %w", err)
	}

	languages := make([]LanguageStat, 0, len(langCounts))
	for lang, cnt := range langCounts {
		languages = append(languages, LanguageStat{Language: lang, Files: cnt})
	}
	sort.Slice(languages, func(i, j int) bool {
		if languages[i].Files != languages[j].Files {
			return languages[i].Files > languages[j].Files
		}
		return languages[i].Language < languages[j].Language
	})

	modules := make([]ModuleSummary, 0, len(moduleCounts))
	for mod, cnt := range moduleCounts {
		modules = append(modules, ModuleSummary{Path: mod, Files: cnt})
	}
	sort.Slice(modules, func(i, j int) bool {
		if modules[i].Files != modules[j].Files {
			return modules[i].Files > modules[j].Files
		}
		return modules[i].Path < modules[j].Path
	})
	if len(modules) > maxModulesInReport {
		modules = modules[:maxModulesInReport]
	}

	return &DiscoverReport{
		RootDir:            absDir,
		State:              *state,
		Languages:          languages,
		BuildManifests:     sortedKeys(manifestSet),
		Entrypoints:        sortedKeys(entrypointSet),
		Modules:            modules,
		DatabaseMigrations: sortedKeys(migrationSet),
		Tests: TestSummary{
			TestFiles: testFiles,
			Commands:  sortedKeys(cmdSet),
		},
		CIConfigs:    sortedKeys(ciSet),
		Integrations: sortedKeys(integrationSet),
		SymbolGraph:  astCollector.build(),
	}, nil
}

func readSafeManifest(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSafeManifestBytes))
	if err != nil {
		return "", false
	}
	return string(raw), true
}

func inspectSafeManifest(path, name string, cmdSet, integrationSet map[string]bool) {
	content, ok := readSafeManifest(path)
	if !ok {
		return
	}
	lower := strings.ToLower(content)

	// Detect integration hints from safe manifest dependencies/services.
	if strings.Contains(lower, "pgx") || strings.Contains(lower, "postgres") || strings.Contains(lower, "lib/pq") || strings.Contains(lower, "psycopg") {
		integrationSet["postgres"] = true
	}
	if strings.Contains(lower, "redis") {
		integrationSet["redis"] = true
	}
	if strings.Contains(lower, "kafka") || strings.Contains(lower, "sarama") || strings.Contains(lower, "franz-go") {
		integrationSet["kafka"] = true
	}
	if strings.Contains(lower, "grpc") {
		integrationSet["grpc"] = true
	}
	if strings.Contains(lower, "openapi") || strings.Contains(lower, "huma") || strings.Contains(lower, "swagger") {
		integrationSet["openapi"] = true
	}
	if strings.Contains(lower, "openviking") || strings.Contains(lower, "viking://") {
		integrationSet["openviking"] = true
	}

	// Detect verification commands.
	switch name {
	case "go.mod":
		cmdSet["go test ./..."] = true
	case "Cargo.toml":
		cmdSet["cargo test"] = true
	case "pyproject.toml":
		if strings.Contains(lower, "pytest") {
			cmdSet["pytest"] = true
		}
	case "Makefile":
		scanner := bufio.NewScanner(strings.NewReader(content))
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ".") {
				continue
			}
			idx := strings.Index(line, ":")
			if idx <= 0 {
				continue
			}
			target := strings.TrimSpace(line[:idx])
			switch target {
			case "test", "check", "lint", "vet", "build":
				cmdSet["make "+target] = true
			}
		}
	case "package.json":
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal([]byte(content), &pkg) == nil {
			for _, k := range []string{"test", "lint", "build", "typecheck", "check"} {
				if _, exists := pkg.Scripts[k]; exists {
					cmdSet["npm run "+k] = true
				}
			}
		}
	}
}

func sortedKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// FormatDiscoverMarkdown formats a DiscoverReport as compact deterministic Markdown.
func FormatDiscoverMarkdown(rep *DiscoverReport) string {
	if rep == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("# Brownfield Discovery Report\n\n")
	fmt.Fprintf(&sb, "- **Root:** `%s`\n", rep.RootDir)
	fmt.Fprintf(&sb, "- **Status:** `%s`\n", rep.State.Status)
	fmt.Fprintf(&sb, "- **Artifacts:** `openspec/architecture.yaml`=%v, `AGENTS.md`=%v, `openspec/specs/`=%d\n",
		rep.State.HasArchitectureManifest, rep.State.HasAgentsMD, rep.State.BaselineSpecCount)
	if len(rep.State.MissingArtifacts) > 0 {
		fmt.Fprintf(&sb, "- **Missing:** %s\n", strings.Join(rep.State.MissingArtifacts, ", "))
	}

	if len(rep.Languages) > 0 {
		sb.WriteString("\n## Languages\n")
		for _, l := range rep.Languages {
			fmt.Fprintf(&sb, "- %s: %d files\n", l.Language, l.Files)
		}
	}
	if len(rep.BuildManifests) > 0 {
		sb.WriteString("\n## Build Manifests\n")
		for _, m := range rep.BuildManifests {
			fmt.Fprintf(&sb, "- `%s`\n", m)
		}
	}
	if len(rep.Entrypoints) > 0 {
		sb.WriteString("\n## Entrypoints\n")
		for _, e := range rep.Entrypoints {
			fmt.Fprintf(&sb, "- `%s`\n", e)
		}
	}
	if len(rep.Modules) > 0 {
		sb.WriteString("\n## Top-Level Modules\n")
		for _, mod := range rep.Modules {
			fmt.Fprintf(&sb, "- `%s` (%d files)\n", mod.Path, mod.Files)
		}
	}
	if len(rep.DatabaseMigrations) > 0 {
		sb.WriteString("\n## Database & Migrations\n")
		for _, d := range rep.DatabaseMigrations {
			fmt.Fprintf(&sb, "- `%s`\n", d)
		}
	}
	sb.WriteString("\n## Tests & Verification\n")
	fmt.Fprintf(&sb, "- Test files: %d\n", rep.Tests.TestFiles)
	if len(rep.Tests.Commands) > 0 {
		fmt.Fprintf(&sb, "- Commands: %s\n", strings.Join(rep.Tests.Commands, ", "))
	}
	if len(rep.CIConfigs) > 0 {
		sb.WriteString("\n## CI Configs\n")
		for _, ci := range rep.CIConfigs {
			fmt.Fprintf(&sb, "- `%s`\n", ci)
		}
	}
	if len(rep.Integrations) > 0 {
		sb.WriteString("\n## Integrations\n")
		fmt.Fprintf(&sb, "- %s\n", strings.Join(rep.Integrations, ", "))
	}
	if len(rep.SymbolGraph) > 0 {
		hasNonGo := false
		for _, pkg := range rep.SymbolGraph {
			if pkg.Language != "" && pkg.Language != "go" {
				hasNonGo = true
				break
			}
		}
		if hasNonGo {
			sb.WriteString("\n## AST Symbol Graph\n")
		} else {
			sb.WriteString("\n## Go AST Symbol Graph\n")
		}
		for _, pkg := range rep.SymbolGraph {
			parts := make([]string, 0, len(pkg.Symbols))
			for _, sym := range pkg.Symbols {
				parts = append(parts, fmt.Sprintf("%s (%s)", sym.Name, sym.Kind))
			}
			if hasNonGo && pkg.Language != "" {
				fmt.Fprintf(&sb, "- `%s` (%s, pkg `%s`): %s\n", pkg.Dir, pkg.Language, pkg.Package, strings.Join(parts, ", "))
			} else {
				fmt.Fprintf(&sb, "- `%s` (pkg `%s`): %s\n", pkg.Dir, pkg.Package, strings.Join(parts, ", "))
			}
		}
	}
	return sb.String()
}
