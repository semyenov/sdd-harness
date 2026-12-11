package openspec

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var (
	reInlineCode  = regexp.MustCompile("`[^`]+`")
	reMarkdownURL = regexp.MustCompile(`\]\([^)]*\)`)
	reRawURL      = regexp.MustCompile(`(?:https?|viking|file)://\S+`)
	reHTMLTag     = regexp.MustCompile(`<[^>]+>`)
)

var specStructuralTokens = map[string]bool{
	"capability": true, "specification": true, "spec": true, "requirements": true,
	"requirement": true, "scenario": true, "added": true, "modified": true,
	"removed": true, "purpose": true, "shall": true, "must": true, "should": true,
	"may": true, "not": true, "given": true, "when": true, "then": true, "and": true,
}

// ValidateConfig проверяет корректность openspec/config.yaml (если файл существует),
// включая допустимость значения поля language (ru или en).
func ValidateConfig(repoRoot string) (*Config, []Issue) {
	cfg, err := LoadConfig(repoRoot)
	if err != nil {
		return nil, []Issue{{Path: "openspec/config.yaml", Message: err.Error()}}
	}
	if _, langErr := NormalizeLanguage(cfg.Language); langErr != nil {
		return cfg, []Issue{{Path: "openspec/config.yaml", Message: langErr.Error()}}
	}
	return cfg, nil
}

// ValidateSpecLanguage проверяет соответствие языка прозы спецификации настроенному языку (ru или en).
// Игнорирует блоки кода, обратные кавычки, URL, аббревиатуры и обязательные структурные маркеры OpenSpec.
func ValidateSpecLanguage(relPath, content, lang string) []Issue {
	normLang, err := NormalizeLanguage(lang)
	if err != nil {
		return []Issue{{Path: relPath, Message: err.Error()}}
	}
	if normLang == "" {
		return nil
	}

	prose := extractSpecProse(content)
	cyrLetters, cyrWords, latinProseLetters := countLanguageSignals(prose)
	total := cyrLetters + latinProseLetters
	if total == 0 {
		return nil
	}

	switch normLang {
	case LanguageRU:
		ratio := float64(cyrLetters) / float64(total)
		if cyrLetters == 0 || ratio < 0.65 {
			return []Issue{{
				Path:    relPath,
				Message: fmt.Sprintf("spec prose language does not match configured language %q (cyrillic=%.0f%%, expected >=65%%)", normLang, ratio*100),
			}}
		}
	case LanguageEN:
		ratio := float64(cyrLetters) / float64(total)
		if cyrWords >= 5 || (cyrLetters > 0 && ratio >= 0.15) {
			return []Issue{{
				Path:    relPath,
				Message: fmt.Sprintf("spec prose language does not match configured language %q (cyrillic=%.0f%%, words=%d)", normLang, ratio*100, cyrWords),
			}}
		}
	}
	return nil
}

// ValidateRepoLanguages проверяет openspec/config.yaml и при явно заданном language (ru/en)
// валидирует соответствие языка всех базовых спецификаций openspec/specs/*/spec.md
// и дельта-спецификаций активных изменений (или указанного changeName).
func ValidateRepoLanguages(repoRoot, changeName string) []Issue {
	cfg, issues := ValidateConfig(repoRoot)
	if cfg == nil {
		return issues
	}
	specLang, err := NormalizeLanguage(cfg.Language)
	if err != nil || specLang == "" {
		return issues
	}

	validateChangeDeltas := func(ch string) {
		specsRoot := filepath.Join(repoRoot, "openspec", "changes", ch, "specs")
		entries, readErr := os.ReadDir(specsRoot)
		if readErr != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			specPath := filepath.Join(specsRoot, e.Name(), "spec.md")
			raw, fileErr := os.ReadFile(specPath)
			if fileErr != nil {
				continue
			}
			issues = append(issues, ValidateSpecLanguage(relOr(repoRoot, specPath), string(raw), specLang)...)
		}
	}

	if strings.TrimSpace(changeName) != "" {
		validateChangeDeltas(strings.TrimSpace(changeName))
		return issues
	}

	specsDir := filepath.Join(repoRoot, "openspec", "specs")
	if entries, readErr := os.ReadDir(specsDir); readErr == nil {
		for _, e := range entries {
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

	changesDir := filepath.Join(repoRoot, "openspec", "changes")
	if entries, readErr := os.ReadDir(changesDir); readErr == nil {
		for _, e := range entries {
			if !e.IsDir() || e.Name() == "archive" || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			validateChangeDeltas(e.Name())
		}
	}
	return issues
}

// IsLocalizedScaffoldSpecPlaceholder возвращает true для нетронутой русской шаблонной
// дельта-спецификации, созданной ScaffoldOpenSpecChangeWithLang.
func IsLocalizedScaffoldSpecPlaceholder(content string) bool {
	reqCount := 0
	for line := range strings.SplitSeq(content, "\n") {
		if reReqHeading.MatchString(strings.TrimSpace(line)) {
			reqCount++
		}
	}
	if reqCount != 1 {
		return false
	}
	return strings.Contains(content, "Система SHALL реализовать ") &&
		strings.Contains(content, " в соответствии с данным изменением.") &&
		strings.Contains(content, "#### Scenario: Основной сценарий выполняется успешно") &&
		strings.Contains(content, "- **GIVEN** необходимые входные данные настроены") &&
		strings.Contains(content, "- **THEN** система формирует ожидаемый проверенный результат")
}

func extractSpecProse(content string) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var b strings.Builder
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
			continue
		}
		if ch, n, ok := parseFenceOpen(trimmed); ok {
			inFence = true
			fenceCh = ch
			fenceLen = n
			continue
		}
		if strings.HasPrefix(trimmed, "# Capability:") {
			continue
		}
		cleaned := reInlineCode.ReplaceAllString(line, " ")
		cleaned = reMarkdownURL.ReplaceAllString(cleaned, "] ")
		cleaned = reRawURL.ReplaceAllString(cleaned, " ")
		cleaned = reHTMLTag.ReplaceAllString(cleaned, " ")
		b.WriteString(cleaned)
		b.WriteByte('\n')
	}
	return b.String()
}

func countLanguageSignals(prose string) (cyrLetters, cyrWords, latinProseLetters int) {
	var cur []rune
	flush := func() {
		if len(cur) == 0 {
			return
		}
		word := string(cur)
		cur = cur[:0]
		cyr := 0
		latLower := 0
		latUpper := 0
		for _, r := range word {
			switch {
			case unicode.In(r, unicode.Cyrillic):
				cyr++
			case unicode.In(r, unicode.Latin):
				if unicode.IsUpper(r) {
					latUpper++
				} else {
					latLower++
				}
			}
		}
		if cyr > 0 {
			cyrLetters += cyr
			cyrWords++
			return
		}
		if latUpper == 0 && latLower >= 4 && !specStructuralTokens[word] {
			latinProseLetters += latLower
		}
	}
	for _, r := range prose {
		if unicode.IsLetter(r) {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	return cyrLetters, cyrWords, latinProseLetters
}
