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
	Schema     string `yaml:"schema" json:"schema,omitempty"`
	BaseBranch string `yaml:"base_branch" json:"base_branch,omitempty"`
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
	return &cfg, nil
}
