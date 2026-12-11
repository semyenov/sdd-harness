// Package openspec реализует нативный валидатор и архиватор OpenSpec на чистом Go,
// совместимый со структурой каталогов Fission-AI/OpenSpec (openspec/specs/ и openspec/changes/).
package openspec

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Issue описывает структурную или семантическую ошибку валидации OpenSpec.
type Issue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (i Issue) String() string {
	return fmt.Sprintf("%s: %s", i.Path, i.Message)
}

var (
	reDeltaHeading = regexp.MustCompile(`^##\s+(ADDED|MODIFIED|REMOVED)\s+Requirements\s*$`)
	reReqHeading   = regexp.MustCompile(`^###\s+Requirement:\s+(.+?)\s*$`)
	reScenario     = regexp.MustCompile(`^####\s+Scenario:\s+(.+?)\s*$`)
	reRFC2119      = regexp.MustCompile(`\b(SHALL|MUST|SHOULD|MAY)\b`)
	reScenarioWhen = regexp.MustCompile(`(?i)\bWHEN\b`)
	reScenarioThen = regexp.MustCompile(`(?i)\bTHEN\b`)
)

// validateChangeName rejects empty, reserved, path-separating, or control-character change names.
func validateChangeName(name string) error {
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("invalid change name %q: control characters are not allowed", name)
		}
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("invalid change name %q: must not be empty", name)
	}
	if trimmed != name {
		return fmt.Errorf("invalid change name %q: leading or trailing whitespace is not allowed", name)
	}
	if strings.EqualFold(trimmed, "archive") || trimmed == "." || trimmed == ".." {
		return fmt.Errorf("invalid change name %q: reserved name", name)
	}
	if strings.ContainsAny(trimmed, `/\`) {
		return fmt.Errorf("invalid change name %q: path separators are not allowed", name)
	}
	return nil
}

// validateChangeDirNoSymlink rejects change directories that are symlinks.
// Non-existent paths return nil so callers handle missing directories normally.
func validateChangeDirNoSymlink(changeDir string) error {
	info, err := os.Lstat(changeDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("invalid change directory %q: symlinks are not allowed", filepath.Base(changeDir))
	}
	return nil
}

// ValidateChange строго валидирует один каталог изменения в <root>/openspec/changes/<changeName>.
func ValidateChange(repoRoot, changeName string) []Issue {
	if err := validateChangeName(changeName); err != nil {
		return []Issue{{Path: "openspec/changes", Message: err.Error()}}
	}
	changeDir := filepath.Join(repoRoot, "openspec", "changes", changeName)
	if err := validateChangeDirNoSymlink(changeDir); err != nil {
		return []Issue{{Path: relOr(repoRoot, changeDir), Message: err.Error()}}
	}
	var issues []Issue
	allowNewCap := false

	for _, required := range []string{"proposal.md", "tasks.md"} {
		p := filepath.Join(changeDir, required)
		raw, err := os.ReadFile(p)
		if err != nil {
			issues = append(issues, Issue{Path: relOr(repoRoot, p), Message: "missing required change file"})
			continue
		}
		if len(strings.TrimSpace(string(raw))) == 0 {
			issues = append(issues, Issue{Path: relOr(repoRoot, p), Message: "file is empty"})
			continue
		}
		if required == "proposal.md" {
			proposalContent := string(raw)
			allowNewCap = proposalAllowsNewCapability(proposalContent)
			meta, hasMeta, metaErr := ParseProposalWaveMetadata(proposalContent)
			if metaErr != nil {
				issues = append(issues, Issue{Path: relOr(repoRoot, p), Message: metaErr.Error()})
			} else if hasMeta {
				issues = append(issues, ValidateWaveMetadata(relOr(repoRoot, p), changeName, meta)...)
			}
		}
	}

	var canonicalSet map[string]bool
	var specLang string
	cfg, cfgIssues := ValidateConfig(repoRoot)
	issues = append(issues, cfgIssues...)
	if cfg != nil {
		if len(cfg.CanonicalCapabilities) > 0 {
			canonicalSet = make(map[string]bool, len(cfg.CanonicalCapabilities))
			for _, c := range cfg.CanonicalCapabilities {
				canonicalSet[c] = true
			}
		}
		if normLang, err := NormalizeLanguage(cfg.Language); err == nil {
			specLang = normLang
		}
	}

	specsRoot := filepath.Join(changeDir, "specs")
	entries, err := os.ReadDir(specsRoot)
	if err != nil {
		issues = append(issues, Issue{Path: relOr(repoRoot, specsRoot), Message: "missing specs/ delta directory"})
		return issues
	}

	specFiles := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		capName := e.Name()
		specPath := filepath.Join(specsRoot, capName, "spec.md")
		raw, err := os.ReadFile(specPath)
		if err != nil {
			issues = append(issues, Issue{Path: relOr(repoRoot, specPath), Message: "missing capability spec.md"})
			continue
		}
		specFiles++
		if len(canonicalSet) > 0 && !canonicalSet[capName] && !allowNewCap {
			existingCapDir := filepath.Join(repoRoot, "openspec", "specs", capName)
			if st, statErr := os.Stat(existingCapDir); statErr != nil || !st.IsDir() {
				issues = append(issues, Issue{
					Path:    relOr(repoRoot, specPath),
					Message: fmt.Sprintf("capability %q is not in canonical_capabilities (openspec/config.yaml) and does not exist in openspec/specs/; use a canonical capability or declare new_capability: true in proposal.md", capName),
				})
			}
		}
		issues = append(issues, ValidateSpecMarkdown(relOr(repoRoot, specPath), string(raw), true)...)
		if specLang != "" {
			issues = append(issues, ValidateSpecLanguage(relOr(repoRoot, specPath), string(raw), specLang)...)
		}
	}
	if specFiles == 0 {
		issues = append(issues, Issue{Path: relOr(repoRoot, specsRoot), Message: "at least one capability specs/<name>/spec.md is required"})
	}
	return issues
}

// proposalAllowsNewCapability возвращает true, если proposal.md явно содержит директиву `new_capability: true`
// в YAML frontmatter или отдельной строкой в теле документа вне fenced code blocks.
func proposalAllowsNewCapability(markdown string) bool {
	normalized := strings.TrimPrefix(strings.ReplaceAll(markdown, "\r\n", "\n"), "\uFEFF")
	inFence := false
	var fenceCh byte
	var fenceLen int
	for line := range strings.SplitSeq(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if inFence {
			if isFenceClose(trimmed, fenceCh, fenceLen) {
				inFence = false
				fenceCh = 0
				fenceLen = 0
			}
			continue
		}
		if ch, n, ok := parseFenceOpen(trimmed); ok {
			inFence = true
			fenceCh = ch
			fenceLen = n
			continue
		}
		if !strings.HasPrefix(trimmed, "new_capability:") {
			continue
		}
		val := stripYAMLInlineComment(strings.TrimSpace(strings.TrimPrefix(trimmed, "new_capability:")))
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if strings.EqualFold(val, "true") {
			return true
		}
	}
	return false
}

// ValidateAllActive валидирует openspec/config.yaml и каждое активное (неархивное) изменение в openspec/changes/.
func ValidateAllActive(repoRoot string) []Issue {
	var issues []Issue
	cfgPath := filepath.Join(repoRoot, "openspec", "config.yaml")
	var specLang string
	if _, err := os.Stat(cfgPath); err != nil {
		issues = append(issues, Issue{Path: "openspec/config.yaml", Message: "missing openspec/config.yaml"})
	} else {
		cfg, cfgIssues := ValidateConfig(repoRoot)
		issues = append(issues, cfgIssues...)
		if cfg != nil {
			if normLang, langErr := NormalizeLanguage(cfg.Language); langErr == nil {
				specLang = normLang
			}
		}
	}
	if specLang != "" {
		specsDir := filepath.Join(repoRoot, "openspec", "specs")
		if specEntries, readErr := os.ReadDir(specsDir); readErr == nil {
			for _, e := range specEntries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				specPath := filepath.Join(specsDir, e.Name(), "spec.md")
				raw, fileErr := os.ReadFile(specPath)
				if fileErr != nil {
					continue
				}
				issues = append(issues, ValidateSpecLanguage(relOr(repoRoot, specPath), string(raw), specLang)...)
			}
		}
	}

	changesDir := filepath.Join(repoRoot, "openspec", "changes")
	entries, err := os.ReadDir(changesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return issues
		}
		issues = append(issues, Issue{Path: "openspec/changes", Message: err.Error()})
		return issues
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		issues = append(issues, ValidateChange(repoRoot, e.Name())...)
	}
	if plan, err := AnalyzeActiveWaves(repoRoot); err == nil {
		for _, cyc := range plan.Cycles {
			issues = append(issues, Issue{
				Path:    "openspec/changes",
				Message: "cyclic wave depends_on detected: " + strings.Join(cyc, " -> "),
			})
		}
	}
	return issues
}

// ValidateSpecMarkdown проверяет правила форматирования требований и сценариев OpenSpec.
func ValidateSpecMarkdown(relPath, content string, isDelta bool) []Issue {
	var issues []Issue
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")

	hasDeltaSection := !isDelta
	reqCount := 0

	var curReqName string
	var curReqBody strings.Builder
	curScenarios := 0
	var curScenName string
	var curScenBody strings.Builder

	flushScenario := func() {
		if curScenName == "" {
			return
		}
		b := curScenBody.String()
		if !reScenarioWhen.MatchString(b) || !reScenarioThen.MatchString(b) {
			issues = append(issues, Issue{
				Path:    relPath,
				Message: fmt.Sprintf("scenario %q must include WHEN and THEN clauses", curScenName),
			})
		}
		curScenName = ""
		curScenBody.Reset()
	}

	flushReq := func() {
		flushScenario()
		if curReqName == "" {
			return
		}
		if !reRFC2119.MatchString(curReqBody.String()) {
			issues = append(issues, Issue{
				Path:    relPath,
				Message: fmt.Sprintf("requirement %q must contain an RFC 2119 verb (SHALL/MUST/SHOULD/MAY)", curReqName),
			})
		}
		if curScenarios == 0 {
			issues = append(issues, Issue{
				Path:    relPath,
				Message: fmt.Sprintf("requirement %q must include at least one #### Scenario:", curReqName),
			})
		}
		curReqName = ""
		curReqBody.Reset()
		curScenarios = 0
	}

	inFence := false
	var fenceCh byte
	var fenceLen int
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if inFence {
			if isFenceClose(trimmed, fenceCh, fenceLen) {
				inFence = false
				fenceCh = 0
				fenceLen = 0
			}
			if curScenName != "" {
				curScenBody.WriteString(line + "\n")
			} else if curReqName != "" {
				curReqBody.WriteString(line + "\n")
			}
			continue
		}
		if ch, n, ok := parseFenceOpen(trimmed); ok {
			inFence = true
			fenceCh = ch
			fenceLen = n
			if curScenName != "" {
				curScenBody.WriteString(line + "\n")
			} else if curReqName != "" {
				curReqBody.WriteString(line + "\n")
			}
			continue
		}
		if reDeltaHeading.MatchString(line) {
			flushReq()
			hasDeltaSection = true
			continue
		}
		if m := reReqHeading.FindStringSubmatch(line); m != nil {
			flushReq()
			reqCount++
			curReqName = m[1]
			continue
		}
		if m := reScenario.FindStringSubmatch(line); m != nil {
			flushScenario()
			curScenarios++
			curScenName = m[1]
			continue
		}
		if curScenName != "" {
			curScenBody.WriteString(line + "\n")
		} else if curReqName != "" {
			curReqBody.WriteString(line + "\n")
		}
	}
	flushReq()

	if isDelta && !hasDeltaSection {
		issues = append(issues, Issue{Path: relPath, Message: "delta spec must declare ## ADDED|MODIFIED|REMOVED Requirements"})
	}
	if reqCount == 0 {
		issues = append(issues, Issue{Path: relPath, Message: "spec must define at least one ### Requirement:"})
	}
	return issues
}

// IsScaffoldSpecPlaceholder возвращает true для нетронутой шаблонной дельта-спецификации,
// сгенерированной ScaffoldOpenSpecChange (ровно один шаблонный Requirement).
func IsScaffoldSpecPlaceholder(content string) bool {
	reqCount := 0
	for line := range strings.SplitSeq(content, "\n") {
		if reReqHeading.MatchString(strings.TrimSpace(line)) {
			reqCount++
		}
	}
	if reqCount != 1 {
		return false
	}
	isEnglish := strings.Contains(content, "The system SHALL implement ") &&
		strings.Contains(content, " as specified in this change.") &&
		strings.Contains(content, "#### Scenario: Primary workflow succeeds") &&
		strings.Contains(content, "- **GIVEN** the required inputs are configured") &&
		strings.Contains(content, "- **THEN** the system produces the expected verified result")
	return isEnglish || IsLocalizedScaffoldSpecPlaceholder(content)
}

// ArchiveChange строго валидирует изменение, сливает его delta-спецификации в openspec/specs/
// и переносит каталог изменения в openspec/changes/archive/YYYY-MM-DD-<changeName>/.
func ArchiveChange(repoRoot, changeName string) (string, error) {
	if err := validateChangeName(changeName); err != nil {
		return "", err
	}
	changeDir := filepath.Join(repoRoot, "openspec", "changes", changeName)
	if err := validateChangeDirNoSymlink(changeDir); err != nil {
		return "", err
	}
	if issues := ValidateChange(repoRoot, changeName); len(issues) > 0 {
		var msgs []string
		for _, is := range issues {
			msgs = append(msgs, is.String())
		}
		return "", fmt.Errorf("validation failed before archive:\n%s", strings.Join(msgs, "\n"))
	}

	deltaRoot := filepath.Join(changeDir, "specs")
	entries, err := os.ReadDir(deltaRoot)
	if err != nil {
		return "", err
	}

	caps := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			caps = append(caps, e.Name())
		}
	}
	sort.Strings(caps)

	type deltaEntry struct {
		capName       string
		raw           []byte
		isPlaceholder bool
	}
	deltas := make([]deltaEntry, 0, len(caps))
	hasRealDelta := false
	for _, capName := range caps {
		srcPath := filepath.Join(deltaRoot, capName, "spec.md")
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return "", err
		}
		isPH := IsScaffoldSpecPlaceholder(string(raw))
		if !isPH {
			hasRealDelta = true
		}
		deltas = append(deltas, deltaEntry{
			capName:       capName,
			raw:           raw,
			isPlaceholder: isPH,
		})
	}

	for _, d := range deltas {
		if hasRealDelta && d.isPlaceholder {
			_ = os.RemoveAll(filepath.Join(deltaRoot, d.capName))
			continue
		}
		dstDir := filepath.Join(repoRoot, "openspec", "specs", d.capName)
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			return "", err
		}
		dstPath := filepath.Join(dstDir, "spec.md")
		existing, _ := os.ReadFile(dstPath)
		merged := mergeDeltaIntoBaseline(string(existing), string(d.raw), d.capName)
		if err := os.WriteFile(dstPath, []byte(merged), 0o644); err != nil {
			return "", err
		}
	}

	archiveDir := filepath.Join(repoRoot, "openspec", "changes", "archive")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return "", err
	}
	baseName := fmt.Sprintf("%s-%s", time.Now().UTC().Format("2006-01-02"), changeName)
	dstArchive := filepath.Join(archiveDir, baseName)
	for suffix := 2; ; suffix++ {
		if _, err := os.Stat(dstArchive); os.IsNotExist(err) {
			break
		}
		dstArchive = filepath.Join(archiveDir, fmt.Sprintf("%s-%d", baseName, suffix))
	}
	if err := os.Rename(changeDir, dstArchive); err != nil {
		return "", err
	}
	return dstArchive, nil
}

type reqBlock struct {
	Key   string
	Title string
	Body  string
}

func normalizeReqKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(name)), " "))
}

// NormalizeBaselineSpec сворачивает базовую спецификацию (включая исторически дописанные delta-секции
// ADDED/MODIFIED/REMOVED) в единый канонический документ с одной секцией "## Requirements".
func NormalizeBaselineSpec(raw, capName string) string {
	return mergeDeltaIntoBaseline(raw, "", capName)
}

// NormalizeAllBaselines приводит все существующие файлы openspec/specs/<cap>/spec.md к каноническому
// формату без сырых delta-заголовков и дубликатов требований. Перезаписывает только изменившиеся файлы.
func NormalizeAllBaselines(repoRoot string) ([]string, error) {
	specsRoot := filepath.Join(repoRoot, "openspec", "specs")
	entries, err := os.ReadDir(specsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var updated []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		specPath := filepath.Join(specsRoot, e.Name(), "spec.md")
		raw, err := os.ReadFile(specPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return updated, err
		}
		normalized := NormalizeBaselineSpec(string(raw), e.Name())
		if normalized == string(raw) {
			continue
		}
		if err := os.WriteFile(specPath, []byte(normalized), 0o644); err != nil {
			return updated, err
		}
		updated = append(updated, relOr(repoRoot, specPath))
	}
	sort.Strings(updated)
	return updated, nil
}

func mergeDeltaIntoBaseline(existing, delta, capName string) string {
	heading := "# Capability: " + capName
	hasHeading := false
	var preamble []string
	var reqs []reqBlock
	applySpecSections(&heading, &hasHeading, &preamble, &reqs, existing, true)
	applySpecSections(&heading, &hasHeading, nil, &reqs, delta, false)

	var out strings.Builder
	out.WriteString(strings.TrimSpace(heading))
	if p := strings.TrimSpace(strings.Join(preamble, "\n")); p != "" {
		out.WriteString("\n\n")
		out.WriteString(p)
	}
	out.WriteString("\n\n## Requirements\n")
	for _, r := range reqs {
		out.WriteString("\n")
		out.WriteString(strings.TrimSpace(r.Body))
		out.WriteString("\n")
	}
	return out.String()
}

type fenceTracker struct {
	inFence  bool
	fenceCh  byte
	fenceLen int
}

// step updates CommonMark fence state for a trimmed line and reports whether the line
// is a fence delimiter or resides inside an open fenced code block.
func (f *fenceTracker) step(trimmed string) bool {
	if f.inFence {
		if isFenceClose(trimmed, f.fenceCh, f.fenceLen) {
			f.inFence = false
			f.fenceCh = 0
			f.fenceLen = 0
		}
		return true
	}
	if ch, n, ok := parseFenceOpen(trimmed); ok {
		f.inFence = true
		f.fenceCh = ch
		f.fenceLen = n
		return true
	}
	return false
}

// parseFenceOpen проверяет, открывает ли строка fenced code block (CommonMark: 3+ '`' или '~').
// Однострочные конструкции вида ```code``` с закрывающими бэктиками на той же строке не считаются открытием блока.
func parseFenceOpen(trimmed string) (byte, int, bool) {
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
	rest := trimmed[n:]
	// В CommonMark info-string для backtick-ограждения не может содержать '`'.
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func isFenceClose(trimmed string, openCh byte, openLen int) bool {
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

func applySpecSections(heading *string, hasHeading *bool, preamble *[]string, reqs *[]reqBlock, content string, capturePreamble bool) {
	if strings.TrimSpace(content) == "" {
		return
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")

	mode := "ADD" // ADD (базовые Requirements и ADDED), MODIFY, REMOVE
	inFence := false
	var fenceCh byte
	var fenceLen int
	inPreamble := false
	var curName string
	var curLines []string

	flushReq := func() {
		if curName == "" {
			return
		}
		key := normalizeReqKey(curName)
		body := strings.TrimSpace(strings.Join(curLines, "\n"))
		idx := -1
		for i, r := range *reqs {
			if r.Key == key {
				idx = i
				break
			}
		}
		switch mode {
		case "REMOVE":
			if idx >= 0 {
				*reqs = append((*reqs)[:idx], (*reqs)[idx+1:]...)
			}
		case "MODIFY":
			if idx >= 0 {
				(*reqs)[idx] = reqBlock{Key: key, Title: curName, Body: body}
			} else {
				*reqs = append(*reqs, reqBlock{Key: key, Title: curName, Body: body})
			}
		default: // ADD
			if idx >= 0 {
				(*reqs)[idx] = reqBlock{Key: key, Title: curName, Body: body}
			} else {
				*reqs = append(*reqs, reqBlock{Key: key, Title: curName, Body: body})
			}
		}
		curName = ""
		curLines = nil
	}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if inFence {
			if isFenceClose(trimmed, fenceCh, fenceLen) {
				inFence = false
				fenceCh = 0
				fenceLen = 0
			}
			if curName != "" {
				curLines = append(curLines, rawLine)
			} else if inPreamble && preamble != nil {
				*preamble = append(*preamble, rawLine)
			}
			continue
		}
		if ch, n, ok := parseFenceOpen(trimmed); ok {
			inFence = true
			fenceCh = ch
			fenceLen = n
			if curName != "" {
				curLines = append(curLines, rawLine)
			} else if inPreamble && preamble != nil {
				*preamble = append(*preamble, rawLine)
			}
			continue
		}

		if strings.HasPrefix(trimmed, "# ") && !strings.HasPrefix(trimmed, "## ") {
			flushReq()
			mode = "ADD"
			if hasHeading != nil && !*hasHeading && heading != nil {
				*heading = trimmed
				*hasHeading = true
				inPreamble = capturePreamble
			} else {
				inPreamble = false
			}
			continue
		}
		if m := reDeltaHeading.FindStringSubmatch(trimmed); len(m) == 2 {
			flushReq()
			inPreamble = false
			switch m[1] {
			case "ADDED":
				mode = "ADD"
			case "MODIFIED":
				mode = "MODIFY"
			case "REMOVED":
				mode = "REMOVE"
			}
			continue
		}
		if strings.EqualFold(trimmed, "## Requirements") {
			flushReq()
			inPreamble = false
			mode = "ADD"
			continue
		}
		if strings.HasPrefix(trimmed, "## ") {
			// Прочие H2-разделы (например, ## Purpose / ## Overview) завершают текущее требование и сбрасывают mode.
			flushReq()
			mode = "ADD"
			inPreamble = capturePreamble
			if inPreamble && preamble != nil {
				*preamble = append(*preamble, rawLine)
			}
			continue
		}
		if m := reReqHeading.FindStringSubmatch(trimmed); len(m) == 2 {
			flushReq()
			inPreamble = false
			curName = strings.TrimSpace(m[1])
			curLines = []string{trimmed}
			continue
		}
		if curName != "" {
			curLines = append(curLines, rawLine)
		} else if inPreamble && preamble != nil {
			*preamble = append(*preamble, rawLine)
		}
	}
	flushReq()
}

func relOr(root, p string) string {
	if rel, err := filepath.Rel(root, p); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(p)
}

// ChangeSpecBundle собирает каноническое объединенное содержимое всех файлов
// openspec/changes/<changeName>/specs/<cap>/spec.md в отсортированном порядке и
// возвращает их текст вместе с нижнерегистровым дайджестом SHA-256.
func ChangeSpecBundle(repoRoot, changeName string) (body string, sha256Hex string, ok bool) {
	if err := validateChangeName(changeName); err != nil {
		return "", "", false
	}
	changeDir := filepath.Join(repoRoot, "openspec", "changes", changeName)
	if err := validateChangeDirNoSymlink(changeDir); err != nil {
		return "", "", false
	}
	specsDir := filepath.Join(changeDir, "specs")
	caps, err := os.ReadDir(specsDir)
	if err != nil {
		return "", "", false
	}
	capNames := make([]string, 0, len(caps))
	for _, c := range caps {
		if c.IsDir() && !strings.HasPrefix(c.Name(), ".") {
			capNames = append(capNames, c.Name())
		}
	}
	sort.Strings(capNames)
	var parts []string
	for _, capName := range capNames {
		raw, err := os.ReadFile(filepath.Join(specsDir, capName, "spec.md"))
		if err == nil && len(raw) > 0 {
			parts = append(parts, strings.TrimSpace(string(raw)))
		}
	}
	if len(parts) == 0 {
		return "", "", false
	}
	combined := strings.Join(parts, "\n\n---\n\n") + "\n"
	sum := sha256.Sum256([]byte(combined))
	return combined, hex.EncodeToString(sum[:]), true
}
