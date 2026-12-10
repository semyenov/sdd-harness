package ctxclient

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// BrownfieldDoctorOptions задает параметры автономного read-only pre-flight аудита репозитория.
type BrownfieldDoctorOptions struct {
	Dir string
}

// BrownfieldCounts содержит сводку проверок pre-flight аудита по статусам.
type BrownfieldCounts struct {
	OK   int `json:"ok"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
}

// BrownfieldReport содержит итоговый структурированный отчет ctx doctor --brownfield.
type BrownfieldReport struct {
	OK       bool             `json:"ok"`
	RepoRoot string           `json:"repo_root"`
	Counts   BrownfieldCounts `json:"counts"`
	Checks   []DoctorCheck    `json:"checks"`
}

// RunBrownfieldDoctor выполняет 7 независимых read-only проверок готовности brownfield-репозитория к SDD.
// Функция не обращается к CTX Hub, PostgreSQL, OpenViking или ctx daemon и не изменяет файлы в репозитории.
func RunBrownfieldDoctor(ctx context.Context, opts BrownfieldDoctorOptions) *BrownfieldReport {
	if ctx == nil {
		ctx = context.Background()
	}
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = "."
	}
	absDir := dir
	if a, err := filepath.Abs(dir); err == nil {
		absDir = a
	}

	report := &BrownfieldReport{
		OK:       true,
		RepoRoot: absDir,
		Checks:   make([]DoctorCheck, 0, 7),
	}

	// 1. git_repo
	gitCheck, repoRoot := checkBrownfieldGitRepo(ctx, dir)
	if repoRoot != "" {
		report.RepoRoot = repoRoot
	}
	report.Checks = append(report.Checks, gitCheck)

	// 2. openspec_init
	report.Checks = append(report.Checks, checkBrownfieldOpenSpec(report.RepoRoot))

	// 3. architecture_c4
	archCheck, archRep := checkBrownfieldArchitecture(ctx, report.RepoRoot)
	report.Checks = append(report.Checks, archCheck)

	// 4. agents_md
	report.Checks = append(report.Checks, checkBrownfieldAgentsMD(report.RepoRoot, archRep))

	// 5. agent_hooks
	report.Checks = append(report.Checks, checkBrownfieldHooks(report.RepoRoot))

	// 6. build_test_tooling
	report.Checks = append(report.Checks, checkBrownfieldBuildTooling(report.RepoRoot))

	// 7. gitignore_hygiene
	report.Checks = append(report.Checks, checkBrownfieldGitignoreHygiene(report.RepoRoot))

	for _, ch := range report.Checks {
		switch ch.Status {
		case DoctorStatusOK:
			report.Counts.OK++
		case DoctorStatusWarn:
			report.Counts.Warn++
		case DoctorStatusFail:
			report.Counts.Fail++
			report.OK = false
		}
	}
	return report
}

func checkBrownfieldGitRepo(ctx context.Context, dir string) (DoctorCheck, string) {
	gitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cmd := exec.CommandContext(gitCtx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return DoctorCheck{
			Name:    "git_repo",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("каталог %s не является git-репозиторием", dir),
			Hint:    "инициализируйте git-репозиторий (git init) или укажите корректный --dir",
		}, ""
	}
	repoRoot := strings.TrimSpace(stdout.String())
	if repoRoot == "" {
		return DoctorCheck{
			Name:    "git_repo",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("не удалось определить корень git-репозитория для %s", dir),
			Hint:    "проверьте состояние .git или укажите корректный --dir",
		}, ""
	}

	statusCtx, cancelStatus := context.WithTimeout(ctx, 3*time.Second)
	defer cancelStatus()
	statusCmd := exec.CommandContext(statusCtx, "git", "-C", repoRoot, "status", "--porcelain")
	var statusOut bytes.Buffer
	statusCmd.Stdout = &statusOut
	if err := statusCmd.Run(); err != nil {
		return DoctorCheck{
			Name:    "git_repo",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("корень git-репозитория %s, но git status завершился с ошибкой", repoRoot),
			Hint:    "проверьте состояние рабочего дерева через git status",
		}, repoRoot
	}
	if dirty := strings.TrimSpace(statusOut.String()); dirty != "" {
		lines := len(strings.Split(dirty, "\n"))
		return DoctorCheck{
			Name:    "git_repo",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("git-репозиторий %s содержит незакоммиченные изменения (%d)", repoRoot, lines),
			Hint:    "зафиксируйте или уберите локальные изменения перед brownfield discovery",
		}, repoRoot
	}
	return DoctorCheck{
		Name:    "git_repo",
		Status:  DoctorStatusOK,
		Summary: fmt.Sprintf("чистый git-репозиторий (%s)", repoRoot),
	}, repoRoot
}

func checkBrownfieldOpenSpec(repoRoot string) DoctorCheck {
	cfgPath := filepath.Join(repoRoot, "openspec", "config.yaml")
	if info, err := os.Stat(cfgPath); err != nil || info.IsDir() {
		return DoctorCheck{
			Name:    "openspec_init",
			Status:  DoctorStatusFail,
			Summary: "отсутствует openspec/config.yaml",
			Hint:    "инициализируйте openspec/config.yaml или выполните ctx agent discover",
		}
	}
	issues := openspec.ValidateAllActive(repoRoot)
	if len(issues) > 0 {
		return DoctorCheck{
			Name:    "openspec_init",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("обнаружены ошибки валидации OpenSpec (%d): %s", len(issues), issues[0].String()),
			Hint:    "выполните ctx agent spec validate и устраните ошибки в openspec/",
		}
	}

	specsCount := 0
	specsDir := filepath.Join(repoRoot, "openspec", "specs")
	if entries, err := os.ReadDir(specsDir); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			specPath := filepath.Join(specsDir, ent.Name(), "spec.md")
			if info, err := os.Stat(specPath); err == nil && !info.IsDir() {
				specsCount++
			}
		}
	}
	if specsCount == 0 {
		return DoctorCheck{
			Name:    "openspec_init",
			Status:  DoctorStatusWarn,
			Summary: "openspec/config.yaml валиден, но базовые спецификации в openspec/specs/ отсутствуют",
			Hint:    "выполните ctx agent discover для формирования базовых спецификаций",
		}
	}
	return DoctorCheck{
		Name:    "openspec_init",
		Status:  DoctorStatusOK,
		Summary: fmt.Sprintf("openspec/config.yaml валиден, базовых спецификаций: %d", specsCount),
	}
}

func checkBrownfieldArchitecture(ctx context.Context, repoRoot string) (DoctorCheck, *openspec.ArchitectureCheckReport) {
	rep, err := openspec.CheckArchitecture(ctx, repoRoot)
	if err != nil {
		return DoctorCheck{
			Name:    "architecture_c4",
			Status:  DoctorStatusFail,
			Summary: fmt.Sprintf("ошибка проверки C4-архитектуры: %v", err),
			Hint:    "выполните ctx agent arch check --dir . для диагностики",
		}, nil
	}
	if rep == nil || rep.C3Status == openspec.C3StatusMissing {
		return DoctorCheck{
			Name:    "architecture_c4",
			Status:  DoctorStatusWarn,
			Summary: "отсутствует openspec/architecture.yaml",
			Hint:    "создайте openspec/architecture.yaml через ctx agent arch init или ctx agent discover",
		}, rep
	}
	if !rep.ManifestValid || rep.C3Status == openspec.C3StatusFailed || len(rep.Violations) > 0 {
		msg := "манифест или C3-границы содержат нарушения"
		if len(rep.Violations) > 0 {
			msg = fmt.Sprintf("нарушений C4/C3: %d (%s)", len(rep.Violations), rep.Violations[0].Message)
		}
		return DoctorCheck{
			Name:    "architecture_c4",
			Status:  DoctorStatusFail,
			Summary: msg,
			Hint:    "выполните ctx agent arch check --dir . и устраните нарушения",
		}, rep
	}

	nonAgentsWarnings := 0
	for _, w := range rep.Warnings {
		if w.Rule == "agents_md_line_budget" || w.Rule == "agents_md_token_budget" {
			continue
		}
		nonAgentsWarnings++
	}
	if nonAgentsWarnings > 0 {
		return DoctorCheck{
			Name:    "architecture_c4",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("C4 валиден (stack=%s, c3=%s), но есть предупреждения фитнес-функций: %d", rep.Stack, rep.C3Status, nonAgentsWarnings),
			Hint:    "выполните ctx agent arch check --dir . для просмотра предупреждений",
		}, rep
	}
	return DoctorCheck{
		Name:    "architecture_c4",
		Status:  DoctorStatusOK,
		Summary: fmt.Sprintf("openspec/architecture.yaml валиден (stack=%s, c3=%s, packages=%d)", rep.Stack, rep.C3Status, rep.CheckedPackages),
	}, rep
}

func checkBrownfieldAgentsMD(repoRoot string, archRep *openspec.ArchitectureCheckReport) DoctorCheck {
	if archRep != nil && archRep.AgentsMD != nil {
		am := archRep.AgentsMD
		if !am.Present {
			return DoctorCheck{
				Name:    "agents_md",
				Status:  DoctorStatusWarn,
				Summary: "файл AGENTS.md отсутствует",
				Hint:    fmt.Sprintf("создайте компактный AGENTS.md в пределах %d строк / %d токенов", am.MaxLines, am.MaxTokens),
			}
		}
		if !am.WithinBudget {
			return DoctorCheck{
				Name:    "agents_md",
				Status:  DoctorStatusWarn,
				Summary: fmt.Sprintf("AGENTS.md превышает бюджет (%d/%d строк, ~%d/%d токенов)", am.Lines, am.MaxLines, am.EstimatedTokens, am.MaxTokens),
				Hint:    "сократите AGENTS.md, вынеся подробности в openspec/specs/",
			}
		}
		return DoctorCheck{
			Name:    "agents_md",
			Status:  DoctorStatusOK,
			Summary: fmt.Sprintf("AGENTS.md в пределах бюджета (%d/%d строк, ~%d/%d токенов)", am.Lines, am.MaxLines, am.EstimatedTokens, am.MaxTokens),
		}
	}

	maxLines := openspec.DefaultAgentsMDMaxLines
	maxTokens := openspec.DefaultAgentsMDMaxTokens
	agentsPath := filepath.Join(repoRoot, openspec.AgentsMDRelPath)
	raw, err := os.ReadFile(agentsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return DoctorCheck{
				Name:    "agents_md",
				Status:  DoctorStatusWarn,
				Summary: "файл AGENTS.md отсутствует",
				Hint:    fmt.Sprintf("создайте компактный AGENTS.md в пределах %d строк / %d токенов", maxLines, maxTokens),
			}
		}
		return DoctorCheck{
			Name:    "agents_md",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("не удалось прочитать AGENTS.md: %v", err),
			Hint:    "проверьте права доступа к AGENTS.md",
		}
	}
	content := string(raw)
	lines := countTextLines(content)
	tokens := estimateTextTokens(content)
	if lines > maxLines || tokens > maxTokens {
		return DoctorCheck{
			Name:    "agents_md",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("AGENTS.md превышает бюджет (%d/%d строк, ~%d/%d токенов)", lines, maxLines, tokens, maxTokens),
			Hint:    "сократите AGENTS.md, вынеся подробности в openspec/specs/",
		}
	}
	return DoctorCheck{
		Name:    "agents_md",
		Status:  DoctorStatusOK,
		Summary: fmt.Sprintf("AGENTS.md в пределах бюджета (%d/%d строк, ~%d/%d токенов)", lines, maxLines, tokens, maxTokens),
	}
}

func countTextLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func estimateTextTokens(s string) int {
	runes := utf8.RuneCountInString(s)
	if runes == 0 {
		return 0
	}
	return (runes + 3) / 4
}

func checkBrownfieldHooks(repoRoot string) DoctorCheck {
	type hookTarget struct {
		label string
		rel   string
	}
	targets := []hookTarget{
		{label: "agy (.agents/hooks.json)", rel: filepath.Join(".agents", "hooks.json")},
		{label: "codex (.codex/hooks.json)", rel: filepath.Join(".codex", "hooks.json")},
		{label: "pigo (.pi-go/config.json)", rel: filepath.Join(".pi-go", "config.json")},
	}
	var found []string
	for _, t := range targets {
		p := filepath.Join(repoRoot, t.rel)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			found = append(found, t.label)
		}
	}
	if len(found) == 0 {
		return DoctorCheck{
			Name:    "agent_hooks",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("конфигурации хуков (agy/codex/pigo) не найдены в %s", repoRoot),
			Hint:    "выполните ctx go, чтобы настроить локальные хуки агента",
		}
	}
	return DoctorCheck{
		Name:    "agent_hooks",
		Status:  DoctorStatusOK,
		Summary: "найдены конфигурации хуков: " + strings.Join(found, ", "),
	}
}

func checkBrownfieldBuildTooling(repoRoot string) DoctorCheck {
	candidates := []string{
		"Makefile",
		"go.mod",
		"package.json",
		"pyproject.toml",
		"pom.xml",
		"build.gradle",
		"build.gradle.kts",
		"Cargo.toml",
	}
	var found []string
	for _, name := range candidates {
		p := filepath.Join(repoRoot, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			found = append(found, name)
		}
	}
	if len(found) == 0 {
		return DoctorCheck{
			Name:    "build_test_tooling",
			Status:  DoctorStatusWarn,
			Summary: "не обнаружены стандартные манифесты сборки и тестирования",
			Hint:    "добавьте Makefile или стандартный манифест проекта (go.mod, package.json, pyproject.toml и т.д.) для верификации SDD",
		}
	}
	return DoctorCheck{
		Name:    "build_test_tooling",
		Status:  DoctorStatusOK,
		Summary: "обнаружены манифесты сборки/тестов: " + strings.Join(found, ", "),
	}
}

func checkBrownfieldGitignoreHygiene(repoRoot string) DoctorCheck {
	giPath := filepath.Join(repoRoot, ".gitignore")
	raw, err := os.ReadFile(giPath)
	if err != nil {
		if os.IsNotExist(err) {
			return DoctorCheck{
				Name:    "gitignore_hygiene",
				Status:  DoctorStatusWarn,
				Summary: "файл .gitignore отсутствует",
				Hint:    "добавьте .gitignore с правилами для .env и .worktrees/",
			}
		}
		return DoctorCheck{
			Name:    "gitignore_hygiene",
			Status:  DoctorStatusWarn,
			Summary: fmt.Sprintf("не удалось прочитать .gitignore: %v", err),
			Hint:    "проверьте права доступа к .gitignore",
		}
	}

	hasEnv := false
	hasWorktrees := false
	for _, line := range strings.Split(string(raw), "\n") {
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
	if len(missing) > 0 {
		return DoctorCheck{
			Name:    "gitignore_hygiene",
			Status:  DoctorStatusWarn,
			Summary: "в .gitignore отсутствуют рекомендуемые правила: " + strings.Join(missing, ", "),
			Hint:    "добавьте " + strings.Join(missing, " и ") + " в .gitignore",
		}
	}
	return DoctorCheck{
		Name:    "gitignore_hygiene",
		Status:  DoctorStatusOK,
		Summary: ".gitignore покрывает .env и .worktrees/",
	}
}
