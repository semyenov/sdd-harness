// Command ctx is the developer CLI for managing control-plane sync, search,
// spec/proposal SHA-256 approvals, and SDD worktree preparation.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/alecthomas/kong"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/sdd-harness/sdd-harness/internal/tui"
)

type CLI struct {
	URL   string `env:"CONTROL_PLANE_URL" default:"http://127.0.0.1:8080" help:"Control plane base URL"`
	Token string `env:"CONTROL_PLANE_TOKEN" help:"Bearer authentication token"`

	Status   StatusCmd   `cmd:"" help:"Check control-plane health and current actor"`
	Sync     SyncCmd     `cmd:"" help:"Trigger Git/Confluence sync or OpenViking rebuild"`
	Search   SearchCmd   `cmd:"" help:"Search active confirmed and team materials"`
	Spec     SpecCmd     `cmd:"" help:"Inspect and approve OpenSpec specifications"`
	Proposal ProposalCmd `cmd:"" help:"Inspect and approve team proposals"`
	Worktree WorktreeCmd `cmd:"" help:"Prepare an SDD-bound git worktree with .context/"`
	Chat     ChatCmd     `cmd:"" help:"Launch an interactive agent (agy, codex, pigo) wired to harnessd inside a worktree"`
	TUI      TUICmd      `cmd:"" name:"tui" help:"Open the Bubble Tea TUI cockpit (Specs, Proposals, Search, Live + Agent Chat)"`
}

type StatusCmd struct{}

func (c *StatusCmd) Run(cli *CLI) error {
	h, err := cli.doJSON(http.MethodGet, "/health", nil)
	if err != nil {
		return err
	}
	fmt.Println("health:", string(h))
	if cli.Token != "" {
		me, err := cli.doJSON(http.MethodGet, "/api/v1/me", nil)
		if err != nil {
			return err
		}
		fmt.Println("me:", string(me))
	}
	return nil
}

type SyncCmd struct {
	Source              string `help:"Specific source name to sync (empty = all enabled)"`
	RepublishOpenViking bool   `help:"Rebuild OpenViking viking://resources/ from Postgres"`
}

func (c *SyncCmd) Run(cli *CLI) error {
	out, err := cli.doJSON(http.MethodPost, "/api/v1/sources/sync", map[string]any{
		"source_name":          c.Source,
		"republish_openviking": c.RepublishOpenViking,
	})
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

type SearchCmd struct {
	Query string `arg:"" help:"Search query (exact ID or Russian/English terms)"`
	Zone  string `help:"Filter by zone: confirmed or team"`
	Limit int    `default:"10"`
}

func (c *SearchCmd) Run(cli *CLI) error {
	q := url.Values{}
	q.Set("q", c.Query)
	if c.Zone != "" {
		q.Set("zone", c.Zone)
	}
	q.Set("limit", fmt.Sprintf("%d", c.Limit))
	out, err := cli.doJSON(http.MethodGet, "/api/v1/search?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

type SpecCmd struct {
	List     SpecListCmd     `cmd:"" help:"List specifications from control-plane"`
	Approve  SpecApproveCmd  `cmd:"" help:"Approve a spec at an exact SHA-256 and revision"`
	Validate SpecValidateCmd `cmd:"" help:"Strictly validate local openspec/ files (pure Go)"`
	Archive  SpecArchiveCmd  `cmd:"" help:"Validate and archive a completed OpenSpec change into openspec/specs/"`
}

type SpecValidateCmd struct {
	Dir    string `default:"." help:"Repository root containing openspec/"`
	Change string `help:"Optional single change name under openspec/changes/"`
}

func (c *SpecValidateCmd) Run(_ *CLI) error {
	var issues []openspec.Issue
	if c.Change != "" {
		issues = openspec.ValidateChange(c.Dir, c.Change)
	} else {
		issues = openspec.ValidateAllActive(c.Dir)
	}
	if len(issues) > 0 {
		for _, is := range issues {
			fmt.Fprintln(os.Stderr, "INVALID:", is.String())
		}
		return fmt.Errorf("openspec validation failed with %d issue(s)", len(issues))
	}
	fmt.Println("openspec validation OK")
	return nil
}

type SpecArchiveCmd struct {
	Change string `arg:"" help:"Change name under openspec/changes/"`
	Dir    string `default:"." help:"Repository root containing openspec/"`
}

func (c *SpecArchiveCmd) Run(_ *CLI) error {
	dst, err := openspec.ArchiveChange(c.Dir, c.Change)
	if err != nil {
		return err
	}
	fmt.Println("Archived change to:", dst)
	return nil
}

type SpecListCmd struct{}

func (c *SpecListCmd) Run(cli *CLI) error {
	out, err := cli.doJSON(http.MethodGet, "/api/v1/specs", nil)
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

type SpecApproveCmd struct {
	Slug string `arg:"" help:"Spec slug"`
	SHA  string `required:"" help:"Expected current_sha256"`
	Rev  int64  `required:"" help:"Expected revision"`
}

func (c *SpecApproveCmd) Run(cli *CLI) error {
	out, err := cli.doJSON(http.MethodPost, "/api/v1/specs/"+url.PathEscape(c.Slug)+"/approve", map[string]any{
		"expected_sha256":   c.SHA,
		"expected_revision": c.Rev,
	})
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

type ProposalCmd struct {
	List    ProposalListCmd    `cmd:"" help:"List proposals"`
	Approve ProposalApproveCmd `cmd:"" help:"Approve a pending proposal by exact SHA-256"`
}

type ProposalListCmd struct {
	Status string `default:"pending" help:"Filter status: pending, approved, rejected"`
}

func (c *ProposalListCmd) Run(cli *CLI) error {
	out, err := cli.doJSON(http.MethodGet, "/api/v1/proposals?status="+url.QueryEscape(c.Status), nil)
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

type ProposalApproveCmd struct {
	ID  string `arg:"" help:"Proposal ID"`
	SHA string `required:"" help:"Expected blob_sha256"`
}

func (c *ProposalApproveCmd) Run(cli *CLI) error {
	out, err := cli.doJSON(http.MethodPost, "/api/v1/proposals/"+url.PathEscape(c.ID)+"/approve", map[string]any{
		"expected_sha256": c.SHA,
	})
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

type WorktreeCmd struct {
	Prepare WorktreePrepareCmd `cmd:"" help:"Create a dedicated git worktree with SDD session binding"`
}

type WorktreePrepareCmd struct {
	Repo          string `required:"" help:"Path to base git repository"`
	Branch        string `required:"" help:"New branch name for the task worktree"`
	BaseRef       string `default:"HEAD" help:"Base commit or branch"`
	Dir           string `default:"/workspace/worktrees" help:"Parent directory for worktrees"`
	Phase         string `default:"implement" enum:"spec,implement,review" help:"SDD phase"`
	Spec          string `help:"Spec slug to pin from control-plane"`
	PinnedPath    string `help:"Relative path of frozen spec file inside repo"`
	Actor         string `env:"SDD_ACTOR_ID" default:"dev"`
}

func (c *WorktreePrepareCmd) Run(cli *CLI) error {
	targetDir := filepath.Join(c.Dir, strings.ReplaceAll(c.Branch, "/", "-"))
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return err
	}
	cmd := exec.Command("git", "worktree", "add", "-b", c.Branch, targetDir, c.BaseRef)
	cmd.Dir = c.Repo
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git worktree add: %w\n%s", err, string(out))
	}

	binding := harness.SessionBinding{
		SessionID:      uuid.NewString(),
		ActorID:        c.Actor,
		RepoName:       filepath.Base(c.Repo),
		WorktreeRoot:   targetDir,
		Phase:          contracts.SDDPhase(c.Phase),
		PinnedSpecPath: c.PinnedPath,
	}

	var specBody string
	if c.Spec != "" {
		raw, err := cli.doJSON(http.MethodGet, "/api/v1/specs/"+url.PathEscape(c.Spec), nil)
		if err != nil {
			return fmt.Errorf("fetch spec %q: %w", c.Spec, err)
		}
		var sp store.SpecRecord
		if err := json.Unmarshal(raw, &sp); err != nil {
			return err
		}
		binding.SpecID = sp.ID
		binding.SpecSlug = sp.Slug
		binding.SpecTitle = sp.Title
		binding.SpecSHA256 = sp.ApprovedSHA256
		if binding.SpecSHA256 == "" {
			binding.SpecSHA256 = sp.CurrentSHA256
		}
		binding.SpecApproved = sp.Status == contracts.SpecApproved
		specBody = sp.BodyText
	}

	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: targetDir,
		SessionID:    binding.SessionID,
		Phase:        binding.Phase,
		SpecSlug:     binding.SpecSlug,
		SpecTitle:    binding.SpecTitle,
		SpecSHA256:   binding.SpecSHA256,
		SpecBody:     specBody,
	}); err != nil {
		return err
	}
	sessBytes, _ := json.MarshalIndent(binding, "", "  ")
	if err := os.WriteFile(filepath.Join(targetDir, ".context", "session.json"), append(sessBytes, '\n'), 0o600); err != nil {
		return err
	}
	fmt.Printf("Prepared SDD worktree: %s (phase=%s, spec=%s, approved=%v)\n", targetDir, binding.Phase, binding.SpecSlug, binding.SpecApproved)
	return nil
}

type TUICmd struct {
	Dir       string `default:"." help:"Repository root directory"`
	Worktrees string `help:"Worktrees directory (default: <dir>/.worktrees)"`
	Agent     string `default:"agy" enum:"agy,codex,pigo" help:"Default interactive agent"`
	Sock      string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"harnessd Unix socket path"`
}

func (c *TUICmd) Run(cli *CLI) error {
	repoDir, err := filepath.Abs(c.Dir)
	if err != nil {
		return err
	}
	selfPath, err := os.Executable()
	if err != nil {
		selfPath = os.Args[0]
	}
	return tui.Run(tui.Options{
		Client:       tui.NewClient(cli.URL, cli.Token),
		RepoDir:      repoDir,
		WorktreesDir: c.Worktrees,
		SockPath:     c.Sock,
		DefaultAgent: c.Agent,
		BuildChatCmd: func(agent, worktreeDir string) *exec.Cmd {
			return exec.Command(selfPath,
				"--url="+cli.URL,
				"--token="+cli.Token,
				"chat",
				"--agent="+agent,
				"--dir="+worktreeDir,
				"--sock="+c.Sock,
			)
		},
	})
}

type ChatCmd struct {
	Agent    string `default:"agy" enum:"agy,codex,pigo" help:"Interactive agent CLI to launch: agy, codex, or pigo"`
	Dir      string `default:"." help:"Worktree directory to run the agent in"`
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"harnessd Unix socket path"`
	HarnessD string `help:"Path to harnessd binary (auto-detected next to ctx)"`
	HookBin  string `help:"Path to harness-hook binary (auto-detected next to ctx)"`
	NoAutoD  bool   `help:"Do not auto-start harnessd if socket is missing"`
}

func (c *ChatCmd) Run(cli *CLI) error {
	workDir, err := filepath.Abs(c.Dir)
	if err != nil {
		return err
	}
	selfPath, _ := os.Executable()
	binDir := filepath.Dir(selfPath)

	hookBin := c.HookBin
	if hookBin == "" {
		hookBin = filepath.Join(binDir, "harness-hook")
		if _, err := os.Stat(hookBin); err != nil {
			hookBin = "harness-hook"
		}
	}
	daemonBin := c.HarnessD
	if daemonBin == "" {
		daemonBin = filepath.Join(binDir, "harnessd")
		if _, err := os.Stat(daemonBin); err != nil {
			daemonBin = "harnessd"
		}
	}

	// Auto-start harnessd in background if socket is not yet up.
	if !c.NoAutoD {
		if _, err := os.Stat(c.Sock); err != nil {
			if err := startHarnessDaemon(daemonBin, c.Sock, cli.URL, cli.Token); err != nil {
				return fmt.Errorf("auto-start harnessd: %w", err)
			}
		}
	}

	// Write worktree-scoped hook config (git-excluded so git status stays clean).
	if err := writeWorktreeHooks(workDir, c.Agent, hookBin, c.Sock); err != nil {
		return fmt.Errorf("configure %s hooks: %w", c.Agent, err)
	}

	agentBin := c.Agent
	if c.Agent == "pigo" {
		localPi := filepath.Join(binDir, "pi-go")
		if _, err := os.Stat(localPi); err == nil {
			agentBin = localPi
		} else {
			agentBin = "pi-go"
		}
	}

	fmt.Printf("Launching %s in %s (harnessd=%s, control-plane=%s)\n", agentBin, workDir, c.Sock, cli.URL)
	cmd := exec.Command(agentBin)
	cmd.Dir = workDir
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"SDD_HARNESS_SOCK="+c.Sock,
		"CONTROL_PLANE_URL="+cli.URL,
		"CONTROL_PLANE_TOKEN="+cli.Token,
	)
	return cmd.Run()
}

func startHarnessDaemon(daemonBin, sockPath, cpURL, token string) error {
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

func writeWorktreeHooks(workDir, agent, hookBin, sockPath string) error {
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
	return nil
}

func (cli *CLI) doJSON(method, path string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, strings.TrimRight(cli.URL, "/")+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cli.Token != "" {
		req.Header.Set("Authorization", "Bearer "+cli.Token)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(out)))
	}
	return bytes.TrimSpace(out), nil
}

func main() {
	var cli CLI
	ctx := kong.Parse(&cli, kong.Name("ctx"), kong.Description("sdd-harness developer CLI"))
	if err := ctx.Run(&cli); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
