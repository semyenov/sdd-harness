package ctxclient

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/harness"
)

// AgentLaunchOptions configures preparing hooks, harnessd, and building an interactive agent command.
type AgentLaunchOptions struct {
	Agent           string // agy | codex | pigo
	WorkDir         string
	SockPath        string
	ControlPlaneURL string
	Token           string
	HarnessDBin     string
	HookBin         string
	NoAutoStart     bool
}

// BuildAgentCommand auto-starts harnessd (unless NoAutoStart), writes git-excluded worktree
// hook config for the chosen agent, and returns an *exec.Cmd ready for Run() or tea.ExecProcess().
func BuildAgentCommand(opts AgentLaunchOptions) (*exec.Cmd, error) {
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

	agentBin := agent
	if agent == "pigo" {
		localPi := filepath.Join(binDir, "pi-go")
		if _, err := os.Stat(localPi); err == nil {
			agentBin = localPi
		} else {
			agentBin = "pi-go"
		}
	}

	cmd := exec.Command(agentBin)
	cmd.Dir = workDir
	cmd.Env = append(os.Environ(),
		"SDD_HARNESS_SOCK="+sockPath,
		"CONTROL_PLANE_URL="+opts.ControlPlaneURL,
		"CONTROL_PLANE_TOKEN="+opts.Token,
	)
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
