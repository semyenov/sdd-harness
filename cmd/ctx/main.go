// Command ctx is the developer CLI for managing control-plane sync, search,
// spec/proposal SHA-256 approvals, SDD worktree preparation, guided workflow steps,
// and the interactive Operator TUI.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"

	"github.com/alecthomas/kong"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/tui/workbench"
)

type CLI struct {
	URL   string `env:"CONTROL_PLANE_URL" help:"Control plane base URL (default http://127.0.0.1:8799)"`
	Token string `env:"CONTROL_PLANE_TOKEN" help:"Bearer authentication token"`

	Start    StartCmd    `cmd:"" help:"Create a linked feat/<slug> worktree (phase=spec) and valid OpenSpec change in one step"`
	Next     NextCmd     `cmd:"" help:"Inspect the active worktree and show or execute the single recommended next step"`
	Go       ChatCmd     `cmd:"" name:"go" help:"Launch the configured default agent in the active worktree (alias for chat)"`
	Status   StatusCmd   `cmd:"" help:"Check control-plane health and current actor"`
	Sync     SyncCmd     `cmd:"" help:"Trigger Git/Confluence sync or OpenViking rebuild"`
	Search   SearchCmd   `cmd:"" help:"Search active confirmed and team materials"`
	Spec     SpecCmd     `cmd:"" help:"Inspect and approve OpenSpec specifications"`
	Proposal ProposalCmd `cmd:"" help:"Inspect, approve, and reject team proposals"`
	Worktree WorktreeCmd `cmd:"" help:"Manage SDD-bound git worktrees with .context/"`
	Chat     ChatCmd     `cmd:"" help:"Launch an interactive agent (agy, codex, pigo) wired to harnessd inside a worktree"`
	Tui      TuiCmd      `cmd:"" name:"tui" help:"Launch the streamlined interactive Operator TUI workbench"`

	in     *os.File
	out    io.Writer
	errOut io.Writer
}

func (cli *CLI) stdout() io.Writer {
	if cli.out != nil {
		return cli.out
	}
	return os.Stdout
}

func (cli *CLI) stderr() io.Writer {
	if cli.errOut != nil {
		return cli.errOut
	}
	return os.Stderr
}

func (cli *CLI) resolvedConfig(agentOverride, worktreeDirOverride string) (ctxclient.UserConfig, error) {
	return ctxclient.ResolveUserConfig(ctxclient.UserConfig{
		ControlPlaneURL:   cli.URL,
		DefaultAgent:      agentOverride,
		WorktreeParentDir: worktreeDirOverride,
	})
}

func (cli *CLI) effectiveURL() string {
	cfg, _ := cli.resolvedConfig("", "")
	if cfg.ControlPlaneURL != "" {
		return cfg.ControlPlaneURL
	}
	return ctxclient.DefaultControlPlaneURL
}

func (cli *CLI) client() *ctxclient.Client {
	return ctxclient.New(cli.effectiveURL(), cli.Token)
}

type StartCmd struct {
	Slug     string `arg:"" help:"Feature name or slug (e.g. simplify-ux)"`
	Why      string `help:"Short problem statement or summary"`
	BaseRef  string `default:"HEAD" help:"Base commit or branch"`
	Dir      string `help:"Parent directory for linked worktrees"`
	Repo     string `default:"." help:"Path to git repository"`
	Agent    string `help:"Interactive agent CLI to launch with --open (agy, codex, pigo)"`
	Open     bool   `help:"Launch the configured default agent inside the new worktree"`
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"harnessd Unix socket path"`
	HarnessD string `help:"Path to harnessd binary"`
	HookBin  string `help:"Path to harness-hook binary"`
	NoAutoD  bool   `help:"Do not auto-start harnessd"`
	Actor    string `env:"SDD_ACTOR_ID" default:"dev"`
}

func (c *StartCmd) Run(cli *CLI) error {
	cfg, err := cli.resolvedConfig(c.Agent, c.Dir)
	if err != nil && c.Agent != "" && !ctxclient.IsValidAgent(c.Agent) {
		return err
	}
	res, err := ctxclient.StartFeature(context.Background(), cli.client(), ctxclient.StartFeatureOptions{
		Repo:      c.Repo,
		Name:      c.Slug,
		Why:       c.Why,
		BaseRef:   c.BaseRef,
		ParentDir: cfg.WorktreeParentDir,
		Actor:     c.Actor,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Worktree: %s (%s, phase=spec)\n", res.WorktreeDir, res.Branch)
	fmt.Fprintf(cli.stdout(), "OpenSpec: %s\n", res.ChangeDir)
	fmt.Fprintf(cli.stdout(), "Next:     cd %s && ctx go\n", res.WorktreeDir)

	if c.Open {
		chat := ChatCmd{
			Agent:    cfg.DefaultAgent,
			Dir:      res.WorktreeDir,
			Sock:     c.Sock,
			HarnessD: c.HarnessD,
			HookBin:  c.HookBin,
			NoAutoD:  c.NoAutoD,
		}
		return chat.Run(cli)
	}
	return nil
}

type NextCmd struct {
	Dir      string `default:"." help:"Worktree directory to inspect"`
	RunStep  bool   `name:"run" help:"Execute the recommended next step when automatable"`
	JSON     bool   `name:"json" help:"Output machine-readable NextStep JSON"`
	Agent    string `help:"Interactive agent CLI override when --run launches an agent"`
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"harnessd Unix socket path"`
	HarnessD string `help:"Path to harnessd binary"`
	HookBin  string `help:"Path to harness-hook binary"`
	NoAutoD  bool   `help:"Do not auto-start harnessd"`
}

func (c *NextCmd) Run(cli *CLI) error {
	ctx := context.Background()
	step, _, err := ctxclient.InspectNextStep(ctx, c.Dir, false)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(step, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}

	changeLabel := step.ChangeName
	if changeLabel == "" {
		changeLabel = "(none)"
	}
	fmt.Fprintf(cli.stdout(), "Phase:   %s | Change: %s\n", step.Phase, changeLabel)
	fmt.Fprintf(cli.stdout(), "Next:    %s (%s)\n", step.Title, step.ID)
	fmt.Fprintf(cli.stdout(), "Why:     %s\n", step.Reason)
	fmt.Fprintf(cli.stdout(), "Command: %s\n", step.CLICommand)

	if !c.RunStep {
		return nil
	}

	switch step.ID {
	case ctxclient.NextStepSyncDrift:
		b, err := ctxclient.SyncWorktreeContext(ctx, cli.client(), c.Dir, "")
		if err != nil {
			return err
		}
		fmt.Fprintf(cli.stdout(), "Synced .context/ (spec=%s, drift cleared)\n", b.SpecSlug)
		return nil

	case ctxclient.NextStepAdvanceImpl:
		if step.ChangeName != "" {
			if issues := openspec.ValidateChange(c.Dir, step.ChangeName); len(issues) > 0 {
				for _, is := range issues {
					fmt.Fprintln(cli.stderr(), "INVALID:", is.String())
				}
				return fmt.Errorf("openspec validation failed with %d issue(s)", len(issues))
			}
		}
		b, err := ctxclient.UpdateWorktreePhase(c.Dir, contracts.PhaseImplement)
		if err != nil {
			return err
		}
		fmt.Fprintf(cli.stdout(), "Advanced %s to phase=%s\n", b.WorktreeRoot, b.Phase)
		return nil

	case ctxclient.NextStepFixSpec:
		issues := openspec.ValidateChange(c.Dir, step.ChangeName)
		for _, is := range issues {
			fmt.Fprintln(cli.stderr(), "INVALID:", is.String())
		}
		if len(issues) > 0 {
			return fmt.Errorf("openspec validation failed with %d issue(s)", len(issues))
		}
		fmt.Fprintln(cli.stdout(), "openspec validation OK")
		return nil

	case ctxclient.NextStepWriteSpec, ctxclient.NextStepLaunchAgent:
		chat := ChatCmd{
			Agent:    c.Agent,
			Dir:      c.Dir,
			Sock:     c.Sock,
			HarnessD: c.HarnessD,
			HookBin:  c.HookBin,
			NoAutoD:  c.NoAutoD,
		}
		return chat.Run(cli)

	case ctxclient.NextStepRunChecks:
		plan, err := harness.LoadChecksPlan(c.Dir)
		if err != nil {
			return err
		}
		results, passed := harness.RunChecks(ctx, c.Dir, plan)
		for _, r := range results {
			status := "PASS"
			if !r.Passed {
				status = "FAIL"
			}
			fmt.Fprintf(cli.stdout(), "[%s] %s (%dms, exit=%d)\n", status, r.Name, r.DurationMS, r.ExitCode)
		}
		if !passed {
			return fmt.Errorf("verification checks failed")
		}
		return nil

	case ctxclient.NextStepArchiveChange:
		dst, err := openspec.ArchiveChange(c.Dir, step.ChangeName)
		if err != nil {
			return err
		}
		fmt.Fprintf(cli.stdout(), "Archived change to: %s\n", dst)
		return nil

	default:
		fmt.Fprintf(cli.stdout(), "Action requires manual input; run: %s\n", step.CLICommand)
		return nil
	}
}

type StatusCmd struct{}

func (c *StatusCmd) Run(cli *CLI) error {
	cl := cli.client()
	ctx := context.Background()
	h, err := cl.DoJSON(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), "health:", string(h))
	if cli.Token != "" {
		me, err := cl.DoJSON(ctx, http.MethodGet, "/api/v1/me", nil)
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), "me:", string(me))
	}
	return nil
}

type SyncCmd struct {
	Source              string `help:"Specific source name to sync (empty = all enabled)"`
	RepublishOpenViking bool   `help:"Rebuild OpenViking viking://resources/ from Postgres"`
}

func (c *SyncCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/sources/sync", map[string]any{
		"source_name":          c.Source,
		"republish_openviking": c.RepublishOpenViking,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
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
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/search?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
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

func (c *SpecValidateCmd) Run(cli *CLI) error {
	var issues []openspec.Issue
	if c.Change != "" {
		issues = openspec.ValidateChange(c.Dir, c.Change)
	} else {
		issues = openspec.ValidateAllActive(c.Dir)
	}
	if len(issues) > 0 {
		for _, is := range issues {
			fmt.Fprintln(cli.stderr(), "INVALID:", is.String())
		}
		return fmt.Errorf("openspec validation failed with %d issue(s)", len(issues))
	}
	fmt.Fprintln(cli.stdout(), "openspec validation OK")
	return nil
}

type SpecArchiveCmd struct {
	Change string `arg:"" help:"Change name under openspec/changes/"`
	Dir    string `default:"." help:"Repository root containing openspec/"`
}

func (c *SpecArchiveCmd) Run(cli *CLI) error {
	dst, err := openspec.ArchiveChange(c.Dir, c.Change)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), "Archived change to:", dst)
	return nil
}

type SpecListCmd struct{}

func (c *SpecListCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/specs", nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type SpecApproveCmd struct {
	Slug string `arg:"" help:"Spec slug"`
	SHA  string `required:"" help:"Expected current_sha256"`
	Rev  int64  `required:"" help:"Expected revision"`
}

func (c *SpecApproveCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/specs/"+url.PathEscape(c.Slug)+"/approve", map[string]any{
		"expected_sha256":   c.SHA,
		"expected_revision": c.Rev,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalCmd struct {
	List    ProposalListCmd    `cmd:"" help:"List proposals"`
	Approve ProposalApproveCmd `cmd:"" help:"Approve a pending proposal by exact SHA-256"`
	Reject  ProposalRejectCmd  `cmd:"" help:"Reject a pending proposal by exact SHA-256"`
}

type ProposalListCmd struct {
	Status string `default:"pending" help:"Filter status: pending, approved, rejected"`
}

func (c *ProposalListCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/proposals?status="+url.QueryEscape(c.Status), nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalApproveCmd struct {
	ID  string `arg:"" help:"Proposal ID"`
	SHA string `required:"" help:"Expected blob_sha256"`
}

func (c *ProposalApproveCmd) Run(cli *CLI) error {
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/proposals/"+url.PathEscape(c.ID)+"/approve", map[string]any{
		"expected_sha256": c.SHA,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type ProposalRejectCmd struct {
	ID     string `arg:"" help:"Proposal ID"`
	SHA    string `required:"" help:"Expected blob_sha256"`
	Reason string `help:"Optional rejection rationale"`
}

func (c *ProposalRejectCmd) Run(cli *CLI) error {
	payload := map[string]any{
		"expected_sha256": c.SHA,
	}
	if c.Reason != "" {
		payload["reason"] = c.Reason
	}
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/proposals/"+url.PathEscape(c.ID)+"/reject", payload)
	if err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), string(out))
	return nil
}

type WorktreeCmd struct {
	Prepare WorktreePrepareCmd `cmd:"" help:"Create a dedicated git worktree with SDD session binding"`
	Phase   WorktreePhaseCmd   `cmd:"" help:"Update the SDD phase of an existing worktree and refresh .context/brief.md"`
}

type WorktreePrepareCmd struct {
	Repo       string `required:"" help:"Path to base git repository"`
	Branch     string `required:"" help:"New branch name for the task worktree"`
	BaseRef    string `default:"HEAD" help:"Base commit or branch"`
	Dir        string `default:"/workspace/worktrees" help:"Parent directory for worktrees"`
	Phase      string `default:"implement" enum:"spec,implement,review" help:"SDD phase"`
	Spec       string `help:"Spec slug to pin from control-plane"`
	PinnedPath string `help:"Relative path of frozen spec file inside repo"`
	Actor      string `env:"SDD_ACTOR_ID" default:"dev"`
}

func (c *WorktreePrepareCmd) Run(cli *CLI) error {
	res, err := ctxclient.PrepareWorktree(context.Background(), cli.client(), ctxclient.PrepareWorktreeOptions{
		Repo:       c.Repo,
		Branch:     c.Branch,
		BaseRef:    c.BaseRef,
		Dir:        c.Dir,
		Phase:      contracts.SDDPhase(c.Phase),
		SpecSlug:   c.Spec,
		PinnedPath: c.PinnedPath,
		Actor:      c.Actor,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Prepared SDD worktree: %s (phase=%s, spec=%s, approved=%v)\n", res.TargetDir, res.Binding.Phase, res.Binding.SpecSlug, res.Binding.SpecApproved)
	return nil
}

type WorktreePhaseCmd struct {
	Dir   string `default:"." help:"Worktree directory to update"`
	Phase string `arg:"" enum:"spec,implement,review" help:"Target SDD phase: spec, implement, or review"`
}

func (c *WorktreePhaseCmd) Run(cli *CLI) error {
	b, err := ctxclient.UpdateWorktreePhase(c.Dir, contracts.SDDPhase(c.Phase))
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Updated SDD worktree phase: %s (phase=%s, spec=%s)\n", b.WorktreeRoot, b.Phase, b.SpecSlug)
	return nil
}

type ChatCmd struct {
	Agent    string `help:"Interactive agent CLI to launch: agy, codex, or pigo (defaults to saved preference)"`
	Dir      string `default:"." help:"Worktree directory to run the agent in"`
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"harnessd Unix socket path"`
	HarnessD string `help:"Path to harnessd binary (auto-detected next to ctx)"`
	HookBin  string `help:"Path to harness-hook binary (auto-detected next to ctx)"`
	NoAutoD  bool   `help:"Do not auto-start harnessd if socket is missing"`
}

func (c *ChatCmd) Run(cli *CLI) error {
	cfg, err := cli.resolvedConfig(c.Agent, "")
	if err != nil && c.Agent != "" && !ctxclient.IsValidAgent(c.Agent) {
		return err
	}
	cmd, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		Agent:           cfg.DefaultAgent,
		WorkDir:         c.Dir,
		SockPath:        c.Sock,
		ControlPlaneURL: cfg.ControlPlaneURL,
		Token:           cli.Token,
		HarnessDBin:     c.HarnessD,
		HookBin:         c.HookBin,
		NoAutoStart:     c.NoAutoD,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cli.stdout(), "Launching %s in %s (harnessd=%s, control-plane=%s)\n", cmd.Path, cmd.Dir, c.Sock, cfg.ControlPlaneURL)
	if cli.in != nil {
		cmd.Stdin = cli.in
	} else {
		cmd.Stdin = os.Stdin
	}
	cmd.Stdout = cli.stdout()
	cmd.Stderr = cli.stderr()
	return cmd.Run()
}

type TuiCmd struct {
	Repo        string `default:"." help:"Repository or worktree directory"`
	Agent       string `help:"Default interactive agent CLI override (agy, codex, pigo)"`
	Sock        string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"harnessd Unix socket path"`
	HarnessD    string `help:"Path to harnessd binary"`
	HookBin     string `help:"Path to harness-hook binary"`
	NoAutoD     bool   `help:"Do not auto-start harnessd when launching agents"`
	Headless    bool   `hidden:"" help:"Run headless smoke initialization for automated tests"`
	OpenTUI     bool   `name:"opentui" help:"Launch the OpenTUI workspace preview"`
	OpenTUIDir  string `name:"opentui-dir" env:"SDD_OPENTUI_DIR" help:"Directory of the OpenTUI client"`
	BridgeStdio bool   `hidden:"" help:"Serve the OpenTUI bridge protocol on stdio"`
}

func (c *TuiCmd) Run(cli *CLI) error {
	cfg, err := cli.resolvedConfig(c.Agent, "")
	if err != nil && c.Agent != "" && !ctxclient.IsValidAgent(c.Agent) {
		return err
	}
	inFile := cli.in
	if inFile == nil {
		inFile = os.Stdin
	}
	outFile := os.Stdout
	if f, ok := cli.out.(*os.File); ok && f != nil {
		outFile = f
	}
	if c.OpenTUI || c.BridgeStdio {
		return c.runOpenTUI(cli, cfg, inFile, outFile)
	}
	return workbench.Run(workbench.Config{
		ControlPlaneURL:   cfg.ControlPlaneURL,
		Token:             cli.Token,
		RepoDir:           c.Repo,
		DefaultAgent:      cfg.DefaultAgent,
		WorktreeParentDir: cfg.WorktreeParentDir,
		ManagedRepos:      cfg.ManagedRepos,
		SockPath:          c.Sock,
		HarnessDBin:       c.HarnessD,
		HookBin:           c.HookBin,
		NoAutoDaemon:      c.NoAutoD,
	}, inFile, outFile, c.Headless)
}

const conciseUsage = `ctx - sdd-harness developer CLI

Quick workflow:
  ctx                     Launch interactive Operator TUI (TTY)
  ctx start <slug>        Create feat/<slug> worktree + OpenSpec skeleton
  ctx next [--run|--json] Show or run the single recommended next step
  ctx go                  Launch your default coding agent wired to harnessd

Additional commands:
  status, sync, search, spec, proposal, worktree, chat, tui
Run "ctx --help" for full flags and subcommands.
`

func runCLI(args []string, in *os.File, out, errOut io.Writer) error {
	if len(args) == 0 {
		outFile, isOutFile := out.(*os.File)
		if workbench.IsTerminal(in) && isOutFile && workbench.IsTerminal(outFile) {
			args = []string{"tui"}
		} else {
			_, err := io.WriteString(out, conciseUsage)
			return err
		}
	}

	var cli CLI
	cli.in = in
	cli.out = out
	cli.errOut = errOut

	parser, err := kong.New(&cli,
		kong.Name("ctx"),
		kong.Description("sdd-harness developer CLI"),
		kong.Writers(out, errOut),
		kong.Exit(func(int) {}),
	)
	if err != nil {
		return err
	}
	kctx, err := parser.Parse(args)
	if err != nil {
		return err
	}
	return kctx.Run(&cli)
}

func main() {
	if err := runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
