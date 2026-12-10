package openspec

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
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
	ParseError          string   `json:"parse_error,omitempty"`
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
	normalized := strings.TrimPrefix(strings.ReplaceAll(markdown, "\r\n", "\n"), "\uFEFF")
	allLines := strings.Split(normalized, "\n")
	if len(allLines) == 0 || strings.TrimSpace(allLines[0]) != "---" {
		return WaveMetadata{}, false, nil
	}
	endIdx := -1
	for i := 1; i < len(allLines); i++ {
		if strings.TrimSpace(allLines[i]) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx < 0 {
		return WaveMetadata{}, true, errors.New("unterminated YAML frontmatter in proposal.md (missing closing ---)")
	}
	fmLines := allLines[1:endIdx]
	var meta WaveMetadata
	currentList := ""
	for lineNo, rawLine := range fmLines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "-\t") || trimmed == "-" {
			if currentList == "" {
				return WaveMetadata{}, true, fmt.Errorf("frontmatter line %d: list item outside owned_paths/depends_on", lineNo+2)
			}
			if currentList == "_ignored" {
				continue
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
		valRaw := stripYAMLInlineComment(strings.TrimSpace(trimmed[colon+1:]))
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
			if valRaw == "" {
				currentList = "_ignored"
			}
		}
	}
	return meta, true, nil
}

func stripYAMLInlineComment(raw string) string {
	var inSingle, inDouble bool
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch ch {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle && (i == 0 || raw[i-1] != '\\') {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble && (i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t') {
				return strings.TrimSpace(raw[:i])
			}
		}
	}
	return strings.TrimSpace(raw)
}

func parseFrontmatterScalar(raw string) string {
	s := stripYAMLInlineComment(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func parseFrontmatterInlineList(raw string) ([]string, error) {
	s := stripYAMLInlineComment(strings.TrimSpace(raw))
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil, errors.New("expected inline list [...] or block list")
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
			return nil, errors.New("empty entry in inline list")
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
				Message: fmt.Sprintf("invalid owned_paths entry %q (must be a clean relative path or valid glob)", p),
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
	for seg := range strings.SplitSeq(p, "/") {
		if seg == ".." {
			return false
		}
		if seg != "" && seg != "**" {
			if _, err := path.Match(seg, ""); err != nil {
				return false
			}
		}
	}
	return true
}

// WaveAnalysisInput описывает разобранные метаданные (или ошибку разбора) одной активной волны для AnalyzeWaveMetadata.
type WaveAnalysisInput struct {
	Metadata   WaveMetadata
	ParseError string
}

// ReadArchivedWaveSlugs возвращает множество архивных slug из openspec/changes/archive/ (как полные имена, так и без префикса YYYY-MM-DD-).
func ReadArchivedWaveSlugs(repoRoot string) map[string]struct{} {
	archived := make(map[string]struct{})
	archEntries, err := os.ReadDir(filepath.Join(repoRoot, "openspec", "changes", "archive"))
	if err != nil {
		return archived
	}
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
	return archived
}

// AnalyzeActiveWaves сканирует активные и архивные изменения OpenSpec в одном каталоге репозитория,
// проверяет зависимости, обнаруживает циклы и пересечения owned_paths между независимыми параллельными волнами.
func AnalyzeActiveWaves(repoRoot string) (WavePlanReport, error) {
	return AnalyzeActiveWavesAcrossRoots([]string{repoRoot})
}

// AnalyzeActiveWavesAcrossRoots объединяет активные и архивные изменения OpenSpec сразу из нескольких
// worktree-корней (например, текущего worktree, main и всех связанных feat/* worktree), чтобы
// зависимости blocked_by и пересечения owned_paths обнаруживались между параллельными сессиями агентов.
func AnalyzeActiveWavesAcrossRoots(roots []string) (WavePlanReport, error) {
	seenRoots := make(map[string]struct{}, len(roots))
	uniqueRoots := make([]string, 0, len(roots))
	for _, raw := range roots {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			abs = filepath.Clean(raw)
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			abs = resolved
		}
		if _, dup := seenRoots[abs]; dup {
			continue
		}
		seenRoots[abs] = struct{}{}
		uniqueRoots = append(uniqueRoots, abs)
	}
	if len(uniqueRoots) == 0 {
		return WavePlanReport{}, nil
	}

	archived := make(map[string]struct{})
	active := make(map[string]WaveAnalysisInput)

	for _, root := range uniqueRoots {
		changesDir := filepath.Join(root, "openspec", "changes")
		entries, err := os.ReadDir(changesDir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return WavePlanReport{}, err
		}
		for slug := range ReadArchivedWaveSlugs(root) {
			archived[slug] = struct{}{}
		}
		for _, e := range entries {
			if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			name := e.Name()
			if _, exists := active[name]; exists {
				// Приоритет у первого встреченного корня (текущего worktree).
				continue
			}
			var item WaveAnalysisInput
			proposalPath := filepath.Join(changesDir, name, "proposal.md")
			if raw, rErr := os.ReadFile(proposalPath); rErr == nil {
				meta, hasMeta, pErr := ParseProposalWaveMetadata(string(raw))
				if pErr != nil {
					item.ParseError = pErr.Error()
				} else if hasMeta {
					item.Metadata = meta
				}
			}
			active[name] = item
		}
	}

	return AnalyzeWaveMetadata(active, archived), nil
}

// AnalyzeWaveMetadata строит полный WavePlanReport (готовность, блокировки, циклы и пересечения owned_paths)
// по уже собранному объединенному набору активных волн и архивных slug.
func AnalyzeWaveMetadata(active map[string]WaveAnalysisInput, archived map[string]struct{}) WavePlanReport {
	if len(active) == 0 {
		return WavePlanReport{}
	}

	activeNames := make([]string, 0, len(active))
	for name := range active {
		activeNames = append(activeNames, name)
	}
	sort.Strings(activeNames)

	// Строим граф активных зависимостей (активные имеют приоритет над архивными при совпадении slug).
	activeDeps := make(map[string][]string, len(activeNames))
	nodes := make([]WaveNodeReport, 0, len(activeNames))
	for _, name := range activeNames {
		item := active[name]
		meta := item.Metadata
		parseErr := item.ParseError
		var blockedBy []string
		var missing []string
		for _, dep := range meta.DependsOn {
			if _, ok := active[dep]; ok {
				blockedBy = append(blockedBy, dep)
				activeDeps[name] = append(activeDeps[name], dep)
				continue
			}
			if _, ok := archived[dep]; ok {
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
			ParseError:          parseErr,
			Ready:               parseErr == "" && len(blockedBy) == 0 && len(missing) == 0,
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
			pathsA := active[a].Metadata.OwnedPaths
			pathsB := active[b].Metadata.OwnedPaths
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
	}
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
				for i, s := range slices.Backward(stack) {
					if s == v {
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

func normalizeWavePattern(raw string) ([]string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, false
	}
	isDir := strings.HasSuffix(s, "/")
	cleaned := path.Clean(s)
	if cleaned == "." || cleaned == "" {
		return nil, false
	}
	segs := strings.Split(cleaned, "/")
	if isDir {
		segs = append(segs, "**")
	}
	return segs, true
}

// wavePathsOverlap проверяет посегментное пересечение двух путей/glob-шаблонов owned_paths
// (поддерживает точные пути, каталоги с завершающим "/", "**" и одиночные сегменты с *, ?, [...]).
func wavePathsOverlap(a, b string) bool {
	segsA, okA := normalizeWavePattern(a)
	segsB, okB := normalizeWavePattern(b)
	if !okA || !okB {
		return false
	}
	memo := make(map[[2]int]bool)
	var match func(i, j int) bool
	match = func(i, j int) bool {
		key := [2]int{i, j}
		if v, ok := memo[key]; ok {
			return v
		}
		var res bool
		switch {
		case i == len(segsA) && j == len(segsB):
			res = true
		case i < len(segsA) && segsA[i] == "**":
			res = match(i+1, j) || (j < len(segsB) && match(i, j+1))
		case j < len(segsB) && segsB[j] == "**":
			res = match(i, j+1) || (i < len(segsA) && match(i+1, j))
		case i == len(segsA) || j == len(segsB):
			// Точный префикс каталога без завершающего "/" пересекается с подфайлами (например internal/api vs internal/api/x.go),
			// но только если последним сегментом был буквальный каталог без wildcard.
			if i == len(segsA) && len(segsA) > 0 && !hasGlobMeta(segsA[len(segsA)-1]) && !strings.Contains(segsA[len(segsA)-1], ".") {
				res = true
			} else if j == len(segsB) && len(segsB) > 0 && !hasGlobMeta(segsB[len(segsB)-1]) && !strings.Contains(segsB[len(segsB)-1], ".") {
				res = true
			} else {
				res = false
			}
		default:
			res = globSegmentsIntersect(segsA[i], segsB[j]) && match(i+1, j+1)
		}
		memo[key] = res
		return res
	}
	return match(0, 0)
}

func hasGlobMeta(seg string) bool {
	return strings.ContainsAny(seg, "*?[")
}

// globSegmentsIntersect проверяет, существует ли хотя бы одна строка сегмента, удовлетворяющая обоим glob-шаблонам.
func globSegmentsIntersect(a, b string) bool {
	if a == b {
		return true
	}
	if !hasGlobMeta(a) && !hasGlobMeta(b) {
		return false
	}
	if !hasGlobMeta(b) {
		ok, _ := path.Match(a, b)
		return ok
	}
	if !hasGlobMeta(a) {
		ok, _ := path.Match(b, a)
		return ok
	}
	// Оба шаблона содержат wildcard: решаем пересечение через DP по двум паттернам (NFA product).
	ra := []rune(a)
	rb := []rune(b)
	type st struct{ i, j int }
	memo := make(map[st]bool)
	var dp func(i, j int) bool
	dp = func(i, j int) bool {
		k := st{i, j}
		if v, ok := memo[k]; ok {
			return v
		}
		var res bool
		switch {
		case i == len(ra) && j == len(rb):
			res = true
		case i < len(ra) && ra[i] == '*':
			res = dp(i+1, j) || (j < len(rb) && dp(i, j+1))
		case j < len(rb) && rb[j] == '*':
			res = dp(i, j+1) || (i < len(ra) && dp(i+1, j))
		case i == len(ra) || j == len(rb):
			res = false
		default:
			tokA, nextI := parseGlobAtom(ra, i)
			tokB, nextJ := parseGlobAtom(rb, j)
			res = globAtomsIntersect(tokA, tokB) && dp(nextI, nextJ)
		}
		memo[k] = res
		return res
	}
	return dp(0, 0)
}

type globAtom struct {
	any     bool
	literal rune
	class   string
}

func parseGlobAtom(r []rune, i int) (globAtom, int) {
	if r[i] == '?' {
		return globAtom{any: true}, i + 1
	}
	if r[i] == '[' {
		end := i + 1
		if end < len(r) && (r[end] == '^' || r[end] == '!') {
			end++
		}
		if end < len(r) && r[end] == ']' {
			end++
		}
		for end < len(r) && r[end] != ']' {
			end++
		}
		if end < len(r) {
			return globAtom{class: string(r[i : end+1])}, end + 1
		}
	}
	return globAtom{literal: r[i]}, i + 1
}

func globAtomsIntersect(a, b globAtom) bool {
	if a.any || b.any {
		return true
	}
	if a.class == "" && b.class == "" {
		return a.literal == b.literal
	}
	if a.class != "" && b.class == "" {
		ok, _ := path.Match(a.class, string(b.literal))
		return ok
	}
	if b.class != "" && a.class == "" {
		ok, _ := path.Match(b.class, string(a.literal))
		return ok
	}
	// Оба -- символьные классы: проверяем пересечение по печатному ASCII.
	for c := rune(32); c <= 126; c++ {
		if c == '/' {
			continue
		}
		okA, _ := path.Match(a.class, string(c))
		okB, _ := path.Match(b.class, string(c))
		if okA && okB {
			return true
		}
	}
	return false
}
