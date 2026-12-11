package openspec

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// LanguageRU задает русский язык прозы спецификаций OpenSpec.
	LanguageRU = "ru"
	// LanguageEN задает английский язык прозы спецификаций OpenSpec.
	LanguageEN = "en"
)

// Config описывает конфигурацию OpenSpec из openspec/config.yaml.
type Config struct {
	Schema                string   `yaml:"schema" json:"schema,omitempty"`
	Language              string   `yaml:"language" json:"language,omitempty"`
	BaseBranch            string   `yaml:"base_branch" json:"base_branch,omitempty"`
	ProjectID             string   `yaml:"project_id" json:"project_id,omitempty"`
	RepoRole              string   `yaml:"repo_role" json:"repo_role,omitempty"`
	ArchivePaths          []string `yaml:"archive_paths" json:"archive_paths,omitempty"`
	IgnorePaths           []string `yaml:"ignore_paths" json:"ignore_paths,omitempty"`
	CanonicalCapabilities []string `yaml:"canonical_capabilities" json:"canonical_capabilities,omitempty"`
}

// NormalizeLanguage нормализует и проверяет код языка OpenSpec (пусто, ru или en).
func NormalizeLanguage(raw string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch norm {
	case "", LanguageRU, LanguageEN:
		return norm, nil
	default:
		return "", fmt.Errorf("unsupported openspec language %q: expected ru or en", raw)
	}
}

// EffectiveLanguage возвращает действующий язык спецификаций (ru или en).
// Если поле language не задано, для обратной совместимости возвращается en.
func (c *Config) EffectiveLanguage() string {
	if c != nil && strings.EqualFold(strings.TrimSpace(c.Language), LanguageRU) {
		return LanguageRU
	}
	return LanguageEN
}

// SetConfigLanguage безопасно обновляет или добавляет поле language в openspec/config.yaml,
// сохраняя существующие секции, форматирование и комментарии.
func SetConfigLanguage(repoRoot, lang string) error {
	norm, err := NormalizeLanguage(lang)
	if err != nil {
		return err
	}
	if norm == "" {
		return errors.New("openspec language is required: expected ru or en")
	}
	dir := strings.TrimSpace(repoRoot)
	if dir == "" {
		dir = "."
	}
	cfgPath := filepath.Join(dir, "openspec", "config.yaml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read openspec/config.yaml: %w", err)
		}
		if mkErr := os.MkdirAll(filepath.Dir(cfgPath), 0o755); mkErr != nil {
			return fmt.Errorf("create openspec dir: %w", mkErr)
		}
		content := fmt.Sprintf("schema: spec-driven\nlanguage: %s\n", norm)
		if writeErr := os.WriteFile(cfgPath, []byte(content), 0o644); writeErr != nil {
			return fmt.Errorf("write openspec/config.yaml: %w", writeErr)
		}
		return nil
	}

	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	hasTrailingNewline := strings.HasSuffix(normalized, "\n")
	if hasTrailingNewline && len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	updated := false
	schemaIdx := -1
	for i, line := range lines {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "language:") {
			lines[i] = "language: " + norm
			updated = true
			break
		}
		if schemaIdx == -1 && strings.HasPrefix(trimmed, "schema:") {
			schemaIdx = i
		}
	}
	if !updated {
		insertIdx := 0
		if schemaIdx >= 0 {
			insertIdx = schemaIdx + 1
		}
		out := make([]string, 0, len(lines)+1)
		out = append(out, lines[:insertIdx]...)
		out = append(out, "language: "+norm)
		out = append(out, lines[insertIdx:]...)
		lines = out
	}

	result := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(cfgPath, []byte(result), 0o644); err != nil {
		return fmt.Errorf("write openspec/config.yaml: %w", err)
	}
	return nil
}

// LoadConfig читает openspec/config.yaml из корня репозитория.
// Если файл отсутствует, возвращается пустой &Config{} без ошибки.
func LoadConfig(repoRoot string) (*Config, error) {
	dir := strings.TrimSpace(repoRoot)
	if dir == "" {
		dir = "."
	}
	cfgPath := filepath.Join(dir, "openspec", "config.yaml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Config{}, nil
		}
		return nil, fmt.Errorf("read openspec/config.yaml: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse openspec/config.yaml: %w", err)
	}
	cfg.Schema = strings.TrimSpace(cfg.Schema)
	cfg.Language = strings.ToLower(strings.TrimSpace(cfg.Language))
	cfg.BaseBranch = strings.TrimSpace(cfg.BaseBranch)
	cfg.ProjectID = strings.TrimSpace(cfg.ProjectID)
	cfg.RepoRole = NormalizeRepoRole(cfg.RepoRole)
	if len(cfg.CanonicalCapabilities) > 0 {
		seen := make(map[string]bool, len(cfg.CanonicalCapabilities))
		clean := make([]string, 0, len(cfg.CanonicalCapabilities))
		for _, capName := range cfg.CanonicalCapabilities {
			c := strings.TrimSpace(capName)
			if c != "" && !seen[c] {
				seen[c] = true
				clean = append(clean, c)
			}
		}
		cfg.CanonicalCapabilities = clean
	}
	return &cfg, nil
}
