package openspec

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// WaveMetadata описывает опциональный YAML frontmatter в openspec/changes/<slug>/proposal.md
// для планирования параллельных волн разработки.
type WaveMetadata struct {
	Wave       int      `json:"wave,omitempty"`
	OwnedPaths []string `json:"owned_paths,omitempty"`
	DependsOn  []string `json:"depends_on,omitempty"`
}

// WaveNodeReport описывает состояние готовности одного активного изменения OpenSpec.
type WaveNodeReport struct {
	Change              string   `json:"change"`
	Wave                int      `json:"wave,omitempty"`
	OwnedPaths          []string `json:"owned_paths,omitempty"`
	DependsOn           []string `json:"depends_on,omitempty"`
	BlockedBy           []string `json:"blocked_by,omitempty"`
	MissingDependencies []string `json:"missing_dependencies,omitempty"`
	Ready               bool     `json:"ready"`
}

// WavePathOverlap фиксирует пересечение owned_paths между двумя независимыми активными волнами.
type WavePathOverlap struct {
	ChangeA string `json:"change_a"`
	ChangeB string `json:"change_b"`
	PathA   string `json:"path_a"`
	PathB   string `json:"path_b"`
}

// WavePlanReport суммирует DAG параллельных волн в openspec/changes/.
type WavePlanReport struct {
	Waves        []WaveNodeReport  `json:"waves,omitempty"`
	Cycles       [][]string        `json:"cycles,omitempty"`
	PathOverlaps []WavePathOverlap `json:"path_overlaps,omitempty"`
}

var (
	reWaveSlug      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,127}$`)
	reArchivePrefix = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-(.+)$`)
)

// ParseProposalWaveMetadata разбирает опциональный YAML frontmatter в начале proposal.md.
// Если frontmatter отсутствует, возвращает hasMetadata=false и err=nil.
func ParseProposalWaveMetadata(markdown string) (WaveMetadata, bool, error) {
	normalized := strings.ReplaceAll(markdown, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") && normalized != "---" {
		return WaveMetadata{}, false, nil
	}
	rest := strings.TrimPrefix(normalized, "---\n")
	lines := strings.Split(rest, "\n")
	endIdx := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx < 0 {
		return WaveMetadata{}, true, fmt.Errorf("unterminated YAML frontmatter in proposal.md (missing closing ---)")
	}
	fmLines := lines[:endIdx]
	var meta WaveMetadata
	currentList := ""
	for lineNo, rawLine := range fmLines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			if currentList == "" {
				return WaveMetadata{}, true, fmt.Errorf("frontmatter line %d: list item outside owned_paths/depends_on", lineNo+2)
			}
			val := parseFrontmatterScalar(strings.TrimPrefix(trimmed, "-"))
			if val == "" {
				return WaveMetadata{}, true, fmt.Errorf("frontmatter line %d: empty list entry in %s", lineNo+2, currentList)
			}
			switch currentList {
			case "owned_paths":
				meta.OwnedPaths = append(meta.OwnedPaths, val)
			case "depends_on":
				meta.DependsOn = append(meta.DependsOn, val)
			}
			continue
		}
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			return WaveMetadata{}, true, fmt.Errorf("frontmatter line %d: invalid key:value syntax", lineNo+2)
		}
		key := strings.TrimSpace(trimmed[:colon])
		valRaw := strings.TrimSpace(trimmed[colon+1:])
		currentList = ""
		switch key {
		case "wave":
			val := parseFrontmatterScalar(valRaw)
			if val == "" {
				return WaveMetadata{}, true, fmt.Errorf("frontmatter line %d: wave must be a positive integer", lineNo+2)
			}
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 {
				return WaveMetadata{}, true, fmt.Errorf("frontmatter line %d: wave must be a positive integer", lineNo+2)
			}
			meta.Wave = n
		case "owned_paths", "depends_on":
			if valRaw == "" {
				currentList = key
				continue
			}
			items, err := parseFrontmatterInlineList(valRaw)
			if err != nil {
				return WaveMetadata{}, true, fmt.Errorf("frontmatter line %d: %w", lineNo+2, err)
			}
			if key == "owned_paths" {
				meta.OwnedPaths = append(meta.OwnedPaths, items...)
			} else {
				meta.DependsOn = append(meta.DependsOn, items...)
			}
		default:
			// Неизвестные ключи frontmatter игнорируются для совместимости с внешними инструментами.
		}
	}
	return meta, true, nil
}

func parseFrontmatterScalar(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	if idx := strings.Index(s, " #"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func parseFrontmatterInlineList(raw string) ([]string, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil, fmt.Errorf("expected inline list [...] or block list")
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return nil, nil
	}
	parts := strings.Split(inner, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		v := parseFrontmatterScalar(p)
		if v == "" {
			return nil, fmt.Errorf("empty entry in inline list")
		}
		out = append(out, v)
	}
	return out, nil
}

// ValidateWaveMetadata проверяет корректность owned_paths и depends_on для одного изменения.
func ValidateWaveMetadata(relPath, changeName string, meta WaveMetadata) []Issue {
	var issues []Issue
	for _, p := range meta.OwnedPaths {
		if !isSafeWaveOwnedPath(p) {
			issues = append(issues, Issue{
				Path:    relPath,
				Message: fmt.Sprintf("invalid owned_paths entry %q (must be a clean relative path or glob)", p),
			})
		}
	}
	seenDep := make(map[string]struct{}, len(meta.DependsOn))
	for _, dep := range meta.DependsOn {
		if !reWaveSlug.MatchString(dep) {
			issues = append(issues, Issue{
				Path:    relPath,
				Message: fmt.Sprintf("invalid depends_on slug %q", dep),
			})
			continue
		}
		if dep == changeName {
			issues = append(issues, Issue{
				Path:    relPath,
				Message: fmt.Sprintf("depends_on must not reference itself (%q)", changeName),
			})
			continue
		}
		if _, dup := seenDep[dep]; dup {
			issues = append(issues, Issue{
				Path:    relPath,
				Message: fmt.Sprintf("duplicate depends_on entry %q", dep),
			})
			continue
		}
		seenDep[dep] = struct{}{}
	}
	return issues
}

func isSafeWaveOwnedPath(raw string) bool {
	p := strings.TrimSpace(raw)
	if p == "" || len(p) > 256 {
		return false
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || strings.Contains(p, "\\") || strings.Contains(p, ":") {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return false
		}
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// AnalyzeActiveWaves сканирует активные и архивные изменения OpenSpec, проверяет зависимости,
// обнаруживает циклы и пересечения owned_paths между независимыми параллельными волнами.
func AnalyzeActiveWaves(repoRoot string) (WavePlanReport, error) {
	changesDir := filepath.Join(repoRoot, "openspec", "changes")
	entries, err := os.ReadDir(changesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return WavePlanReport{}, nil
		}
		return WavePlanReport{}, err
	}

	archived := make(map[string]struct{})
	if archEntries, aErr := os.ReadDir(filepath.Join(changesDir, "archive")); aErr == nil {
		for _, ae := range archEntries {
			if !ae.IsDir() {
				continue
			}
			name := ae.Name()
			archived[name] = struct{}{}
			if m := reArchivePrefix.FindStringSubmatch(name); len(m) == 2 {
				archived[m[1]] = struct{}{}
			}
		}
	}

	activeNames := make([]string, 0, len(entries))
	metaByChange := make(map[string]WaveMetadata)
	activeSet := make(map[string]struct{})
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		name := e.Name()
		activeNames = append(activeNames, name)
		activeSet[name] = struct{}{}
		proposalPath := filepath.Join(changesDir, name, "proposal.md")
		if raw, rErr := os.ReadFile(proposalPath); rErr == nil {
			if meta, hasMeta, pErr := ParseProposalWaveMetadata(string(raw)); pErr == nil && hasMeta {
				metaByChange[name] = meta
			}
		}
	}
	sort.Strings(activeNames)

	// Строим граф активных зависимостей и ищем циклы.
	activeDeps := make(map[string][]string, len(activeNames))
	nodes := make([]WaveNodeReport, 0, len(activeNames))
	for _, name := range activeNames {
		meta := metaByChange[name]
		var blockedBy []string
		var missing []string
		for _, dep := range meta.DependsOn {
			if _, ok := archived[dep]; ok {
				continue
			}
			if _, ok := activeSet[dep]; ok {
				blockedBy = append(blockedBy, dep)
				activeDeps[name] = append(activeDeps[name], dep)
				continue
			}
			missing = append(missing, dep)
		}
		sort.Strings(blockedBy)
		sort.Strings(missing)
		nodes = append(nodes, WaveNodeReport{
			Change:              name,
			Wave:                meta.Wave,
			OwnedPaths:          append([]string(nil), meta.OwnedPaths...),
			DependsOn:           append([]string(nil), meta.DependsOn...),
			BlockedBy:           blockedBy,
			MissingDependencies: missing,
			Ready:               len(blockedBy) == 0 && len(missing) == 0,
		})
	}

	cycles := detectWaveCycles(activeNames, activeDeps)

	// Вычисляем транзитивную достижимость, чтобы проверять пересечения owned_paths
	// только для независимых волн, которые могут запускаться параллельно.
	reachable := make(map[string]map[string]bool, len(activeNames))
	for _, name := range activeNames {
		visited := make(map[string]bool)
		var dfs func(cur string)
		dfs = func(cur string) {
			for _, next := range activeDeps[cur] {
				if !visited[next] {
					visited[next] = true
					dfs(next)
				}
			}
		}
		dfs(name)
		reachable[name] = visited
	}

	var overlaps []WavePathOverlap
	for i := 0; i < len(activeNames); i++ {
		for j := i + 1; j < len(activeNames); j++ {
			a := activeNames[i]
			b := activeNames[j]
			if reachable[a][b] || reachable[b][a] {
				continue
			}
			pathsA := metaByChange[a].OwnedPaths
			pathsB := metaByChange[b].OwnedPaths
			for _, pa := range pathsA {
				for _, pb := range pathsB {
					if wavePathsOverlap(pa, pb) {
						overlaps = append(overlaps, WavePathOverlap{
							ChangeA: a,
							ChangeB: b,
							PathA:   pa,
							PathB:   pb,
						})
					}
				}
			}
		}
	}

	return WavePlanReport{
		Waves:        nodes,
		Cycles:       cycles,
		PathOverlaps: overlaps,
	}, nil
}

func detectWaveCycles(nodes []string, adj map[string][]string) [][]string {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(nodes))
	var stack []string
	var cycles [][]string
	seenSig := make(map[string]struct{})

	var dfs func(u string)
	dfs = func(u string) {
		state[u] = visiting
		stack = append(stack, u)
		for _, v := range adj[u] {
			switch state[v] {
			case visiting:
				idx := -1
				for i := len(stack) - 1; i >= 0; i-- {
					if stack[i] == v {
						idx = i
						break
					}
				}
				if idx >= 0 {
					cyc := append([]string(nil), stack[idx:]...)
					cyc = append(cyc, v)
					sig := strings.Join(cyc, "->")
					if _, dup := seenSig[sig]; !dup {
						seenSig[sig] = struct{}{}
						cycles = append(cycles, cyc)
					}
				}
			case unvisited:
				dfs(v)
			}
		}
		stack = stack[:len(stack)-1]
		state[u] = visited
	}
	for _, n := range nodes {
		if state[n] == unvisited {
			dfs(n)
		}
	}
	return cycles
}

// wavePathsOverlap проверяет, пересекаются ли два шаблона/префикса owned_paths.
func wavePathsOverlap(a, b string) bool {
	na := strings.TrimPrefix(strings.TrimSpace(a), "./")
	nb := strings.TrimPrefix(strings.TrimSpace(b), "./")
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	if isDirPrefixOverlap(na, nb) || isDirPrefixOverlap(nb, na) {
		return true
	}
	if matched, _ := path.Match(na, nb); matched {
		return true
	}
	if matched, _ := path.Match(nb, na); matched {
		return true
	}
	// Сравниваем статические префиксы до первого wildcard, если один шаблон целиком лежит под каталогом другого.
	pa := staticPathPrefix(na)
	pb := staticPathPrefix(nb)
	if pa != "" && pb != "" && (strings.HasPrefix(na, pb) || strings.HasPrefix(nb, pa)) {
		if strings.HasSuffix(pa, "/") && strings.HasPrefix(nb, pa) {
			return true
		}
		if strings.HasSuffix(pb, "/") && strings.HasPrefix(na, pb) {
			return true
		}
	}
	return false
}

func isDirPrefixOverlap(prefix, candidate string) bool {
	if strings.HasSuffix(prefix, "/") {
		return strings.HasPrefix(candidate, prefix) || candidate+"/" == prefix
	}
	return strings.HasPrefix(candidate, prefix+"/")
}

func staticPathPrefix(pattern string) string {
	idx := strings.IndexAny(pattern, "*?[")
	if idx < 0 {
		return pattern
	}
	return pattern[:idx]
}
