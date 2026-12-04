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
)

// ValidateChange строго валидирует один каталог изменения в <root>/openspec/changes/<changeName>.
func ValidateChange(repoRoot, changeName string) []Issue {
	changeDir := filepath.Join(repoRoot, "openspec", "changes", changeName)
	var issues []Issue

	for _, required := range []string{"proposal.md", "tasks.md"} {
		p := filepath.Join(changeDir, required)
		raw, err := os.ReadFile(p)
		if err != nil {
			issues = append(issues, Issue{Path: relOr(repoRoot, p), Message: "missing required change file"})
			continue
		}
		if len(strings.TrimSpace(string(raw))) == 0 {
			issues = append(issues, Issue{Path: relOr(repoRoot, p), Message: "file is empty"})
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
		specPath := filepath.Join(specsRoot, e.Name(), "spec.md")
		raw, err := os.ReadFile(specPath)
		if err != nil {
			issues = append(issues, Issue{Path: relOr(repoRoot, specPath), Message: "missing capability spec.md"})
			continue
		}
		specFiles++
		issues = append(issues, ValidateSpecMarkdown(relOr(repoRoot, specPath), string(raw), true)...)
	}
	if specFiles == 0 {
		issues = append(issues, Issue{Path: relOr(repoRoot, specsRoot), Message: "at least one capability specs/<name>/spec.md is required"})
	}
	return issues
}

// ValidateAllActive валидирует openspec/config.yaml и каждое активное (неархивное) изменение в openspec/changes/.
func ValidateAllActive(repoRoot string) []Issue {
	var issues []Issue
	cfgPath := filepath.Join(repoRoot, "openspec", "config.yaml")
	if _, err := os.Stat(cfgPath); err != nil {
		issues = append(issues, Issue{Path: "openspec/config.yaml", Message: "missing openspec/config.yaml"})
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
		b := strings.ToUpper(curScenBody.String())
		if !strings.Contains(b, "WHEN") || !strings.Contains(b, "THEN") {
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

	for _, line := range lines {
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

// ArchiveChange строго валидирует изменение, сливает его delta-спецификации в openspec/specs/
// и переносит каталог изменения в openspec/changes/archive/YYYY-MM-DD-<changeName>/.
func ArchiveChange(repoRoot, changeName string) (string, error) {
	if issues := ValidateChange(repoRoot, changeName); len(issues) > 0 {
		var msgs []string
		for _, is := range issues {
			msgs = append(msgs, is.String())
		}
		return "", fmt.Errorf("validation failed before archive:\n%s", strings.Join(msgs, "\n"))
	}

	changeDir := filepath.Join(repoRoot, "openspec", "changes", changeName)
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

	for _, capName := range caps {
		srcPath := filepath.Join(deltaRoot, capName, "spec.md")
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return "", err
		}
		dstDir := filepath.Join(repoRoot, "openspec", "specs", capName)
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			return "", err
		}
		dstPath := filepath.Join(dstDir, "spec.md")
		existing, _ := os.ReadFile(dstPath)
		merged := mergeDeltaIntoBaseline(string(existing), string(raw), capName)
		if err := os.WriteFile(dstPath, []byte(merged), 0o644); err != nil {
			return "", err
		}
	}

	archiveDir := filepath.Join(repoRoot, "openspec", "changes", "archive")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return "", err
	}
	dstArchive := filepath.Join(archiveDir, fmt.Sprintf("%s-%s", time.Now().UTC().Format("2006-01-02"), changeName))
	if err := os.Rename(changeDir, dstArchive); err != nil {
		return "", err
	}
	return dstArchive, nil
}

func mergeDeltaIntoBaseline(existing, delta, capName string) string {
	// Преобразовать "## ADDED Requirements" в "## Requirements" для новой базовой спецификации
	// или аккуратно дописать delta-разделы, если базовая спецификация уже существует.
	cleaned := strings.ReplaceAll(delta, "## ADDED Requirements", "## Requirements")
	if strings.TrimSpace(existing) == "" {
		if !strings.HasPrefix(strings.TrimSpace(cleaned), "# ") {
			return fmt.Sprintf("# Capability: %s\n\n%s", capName, strings.TrimSpace(cleaned)+"\n")
		}
		return strings.TrimSpace(cleaned) + "\n"
	}
	return strings.TrimRight(existing, "\n") + "\n\n" + strings.TrimSpace(delta) + "\n"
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
	changeName = strings.TrimSpace(changeName)
	if changeName == "" || changeName == "archive" || strings.Contains(changeName, "/") || strings.Contains(changeName, "\\") {
		return "", "", false
	}
	specsDir := filepath.Join(repoRoot, "openspec", "changes", changeName, "specs")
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
