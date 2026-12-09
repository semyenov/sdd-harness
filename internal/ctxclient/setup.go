package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	sddharness "github.com/sdd-harness/sdd-harness"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// SetupOptions задает параметры автономной настройки рабочей станции разработчика (ctx setup).
type SetupOptions struct {
	HomeDir       string // По умолчанию os.UserHomeDir()
	GOOS          string // По умолчанию runtime.GOOS
	CtxBin        string // Путь к бинарнику ctx (по умолчанию ~/.local/bin/ctx или os.Executable())
	URL           string // Базовый URL ctx-serve
	Token         string // Персональный токен (сохраняется в credentials.json 0600, не в plist/unit)
	ProfileName   string // Имя профиля авторизации (по умолчанию "default")
	SkipDaemonSvc bool   // Не создавать LaunchAgent / systemd unit
	Force         bool   // Перезаписывать симлинки skills управляемыми файлами
}

// SetupResult отражает итоги настройки рабочей станции.
type SetupResult struct {
	SkillSHA256    string   `json:"skill_sha256"`
	SkillDirs      []string `json:"skill_dirs"`
	CodexRulesPath string   `json:"codex_rules_path"`
	AgyMCPPath     string   `json:"agy_mcp_path,omitempty"`
	CodexMCPPath   string   `json:"codex_mcp_path,omitempty"`
	ServicePath    string   `json:"service_path,omitempty"`
	ProfileSaved   bool     `json:"profile_saved"`
	ConfigSaved    bool     `json:"config_saved"`
}

// InstallEmbeddedSkills распаковывает единый встроенный навык ctx (embed_skills.go)
// в каталоги навыков agy (~/.gemini/config/skills/ctx), codex (~/.codex/skills/ctx) и pi-go (~/.pi-go/skills/ctx),
// очищает устаревшие skills/sdd-harness и sdd-harness.rules, и записывает ~/.codex/rules/ctx.rules.
func InstallEmbeddedSkills(homeDir string, force bool) (string, []string, string, error) {
	if strings.TrimSpace(homeDir) == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", nil, "", fmt.Errorf("определение HOME: %w", err)
		}
		homeDir = h
	}
	sub, err := sddharness.EmbeddedSkillFS()
	if err != nil {
		return "", nil, "", fmt.Errorf("чтение встроенного навыка: %w", err)
	}
	skillSHA, err := sddharness.EmbeddedSkillSHA256()
	if err != nil {
		return "", nil, "", fmt.Errorf("вычисление SHA-256 навыка: %w", err)
	}

	targets := []string{
		filepath.Join(homeDir, ".gemini", "config", "skills", "ctx"),
		filepath.Join(homeDir, ".codex", "skills", "ctx"),
		filepath.Join(homeDir, ".pi-go", "skills", "ctx"),
	}
	legacyTargets := []string{
		filepath.Join(homeDir, ".gemini", "config", "skills", "sdd-harness"),
		filepath.Join(homeDir, ".codex", "skills", "sdd-harness"),
		filepath.Join(homeDir, ".pi-go", "skills", "sdd-harness"),
	}
	for _, old := range legacyTargets {
		_ = os.RemoveAll(old)
	}
	entries, err := fs.ReadDir(sub, ".")
	if err != nil {
		return "", nil, "", err
	}
	for _, dst := range targets {
		if info, lErr := os.Lstat(dst); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
			if !force {
				// Сохраняем существующий dev-симлинк, если не передан --force.
				continue
			}
			if err := os.Remove(dst); err != nil {
				return "", nil, "", fmt.Errorf("удаление симлинка %s: %w", dst, err)
			}
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return "", nil, "", fmt.Errorf("создание %s: %w", dst, err)
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			raw, err := fs.ReadFile(sub, e.Name())
			if err != nil {
				return "", nil, "", err
			}
			if err := os.WriteFile(filepath.Join(dst, e.Name()), raw, 0o644); err != nil {
				return "", nil, "", fmt.Errorf("запись %s: %w", filepath.Join(dst, e.Name()), err)
			}
		}
		_ = os.WriteFile(filepath.Join(dst, ".sdd-skill-sha256"), []byte(skillSHA+"\n"), 0o644)
	}

	rulesPath := filepath.Join(homeDir, ".codex", "rules", "ctx.rules")
	if err := os.MkdirAll(filepath.Dir(rulesPath), 0o755); err != nil {
		return "", nil, "", err
	}
	_ = os.Remove(filepath.Join(homeDir, ".codex", "rules", "sdd-harness.rules"))
	rulesContent := strings.Join([]string{
		"# Managed by ctx setup: allow non-interactive ctx agent commands without confirmation",
		`prefix_rule(pattern=["ctx", "agent"], decision="allow")`,
		`prefix_rule(pattern=["./bin/ctx", "agent"], decision="allow")`,
		`prefix_rule(pattern=["/usr/local/bin/ctx", "agent"], decision="allow")`,
		fmt.Sprintf(`prefix_rule(pattern=["%s/.local/bin/ctx", "agent"], decision="allow")`, homeDir),
		"",
	}, "\n")
	if err := os.WriteFile(rulesPath, []byte(rulesContent), 0o644); err != nil {
		return "", nil, "", fmt.Errorf("запись %s: %w", rulesPath, err)
	}
	return skillSHA, targets, rulesPath, nil
}

// SetupWorkstation настраивает рабочую станцию разработчика: профиль, embedded skills,
// правила Codex и пользовательский сервис автозапуска `ctx daemon run` (macOS LaunchAgent / Linux systemd).
func SetupWorkstation(_ context.Context, opts SetupOptions) (*SetupResult, error) {
	homeDir := strings.TrimSpace(opts.HomeDir)
	if homeDir == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("определение HOME: %w", err)
		}
		homeDir = h
	}
	goos := strings.TrimSpace(opts.GOOS)
	if goos == "" {
		goos = runtime.GOOS
	}
	ctxBin := strings.TrimSpace(opts.CtxBin)
	if ctxBin == "" {
		candidate := filepath.Join(homeDir, ".local", "bin", "ctx")
		if _, err := os.Stat(candidate); err == nil {
			ctxBin = candidate
		} else if exe, err := os.Executable(); err == nil {
			ctxBin = exe
		} else {
			ctxBin = candidate
		}
	}

	res := &SetupResult{}
	skillSHA, skillDirs, rulesPath, err := InstallEmbeddedSkills(homeDir, opts.Force)
	if err != nil {
		return nil, err
	}
	res.SkillSHA256 = skillSHA
	res.SkillDirs = skillDirs
	res.CodexRulesPath = rulesPath

	if strings.TrimSpace(opts.URL) != "" {
		cfg, _ := LoadUserConfig()
		cfg.ControlPlaneURL = strings.TrimSpace(opts.URL)
		if codexBin := resolveCodexBinary(homeDir, goos); codexBin != "" {
			cfg.Daemon.Wake.CodexResume = true
			cfg.Daemon.Wake.CodexBin = codexBin
		}
		if err := SaveUserConfig(cfg); err == nil {
			res.ConfigSaved = true
		}
		agyMCP, codexMCP, mcpErr := configureMCPClients(homeDir, strings.TrimSpace(opts.URL), strings.TrimSpace(opts.Token))
		if mcpErr != nil {
			return nil, fmt.Errorf("настройка MCP-конфигов: %w", mcpErr)
		}
		res.AgyMCPPath = agyMCP
		res.CodexMCPPath = codexMCP
	}
	if strings.TrimSpace(opts.URL) != "" && strings.TrimSpace(opts.Token) != "" {
		profileName := strings.TrimSpace(opts.ProfileName)
		if profileName == "" {
			profileName = "default"
		}
		cs, err := LoadCredentials()
		if err != nil {
			cs = &CredentialsStore{Profiles: map[string]AuthProfile{}}
		}
		if err := cs.SetProfile(AuthProfile{
			Name:      profileName,
			URL:       strings.TrimSpace(opts.URL),
			Token:     strings.TrimSpace(opts.Token),
			UpdatedAt: time.Now().UTC(),
		}, true); err != nil {
			return nil, fmt.Errorf("сохранение профиля авторизации: %w", err)
		}
		if err := SaveCredentials(cs); err != nil {
			return nil, fmt.Errorf("запись credentials.json: %w", err)
		}
		res.ProfileSaved = true
	}

	if !opts.SkipDaemonSvc {
		svcPath, err := writeDaemonServiceFile(homeDir, goos, ctxBin)
		if err != nil {
			return nil, err
		}
		res.ServicePath = svcPath
	}

	return res, nil
}

func buildDaemonServicePath(homeDir, goos string) string {
	candidates := []string{
		filepath.Join(homeDir, ".local", "bin"),
	}
	if goos == "darwin" {
		candidates = append(candidates, "/opt/homebrew/bin", "/opt/homebrew/sbin")
	}
	candidates = append(candidates, "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin")
	if goBin, err := exec.LookPath("go"); err == nil && strings.TrimSpace(goBin) != "" {
		candidates = append(candidates, filepath.Dir(goBin))
	}
	seen := make(map[string]bool, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, dir := range candidates {
		d := strings.TrimSpace(dir)
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return strings.Join(out, ":")
}

func isExecutableFile(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0o111 != 0
}

func resolveCodexBinary(homeDir, goos string) string {
	localCodex := filepath.Join(homeDir, ".local", "bin", "codex")
	if isExecutableFile(localCodex) {
		return localCodex
	}
	if found, err := exec.LookPath("codex"); err == nil && isExecutableFile(found) {
		return found
	}
	fallbacks := []string{"/usr/local/bin/codex"}
	if goos == "darwin" {
		fallbacks = append([]string{"/opt/homebrew/bin/codex"}, fallbacks...)
	}
	for _, candidate := range fallbacks {
		if isExecutableFile(candidate) {
			return candidate
		}
	}
	return ""
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func systemdEscapeEnv(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "", "\r", "")
	return r.Replace(s)
}

func writeDaemonServiceFile(homeDir, goos, ctxBin string) (string, error) {
	pathEnv := buildDaemonServicePath(homeDir, goos)
	codexBin := resolveCodexBinary(homeDir, goos)
	logPath := ctxpaths.DaemonLogPathFor(homeDir)
	_ = os.MkdirAll(ctxpaths.HomeDirFor(homeDir), 0o700)

	switch goos {
	case "darwin":
		agentsDir := filepath.Join(homeDir, "Library", "LaunchAgents")
		plistPath := filepath.Join(agentsDir, "io.ctx.daemon.plist")
		if err := os.MkdirAll(agentsDir, 0o755); err != nil {
			return "", err
		}
		_ = os.Remove(filepath.Join(agentsDir, "io.sdd-harness.harnessd.plist"))
		_ = os.Remove(filepath.Join(agentsDir, "io.sdd-harness.ctx-daemon.plist"))
		var envBlock strings.Builder
		envBlock.WriteString("  <key>EnvironmentVariables</key>\n  <dict>\n")
		fmt.Fprintf(&envBlock, "    <key>PATH</key><string>%s</string>\n", xmlEscape(pathEnv))
		if codexBin != "" {
			envBlock.WriteString("    <key>SDD_WAKE_CODEX_RESUME</key><string>1</string>\n")
			fmt.Fprintf(&envBlock, "    <key>SDD_WAKE_CODEX_BIN</key><string>%s</string>\n", xmlEscape(codexBin))
		}
		envBlock.WriteString("  </dict>\n")
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>io.ctx.daemon</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>daemon</string>
    <string>run</string>
  </array>
%s  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, xmlEscape(ctxBin), envBlock.String(), xmlEscape(logPath), xmlEscape(logPath))
		if err := os.WriteFile(plistPath, []byte(plist), 0o644); err != nil {
			return "", fmt.Errorf("запись LaunchAgent %s: %w", plistPath, err)
		}
		return plistPath, nil

	case "linux":
		unitPath := filepath.Join(homeDir, ".config", "systemd", "user", "ctx-daemon.service")
		if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
			return "", err
		}
		var envLines strings.Builder
		fmt.Fprintf(&envLines, "Environment=\"PATH=%s\"\n", systemdEscapeEnv(pathEnv))
		if codexBin != "" {
			envLines.WriteString("Environment=\"SDD_WAKE_CODEX_RESUME=1\"\n")
			fmt.Fprintf(&envLines, "Environment=\"SDD_WAKE_CODEX_BIN=%s\"\n", systemdEscapeEnv(codexBin))
		}
		unit := fmt.Sprintf(`[Unit]
Description=CTX Local Policy Daemon (ctx daemon)
After=network.target

[Service]
Type=simple
%sExecStart=%s daemon run
Restart=on-failure
RestartSec=2

[Install]
WantedBy=default.target
`, envLines.String(), ctxBin)
		if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
			return "", fmt.Errorf("запись systemd unit %s: %w", unitPath, err)
		}
		return unitPath, nil
	default:
		return "", nil
	}
}

// InitRepoOptions задает параметры инициализации переносимых хуков в репозитории (ctx init).
type InitRepoOptions struct {
	RepoDir   string
	WithArch  bool
	LocalOnly bool
	Force     bool
}

// InitRepoResult описывает созданные/обновленные файлы в репозитории.
type InitRepoResult struct {
	AgyHooksPath   string                   `json:"agy_hooks_path"`
	CodexHooksPath string                   `json:"codex_hooks_path"`
	ExcludePath    string                   `json:"exclude_path,omitempty"`
	ArchPath       string                   `json:"arch_path,omitempty"`
	DiscoveryState *openspec.DiscoveryState `json:"discovery_state,omitempty"`
}

// InitRepoHooks записывает переносимые .agents/hooks.json и .codex/hooks.json
// с командой `ctx hook --agent=<dialect> --event=<event>` без личных путей домашнего каталога.
func InitRepoHooks(ctx context.Context, opts InitRepoOptions) (*InitRepoResult, error) {
	dir := strings.TrimSpace(opts.RepoDir)
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	agyPath := filepath.Join(absDir, ".agents", "hooks.json")
	codexPath := filepath.Join(absDir, ".codex", "hooks.json")

	agyHookEntry := func(event string, timeout int) map[string]any {
		return map[string]any{
			"matcher": "*",
			"hooks": []map[string]any{{
				"type":    "command",
				"command": fmt.Sprintf("ctx hook --agent=agy --event=%s", event),
				"timeout": timeout,
			}},
		}
	}
	agyDoc := map[string]any{
		"sdd-harness": map[string]any{
			"enabled":       true,
			"SessionStart":  []any{agyHookEntry("session_start", 15)},
			"PreInvocation": []any{agyHookEntry("before_turn", 15)},
			"PreToolUse":    []any{agyHookEntry("pre_tool", 15)},
			"PostToolUse":   []any{agyHookEntry("post_tool", 15)},
			"Stop":          []any{agyHookEntry("stop", 120)},
		},
	}

	codexHookEntry := func(event string, timeout int) map[string]any {
		return map[string]any{
			"matcher": "*",
			"hooks": []map[string]any{{
				"type":    "command",
				"command": fmt.Sprintf("ctx hook --agent=codex --event=%s", event),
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

	writeJSON := func(p string, doc any) error {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		raw, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		raw = append(raw, '\n')
		return os.WriteFile(p, raw, 0o644)
	}
	if err := writeJSON(agyPath, agyDoc); err != nil {
		return nil, fmt.Errorf("запись %s: %w", agyPath, err)
	}
	if err := writeJSON(codexPath, codexDoc); err != nil {
		return nil, fmt.Errorf("запись %s: %w", codexPath, err)
	}

	res := &InitRepoResult{
		AgyHooksPath:   agyPath,
		CodexHooksPath: codexPath,
	}
	if opts.LocalOnly {
		if exPath, err := ensureGitInfoExclude(absDir, []string{".agents/hooks.json", ".codex/hooks.json"}); err == nil {
			res.ExcludePath = exPath
		}
	}
	if opts.WithArch {
		archFull := filepath.Join(absDir, openspec.ArchitectureManifestRelPath)
		if _, statErr := os.Stat(archFull); opts.Force || os.IsNotExist(statErr) {
			m, err := openspec.GenerateArchitectureManifest(ctx, absDir)
			if err != nil {
				return nil, err
			}
			raw, err := openspec.MarshalArchitectureYAML(m)
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(filepath.Dir(archFull), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(archFull, raw, 0o644); err != nil {
				return nil, err
			}
			res.ArchPath = archFull
		}
	}
	if st, stErr := openspec.InspectDiscoveryState(absDir); stErr == nil {
		res.DiscoveryState = st
	}
	return res, nil
}
