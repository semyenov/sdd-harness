package ctxclient

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

// AgentLaunchOptions configures preparing hooks, MCP configs, harnessd, and building an interactive agent command.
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
		sockPath = "/tmp/sdd-harnessd.sock"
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
		if _, err := os.Stat(sockPath); err != nil {
			if err := EnsureHarnessDaemon(daemonBin, sockPath, opts.ControlPlaneURL, opts.Token); err != nil {
				return nil, fmt.Errorf("auto-start harnessd: %w", err)
			}
		}
	}

	if err := WriteWorktreeHooks(workDir, agent, hookBin, sockPath); err != nil {
		return nil, fmt.Errorf("configure %s hooks: %w", agent, err)
	}

	ovURL := strings.TrimSpace(opts.OpenVikingURL)
	if ovURL == "" {
		ovURL = strings.TrimSpace(os.Getenv("OPENVIKING_URL"))
	}
	if ovURL == "" {
		ovURL = "http://127.0.0.1:1933"
	}
	ovKey := strings.TrimSpace(opts.OpenVikingAPIKey)
	if ovKey == "" {
		ovKey = strings.TrimSpace(os.Getenv("OPENVIKING_API_KEY"))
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

// BuildAgentCommand auto-starts harnessd (unless NoAutoStart), writes git-excluded worktree
// hook config for the chosen agent, and returns an *exec.Cmd ready for Run() or tea.ExecProcess().
func BuildAgentCommand(opts AgentLaunchOptions) (*exec.Cmd, error) {
	prep, err := prepareAgentEnvironment(opts, "")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(prep.agentBin)
	cmd.Dir = prep.workDir
	cmd.Env = prep.env
	return cmd, nil
}

// EnsureHarnessDaemon launches harnessd in the background and waits briefly for its Unix socket.
func EnsureHarnessDaemon(daemonBin, sockPath, cpURL, token string) error {
	logPath := filepath.Join(filepath.Dir(sockPath), "sdd-harnessd.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.Command(daemonBin)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(),
		"SDD_HARNESS_SOCK="+sockPath,
		"SDD_HARNESS_STATE_DIR="+filepath.Dir(sockPath),
		"CONTROL_PLANE_URL="+cpURL,
		"CONTROL_PLANE_TOKEN="+token,
	)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return err
	}
	_ = logFile.Close()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sockPath); err == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("harnessd socket %s did not appear (see %s)", sockPath, logPath)
}

// WriteWorktreeHooks writes worktree-scoped hook configuration for agy, codex, or pigo
// and adds it to .git/info/exclude so git status remains clean.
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
		return os.WriteFile(filepath.Join(dir, "hooks.json"), append(raw, '\n'), 0o644)

	case "pigo":
		if err := harness.EnsureGitExclude(workDir, ".pi/config.json"); err != nil {
			return err
		}
		dir := filepath.Join(workDir, ".pi")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		cfg := map[string]any{
			"hooks": []map[string]any{
				{"event": "before_tool", "command": hookCmd("before_tool"), "timeout": 15},
				{"event": "after_tool", "command": hookCmd("after_tool"), "timeout": 15},
				{"event": "turn_complete", "command": hookCmd("turn_complete"), "timeout": 120},
			},
		}
		raw, _ := json.MarshalIndent(cfg, "", "  ")
		return os.WriteFile(filepath.Join(dir, "config.json"), append(raw, '\n'), 0o644)
	}
	return fmt.Errorf("unsupported agent %q", agent)
}

// WriteWorktreeMCP writes git-excluded Streamable HTTP MCP configurations pointing to
// control-plane (/mcp) and OpenViking (/mcp) for agy, codex, or pigo.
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
		servers := map[string]any{}
		if cpURL != "" {
			entry := map[string]any{"url": cpURL + "/mcp"}
			if cpToken != "" {
				entry["headers"] = map[string]string{"Authorization": "Bearer " + cpToken}
			}
			servers["sdd-control-plane"] = entry
		}
		if ovURL != "" {
			headers := map[string]string{
				"X-OpenViking-Account": "default",
				"X-OpenViking-User":    "control-plane",
				"X-OpenViking-Role":    "admin",
			}
			if ovAPIKey != "" {
				headers["X-API-Key"] = ovAPIKey
			}
			servers["openviking"] = map[string]any{
				"url":     ovURL + "/mcp",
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
		b.WriteString("# Managed by sdd-harness (git-excluded)\n")
		if cpURL != "" {
			fmt.Fprintf(&b, "\n[mcp_servers.sdd_control_plane]\nurl = %q\nbearer_token_env_var = \"CONTROL_PLANE_TOKEN\"\n", cpURL+"/mcp")
		}
		if ovURL != "" {
			fmt.Fprintf(&b, "\n[mcp_servers.openviking]\nurl = %q\n", ovURL+"/mcp")
			b.WriteString("http_headers = { \"X-OpenViking-Account\" = \"default\", \"X-OpenViking-User\" = \"control-plane\", \"X-OpenViking-Role\" = \"admin\" }\n")
			b.WriteString("env_http_headers = { \"X-API-Key\" = \"OPENVIKING_API_KEY\" }\n")
		}
		return os.WriteFile(filepath.Join(dir, "config.toml"), []byte(b.String()), 0o600)

	case "pigo":
		if err := harness.EnsureGitExclude(workDir, ".pi/config.json"); err != nil {
			return err
		}
		cfgPath := filepath.Join(workDir, ".pi", "config.json")
		cfg := map[string]any{}
		if existing, err := os.ReadFile(cfgPath); err == nil {
			_ = json.Unmarshal(existing, &cfg)
		}
		var servers []map[string]any
		if cpURL != "" {
			entry := map[string]any{"name": "sdd-control-plane", "url": cpURL + "/mcp"}
			if cpToken != "" {
				entry["headers"] = map[string]string{"Authorization": "Bearer " + cpToken}
			}
			servers = append(servers, entry)
		}
		if ovURL != "" {
			headers := map[string]string{
				"X-OpenViking-Account": "default",
				"X-OpenViking-User":    "control-plane",
				"X-OpenViking-Role":    "admin",
			}
			if ovAPIKey != "" {
				headers["X-API-Key"] = ovAPIKey
			}
			servers = append(servers, map[string]any{
				"name":    "openviking",
				"url":     ovURL + "/mcp",
				"headers": headers,
			})
		}
		cfg["mcp"] = map[string]any{"servers": servers}
		raw, _ := json.MarshalIndent(cfg, "", "  ")
		return os.WriteFile(cfgPath, append(raw, '\n'), 0o600)
	}
	return fmt.Errorf("unsupported agent %q", agent)
}

// reconcileLaunchSession ensures launching an agent in a worktree stuck in implement
// phase without an approved spec either binds a valid local OpenSpec change or falls
// back to spec phase when no spec slug is pinned at all.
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
