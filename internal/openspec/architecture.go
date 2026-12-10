package openspec

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// ArchitectureManifestRelPath -- канонический путь к декларативному C4/Multi-Repo манифесту.
	ArchitectureManifestRelPath = "openspec/architecture.yaml"
	// ArchitectureSchemaVersionV1 -- актуальная версия схемы манифеста архитектуры.
	ArchitectureSchemaVersionV1 = "v1"
)

var (
	validRepoKinds = map[string]bool{
		"service":  true,
		"library":  true,
		"schemas":  true,
		"web":      true,
		"dag":      true,
		"infra":    true,
		"docs":     true,
		"platform": true,
		"cli":      true,
	}
	validStacks = map[string]bool{
		"go":     true,
		"jvm":    true,
		"ts":     true,
		"python": true,
		"rust":   true,
		"infra":  true,
		"docs":   true,
	}
)

// ArchitectureManifest описывает исполняемую C4-архитектуру (C1/C2/C3) и каноническую
// идентичность репозитория для мульти-репозиторной работы команды.
type ArchitectureManifest struct {
	SchemaVersion string           `yaml:"schema_version" json:"schema_version"`
	ProjectID     string           `yaml:"project_id,omitempty" json:"project_id,omitempty"`
	RepoID        string           `yaml:"repo_id" json:"repo_id"`
	DisplayName   string           `yaml:"display_name,omitempty" json:"display_name,omitempty"`
	Kind          string           `yaml:"kind" json:"kind"`
	Stack         string           `yaml:"stack" json:"stack"`
	DefaultBranch string           `yaml:"default_branch,omitempty" json:"default_branch,omitempty"`
	RemoteURLs    []string         `yaml:"remote_urls,omitempty" json:"remote_urls,omitempty"`
	C1            C1Context        `yaml:"c1,omitempty" json:"c1"`
	Containers    []C2Container    `yaml:"containers,omitempty" json:"containers,omitempty"`
	Components    []C3Component    `yaml:"components,omitempty" json:"components,omitempty"`
	Exposes       []ContractExpose `yaml:"exposes,omitempty" json:"exposes,omitempty"`
	DependsOn     []ContractPin    `yaml:"depends_on,omitempty" json:"depends_on,omitempty"`
	Fitness       *FitnessConfig   `yaml:"fitness,omitempty" json:"fitness,omitempty"`
}

// FitnessConfig задает настраиваемые пороги и режимы C4/Agent Legibility фитнес-функций.
type FitnessConfig struct {
	OrphanMode        string `yaml:"orphan_mode,omitempty" json:"orphan_mode,omitempty"`
	MaxFileLines      int    `yaml:"max_file_lines,omitempty" json:"max_file_lines,omitempty"`
	AgentsMDMaxLines  int    `yaml:"agents_md_max_lines,omitempty" json:"agents_md_max_lines,omitempty"`
	AgentsMDMaxTokens int    `yaml:"agents_md_max_tokens,omitempty" json:"agents_md_max_tokens,omitempty"`
}

// C1Context описывает контекст системы (уровень C1).
type C1Context struct {
	System          string   `yaml:"system,omitempty" json:"system,omitempty"`
	ExternalActors  []string `yaml:"external_actors,omitempty" json:"external_actors,omitempty"`
	ExternalSystems []string `yaml:"external_systems,omitempty" json:"external_systems,omitempty"`
}

// C2Container описывает логический контейнер внутри репозитория (уровень C2).
type C2Container struct {
	ID          string           `yaml:"id" json:"id"`
	Kind        string           `yaml:"kind" json:"kind"`
	Stack       string           `yaml:"stack,omitempty" json:"stack,omitempty"`
	Description string           `yaml:"description,omitempty" json:"description,omitempty"`
	Maintainers []string         `yaml:"maintainers,omitempty" json:"maintainers,omitempty"`
	Exposes     []ContractExpose `yaml:"exposes,omitempty" json:"exposes,omitempty"`
	DependsOn   []ContractPin    `yaml:"depends_on,omitempty" json:"depends_on,omitempty"`
}

// ContractExpose описывает публичный контракт, предоставляемый репозиторием или контейнером.
type ContractExpose struct {
	Slug        string `yaml:"slug" json:"slug"`
	Kind        string `yaml:"kind,omitempty" json:"kind,omitempty"` // contract | api | event | schema
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// ContractPin описывает зависимость от конкретного публичного контракта другого репозитория.
type ContractPin struct {
	ProviderRepoID string `yaml:"provider_repo_id" json:"provider_repo_id"`
	ContractSlug   string `yaml:"contract_slug" json:"contract_slug"`
	PinnedSHA256   string `yaml:"pinned_sha256,omitempty" json:"pinned_sha256,omitempty"`
}

// C3Component описывает внутренний компонент (группу пакетов) и его допустимые зависимости.
type C3Component struct {
	ID             string   `yaml:"id" json:"id"`
	ContainerID    string   `yaml:"container_id,omitempty" json:"container_id,omitempty"`
	Description    string   `yaml:"description,omitempty" json:"description,omitempty"`
	Packages       []string `yaml:"packages" json:"packages"`
	Specs          []string `yaml:"specs,omitempty" json:"specs,omitempty"`
	AllowedImports []string `yaml:"allowed_imports,omitempty" json:"allowed_imports,omitempty"`
	StdlibOnly     bool     `yaml:"stdlib_only,omitempty" json:"stdlib_only,omitempty"`
}

// NormalizeRemoteURL нормализует SSH/HTTPS/SCP git remote URL в канонический идентификатор
// вида "org/repo" без схемы, учетных данных, хоста и суффикса ".git".
func NormalizeRemoteURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var pathPart string
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			pathPart = u.Path
		}
	} else if idx := strings.Index(s, ":"); idx > 0 && !strings.Contains(s[:idx], "/") {
		// SCP-синтаксис: git@host:org/repo.git
		pathPart = s[idx+1:]
	} else {
		pathPart = s
	}
	pathPart = strings.TrimSpace(pathPart)
	pathPart = strings.TrimPrefix(pathPart, "/")
	pathPart = strings.TrimSuffix(pathPart, "/")
	pathPart = strings.TrimSuffix(pathPart, ".git")
	pathPart = strings.TrimSuffix(pathPart, "/")
	return strings.ToLower(pathPart)
}

// LoadArchitecture читает и валидирует openspec/architecture.yaml из корня репозитория.
func LoadArchitecture(repoRoot string) (*ArchitectureManifest, error) {
	fullPath := filepath.Join(repoRoot, ArchitectureManifestRelPath)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, err
	}
	return ParseArchitecture(raw)
}

// ParseArchitecture разбирает и валидирует YAML-манифест архитектуры.
func ParseArchitecture(raw []byte) (*ArchitectureManifest, error) {
	var m ArchitectureManifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", ArchitectureManifestRelPath, err)
	}
	normalizeManifest(&m)
	if err := ValidateArchitecture(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

func normalizeManifest(m *ArchitectureManifest) {
	if strings.TrimSpace(m.SchemaVersion) == "" {
		m.SchemaVersion = ArchitectureSchemaVersionV1
	}
	m.RepoID = strings.ToLower(strings.TrimSpace(m.RepoID))
	m.DisplayName = strings.TrimSpace(m.DisplayName)
	m.Kind = strings.ToLower(strings.TrimSpace(m.Kind))
	m.Stack = strings.ToLower(strings.TrimSpace(m.Stack))
	m.DefaultBranch = strings.TrimSpace(m.DefaultBranch)

	if len(m.RemoteURLs) > 0 {
		seen := make(map[string]bool, len(m.RemoteURLs))
		clean := make([]string, 0, len(m.RemoteURLs))
		for _, u := range m.RemoteURLs {
			n := NormalizeRemoteURL(u)
			if n != "" && !seen[n] {
				seen[n] = true
				clean = append(clean, n)
			}
		}
		sort.Strings(clean)
		m.RemoteURLs = clean
	}
	for i := range m.Components {
		m.Components[i].ContainerID = strings.TrimSpace(m.Components[i].ContainerID)
		if len(m.Components[i].Specs) > 0 {
			seen := make(map[string]bool, len(m.Components[i].Specs))
			clean := make([]string, 0, len(m.Components[i].Specs))
			for _, sp := range m.Components[i].Specs {
				s := strings.TrimSpace(sp)
				if s != "" && !seen[s] {
					seen[s] = true
					clean = append(clean, s)
				}
			}
			sort.Strings(clean)
			m.Components[i].Specs = clean
		}
	}
	if m.Fitness != nil {
		m.Fitness.OrphanMode = strings.ToLower(strings.TrimSpace(m.Fitness.OrphanMode))
	}
}

// ValidateArchitecture проверяет структурные инварианты манифеста C1/C2/C3.
func ValidateArchitecture(m *ArchitectureManifest) error {
	if m == nil {
		return errors.New("architecture manifest is nil")
	}
	if m.SchemaVersion != ArchitectureSchemaVersionV1 {
		return fmt.Errorf("unsupported schema_version %q (expected %q)", m.SchemaVersion, ArchitectureSchemaVersionV1)
	}
	if m.RepoID == "" {
		return errors.New("repo_id is required")
	}
	if strings.ContainsAny(m.RepoID, " \t\r\n:@") {
		return fmt.Errorf("invalid repo_id %q", m.RepoID)
	}
	if !validRepoKinds[m.Kind] {
		return fmt.Errorf("unsupported kind %q", m.Kind)
	}
	if !validStacks[m.Stack] {
		return fmt.Errorf("unsupported stack %q", m.Stack)
	}

	seenContainers := make(map[string]bool, len(m.Containers))
	seenDeps := make(map[string]bool)
	checkDeps := func(deps []ContractPin) error {
		for _, d := range deps {
			prov := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
			slug := strings.TrimSpace(d.ContractSlug)
			if prov == "" || slug == "" {
				return errors.New("depends_on entry requires provider_repo_id and contract_slug")
			}
			key := prov + "\x00" + slug
			if seenDeps[key] {
				return fmt.Errorf("duplicate depends_on entry (%s, %s)", prov, slug)
			}
			seenDeps[key] = true
		}
		return nil
	}
	if err := checkDeps(m.DependsOn); err != nil {
		return err
	}
	for _, c2 := range m.Containers {
		id := strings.TrimSpace(c2.ID)
		if id == "" {
			return errors.New("container id is required")
		}
		if seenContainers[id] {
			return fmt.Errorf("duplicate container id %q", id)
		}
		seenContainers[id] = true
		if c2.Kind != "" && !validRepoKinds[strings.ToLower(strings.TrimSpace(c2.Kind))] {
			return fmt.Errorf("container %q: unsupported kind %q", id, c2.Kind)
		}
		if c2.Stack != "" && !validStacks[strings.ToLower(strings.TrimSpace(c2.Stack))] {
			return fmt.Errorf("container %q: unsupported stack %q", id, c2.Stack)
		}
		if err := checkDeps(c2.DependsOn); err != nil {
			return fmt.Errorf("container %q: %w", id, err)
		}
	}

	seenComponents := make(map[string]bool, len(m.Components))
	for _, c3 := range m.Components {
		id := strings.TrimSpace(c3.ID)
		if id == "" {
			return errors.New("component id is required")
		}
		if seenComponents[id] {
			return fmt.Errorf("duplicate component id %q", id)
		}
		seenComponents[id] = true
		if len(c3.Packages) == 0 {
			return fmt.Errorf("component %q must declare at least one package pattern", id)
		}
		if cid := strings.TrimSpace(c3.ContainerID); cid != "" {
			if !seenContainers[cid] {
				return fmt.Errorf("component %q references unknown container_id %q", id, cid)
			}
		}
		for _, sp := range c3.Specs {
			s := strings.TrimSpace(sp)
			if s == "" {
				continue
			}
			if strings.ContainsAny(s, " \t\r\n") || strings.Contains(s, "..") {
				return fmt.Errorf("component %q has invalid spec slug %q", id, sp)
			}
		}
	}
	if m.Fitness != nil {
		switch m.Fitness.OrphanMode {
		case "", OrphanModeError, OrphanModeWarning, OrphanModeOff:
		default:
			return fmt.Errorf("unsupported fitness.orphan_mode %q (expected error, warning, or off)", m.Fitness.OrphanMode)
		}
		if m.Fitness.MaxFileLines < 0 {
			return errors.New("fitness.max_file_lines must be >= 0")
		}
		if m.Fitness.AgentsMDMaxLines < 0 {
			return errors.New("fitness.agents_md_max_lines must be >= 0")
		}
		if m.Fitness.AgentsMDMaxTokens < 0 {
			return errors.New("fitness.agents_md_max_tokens must be >= 0")
		}
	}
	return nil
}

// CanonicalArchitectureSHA256 вычисляет детерминированный SHA-256 от канонического JSON-представления манифеста.
func CanonicalArchitectureSHA256(m *ArchitectureManifest) (string, error) {
	if m == nil {
		return "", errors.New("architecture manifest is nil")
	}
	cp := *m
	cp.RemoteURLs = append([]string(nil), m.RemoteURLs...)
	cp.Containers = append([]C2Container(nil), m.Containers...)
	cp.Components = make([]C3Component, len(m.Components))
	for i, c3 := range m.Components {
		c3.Packages = append([]string(nil), c3.Packages...)
		c3.Specs = append([]string(nil), c3.Specs...)
		c3.AllowedImports = append([]string(nil), c3.AllowedImports...)
		cp.Components[i] = c3
	}
	cp.Exposes = append([]ContractExpose(nil), m.Exposes...)
	cp.DependsOn = append([]ContractPin(nil), m.DependsOn...)
	normalizeManifest(&cp)
	sort.Slice(cp.Containers, func(i, j int) bool { return cp.Containers[i].ID < cp.Containers[j].ID })
	sort.Slice(cp.Components, func(i, j int) bool { return cp.Components[i].ID < cp.Components[j].ID })
	sort.Slice(cp.Exposes, func(i, j int) bool { return cp.Exposes[i].Slug < cp.Exposes[j].Slug })
	sort.Slice(cp.DependsOn, func(i, j int) bool {
		if cp.DependsOn[i].ProviderRepoID != cp.DependsOn[j].ProviderRepoID {
			return cp.DependsOn[i].ProviderRepoID < cp.DependsOn[j].ProviderRepoID
		}
		return cp.DependsOn[i].ContractSlug < cp.DependsOn[j].ContractSlug
	})
	raw, err := json.Marshal(cp)
	if err != nil {
		return "", fmt.Errorf("marshal canonical architecture: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// AllDependencies возвращает объединенный дедуплицированный список всех C2-зависимостей манифеста.
func (m *ArchitectureManifest) AllDependencies() []ContractPin {
	if m == nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []ContractPin
	add := func(list []ContractPin) {
		for _, d := range list {
			prov := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
			slug := strings.TrimSpace(d.ContractSlug)
			if prov == "" || slug == "" {
				continue
			}
			key := prov + "\x00" + slug
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, ContractPin{
				ProviderRepoID: prov,
				ContractSlug:   slug,
				PinnedSHA256:   strings.TrimSpace(d.PinnedSHA256),
			})
		}
	}
	add(m.DependsOn)
	for _, c2 := range m.Containers {
		add(c2.DependsOn)
	}
	return out
}

// GenerateArchitectureManifest создает стартовый манифест openspec/architecture.yaml из метаданных Git и пакетов Go.
func GenerateArchitectureManifest(ctx context.Context, repoRoot string) (*ArchitectureManifest, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	remoteURL := detectGitOrigin(ctx, absRoot)
	repoID := NormalizeRemoteURL(remoteURL)
	if repoID == "" {
		repoID = strings.ToLower(filepath.Base(absRoot))
	}
	defaultBranch := detectDefaultBranch(ctx, absRoot)
	stack := detectRepoStack(absRoot)
	kind := "service"
	switch stack {
	case "docs":
		kind = "docs"
	case "infra":
		kind = "infra"
	case "ts":
		kind = "web"
	case "python":
		kind = "dag"
	}

	m := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        repoID,
		DisplayName:   filepath.Base(absRoot),
		Kind:          kind,
		Stack:         stack,
		DefaultBranch: defaultBranch,
	}
	if remoteURL != "" {
		m.RemoteURLs = []string{NormalizeRemoteURL(remoteURL)}
	}

	if stack == "go" {
		pkgs, modPath, err := loadGoPackages(ctx, absRoot, false, "./...")
		if err == nil && modPath != "" {
			byGroup := make(map[string][]string)
			for _, p := range pkgs {
				rel := strings.TrimPrefix(p.ImportPath, modPath+"/")
				if rel == p.ImportPath {
					rel = "."
				}
				parts := strings.Split(rel, "/")
				group := parts[0]
				if len(parts) >= 2 && (parts[0] == "internal" || parts[0] == "cmd") {
					group = parts[0] + "-" + parts[1]
				}
				byGroup[group] = append(byGroup[group], rel)
			}
			groups := make([]string, 0, len(byGroup))
			for g := range byGroup {
				groups = append(groups, g)
			}
			sort.Strings(groups)
			for _, g := range groups {
				sort.Strings(byGroup[g])
				m.Components = append(m.Components, C3Component{
					ID:       g,
					Packages: byGroup[g],
				})
			}
		}
	}
	normalizeManifest(m)
	return m, nil
}

// MarshalArchitectureYAML сериализует манифест в аккуратный YAML.
func MarshalArchitectureYAML(m *ArchitectureManifest) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	_ = enc.Close()
	return buf.Bytes(), nil
}

func detectGitOrigin(ctx context.Context, dir string) string {
	cmd := exec.CommandContext(ctx, "git", "remote", "get-url", "origin")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func detectDefaultBranch(ctx context.Context, dir string) string {
	if cfg, err := LoadConfig(dir); err == nil && cfg != nil && cfg.BaseBranch != "" {
		return cfg.BaseBranch
	}
	cmd := exec.CommandContext(ctx, "git", "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		s := strings.TrimSpace(string(out))
		s = strings.TrimPrefix(s, "origin/")
		if s != "" {
			return s
		}
	}
	for _, candidate := range []string{"develop", "main", "master"} {
		c := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--quiet", candidate)
		c.Dir = dir
		if err := c.Run(); err == nil {
			return candidate
		}
	}
	cmd = exec.CommandContext(ctx, "git", "rev-parse", "--abbrev-ref", "HEAD")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" && s != "HEAD" {
			return s
		}
	}
	return "main"
}

func detectRepoStack(dir string) string {
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	switch {
	case exists("go.mod"):
		return "go"
	case exists("pom.xml") || exists("build.gradle") || exists("build.gradle.kts"):
		return "jvm"
	case exists("package.json"):
		return "ts"
	case exists("pyproject.toml") || exists("requirements.txt"):
		return "python"
	case exists("Cargo.toml"):
		return "rust"
	case exists("Chart.yaml") || exists("values.yaml"):
		return "infra"
	default:
		return "docs"
	}
}
