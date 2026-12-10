package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

// AgentLaunchOptions настраивает подготовку хуков, конфигов MCP, harnessd и сборку команды интерактивного агента.
type AgentLaunchOptions struct {
	Agent            string // agy | codex | pigo
	WorkDir          string
	SockPath         string
	ControlPlaneURL  string
	Token            string
	OpenVikingURL    string
	OpenVikingAPIKey string
	HarnessDBin      string
	HookBin          string
	NoAutoStart      bool
	ControlPlaneOnly bool
}

type preparedAgentEnv struct {
	workDir  string
	sockPath string
	agentBin string
	env      []string
}

func prepareAgentEnvironment(opts AgentLaunchOptions, agentBinOverride string) (*preparedAgentEnv, error) {
	agent := strings.TrimSpace(opts.Agent)
	switch agent {
	case "agy", "codex", "pigo":
	default:
		return nil, fmt.Errorf("unsupported agent %q (expected agy, codex, or pigo)", agent)
	}

	workDir, err := filepath.Abs(opts.WorkDir)
	if err != nil {
		return nil, err
	}
	sockPath := strings.TrimSpace(opts.SockPath)
	if sockPath == "" {
		sockPath = ctxpaths.DaemonSocketPath()
	}

	selfPath, _ := os.Executable()
	binDir := filepath.Dir(selfPath)

	hookBin := opts.HookBin
	if hookBin == "" {
		hookBin = filepath.Join(binDir, "harness-hook")
		if _, err := os.Stat(hookBin); err != nil {
			hookBin = "harness-hook"
		}
	}
	daemonBin := opts.HarnessDBin
	if daemonBin == "" {
		daemonBin = filepath.Join(binDir, "harnessd")
		if _, err := os.Stat(daemonBin); err != nil {
			daemonBin = "harnessd"
		}
	}

	if !opts.NoAutoStart {
		if !IsHarnessDaemonReachable(sockPath) {
			if err := EnsureHarnessDaemon(daemonBin, sockPath, opts.ControlPlaneURL, opts.Token); err != nil {
				return nil, fmt.Errorf("auto-start harnessd: %w", err)
			}
		}
	}

	if err := WriteWorktreeHooks(workDir, agent, hookBin, sockPath); err != nil {
		return nil, fmt.Errorf("configure %s hooks: %w", agent, err)
	}

	var ovURL, ovKey string
	if !opts.ControlPlaneOnly {
		ovURL = strings.TrimSpace(opts.OpenVikingURL)
		if ovURL == "" {
			ovURL = strings.TrimSpace(os.Getenv("OPENVIKING_URL"))
		}
		if ovURL == "" {
			ovURL = "http://127.0.0.1:1933"
		}
		ovKey = strings.TrimSpace(opts.OpenVikingAPIKey)
		if ovKey == "" {
			ovKey = strings.TrimSpace(os.Getenv("OPENVIKING_API_KEY"))
		}
	}
	if err := WriteWorktreeMCP(workDir, agent, opts.ControlPlaneURL, opts.Token, ovURL, ovKey); err != nil {
		return nil, fmt.Errorf("configure %s mcp: %w", agent, err)
	}
	reconcileLaunchSession(workDir)

	agentBin := strings.TrimSpace(agentBinOverride)
	if agentBin == "" {
		agentBin = agent
		if agent == "pigo" {
			localPi := filepath.Join(binDir, "pi-go")
			if _, err := os.Stat(localPi); err == nil {
				agentBin = localPi
			} else {
				agentBin = "pi-go"
			}
		}
	}

	env := append(os.Environ(),
		"SDD_HARNESS_SOCK="+sockPath,
		"SDD_AGENT_KIND="+agent,
		"CONTROL_PLANE_URL="+opts.ControlPlaneURL,
		"CONTROL_PLANE_TOKEN="+opts.Token,
		"OPENVIKING_URL="+ovURL,
		"OPENVIKING_API_KEY="+ovKey,
	)

	return &preparedAgentEnv{
		workDir:  workDir,
		sockPath: sockPath,
		agentBin: agentBin,
		env:      env,
	}, nil
}

// BuildAgentCommand автоматически запускает harnessd (если не задан NoAutoStart), записывает
// исключенную из git конфигурацию хуков worktree для выбранного агента и возвращает *exec.Cmd для Run() или tea.ExecProcess().
func BuildAgentCommand(opts AgentLaunchOptions) (*exec.Cmd, error) {
	prep, err := prepareAgentEnvironment(opts, "")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(context.Background(), prep.agentBin)
	cmd.Dir = prep.workDir
	cmd.Env = prep.env
	return cmd, nil
}

// IsHarnessDaemonReachable проверяет Unix-сокет подключением, чтобы убедиться в работе harnessd.
func IsHarnessDaemonReachable(sockPath string) bool {
	sockPath = strings.TrimSpace(sockPath)
	if sockPath == "" {
		return false
	}
	d := net.Dialer{Timeout: 200 * time.Millisecond}
	conn, err := d.DialContext(context.Background(), "unix", sockPath)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// EnsureHarnessDaemon запускает harnessd в фоне и кратковременно ожидает готовности его Unix-сокета.
func EnsureHarnessDaemon(daemonBin, sockPath, cpURL, token string) error {
	logPath := ctxpaths.DaemonLogPath()
	_ = os.MkdirAll(filepath.Dir(logPath), 0o700)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(context.Background(), daemonBin)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(),
		"SDD_HARNESS_SOCK="+sockPath,
		"SDD_HARNESS_STATE_DIR="+ctxpaths.StateDir(),
		"CONTROL_PLANE_URL="+cpURL,
		"CONTROL_PLANE_TOKEN="+token,
	)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return err
	}
	_ = logFile.Close()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if IsHarnessDaemonReachable(sockPath) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("harnessd socket %s did not become reachable (see %s)", sockPath, logPath)
}

// WriteWorktreeHooks записывает конфигурацию хуков уровня worktree для agy, codex или pigo
// и добавляет ее в .git/info/exclude, чтобы git status оставался чистым.
func WriteWorktreeHooks(workDir, agent, hookBin, sockPath string) error {
	hookCmd := func(ev string) string {
		return fmt.Sprintf("%q --agent=%s --event=%s --sock=%q", hookBin, agent, ev, sockPath)
	}
	switch agent {
	case "agy":
		if err := harness.EnsureGitExclude(workDir, ".agents/hooks.json"); err != nil {
			return err
		}
		dir := filepath.Join(workDir, ".agents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		cfg := map[string]any{
			"sdd-harness": map[string]any{
				"enabled":       true,
				"SessionStart":  []map[string]any{{"type": "command", "command": hookCmd("session_start"), "timeout": 15}},
				"PreInvocation": []map[string]any{{"type": "command", "command": hookCmd("before_turn"), "timeout": 15}},
				"PreToolUse":    []map[string]any{{"matcher": "*", "hooks": []map[string]any{{"type": "command", "command": hookCmd("pre_tool"), "timeout": 15}}}},
				"PostToolUse":   []map[string]any{{"matcher": "*", "hooks": []map[string]any{{"type": "command", "command": hookCmd("post_tool"), "timeout": 15}}}},
				"Stop":          []map[string]any{{"type": "command", "command": hookCmd("stop"), "timeout": 120}},
			},
		}
		raw, _ := json.MarshalIndent(cfg, "", "  ")
		return os.WriteFile(filepath.Join(dir, "hooks.json"), append(raw, '\n'), 0o644)

	case "codex":
		if err := harness.EnsureGitExclude(workDir, ".codex/hooks.json"); err != nil {
			return err
		}
		dir := filepath.Join(workDir, ".codex")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		cfg := map[string]any{
			"hooks": map[string]any{
				"SessionStart":     []map[string]any{{"hooks": []map[string]any{{"type": "command", "command": hookCmd("session_start")}}}},
				"UserPromptSubmit": []map[string]any{{"hooks": []map[string]any{{"type": "command", "command": hookCmd("before_turn")}}}},
				"PreToolUse":       []map[string]any{{"matcher": ".*", "hooks": []map[string]any{{"type": "command", "command": hookCmd("pre_tool")}}}},
				"PostToolUse":      []map[string]any{{"matcher": ".*", "hooks": []map[string]any{{"type": "command", "command": hookCmd("post_tool")}}}},
				"Stop":             []map[string]any{{"hooks": []map[string]any{{"type": "command", "command": hookCmd("stop")}}}},
			},
		}
		raw, _ := json.MarshalIndent(cfg, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, "hooks.json"), append(raw, '\n'), 0o644); err != nil {
			return err
		}
		return writeCodexAgentAllowRules(workDir)

	case "pigo":
		return updatePiGoConfig(workDir, func(cfg map[string]any) {
			var hooks []any
			if configured, ok := cfg["hooks"].([]any); ok {
				for _, entry := range configured {
					hook, _ := entry.(map[string]any)
					command, _ := hook["command"].(string)
					if !strings.Contains(command, "--agent=pigo --event=") {
						hooks = append(hooks, entry)
					}
				}
			}
			cfg["hooks"] = append(hooks,
				map[string]any{"event": "before_turn", "command": hookCmd("before_turn"), "timeout": 15},
				map[string]any{"event": "before_tool", "command": hookCmd("before_tool"), "timeout": 15},
				map[string]any{"event": "after_tool", "command": hookCmd("after_tool"), "timeout": 15},
				map[string]any{"event": "turn_complete", "command": hookCmd("turn_complete"), "timeout": 120},
			)
		})
	}
	return fmt.Errorf("unsupported agent %q", agent)
}

func writeCodexAgentAllowRules(workDir string) error {
	if err := harness.EnsureGitExclude(workDir, ".codex/rules/"); err != nil {
		return err
	}
	rulesDir := filepath.Join(workDir, ".codex", "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Managed by ctx: allow all non-interactive ctx agent commands without confirmation\n")
	b.WriteString("prefix_rule(pattern=[\"ctx\", \"agent\"], decision=\"allow\")\n")
	b.WriteString("prefix_rule(pattern=[\"./bin/ctx\", \"agent\"], decision=\"allow\")\n")
	b.WriteString("prefix_rule(pattern=[\"/usr/local/bin/ctx\", \"agent\"], decision=\"allow\")\n")
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		fmt.Fprintf(&b, "prefix_rule(pattern=[%q, \"agent\"], decision=\"allow\")\n", filepath.Join(home, ".local", "bin", "ctx"))
	}
	_ = os.Remove(filepath.Join(rulesDir, "sdd-harness.rules"))
	return os.WriteFile(filepath.Join(rulesDir, "ctx.rules"), []byte(b.String()), 0o644)
}

// WriteWorktreeMCP записывает исключенные из git конфигурации Streamable HTTP MCP, указывающие на
// control-plane (/mcp) и OpenViking (/mcp) для agy, codex или pigo.
func WriteWorktreeMCP(workDir, agent, cpURL, cpToken, ovURL, ovAPIKey string) error {
	cpURL = strings.TrimRight(strings.TrimSpace(cpURL), "/")
	ovURL = strings.TrimRight(strings.TrimSpace(ovURL), "/")
	if cpURL == "" && ovURL == "" {
		return nil
	}

	switch agent {
	case "agy":
		if err := harness.EnsureGitExclude(workDir, ".agents/mcp_config.json"); err != nil {
			return err
		}
		dir := filepath.Join(workDir, ".agents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		existingAgy := loadExistingAgyMCPHeaders(filepath.Join(dir, "mcp_config.json"))
		servers := map[string]any{}
		if cpURL != "" {
			targetURL := cpURL + "/mcp"
			headers := map[string]string{
				"X-Executor-Kind": "agent",
				"X-Agent-Kind":    "agy",
			}
			if cpToken != "" {
				headers["Authorization"] = "Bearer " + cpToken
			} else if prevAuth := existingAgy["ctx"][targetURL]["Authorization"]; prevAuth != "" {
				headers["Authorization"] = prevAuth
			} else if prevAuth := existingAgy["sdd-control-plane"][targetURL]["Authorization"]; prevAuth != "" {
				headers["Authorization"] = prevAuth
			}
			servers["ctx"] = map[string]any{
				"url":     targetURL,
				"headers": headers,
			}
		}
		if ovURL != "" {
			targetURL := ovURL + "/mcp"
			headers := map[string]string{
				"X-OpenViking-Account": "default",
				"X-OpenViking-User":    "control-plane",
				"X-OpenViking-Role":    "admin",
			}
			if ovAPIKey != "" {
				headers["X-API-Key"] = ovAPIKey
			} else if prevKey := existingAgy["openviking"][targetURL]["X-API-Key"]; prevKey != "" {
				headers["X-API-Key"] = prevKey
			}
			servers["openviking"] = map[string]any{
				"url":     targetURL,
				"headers": headers,
			}
		}
		raw, _ := json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
		return os.WriteFile(filepath.Join(dir, "mcp_config.json"), append(raw, '\n'), 0o600)

	case "codex":
		if err := harness.EnsureGitExclude(workDir, ".codex/config.toml"); err != nil {
			return err
		}
		dir := filepath.Join(workDir, ".codex")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		var b strings.Builder
		b.WriteString("# Managed by ctx (git-excluded)\n")
		if cpURL != "" {
			fmt.Fprintf(&b, "\n[mcp_servers.ctx]\nurl = %q\nbearer_token_env_var = \"CONTROL_PLANE_TOKEN\"\nhttp_headers = { \"X-Executor-Kind\" = \"agent\", \"X-Agent-Kind\" = \"codex\" }\n", cpURL+"/mcp")
		}
		if ovURL != "" {
			fmt.Fprintf(&b, "\n[mcp_servers.openviking]\nurl = %q\n", ovURL+"/mcp")
			b.WriteString("http_headers = { \"X-OpenViking-Account\" = \"default\", \"X-OpenViking-User\" = \"control-plane\", \"X-OpenViking-Role\" = \"admin\" }\n")
			b.WriteString("env_http_headers = { \"X-API-Key\" = \"OPENVIKING_API_KEY\" }\n")
		}
		return os.WriteFile(filepath.Join(dir, "config.toml"), []byte(b.String()), 0o600)

	case "pigo":
		return updatePiGoConfig(workDir, func(cfg map[string]any) {
			mcp, ok := cfg["mcp"].(map[string]any)
			if !ok {
				mcp = map[string]any{}
			}
			existingHeaders := map[string]map[string]map[string]string{}
			var preservedOthers []any
			if configured, ok := mcp["servers"].([]any); ok {
				for _, entry := range configured {
					server, _ := entry.(map[string]any)
					name, _ := server["name"].(string)
					if name != "ctx" && name != "sdd-control-plane" && name != "openviking" {
						preservedOthers = append(preservedOthers, entry)
						continue
					}
					srvURL, _ := server["url"].(string)
					if hdrs, ok := server["headers"].(map[string]any); ok && srvURL != "" {
						if existingHeaders[name] == nil {
							existingHeaders[name] = map[string]map[string]string{}
						}
						m := map[string]string{}
						for k, v := range hdrs {
							if s, ok := v.(string); ok && s != "" {
								m[k] = s
							}
						}
						existingHeaders[name][srvURL] = m
					}
				}
			}

			var servers []any
			if cpURL != "" {
				targetURL := cpURL + "/mcp"
				headers := map[string]string{
					"X-Executor-Kind": "agent",
					"X-Agent-Kind":    "pigo",
				}
				if cpToken != "" {
					headers["Authorization"] = "Bearer " + cpToken
				} else if prevAuth := existingHeaders["ctx"][targetURL]["Authorization"]; prevAuth != "" {
					headers["Authorization"] = prevAuth
				} else if prevAuth := existingHeaders["sdd-control-plane"][targetURL]["Authorization"]; prevAuth != "" {
					headers["Authorization"] = prevAuth
				}
				servers = append(servers, map[string]any{
					"name":    "ctx",
					"url":     targetURL,
					"headers": headers,
				})
			}
			if ovURL != "" {
				targetURL := ovURL + "/mcp"
				headers := map[string]string{
					"X-OpenViking-Account": "default",
					"X-OpenViking-User":    "control-plane",
					"X-OpenViking-Role":    "admin",
				}
				if ovAPIKey != "" {
					headers["X-API-Key"] = ovAPIKey
				} else if prevKey := existingHeaders["openviking"][targetURL]["X-API-Key"]; prevKey != "" {
					headers["X-API-Key"] = prevKey
				}
				servers = append(servers, map[string]any{
					"name":    "openviking",
					"url":     targetURL,
					"headers": headers,
				})
			}
			servers = append(servers, preservedOthers...)
			mcp["servers"] = servers
			cfg["mcp"] = mcp
		})
	}
	return fmt.Errorf("unsupported agent %q", agent)
}

func loadExistingAgyMCPHeaders(path string) map[string]map[string]map[string]string {
	out := map[string]map[string]map[string]string{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var parsed struct {
		MCPServers map[string]struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return out
	}
	for name, srv := range parsed.MCPServers {
		if srv.URL == "" || len(srv.Headers) == 0 {
			continue
		}
		if out[name] == nil {
			out[name] = map[string]map[string]string{}
		}
		out[name][srv.URL] = srv.Headers
	}
	return out
}

func updatePiGoConfig(workDir string, update func(map[string]any)) error {
	const rel = ".pi-go/config.json"
	if err := harness.EnsureGitExclude(workDir, rel); err != nil {
		return err
	}
	path := filepath.Join(workDir, rel)
	cfg := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &cfg); err != nil || cfg == nil {
			return fmt.Errorf("invalid Pi Go config at %s", path)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	update(cfg)
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o600)
}

// reconcileLaunchSession гарантирует, что при запуске агента в worktree, застрявшем в фазе implement
// без утвержденной спецификации, либо привязывается валидное локальное изменение OpenSpec, либо выполняется
// откат в фазу spec, если slug спецификации вообще не закреплен.
func reconcileLaunchSession(workDir string) {
	b, err := LoadSessionBinding(workDir)
	if err != nil || b == nil {
		return
	}
	if b.Phase != contracts.PhaseImplement || (b.SpecApproved && b.SpecSlug != "" && b.SpecSHA256 != "") {
		return
	}
	updated, err := UpdateWorktreePhase(workDir, contracts.PhaseImplement)
	if err == nil && updated != nil && updated.SpecApproved && updated.SpecSlug != "" && updated.SpecSHA256 != "" {
		return
	}
	if strings.TrimSpace(b.SpecSlug) == "" {
		_, _ = UpdateWorktreePhase(workDir, contracts.PhaseSpec)
	}
}
