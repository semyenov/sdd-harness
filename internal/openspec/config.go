package openspec

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config описывает конфигурацию OpenSpec из openspec/config.yaml.
type Config struct {
	Schema                string   `yaml:"schema" json:"schema,omitempty"`
	BaseBranch            string   `yaml:"base_branch" json:"base_branch,omitempty"`
	ProjectID             string   `yaml:"project_id" json:"project_id,omitempty"`
	RepoRole              string   `yaml:"repo_role" json:"repo_role,omitempty"`
	ArchivePaths          []string `yaml:"archive_paths" json:"archive_paths,omitempty"`
	IgnorePaths           []string `yaml:"ignore_paths" json:"ignore_paths,omitempty"`
	CanonicalCapabilities []string `yaml:"canonical_capabilities" json:"canonical_capabilities,omitempty"`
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
