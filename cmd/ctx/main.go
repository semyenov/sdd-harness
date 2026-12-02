// Command ctx is the developer CLI for managing control-plane sync, search,
// spec/proposal SHA-256 approvals, SDD worktree preparation, and interactive TUI.
package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"github.com/alecthomas/kong"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/tui"
)

type CLI struct {
	URL   string `env:"CONTROL_PLANE_URL" default:"http://127.0.0.1:8080" help:"Control plane base URL"`
	Token string `env:"CONTROL_PLANE_TOKEN" help:"Bearer authentication token"`

	Status   StatusCmd   `cmd:"" help:"Check control-plane health and current actor"`
	Sync     SyncCmd     `cmd:"" help:"Trigger Git/Confluence sync or OpenViking rebuild"`
	Search   SearchCmd   `cmd:"" help:"Search active confirmed and team materials"`
	Spec     SpecCmd     `cmd:"" help:"Inspect and approve OpenSpec specifications"`
	Proposal ProposalCmd `cmd:"" help:"Inspect, approve, and reject team proposals"`
	Worktree WorktreeCmd `cmd:"" help:"Manage SDD-bound git worktrees with .context/"`
	Chat     ChatCmd     `cmd:"" help:"Launch an interactive agent (agy, codex, pigo) wired to harnessd inside a worktree"`
	Tui      TuiCmd      `cmd:"" name:"tui" help:"Launch the full-lifecycle interactive Operator TUI workbench"`
}

func (cli *CLI) client() *ctxclient.Client {
	return ctxclient.New(cli.URL, cli.Token)
}

type StatusCmd struct{}

func (c *StatusCmd) Run(cli *CLI) error {
	cl := cli.client()
	ctx := context.Background()
	h, err := cl.DoJSON(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		return err
	}
	fmt.Println("health:", string(h))
	if cli.Token != "" {
		me, err := cl.DoJSON(ctx, http.MethodGet, "/api/v1/me", nil)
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
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/sources/sync", map[string]any{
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
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/search?"+q.Encode(), nil)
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
	out, err := cli.client().DoJSON(context.Background(), http.MethodGet, "/api/v1/specs", nil)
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
	out, err := cli.client().DoJSON(context.Background(), http.MethodPost, "/api/v1/specs/"+url.PathEscape(c.Slug)+"/approve", map[string]any{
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
	fmt.Println(string(out))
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
	fmt.Println(string(out))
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
	fmt.Println(string(out))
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
	fmt.Printf("Prepared SDD worktree: %s (phase=%s, spec=%s, approved=%v)\n", res.TargetDir, res.Binding.Phase, res.Binding.SpecSlug, res.Binding.SpecApproved)
	return nil
}

type WorktreePhaseCmd struct {
	Dir   string `default:"." help:"Worktree directory to update"`
	Phase string `arg:"" enum:"spec,implement,review" help:"Target SDD phase: spec, implement, or review"`
}

func (c *WorktreePhaseCmd) Run(_ *CLI) error {
	b, err := ctxclient.UpdateWorktreePhase(c.Dir, contracts.SDDPhase(c.Phase))
	if err != nil {
		return err
	}
	fmt.Printf("Updated SDD worktree phase: %s (phase=%s, spec=%s)\n", b.WorktreeRoot, b.Phase, b.SpecSlug)
	return nil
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
	cmd, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		Agent:           c.Agent,
		WorkDir:         c.Dir,
		SockPath:        c.Sock,
		ControlPlaneURL: cli.URL,
		Token:           cli.Token,
		HarnessDBin:     c.HarnessD,
		HookBin:         c.HookBin,
		NoAutoStart:     c.NoAutoD,
	})
	if err != nil {
		return err
	}
	fmt.Printf("Launching %s in %s (harnessd=%s, control-plane=%s)\n", cmd.Path, cmd.Dir, c.Sock, cli.URL)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

type TuiCmd struct {
	Repo     string `default:"." help:"Repository or worktree directory"`
	Agent    string `default:"agy" enum:"agy,codex,pigo" help:"Default interactive agent CLI"`
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"harnessd Unix socket path"`
	HarnessD string `help:"Path to harnessd binary"`
	HookBin  string `help:"Path to harness-hook binary"`
	NoAutoD  bool   `help:"Do not auto-start harnessd when launching agents"`
	Headless bool   `hidden:"" help:"Run headless smoke initialization for automated tests"`
}

func (c *TuiCmd) Run(cli *CLI) error {
	return tui.Run(tui.Config{
		ControlPlaneURL: cli.URL,
		Token:           cli.Token,
		RepoDir:         c.Repo,
		DefaultAgent:    c.Agent,
		SockPath:        c.Sock,
		HarnessDBin:     c.HarnessD,
		HookBin:         c.HookBin,
		NoAutoDaemon:    c.NoAutoD,
	}, os.Stdin, os.Stdout, c.Headless)
}

func main() {
	var cli CLI
	ctx := kong.Parse(&cli, kong.Name("ctx"), kong.Description("sdd-harness developer CLI"))
	if err := ctx.Run(&cli); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
