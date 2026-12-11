package ctxclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/security"
	gitsource "github.com/sdd-harness/sdd-harness/internal/sources/git"
)

// InitStepStatus описывает результат выполнения отдельного шага ctx init.
type InitStepStatus string

const (
	InitStepCreated   InitStepStatus = "created"
	InitStepUpdated   InitStepStatus = "updated"
	InitStepUnchanged InitStepStatus = "unchanged"
	InitStepSkipped   InitStepStatus = "skipped"
	InitStepPlanned   InitStepStatus = "planned"
)

// InitStepResult отражает итог одного шага единого онбординга ctx init.
type InitStepResult struct {
	Name   string         `json:"name"`
	Status InitStepStatus `json:"status"`
	Path   string         `json:"path,omitempty"`
	Detail string         `json:"detail,omitempty"`
}

// InitRepoOptions задает параметры единого идемпотентного онбординга репозитория (ctx init).
type InitRepoOptions struct {
	RepoDir       string
	BaseBranch    string
	Language      string
	WithArch      bool
	SkipArch      bool
	SkipGitignore bool
	LocalOnly     bool
	Force         bool
	DryRun        bool
	Register      bool
	SourceName    string
	Allowlist     []string
	SyncNow       bool
	Client        *Client
}

// InitRepoResult описывает итоги онбординга репозитория и post-init аудита.
type InitRepoResult struct {
	RepoRoot           string                   `json:"repo_root"`
	BaseBranch         string                   `json:"base_branch,omitempty"`
	Language           string                   `json:"language,omitempty"`
	DryRun             bool                     `json:"dry_run,omitempty"`
	OpenSpecConfigPath string                   `json:"openspec_config_path,omitempty"`
	AgyHooksPath       string                   `json:"agy_hooks_path"`
	CodexHooksPath     string                   `json:"codex_hooks_path"`
	ExcludePath        string                   `json:"exclude_path,omitempty"`
	ArchPath           string                   `json:"arch_path,omitempty"`
	GitignorePath      string                   `json:"gitignore_path,omitempty"`
	AgentsMDPath       string                   `json:"agents_md_path,omitempty"`
	Steps              []InitStepResult         `json:"steps"`
	IndexPreview       *gitsource.DryRunReport  `json:"index_preview,omitempty"`
	SourceRegistered   bool                     `json:"source_registered,omitempty"`
	SourceID           string                   `json:"source_id,omitempty"`
	SourceName         string                   `json:"source_name,omitempty"`
	DiscoveryState     *openspec.DiscoveryState `json:"discovery_state,omitempty"`
	Brownfield         *BrownfieldReport        `json:"brownfield,omitempty"`
}

// InitRepoHooks выполняет единый, универсальный и идемпотентный онбординг любого Git-репозитория.
func InitRepoHooks(ctx context.Context, opts InitRepoOptions) (*InitRepoResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dir := strings.TrimSpace(opts.RepoDir)
	if dir == "" {
		dir = "."
	}

	// 0. Валидация языка спецификаций до любых операций на диске.
	lang, err := openspec.NormalizeLanguage(opts.Language)
	if err != nil {
		return nil, err
	}

	// 1. Проверка корня Git-репозитория.
	repoRoot, err := resolveGitRepoRoot(ctx, dir)
	if err != nil {
		return nil, err
	}

	// 2. Детерминированное определение базовой ветки.
	baseBranch, err := resolveInitBaseBranch(ctx, repoRoot, opts.BaseBranch)
	if err != nil {
		return nil, err
	}

	sourceName := strings.TrimSpace(opts.SourceName)
	if sourceName == "" {
		sourceName = filepath.Base(repoRoot)
	}

	res := &InitRepoResult{
		RepoRoot:       repoRoot,
		BaseBranch:     baseBranch,
		Language:       lang,
		DryRun:         opts.DryRun,
		AgyHooksPath:   filepath.Join(repoRoot, ".agents", "hooks.json"),
		CodexHooksPath: filepath.Join(repoRoot, ".codex", "hooks.json"),
		Steps:          make([]InitStepResult, 0, 8),
	}

	// 3. Bootstrap OpenSpec (openspec/config.yaml + specs/ + changes/).
	openSpecStep, cfgPath, err := runInitOpenSpecStep(repoRoot, baseBranch, lang, opts.Force, opts.DryRun)
	if err != nil {
		return nil, err
	}
	res.OpenSpecConfigPath = cfgPath
	if res.Language == "" {
		if cfg, cfgErr := openspec.LoadConfig(repoRoot); cfgErr == nil && cfg != nil {
			res.Language = cfg.Language
		}
	}
	res.Steps = append(res.Steps, openSpecStep)

	// 4. Манифест архитектуры C4 (openspec/architecture.yaml).
	archStep, archPath, err := runInitArchStep(ctx, repoRoot, opts.SkipArch, opts.Force, opts.DryRun)
	if err != nil {
		return nil, err
	}
	res.ArchPath = archPath
	res.Steps = append(res.Steps, archStep)

	// 5. Переносимые хуки агентов (.agents/hooks.json, .codex/hooks.json).
	hooksStep, excludePath, err := runInitHooksStep(repoRoot, opts.LocalOnly, opts.DryRun)
	if err != nil {
		return nil, err
	}
	res.ExcludePath = excludePath
	res.Steps = append(res.Steps, hooksStep)

	// 6. Гигиена .gitignore (.env и .worktrees/).
	giStep, giPath, giExcludePath, err := runInitGitignoreStep(repoRoot, opts.SkipGitignore, opts.LocalOnly, opts.DryRun)
	if err != nil {
		return nil, err
	}
	res.GitignorePath = giPath
	if res.ExcludePath == "" && giExcludePath != "" {
		res.ExcludePath = giExcludePath
	}
	res.Steps = append(res.Steps, giStep)

	// 6b. Идемпотентный bootstrap AGENTS.md с инструкцией старта интерактивной сессии.
	agentsStep, agentsPath, err := runInitAgentsMDStep(repoRoot, opts.DryRun)
	if err != nil {
		return nil, err
	}
	res.AgentsMDPath = agentsPath
	res.Steps = append(res.Steps, agentsStep)

	// 7. Read-only предпросмотр индексации, секретов и PII (gitsource.DryRun).
	previewStep, previewRep, err := runInitIndexPreviewStep(ctx, repoRoot, sourceName, opts.Allowlist)
	if err != nil {
		return nil, err
	}
	res.IndexPreview = previewRep
	res.Steps = append(res.Steps, previewStep)

	// 8. Опциональная регистрация в CTX Hub (--register).
	regStep, err := runInitRegisterStep(ctx, opts, repoRoot, sourceName, baseBranch, res)
	if err != nil {
		return nil, err
	}
	res.Steps = append(res.Steps, regStep)

	// 9. Post-init discovery state и brownfield pre-flight аудит.
	if st, stErr := openspec.InspectDiscoveryState(repoRoot); stErr == nil {
		res.DiscoveryState = st
	}
	res.Brownfield = RunBrownfieldDoctor(ctx, BrownfieldDoctorOptions{Dir: repoRoot})

	return res, nil
}

func resolveGitRepoRoot(ctx context.Context, dir string) (string, error) {
	gitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(gitCtx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("каталог %q не является валидным Git-репозиторием: %s", dir, strings.TrimSpace(stderr.String()))
	}
	root := strings.TrimSpace(stdout.String())
	if root == "" {
		return "", fmt.Errorf("не удалось определить корень Git-репозитория для %q", dir)
	}
	if abs, err := filepath.Abs(root); err == nil {
		return abs, nil
	}
	return root, nil
}

func resolveInitBaseBranch(ctx context.Context, repoRoot, explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		ref, err := ResolveBaseBranch(ctx, repoRoot, explicit)
		if err != nil {
			return "", err
		}
		return strings.TrimPrefix(strings.TrimSpace(ref), "origin/"), nil
	}
	if ref, err := ResolveBaseBranch(ctx, repoRoot, ""); err == nil && strings.TrimSpace(ref) != "" {
		return strings.TrimPrefix(strings.TrimSpace(ref), "origin/"), nil
	}
	if out, _, err := runGit(ctx, repoRoot, "symbolic-ref", "--short", "HEAD"); err == nil {
		if branch := strings.TrimSpace(out); branch != "" {
			return branch, nil
		}
	}
	return "main", nil
}

func runInitOpenSpecStep(repoRoot, baseBranch, lang string, force, dryRun bool) (InitStepResult, string, error) {
	cfgPath := filepath.Join(repoRoot, "openspec", "config.yaml")
	specsDir := filepath.Join(repoRoot, "openspec", "specs")
	changesDir := filepath.Join(repoRoot, "openspec", "changes")

	desired := fmt.Sprintf("schema: spec-driven\nbase_branch: %s\n", baseBranch)
	detail := "base_branch=" + baseBranch
	if lang != "" {
		desired = fmt.Sprintf("schema: spec-driven\nlanguage: %s\nbase_branch: %s\n", lang, baseBranch)
		detail += ", language=" + lang
	}
	existingRaw, statErr := os.ReadFile(cfgPath)
	exists := statErr == nil

	if exists && !force {
		// Убеждаемся, что каталоги specs/ и changes/ существуют (не в dry-run).
		if !dryRun {
			_ = os.MkdirAll(specsDir, 0o755)
			_ = os.MkdirAll(changesDir, 0o755)
		}
		if lang != "" {
			cfg, cfgErr := openspec.LoadConfig(repoRoot)
			if cfgErr == nil && cfg != nil && cfg.Language == lang {
				return InitStepResult{
					Name:   "openspec_config",
					Status: InitStepUnchanged,
					Path:   cfgPath,
					Detail: "language=" + lang + " (существующий openspec/config.yaml сохранен)",
				}, cfgPath, nil
			}
			if dryRun {
				return InitStepResult{
					Name:   "openspec_config",
					Status: InitStepPlanned,
					Path:   cfgPath,
					Detail: "обновить language=" + lang,
				}, cfgPath, nil
			}
			if err := openspec.SetConfigLanguage(repoRoot, lang); err != nil {
				return InitStepResult{}, "", fmt.Errorf("обновление language в %s: %w", cfgPath, err)
			}
			return InitStepResult{
				Name:   "openspec_config",
				Status: InitStepUpdated,
				Path:   cfgPath,
				Detail: "обновлен language=" + lang,
			}, cfgPath, nil
		}
		return InitStepResult{
			Name:   "openspec_config",
			Status: InitStepUnchanged,
			Path:   cfgPath,
			Detail: "существующий openspec/config.yaml сохранен",
		}, cfgPath, nil
	}

	if exists && string(existingRaw) == desired {
		return InitStepResult{
			Name:   "openspec_config",
			Status: InitStepUnchanged,
			Path:   cfgPath,
		}, cfgPath, nil
	}

	if dryRun {
		return InitStepResult{
			Name:   "openspec_config",
			Status: InitStepPlanned,
			Path:   cfgPath,
			Detail: detail,
		}, cfgPath, nil
	}

	for _, d := range []string{filepath.Dir(cfgPath), specsDir, changesDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return InitStepResult{}, "", fmt.Errorf("создание каталога %s: %w", d, err)
		}
	}
	if err := os.WriteFile(cfgPath, []byte(desired), 0o644); err != nil {
		return InitStepResult{}, "", fmt.Errorf("запись %s: %w", cfgPath, err)
	}
	status := InitStepCreated
	if exists {
		status = InitStepUpdated
	}
	return InitStepResult{
		Name:   "openspec_config",
		Status: status,
		Path:   cfgPath,
		Detail: detail,
	}, cfgPath, nil
}

func runInitArchStep(ctx context.Context, repoRoot string, skipArch, force, dryRun bool) (InitStepResult, string, error) {
	if skipArch {
		return InitStepResult{
			Name:   "architecture_c4",
			Status: InitStepSkipped,
			Detail: "отключено флагом --no-arch",
		}, "", nil
	}
	archFull := filepath.Join(repoRoot, openspec.ArchitectureManifestRelPath)
	_, statErr := os.Stat(archFull)
	exists := statErr == nil
	if exists && !force {
		return InitStepResult{
			Name:   "architecture_c4",
			Status: InitStepUnchanged,
			Path:   archFull,
			Detail: "существующий openspec/architecture.yaml сохранен",
		}, archFull, nil
	}
	if dryRun {
		return InitStepResult{
			Name:   "architecture_c4",
			Status: InitStepPlanned,
			Path:   archFull,
		}, archFull, nil
	}

	m, err := openspec.GenerateArchitectureManifest(ctx, repoRoot)
	if err != nil {
		return InitStepResult{}, "", fmt.Errorf("генерация openspec/architecture.yaml: %w", err)
	}
	raw, err := openspec.MarshalArchitectureYAML(m)
	if err != nil {
		return InitStepResult{}, "", fmt.Errorf("сериализация openspec/architecture.yaml: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(archFull), 0o755); err != nil {
		return InitStepResult{}, "", err
	}
	if err := os.WriteFile(archFull, raw, 0o644); err != nil {
		return InitStepResult{}, "", fmt.Errorf("запись %s: %w", archFull, err)
	}
	status := InitStepCreated
	if exists {
		status = InitStepUpdated
	}
	return InitStepResult{
		Name:   "architecture_c4",
		Status: status,
		Path:   archFull,
	}, archFull, nil
}

func agyFlatHookEntry(command string, timeout int) map[string]any {
	return map[string]any{
		"type":    "command",
		"command": command,
		"timeout": timeout,
	}
}

func agyGroupedHookEntry(matcher, command string, timeout int) map[string]any {
	return map[string]any{
		"matcher": matcher,
		"hooks":   []map[string]any{agyFlatHookEntry(command, timeout)},
	}
}

// buildAgyHooksConfig формирует конфигурацию .agents/hooks.json по официальной
// спецификации Antigravity CLI: Grouped-формат (matcher + hooks) для PreToolUse и
// PostToolUse, и Flat-формат (без matcher/hooks) для SessionStart, PreInvocation и Stop.
func buildAgyHooksConfig(cmdForEvent func(event string) string) map[string]any {
	return map[string]any{
		"sdd-harness": map[string]any{
			"enabled":       true,
			"SessionStart":  []map[string]any{agyFlatHookEntry(cmdForEvent("session_start"), 15)},
			"PreInvocation": []map[string]any{agyFlatHookEntry(cmdForEvent("before_turn"), 15)},
			"PreToolUse":    []map[string]any{agyGroupedHookEntry("*", cmdForEvent("pre_tool"), 15)},
			"PostToolUse":   []map[string]any{agyGroupedHookEntry("*", cmdForEvent("post_tool"), 15)},
			"Stop":          []map[string]any{agyFlatHookEntry(cmdForEvent("stop"), 120)},
		},
	}
}

func runInitHooksStep(repoRoot string, localOnly, dryRun bool) (InitStepResult, string, error) {
	agyPath := filepath.Join(repoRoot, ".agents", "hooks.json")
	codexPath := filepath.Join(repoRoot, ".codex", "hooks.json")

	agyDoc := buildAgyHooksConfig(func(event string) string {
		return "ctx hook --agent=agy --event=" + event
	})

	codexHookEntry := func(event string, timeout int) map[string]any {
		return map[string]any{
			"matcher": "*",
			"hooks": []map[string]any{{
				"type":    "command",
				"command": "ctx hook --agent=codex --event=" + event,
				"timeout": timeout,
			}},
		}
	}
	codexDoc := map[string]any{
		"hooks": map[string]any{
			"SessionStart":     []any{codexHookEntry("session_start", 15)},
			"UserPromptSubmit": []any{codexHookEntry("before_turn", 15)},
			"PreToolUse":       []any{codexHookEntry("pre_tool", 15)},
			"PostToolUse":      []any{codexHookEntry("post_tool", 15)},
			"Stop":             []any{codexHookEntry("stop", 120)},
		},
	}

	agyRaw, err := marshalPrettyJSON(agyDoc)
	if err != nil {
		return InitStepResult{}, "", err
	}
	codexRaw, err := marshalPrettyJSON(codexDoc)
	if err != nil {
		return InitStepResult{}, "", err
	}

	agyExisting, agyErr := os.ReadFile(agyPath)
	codexExisting, codexErr := os.ReadFile(codexPath)
	agySame := agyErr == nil && bytes.Equal(agyExisting, agyRaw)
	codexSame := codexErr == nil && bytes.Equal(codexExisting, codexRaw)

	var excludePath string
	if agySame && codexSame {
		if localOnly && !dryRun {
			if exPath, exErr := ensureGitInfoExclude(repoRoot, []string{".agents/hooks.json", ".codex/hooks.json"}); exErr == nil {
				excludePath = exPath
			}
		}
		return InitStepResult{
			Name:   "agent_hooks",
			Status: InitStepUnchanged,
			Path:   agyPath,
		}, excludePath, nil
	}

	if dryRun {
		return InitStepResult{
			Name:   "agent_hooks",
			Status: InitStepPlanned,
			Path:   agyPath,
			Detail: ".agents/hooks.json, .codex/hooks.json",
		}, "", nil
	}

	if !agySame {
		if err := os.MkdirAll(filepath.Dir(agyPath), 0o755); err != nil {
			return InitStepResult{}, "", err
		}
		if err := os.WriteFile(agyPath, agyRaw, 0o644); err != nil {
			return InitStepResult{}, "", fmt.Errorf("запись %s: %w", agyPath, err)
		}
	}
	if !codexSame {
		if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
			return InitStepResult{}, "", err
		}
		if err := os.WriteFile(codexPath, codexRaw, 0o644); err != nil {
			return InitStepResult{}, "", fmt.Errorf("запись %s: %w", codexPath, err)
		}
	}
	if localOnly {
		if exPath, exErr := ensureGitInfoExclude(repoRoot, []string{".agents/hooks.json", ".codex/hooks.json"}); exErr == nil {
			excludePath = exPath
		}
	}

	status := InitStepCreated
	if agyErr == nil || codexErr == nil {
		status = InitStepUpdated
	}
	return InitStepResult{
		Name:   "agent_hooks",
		Status: status,
		Path:   agyPath,
		Detail: ".agents/hooks.json, .codex/hooks.json",
	}, excludePath, nil
}

func marshalPrettyJSON(doc any) ([]byte, error) {
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func runInitGitignoreStep(repoRoot string, skipGitignore, localOnly, dryRun bool) (InitStepResult, string, string, error) {
	if skipGitignore {
		return InitStepResult{
			Name:   "gitignore_hygiene",
			Status: InitStepSkipped,
			Detail: "отключено флагом --no-gitignore",
		}, "", "", nil
	}
	if localOnly {
		if dryRun {
			return InitStepResult{
				Name:   "gitignore_hygiene",
				Status: InitStepPlanned,
				Detail: ".worktrees/ -> .git/info/exclude",
			}, "", "", nil
		}
		exPath, err := ensureGitInfoExclude(repoRoot, []string{".worktrees/"})
		if err != nil {
			return InitStepResult{}, "", "", fmt.Errorf("обновление .git/info/exclude: %w", err)
		}
		return InitStepResult{
			Name:   "gitignore_hygiene",
			Status: InitStepUpdated,
			Path:   exPath,
			Detail: ".worktrees/ добавлено в .git/info/exclude (локальный режим)",
		}, "", exPath, nil
	}

	giPath := filepath.Join(repoRoot, ".gitignore")
	raw, err := os.ReadFile(giPath)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return InitStepResult{}, "", "", fmt.Errorf("чтение %s: %w", giPath, err)
	}

	hasEnv := false
	hasWorktrees := false
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			continue
		}
		norm := strings.TrimPrefix(trimmed, "/")
		if norm == ".env" || norm == ".env*" || norm == ".env.*" || norm == "*.env" {
			hasEnv = true
		}
		if norm == ".worktrees" || norm == ".worktrees/" || norm == ".worktrees/*" {
			hasWorktrees = true
		}
	}

	var missing []string
	if !hasEnv {
		missing = append(missing, ".env")
	}
	if !hasWorktrees {
		missing = append(missing, ".worktrees/")
	}
	if len(missing) == 0 {
		return InitStepResult{
			Name:   "gitignore_hygiene",
			Status: InitStepUnchanged,
			Path:   giPath,
		}, giPath, "", nil
	}
	if dryRun {
		return InitStepResult{
			Name:   "gitignore_hygiene",
			Status: InitStepPlanned,
			Path:   giPath,
			Detail: "добавить: " + strings.Join(missing, ", "),
		}, giPath, "", nil
	}

	var b strings.Builder
	existing := strings.TrimRight(string(raw), "\n")
	if existing != "" {
		b.WriteString(existing)
		b.WriteString("\n")
	}
	for _, entry := range missing {
		b.WriteString(entry)
		b.WriteString("\n")
	}
	if err := os.WriteFile(giPath, []byte(b.String()), 0o644); err != nil {
		return InitStepResult{}, "", "", fmt.Errorf("запись %s: %w", giPath, err)
	}
	status := InitStepCreated
	if exists {
		status = InitStepUpdated
	}
	return InitStepResult{
		Name:   "gitignore_hygiene",
		Status: status,
		Path:   giPath,
		Detail: "добавлены правила: " + strings.Join(missing, ", "),
	}, giPath, "", nil
}

const agentsMDBootstrapBlock = "## Старт интерактивной сессии\n\n" +
	"На первом интерактивном ходе в этом репозитории или его worktree прочитайте скилл `ctx` (`SKILL.md`) и выполните его процедуру read-only брифинга перед тем, как переходить к запросу пользователя. Не ждите отдельного запроса статуса.\n"

func runInitAgentsMDStep(repoRoot string, dryRun bool) (InitStepResult, string, error) {
	agentsPath := filepath.Join(repoRoot, "AGENTS.md")
	raw, err := os.ReadFile(agentsPath)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return InitStepResult{}, "", fmt.Errorf("чтение %s: %w", agentsPath, err)
	}

	existing := string(raw)
	if exists && (strings.Contains(existing, "skills/ctx/SKILL.md") ||
		strings.Contains(existing, "скилл `ctx` (`SKILL.md`)") ||
		strings.Contains(existing, "## Старт интерактивной сессии")) {
		return InitStepResult{
			Name:   "agents_md_bootstrap",
			Status: InitStepUnchanged,
			Path:   agentsPath,
			Detail: "AGENTS.md уже содержит инструкцию старта сессии",
		}, agentsPath, nil
	}

	if dryRun {
		detail := "создать AGENTS.md с инструкцией старта сессии"
		if exists {
			detail = "добавить инструкцию старта сессии в начало AGENTS.md"
		}
		return InitStepResult{
			Name:   "agents_md_bootstrap",
			Status: InitStepPlanned,
			Path:   agentsPath,
			Detail: detail,
		}, agentsPath, nil
	}

	var nextContent string
	trimmed := strings.TrimLeft(existing, "\n")
	if trimmed == "" {
		nextContent = agentsMDBootstrapBlock
	} else {
		nextContent = agentsMDBootstrapBlock + "\n" + trimmed
	}

	if err := os.WriteFile(agentsPath, []byte(nextContent), 0o644); err != nil {
		return InitStepResult{}, "", fmt.Errorf("запись %s: %w", agentsPath, err)
	}

	status := InitStepCreated
	detail := "создан AGENTS.md с инструкцией старта сессии"
	if exists {
		status = InitStepUpdated
		detail = "инструкция старта сессии добавлена в начало AGENTS.md"
	}
	return InitStepResult{
		Name:   "agents_md_bootstrap",
		Status: status,
		Path:   agentsPath,
		Detail: detail,
	}, agentsPath, nil
}

func runInitIndexPreviewStep(ctx context.Context, repoRoot, sourceName string, allowlist []string) (InitStepResult, *gitsource.DryRunReport, error) {
	if _, _, err := runGit(ctx, repoRoot, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		//nolint:nilerr // unborn HEAD means repository has no commits yet, skip index preview
		return InitStepResult{
			Name:   "index_preview",
			Status: InitStepSkipped,
			Detail: "репозиторий без коммитов (unborn HEAD)",
		}, nil, nil
	}
	sc, err := security.NewScanner()
	if err != nil {
		return InitStepResult{}, nil, fmt.Errorf("инициализация сканера безопасности: %w", err)
	}
	rep, err := gitsource.DryRun(ctx, sc, gitsource.Config{
		RepoName:  sourceName,
		LocalPath: repoRoot,
		Branch:    "HEAD",
		Allowlist: allowlist,
	})
	if err != nil {
		return InitStepResult{}, nil, fmt.Errorf("предпросмотр индексации: %w", err)
	}
	detail := fmt.Sprintf("md=%d, к индексации=%d, заблокировано секретами=%d, файлов с PII=%d",
		rep.Summary.TotalMarkdown,
		rep.Summary.IncludedCount,
		rep.Summary.BlockedSecretCount,
		rep.Summary.PIIRedactedFilesCount,
	)
	return InitStepResult{
		Name:   "index_preview",
		Status: InitStepUnchanged,
		Detail: detail,
	}, rep, nil
}

func runInitRegisterStep(ctx context.Context, opts InitRepoOptions, repoRoot, sourceName, baseBranch string, res *InitRepoResult) (InitStepResult, error) {
	if !opts.Register {
		return InitStepResult{
			Name:   "hub_register",
			Status: InitStepSkipped,
			Detail: "автономный режим (для регистрации укажите --register)",
		}, nil
	}
	if opts.DryRun {
		return InitStepResult{
			Name:   "hub_register",
			Status: InitStepPlanned,
			Detail: fmt.Sprintf("POST /api/v1/sources (name=%s, branch=%s, sync_now=%v)", sourceName, baseBranch, opts.SyncNow),
		}, nil
	}
	if opts.SyncNow && res.IndexPreview != nil && res.IndexPreview.Summary.BlockedSecretCount > 0 {
		blockedPaths := make([]string, 0, len(res.IndexPreview.BlockedSecrets))
		for _, bf := range res.IndexPreview.BlockedSecrets {
			blockedPaths = append(blockedPaths, bf.Path)
		}
		return InitStepResult{}, fmt.Errorf("fail-closed: обнаружены секреты в файлах (%s); уберите секреты или добавьте пути в .ctxignore перед --register --sync-now", strings.Join(blockedPaths, ", "))
	}
	if opts.Client == nil {
		return InitStepResult{}, errors.New("клиент CTX Hub недоступен для --register")
	}

	cfgMap := map[string]any{
		"local_path": repoRoot,
		"repo_name":  sourceName,
		"branch":     baseBranch,
	}
	if len(opts.Allowlist) > 0 {
		cfgMap["allowlist"] = opts.Allowlist
	}
	enabled := true
	src, err := opts.Client.UpsertSource(ctx, UpsertSourceRequest{
		Name:    sourceName,
		Kind:    "git",
		Config:  cfgMap,
		Enabled: &enabled,
		SyncNow: opts.SyncNow,
	})
	if err != nil {
		return InitStepResult{}, fmt.Errorf("регистрация Git-источника в CTX Hub: %w", err)
	}
	res.SourceRegistered = true
	if _, statErr := os.Stat(filepath.Join(repoRoot, "openspec", "architecture.yaml")); statErr == nil {
		_, _ = SyncRepoManifest(ctx, opts.Client, repoRoot)
	}
	res.SourceID = src.ID
	res.SourceName = src.Name
	return InitStepResult{
		Name:   "hub_register",
		Status: InitStepCreated,
		Detail: fmt.Sprintf("source=%s (id=%s)", src.Name, src.ID),
	}, nil
}
