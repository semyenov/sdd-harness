package adrparser

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"gopkg.in/yaml.v3"
)

// DefaultGlobs are the default recursive glob patterns for discovering ADR Markdown files.
var DefaultGlobs = []string{
	"**/adr/**/*.md",
	"**/ADR/**/*.md",
}

// Config configures ADR discovery and parsing without any hardcoded project or repository names.
type Config struct {
	Globs         []string
	DefaultScope  contracts.ADRScope
	StatusAliases map[string]contracts.ADRStatus
	IgnoredDirs   []string
}

// ParsedADR is the universal parser output for a single Markdown ADR file.
type ParsedADR struct {
	SourcePath    string
	ADRNumber     *int
	TicketKey     string
	Title         string
	Status        contracts.ADRStatus
	Scope         contracts.ADRScope
	BodyMD        string
	AffectsC4     []string
	EvidenceRefs  []contracts.ADREvidenceRef
	DiagramRefs   []string
	ParseWarnings []contracts.ADRParseWarning
	SHA256        string
}

var (
	reHTMLTag   = regexp.MustCompile(`<[^>]+>`)
	reTicketSeg = regexp.MustCompile(`^[A-Z][A-Z0-9]+-[0-9]+$`)
	reFileNum   = regexp.MustCompile(`(?i)^(?:adr[-_]?)?0*([0-9]+)(?:[-_.\s]|$)`)
	reH1Line    = regexp.MustCompile(`(?m)^#\s+(.+?)\s*$`)
	reH1Num     = regexp.MustCompile(`(?i)^(?:adr[-_\s#]*)?0*([0-9]+)\b|\badr[-_\s#]+0*([0-9]+)\b`)
	reMDLink    = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)\)`)
	reKVBullet  = regexp.MustCompile(`(?i)^[-*]\s*\*{0,2}([^:*]+?)\*{0,2}\s*:\s*(.+)$`)
	reKVPlain   = regexp.MustCompile(`(?i)^\*{0,2}(status|статус|scope|область|ticket|тикет|c4|affects_c4|title|название)\*{0,2}\s*:\s*(.+)$`)
	reTableRow  = regexp.MustCompile(`^\|([^|]+)\|([^|]+)\|`)
	reJiraKey   = regexp.MustCompile(`\b([A-Z][A-Z0-9]+-[0-9]+)\b`)
)

var defaultStatusMap = map[string]contracts.ADRStatus{
	"draft":               contracts.ADRStatusDraft,
	"черновик":            contracts.ADRStatusDraft,
	"в работе":            contracts.ADRStatusDraft,
	"wip":                 contracts.ADRStatusDraft,
	"proposed":            contracts.ADRStatusProposed,
	"предложено":          contracts.ADRStatusProposed,
	"на согласовании":     contracts.ADRStatusProposed,
	"review":              contracts.ADRStatusProposed,
	"rfc":                 contracts.ADRStatusProposed,
	"accepted":            contracts.ADRStatusAccepted,
	"принято":             contracts.ADRStatusAccepted,
	"утверждено":          contracts.ADRStatusAccepted,
	"approved":            contracts.ADRStatusAccepted,
	"active":              contracts.ADRStatusAccepted,
	"действует":           contracts.ADRStatusAccepted,
	"amended":             contracts.ADRStatusAmended,
	"изменено":            contracts.ADRStatusAmended,
	"обновлено":           contracts.ADRStatusAmended,
	"дополнено":           contracts.ADRStatusAmended,
	"superseded":          contracts.ADRStatusSuperseded,
	"заменено":            contracts.ADRStatusSuperseded,
	"устарело (заменено)": contracts.ADRStatusSuperseded,
	"deprecated":          contracts.ADRStatusDeprecated,
	"устарело":            contracts.ADRStatusDeprecated,
	"выведено из эксплуатации": contracts.ADRStatusDeprecated,
	"rejected":  contracts.ADRStatusRejected,
	"отклонено": contracts.ADRStatusRejected,
}

// Discover walks rootDir and returns slash-normalized relative paths matching cfg.Globs.
func Discover(rootDir string, cfg Config) ([]string, error) {
	globs := cfg.Globs
	if len(globs) == 0 {
		globs = DefaultGlobs
	}
	ignored := map[string]bool{
		".git":         true,
		".worktrees":   true,
		"node_modules": true,
		"vendor":       true,
	}
	for _, d := range cfg.IgnoredDirs {
		if d = strings.TrimSpace(d); d != "" {
			ignored[d] = true
		}
	}

	var matched []string
	err := filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != rootDir && ignored[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(rootDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		for _, g := range globs {
			if matchGlob(g, rel) {
				matched = append(matched, rel)
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(matched)
	return matched, nil
}

// ParseFile reads and parses a single ADR Markdown file at rootDir/relPath.
func ParseFile(rootDir, relPath string, cfg Config) (*ParsedADR, error) {
	raw, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(relPath)))
	if err != nil {
		return nil, err
	}
	return ParseBytes(relPath, raw, cfg), nil
}

// ParseBytes parses ADR Markdown bytes using the 3-tier brownfield cascade.
func ParseBytes(relPath string, content []byte, cfg Config) *ParsedADR {
	relPath = path.Clean(strings.ReplaceAll(relPath, "\\", "/"))
	sum := sha256.Sum256(content)
	text := string(content)

	scope := cfg.DefaultScope
	if !contracts.ValidADRScope(scope) {
		scope = contracts.ADRScopeService
	}

	res := &ParsedADR{
		SourcePath:    relPath,
		TicketKey:     extractTicketKeyFromPath(relPath),
		Scope:         scope,
		Status:        contracts.ADRStatusDraft,
		BodyMD:        text,
		AffectsC4:     []string{},
		EvidenceRefs:  []contracts.ADREvidenceRef{},
		DiagramRefs:   []string{},
		ParseWarnings: []contracts.ADRParseWarning{},
		SHA256:        hex.EncodeToString(sum[:]),
	}

	// Tier 1: MADR YAML frontmatter
	fmParsed, fmBody, fmWarnings := parseFrontmatter(text, cfg, res)
	res.ParseWarnings = append(res.ParseWarnings, fmWarnings...)

	// Tier 2: Markdown key-value metadata (if frontmatter was absent)
	kvParsed := false
	if !fmParsed {
		kvParsed = parseKeyValueMetadata(fmBody, cfg, res)
	}

	// Tier 3: H1-only fallback
	h1 := extractH1(fmBody)
	if res.Title == "" {
		if h1 != "" {
			res.Title = h1
		} else {
			res.Title = strings.TrimSuffix(path.Base(relPath), path.Ext(relPath))
		}
	}
	if !fmParsed && !kvParsed {
		res.ParseWarnings = append(res.ParseWarnings, contracts.ADRParseWarning{
			Code:    "metadata_fallback_h1",
			Message: "no frontmatter or key-value metadata found; defaulted status to draft",
		})
	}

	// Filename vs H1 ADR number drift detection
	fileNum := extractNumberFromFilename(path.Base(relPath))
	h1Num := extractNumberFromH1(h1)
	if fileNum != nil && h1Num != nil && *fileNum != *h1Num {
		res.ParseWarnings = append(res.ParseWarnings, contracts.ADRParseWarning{
			Code:    "number_drift",
			Message: "filename ADR number (" + strconv.Itoa(*fileNum) + ") differs from H1 ADR number (" + strconv.Itoa(*h1Num) + ")",
		})
	}
	if fileNum != nil {
		res.ADRNumber = fileNum
	} else if h1Num != nil {
		res.ADRNumber = h1Num
	}

	// Extract relative .puml/.mmd diagram refs and external evidence refs
	extractLinks(fmBody, res)

	return res
}

type frontmatterDoc struct {
	Title        string                     `yaml:"title"`
	Status       string                     `yaml:"status"`
	Scope        string                     `yaml:"scope"`
	TicketKey    string                     `yaml:"ticket_key"`
	AffectsC4    []string                   `yaml:"affects_c4"`
	EvidenceRefs []contracts.ADREvidenceRef `yaml:"evidence_refs"`
	DiagramRefs  []string                   `yaml:"diagram_refs"`
}

func parseFrontmatter(text string, cfg Config, res *ParsedADR) (bool, string, []contracts.ADRParseWarning) {
	trimmed := strings.TrimPrefix(text, "\ufeff")
	normalized := strings.ReplaceAll(trimmed, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return false, trimmed, nil
	}
	endLine := -1
	for i := 1; i < len(lines); i++ {
		delim := strings.TrimRight(lines[i], " \t")
		if delim == "---" || delim == "..." {
			endLine = i
			break
		}
	}
	if endLine < 0 {
		return false, trimmed, []contracts.ADRParseWarning{{
			Code:    "malformed_frontmatter",
			Message: "unclosed YAML frontmatter block",
		}}
	}
	yamlBlock := strings.Join(lines[1:endLine], "\n")
	body := strings.TrimLeft(strings.Join(lines[endLine+1:], "\n"), "\n")
	if strings.TrimSpace(yamlBlock) == "" {
		return false, body, nil
	}

	var doc frontmatterDoc
	if err := yaml.Unmarshal([]byte(yamlBlock), &doc); err != nil {
		return false, body, []contracts.ADRParseWarning{{
			Code:    "malformed_frontmatter",
			Message: "failed to parse YAML frontmatter: " + err.Error(),
		}}
	}
	if t := strings.TrimSpace(doc.Title); t != "" {
		res.Title = t
	}
	if s := strings.TrimSpace(doc.Status); s != "" {
		st, ok := NormalizeStatus(s, cfg.StatusAliases)
		res.Status = st
		if !ok {
			res.ParseWarnings = append(res.ParseWarnings, contracts.ADRParseWarning{
				Code:    "unknown_status",
				Message: "unrecognized status " + strconv.Quote(s) + "; defaulted to draft",
			})
		}
	}
	if sc := contracts.ADRScope(strings.ToLower(strings.TrimSpace(doc.Scope))); contracts.ValidADRScope(sc) {
		res.Scope = sc
	}
	if tk := strings.TrimSpace(doc.TicketKey); tk != "" {
		res.TicketKey = tk
	}
	if len(doc.AffectsC4) > 0 {
		res.AffectsC4 = append(res.AffectsC4, doc.AffectsC4...)
	}
	if len(doc.EvidenceRefs) > 0 {
		res.EvidenceRefs = append(res.EvidenceRefs, doc.EvidenceRefs...)
	}
	if len(doc.DiagramRefs) > 0 {
		res.DiagramRefs = append(res.DiagramRefs, doc.DiagramRefs...)
	}
	return true, body, nil
}

type adrFenceTracker struct {
	inFence  bool
	fenceCh  byte
	fenceLen int
}

func (f *adrFenceTracker) step(trimmed string) bool {
	if f.inFence {
		if isADRFenceClose(trimmed, f.fenceCh, f.fenceLen) {
			f.inFence = false
			f.fenceCh = 0
			f.fenceLen = 0
		}
		return true
	}
	if ch, n, ok := parseADRFenceOpen(trimmed); ok {
		f.inFence = true
		f.fenceCh = ch
		f.fenceLen = n
		return true
	}
	return false
}

func parseADRFenceOpen(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func isADRFenceClose(trimmed string, openCh byte, openLen int) bool {
	if len(trimmed) < openLen || trimmed[0] != openCh {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == openCh {
		n++
	}
	if n < openLen {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

func parseKeyValueMetadata(body string, cfg Config, res *ParsedADR) bool {
	found := false
	seenStatus := false
	seenScope := false
	seenTicket := false
	var fences adrFenceTracker
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	for rawLine := range strings.SplitSeq(normalized, "\n") {
		line := strings.TrimSpace(rawLine)
		if fences.step(line) {
			continue
		}
		if line == "" {
			continue
		}
		var key, val string
		if m := reTableRow.FindStringSubmatch(line); len(m) == 3 {
			key = stripHTML(m[1])
			val = stripHTML(m[2])
			if strings.HasPrefix(key, "---") || strings.HasPrefix(val, "---") {
				continue
			}
		} else if m := reKVBullet.FindStringSubmatch(line); len(m) == 3 {
			key = stripHTML(m[1])
			val = stripHTML(m[2])
		} else if m := reKVPlain.FindStringSubmatch(line); len(m) == 3 {
			key = stripHTML(m[1])
			val = stripHTML(m[2])
		} else {
			continue
		}

		kLower := strings.ToLower(strings.TrimSpace(key))
		vClean := strings.TrimSpace(val)
		if vClean == "" {
			continue
		}

		switch kLower {
		case "status", "статус":
			if seenStatus {
				continue
			}
			seenStatus = true
			found = true
			st, ok := NormalizeStatus(vClean, cfg.StatusAliases)
			res.Status = st
			if !ok {
				res.ParseWarnings = append(res.ParseWarnings, contracts.ADRParseWarning{
					Code:    "unknown_status",
					Message: "unrecognized status " + strconv.Quote(vClean) + "; defaulted to draft",
				})
			}
		case "scope", "область":
			if seenScope {
				continue
			}
			if sc := contracts.ADRScope(strings.ToLower(vClean)); contracts.ValidADRScope(sc) {
				seenScope = true
				found = true
				res.Scope = sc
			}
		case "ticket", "тикет", "ticket_key":
			if seenTicket {
				continue
			}
			seenTicket = true
			found = true
			if m := reJiraKey.FindStringSubmatch(vClean); len(m) == 2 {
				res.TicketKey = m[1]
			} else {
				res.TicketKey = vClean
			}
		case "affects_c4", "c4":
			found = true
			for part := range strings.SplitSeq(vClean, ",") {
				if p := strings.TrimSpace(part); p != "" && !slices.Contains(res.AffectsC4, p) {
					res.AffectsC4 = append(res.AffectsC4, p)
				}
			}
		case "title", "название":
			found = true
			if res.Title == "" {
				res.Title = vClean
			}
		}
	}
	return found
}

// NormalizeStatus maps English and Russian status labels (plus optional custom aliases) to canonical ADRStatus.
func NormalizeStatus(raw string, custom map[string]contracts.ADRStatus) (contracts.ADRStatus, bool) {
	clean := strings.ToLower(strings.TrimSpace(stripHTML(raw)))
	if custom != nil {
		if st, ok := custom[clean]; ok && contracts.ValidADRStatus(st) {
			return st, true
		}
	}
	if st, ok := defaultStatusMap[clean]; ok {
		return st, true
	}
	return contracts.ADRStatusDraft, false
}

func stripHTML(s string) string {
	s = reHTMLTag.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "*_`")
	return strings.TrimSpace(s)
}

func extractH1(body string) string {
	var fences adrFenceTracker
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	for rawLine := range strings.SplitSeq(normalized, "\n") {
		if fences.step(strings.TrimSpace(rawLine)) {
			continue
		}
		if m := reH1Line.FindStringSubmatch(rawLine); len(m) == 2 {
			return stripHTML(m[1])
		}
	}
	return ""
}

func extractNumberFromFilename(base string) *int {
	if m := reFileNum.FindStringSubmatch(base); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return &n
		}
	}
	return nil
}

func extractNumberFromH1(h1 string) *int {
	trimmed := strings.TrimSpace(h1)
	if trimmed == "" {
		return nil
	}
	m := reH1Num.FindStringSubmatch(trimmed)
	if len(m) < 3 {
		return nil
	}
	rawNum := m[1]
	if rawNum == "" {
		rawNum = m[2]
	}
	if rawNum == "" {
		return nil
	}
	if n, err := strconv.Atoi(rawNum); err == nil {
		return &n
	}
	return nil
}

func extractTicketKeyFromPath(relPath string) string {
	segs := strings.Split(relPath, "/")
	for i := 1; i < len(segs); i++ {
		if strings.EqualFold(segs[i], "adr") && reTicketSeg.MatchString(segs[i-1]) {
			return segs[i-1]
		}
	}
	return ""
}

func extractLinks(body string, res *ParsedADR) {
	seenDiag := make(map[string]bool, len(res.DiagramRefs))
	for _, d := range res.DiagramRefs {
		seenDiag[d] = true
	}
	seenEv := make(map[string]bool, len(res.EvidenceRefs))
	for _, e := range res.EvidenceRefs {
		seenEv[e.Kind+"|"+e.Ref] = true
	}

	var fences adrFenceTracker
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	for rawLine := range strings.SplitSeq(normalized, "\n") {
		if fences.step(strings.TrimSpace(rawLine)) {
			continue
		}
		for _, m := range reMDLink.FindAllStringSubmatch(rawLine, -1) {
			title := strings.TrimSpace(m[1])
			target := strings.TrimSpace(m[2])
			lower := strings.ToLower(target)

			if (strings.HasSuffix(lower, ".puml") || strings.HasSuffix(lower, ".mmd")) &&
				!strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
				if !seenDiag[target] {
					seenDiag[target] = true
					res.DiagramRefs = append(res.DiagramRefs, target)
				}
				continue
			}

			kind := classifyEvidenceURL(lower)
			if kind != "" {
				key := kind + "|" + target
				if !seenEv[key] {
					seenEv[key] = true
					res.EvidenceRefs = append(res.EvidenceRefs, contracts.ADREvidenceRef{
						Kind:  kind,
						Ref:   target,
						Title: title,
					})
				}
			}
		}
	}
}

func classifyEvidenceURL(lowerURL string) string {
	if strings.HasPrefix(lowerURL, "mailto:") {
		return "email"
	}
	if !strings.HasPrefix(lowerURL, "http://") && !strings.HasPrefix(lowerURL, "https://") {
		return ""
	}
	switch {
	case strings.Contains(lowerURL, "jira") || strings.Contains(lowerURL, "/browse/"):
		return "jira"
	case strings.Contains(lowerURL, "confluence") || strings.Contains(lowerURL, "/wiki/"):
		return "confluence"
	case strings.Contains(lowerURL, "owa") || strings.Contains(lowerURL, "mail"):
		return "email"
	case strings.Contains(lowerURL, "slack") || strings.Contains(lowerURL, "teams") || strings.Contains(lowerURL, "chat") || strings.Contains(lowerURL, "t.me"):
		return "chat"
	default:
		return ""
	}
}

// matchGlob supports ** recursive segments and standard path.Match wildcards.
func matchGlob(pattern, name string) bool {
	patSegs := strings.Split(path.Clean(pattern), "/")
	nameSegs := strings.Split(path.Clean(name), "/")
	memo := make(map[[2]int]bool, (len(patSegs)+1)*(len(nameSegs)+1))
	return matchSegments(patSegs, nameSegs, 0, 0, memo)
}

func matchSegments(pat, name []string, pi, ni int, memo map[[2]int]bool) bool {
	key := [2]int{pi, ni}
	if cached, ok := memo[key]; ok {
		return cached
	}
	res := false
	switch {
	case pi == len(pat):
		res = ni == len(name)
	case pat[pi] == "**":
		res = matchSegments(pat, name, pi+1, ni, memo) ||
			(ni < len(name) && matchSegments(pat, name, pi, ni+1, memo))
	case ni < len(name):
		if ok, err := path.Match(pat[pi], name[ni]); err == nil && ok {
			res = matchSegments(pat, name, pi+1, ni+1, memo)
		}
	}
	memo[key] = res
	return res
}
