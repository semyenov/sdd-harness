package ctxclient

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// TaskItem представляет один пункт чек-листа Markdown внутри openspec/changes/<slug>/tasks.md.
type TaskItem struct {
	Line    int
	Checked bool
	Text    string
	Section string
}

// OpenSpecChangeInfo описывает сводку по активной локальной директории изменения OpenSpec.
type OpenSpecChangeInfo struct {
	Name       string
	Dir        string
	Files      []string // относительные пути внутри директории изменения
	Issues     []openspec.Issue
	Tasks      []TaskItem
	DoneTasks  int
	TotalTasks int
}

var (
	reSlugClean = regexp.MustCompile(`[^a-z0-9-]+`)
	reTaskLine  = regexp.MustCompile(`^(\s*-\s+\[)([ xX])(\]\s+)(.*)$`)
)

var cyrillicTranslit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d",
	'е': "e", 'ё': "yo", 'ж': "zh", 'з': "z", 'и': "i",
	'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n",
	'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
	'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch",
	'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "",
	'э': "e", 'ю': "yu", 'я': "ya",
	// Распространенные украинские и белорусские буквы кириллицы
	'і': "i", 'ї': "yi", 'є': "ye", 'ґ': "g", 'ў': "u",
}

// transliterateCyrillic преобразует руны кириллицы в детерминированные ASCII-эквиваленты латиницы.
func transliterateCyrillic(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if repl, ok := cyrillicTranslit[r]; ok {
			b.WriteString(repl)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormalizeSlug преобразует произвольный slug (латиница или кириллица) в идентификатор kebab-case в нижнем регистре.
func NormalizeSlug(raw string) string {
	s := transliterateCyrillic(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	s = reSlugClean.ReplaceAllString(s, "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return strings.Trim(s, "-")
}

// ListOpenSpecChanges перечисляет все активные (неархивные) изменения в <repoRoot>/openspec/changes/.
func ListOpenSpecChanges(repoRoot string) ([]OpenSpecChangeInfo, error) {
	changesDir := filepath.Join(repoRoot, "openspec", "changes")
	entries, err := os.ReadDir(changesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var out []OpenSpecChangeInfo
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		cDir := filepath.Join(changesDir, e.Name())
		info := OpenSpecChangeInfo{
			Name:   e.Name(),
			Dir:    cDir,
			Issues: openspec.ValidateChange(repoRoot, e.Name()),
		}
		_ = filepath.WalkDir(cDir, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil //nolint:nilerr // skip unreadable entries while listing change files
			}
			if rel, err := filepath.Rel(cDir, path); err == nil {
				info.Files = append(info.Files, filepath.ToSlash(rel))
			}
			return nil
		})
		sort.Strings(info.Files)

		tasksPath := filepath.Join(cDir, "tasks.md")
		if tasks, err := ParseTasksFile(tasksPath); err == nil {
			info.Tasks = tasks
			info.TotalTasks = len(tasks)
			for _, t := range tasks {
				if t.Checked {
					info.DoneTasks++
				}
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ScaffoldOpenSpecChange создает валидную директорию изменения OpenSpec с файлами
// proposal.md, design.md, tasks.md и specs/<capability>/spec.md на языке из openspec/config.yaml.
func ScaffoldOpenSpecChange(repoRoot, rawSlug, rawCapability, title, why string) (string, error) {
	return ScaffoldOpenSpecChangeWithLang(repoRoot, rawSlug, rawCapability, title, why, "")
}

// ScaffoldOpenSpecChangeWithLang создает валидную директорию изменения OpenSpec с локализованными
// шаблонами на языке langOverride (если задан) или openspec/config.yaml (ru/en, по умолчанию en).
func ScaffoldOpenSpecChangeWithLang(repoRoot, rawSlug, rawCapability, title, why, langOverride string) (string, error) {
	slug := NormalizeSlug(rawSlug)
	if slug == "" {
		return "", errors.New("change slug is required")
	}
	lang, err := openspec.NormalizeLanguage(langOverride)
	if err != nil {
		return "", err
	}
	cfg, cfgErr := openspec.LoadConfig(repoRoot)
	if lang == "" {
		if cfgErr == nil && cfg != nil {
			lang = cfg.EffectiveLanguage()
		} else {
			lang = openspec.LanguageEN
		}
	}

	capName := NormalizeSlug(rawCapability)
	if capName == "" {
		capName = inferCapabilityFromExistingSpecs(repoRoot, slug)
	}
	if capName == "" {
		if cfgErr == nil && cfg != nil && len(cfg.CanonicalCapabilities) > 0 {
			capName = NormalizeSlug(cfg.CanonicalCapabilities[0])
		}
	}
	if capName == "" {
		capName = slug
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = slug
	}
	why = strings.TrimSpace(why)
	if why == "" {
		if lang == openspec.LanguageRU {
			why = "Добавить возможность " + capName + " в рамках Spec-Driven Development."
		} else {
			why = "Introduce capability " + capName + " following Spec-Driven Development."
		}
	}

	changeDir := filepath.Join(repoRoot, "openspec", "changes", slug)
	if _, err := os.Stat(changeDir); err == nil {
		return "", fmt.Errorf("openspec change %q already exists", slug)
	}
	specDir := filepath.Join(changeDir, "specs", capName)
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		return "", err
	}

	// Убеждаемся, что openspec/config.yaml существует, чтобы ValidateAllActive проходила в новых репозиториях.
	cfgPath := filepath.Join(repoRoot, "openspec", "config.yaml")
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		cfgContent := "schema: spec-driven\n"
		if strings.TrimSpace(langOverride) != "" {
			cfgContent += "language: " + lang + "\n"
		}
		_ = os.WriteFile(cfgPath, []byte(cfgContent), 0o644)
	}

	proposal, design, tasks, spec := renderScaffoldTemplates(lang, capName, title, why)

	files := map[string]string{
		filepath.Join(changeDir, "proposal.md"): proposal,
		filepath.Join(changeDir, "design.md"):   design,
		filepath.Join(changeDir, "tasks.md"):    tasks,
		filepath.Join(specDir, "spec.md"):       spec,
	}
	for p, content := range files {
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return "", err
		}
	}
	issues := openspec.ValidateChange(repoRoot, slug)
	if strings.TrimSpace(langOverride) == "" {
		issues = append(issues, openspec.ValidateRepoLanguages(repoRoot, slug)...)
	} else {
		issues = append(issues, openspec.ValidateSpecLanguage(filepath.ToSlash(filepath.Join("openspec", "changes", slug, "specs", capName, "spec.md")), spec, lang)...)
	}
	if len(issues) > 0 {
		return "", fmt.Errorf("scaffolded change failed validation: %s", issues[0].String())
	}
	return changeDir, nil
}

func renderScaffoldTemplates(lang, capName, title, why string) (proposal, design, tasks, spec string) {
	if lang == openspec.LanguageRU {
		proposal = fmt.Sprintf(`# Предложение: %s

## Why

%s

## What Changes

- Добавить возможность %s для %s.

## Boundaries & Constraints

- **Always:** Сохранять существующие инварианты, границы безопасности и детерминированные проверки верификации.
- **Ask First:** Любое изменение публичного контракта, расширение скоупа или несовместимая миграция требуют явного подтверждения человека.
- **Never:** Обходить гейты SDD, допускать утечку секретов или молча менять утвержденные требования.

## Non-Goals

- Изменения за пределами области %s.
`, title, why, capName, title, capName)

		design = fmt.Sprintf(`# Дизайн: %s

## Architecture

Опишите границы компонентов, контракты и хранение данных для %s.

## Code Map

- `+"`<path>`"+` -- роль и планируемое изменение для %s.

## Spec Change Log

<!-- Append-only: фиксировать причину правки, измененный раздел, предотвращенное ошибочное состояние и инструкции KEEP. -->

## Review Triage Log

<!-- Append-only: фиксировать счетчики триажа (intent_gap, bad_spec, patch, defer, reject) и закрытые замечания. -->

## Verification Strategy

- Автоматизированные модульные и интеграционные тесты, покрывающие каждый сценарий OpenSpec.
`, title, capName, capName)

		tasks = fmt.Sprintf(`# Задачи: %s

## Фаза 1: Реализация

- [ ] **1.1 Реализовать базовое поведение %s**
  - Реализовать возможность согласно specs/%s/spec.md.
- [ ] **1.2 Добавить автоматизированные тесты и верифицировать**
  - Проверить все сценарии командой go test -race ./...
`, title, capName, capName)

		spec = fmt.Sprintf(`# Capability: %s

## ADDED Requirements

### Requirement: %s
Система SHALL реализовать %s в соответствии с данным изменением.

#### Scenario: Основной сценарий выполняется успешно
- **GIVEN** необходимые входные данные настроены
- **WHEN** выполняется сценарий %s
- **THEN** система формирует ожидаемый проверенный результат
`, capName, title, title, capName)
		return proposal, design, tasks, spec
	}

	proposal = fmt.Sprintf(`# Proposal: %s

## Why

%s

## What Changes

- Add capability %s covering %s.

## Boundaries & Constraints

- **Always:** Preserve existing invariants, security boundaries, and deterministic verification checks.
- **Ask First:** Any public contract change, scope expansion, or breaking migration requires explicit human confirmation.
- **Never:** Bypass SDD phase gates, leak secrets, or silently alter approved requirements.

## Non-Goals

- Changes outside the %s capability scope.
`, title, why, capName, title, capName)

	design = fmt.Sprintf(`# Design: %s

## Architecture

Describe component boundaries, contracts, and persistence for %s.

## Code Map

- `+"`<path>`"+` -- role and expected change for %s.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- Automated unit and integration tests covering every OpenSpec scenario.
`, title, capName, capName)

	tasks = fmt.Sprintf(`# Tasks: %s

## Phase 1: Implementation

- [ ] **1.1 Implement %s core behavior**
  - Implement capability according to specs/%s/spec.md.
- [ ] **1.2 Add automated tests and verify**
  - Verify all scenarios with go test -race ./...
`, title, capName, capName)

	spec = fmt.Sprintf(`# Capability: %s

## ADDED Requirements

### Requirement: %s
The system SHALL implement %s as specified in this change.

#### Scenario: Primary workflow succeeds
- **GIVEN** the required inputs are configured
- **WHEN** the %s workflow is executed
- **THEN** the system produces the expected verified result
`, capName, title, title, capName)
	return proposal, design, tasks, spec
}

// ParseTasks извлекает все задачи с чекбоксами Markdown из content.
func ParseTasks(content string) []TaskItem {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var items []TaskItem
	section := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "## "); ok {
			section = strings.TrimSpace(after)
			continue
		}
		if m := reTaskLine.FindStringSubmatch(line); m != nil {
			items = append(items, TaskItem{
				Line:    i,
				Checked: m[2] == "x" || m[2] == "X",
				Text:    strings.TrimSpace(m[4]),
				Section: section,
			})
		}
	}
	return items
}

// ParseTasksFile разбирает задачи с чекбоксами Markdown из файла tasks.md.
func ParseTasksFile(path string) ([]TaskItem, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseTasks(string(raw)), nil
}

// ToggleTaskFile переключает состояние задачи с индексом taskIndex (с нуля среди разобранных TaskItem)
// внутри path и записывает обновленный файл обратно на диск.
func ToggleTaskFile(path string, taskIndex int) ([]TaskItem, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	items := ParseTasks(content)
	if taskIndex < 0 || taskIndex >= len(items) {
		return nil, fmt.Errorf("task index %d out of range (0..%d)", taskIndex, len(items)-1)
	}
	target := items[taskIndex]
	lines := strings.Split(content, "\n")
	m := reTaskLine.FindStringSubmatch(lines[target.Line])
	if m == nil {
		return nil, fmt.Errorf("line %d is no longer a task checkbox", target.Line+1)
	}
	mark := "x"
	if target.Checked {
		mark = " "
	}
	lines[target.Line] = m[1] + mark + m[3] + m[4]
	updated := strings.Join(lines, "\n")
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		return nil, err
	}
	return ParseTasks(updated), nil
}

// AddTaskItem добавляет новую неотмеченную запись чек-листа Markdown (`- [ ] <text>`) в tasksPath
// и возвращает обновленный срез разобранных TaskItem.
func AddTaskItem(tasksPath, text string) ([]TaskItem, error) {
	if strings.TrimSpace(tasksPath) == "" {
		return nil, errors.New("tasks file path is required")
	}
	desc := strings.TrimSpace(text)
	desc = strings.TrimPrefix(desc, "- [ ] ")
	desc = strings.TrimPrefix(desc, "- [x] ")
	desc = strings.TrimPrefix(desc, "- [X] ")
	desc = strings.TrimSpace(desc)
	if desc == "" {
		return nil, errors.New("task item description is required")
	}

	var existing string
	raw, err := os.ReadFile(tasksPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(tasksPath), 0o755); err != nil {
			return nil, err
		}
		existing = "# Tasks\n\n## Tasks\n\n"
	} else {
		existing = strings.ReplaceAll(string(raw), "\r\n", "\n")
	}

	var b strings.Builder
	b.WriteString(existing)
	if len(existing) > 0 && !strings.HasSuffix(existing, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString("- [ ] ")
	b.WriteString(desc)
	b.WriteByte('\n')

	updated := b.String()
	if err := os.WriteFile(tasksPath, []byte(updated), 0o644); err != nil {
		return nil, err
	}
	return ParseTasks(updated), nil
}

// inferCapabilityFromExistingSpecs выбирает существующую возможность в openspec/specs/,
// если slug изменения однозначно с ней совпадает; иначе возвращает пустую строку.
func inferCapabilityFromExistingSpecs(repoRoot, slug string) string {
	entries, err := os.ReadDir(filepath.Join(repoRoot, "openspec", "specs"))
	if err != nil {
		return ""
	}
	var caps []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			caps = append(caps, e.Name())
		}
	}
	if len(caps) == 0 {
		return ""
	}
	for _, c := range caps {
		if c == slug {
			return c
		}
	}
	stopWords := map[string]bool{
		"add": true, "fix": true, "new": true, "feat": true, "bug": true,
		"chore": true, "update": true, "refactor": true, "improve": true,
		"change": true, "impl": true, "implement": true, "task": true,
	}
	var slugTokens []string
	for tok := range strings.SplitSeq(slug, "-") {
		if len(tok) >= 3 && !stopWords[tok] {
			slugTokens = append(slugTokens, tok)
		}
	}
	if len(slugTokens) == 0 {
		return ""
	}
	var matches []string
	for _, c := range caps {
		capTokens := map[string]bool{}
		for ct := range strings.SplitSeq(c, "-") {
			capTokens[ct] = true
		}
		for _, st := range slugTokens {
			if capTokens[st] {
				matches = append(matches, c)
				break
			}
		}
	}
	if len(matches) == 1 {
		return matches[0]
	}
	return ""
}
