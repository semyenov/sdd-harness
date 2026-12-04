package workbench

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// SupportedClients lists supported local interactive clients in chooser display order.
var SupportedClients = []string{"codex", "agy", "pigo"}

// CallbackVerification reports whether an installed client has verified callback support
// for the active harness and context-delivery policies.
type CallbackVerification struct {
	Verified bool
	Reason   string
	Missing  []string
}

// ClientStatus describes availability and eligibility for one supported client in the chooser.
type ClientStatus struct {
	Client      string
	Label       string
	BinaryPath  string
	Installed   bool
	Eligible    bool
	IsDefault   bool
	Reason      string
	Remediation string
}

// PreflightReport captures all prerequisite checks immediately before client handoff.
type PreflightReport struct {
	Origin        TaskOrigin
	SessionOK     bool
	SessionReason string
	ContextFresh  bool
	ContextReason string
	Remediation   string
	Clients       []ClientStatus
}

// PreflightOptions configures executable lookup and callback verification policies.
type PreflightOptions struct {
	DefaultAgent            string
	RequireContextCallbacks bool
	LookPath                func(string) (string, error)
	CallbackVerifier        func(client, binaryPath, workDir string) CallbackVerification
	BuildCommand            func(ctxclient.AgentLaunchOptions) (*exec.Cmd, error)
}

func clientDisplayName(client string) string {
	switch client {
	case "codex":
		return "Codex"
	case "agy":
		return "Antigravity (agy)"
	case "pigo":
		return "Pi Go (pi-go)"
	default:
		return client
	}
}

func resolveClientBinary(client string, lookPath func(string) (string, error)) (string, error) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if client == "pigo" {
		if selfPath, err := os.Executable(); err == nil {
			sibling := filepath.Join(filepath.Dir(selfPath), "pi-go")
			if info, err := os.Stat(sibling); err == nil && !info.IsDir() {
				return sibling, nil
			}
		}
		return lookPath("pi-go")
	}
	return lookPath(client)
}

// DefaultCallbackVerifier enforces documented runtime hook callback support.
// Generated configuration files alone are never treated as runtime proof.
func DefaultCallbackVerifier(client, binaryPath, _ string) CallbackVerification {
	if strings.TrimSpace(binaryPath) == "" {
		return CallbackVerification{
			Verified: false,
			Reason:   "Client executable is not installed.",
		}
	}
	switch client {
	case "agy":
		// agy wires SessionStart, PreInvocation (before_turn), PreToolUse, PostToolUse, Stop.
		return CallbackVerification{Verified: true}
	case "codex":
		// codex wires SessionStart, UserPromptSubmit (before_turn), PreToolUse, PostToolUse, Stop.
		return CallbackVerification{Verified: true}
	case "pigo":
		// pigo currently declares only before_tool, after_tool, and turn_complete;
		// it lacks verified SessionStart and BeforeTurn delivery equivalents.
		return CallbackVerification{
			Verified: false,
			Reason:   "pigo/pi-go lacks verified SessionStart and BeforeTurn callback equivalents (only tool and turn_complete hooks are defined).",
			Missing:  []string{"SessionStart", "BeforeTurn"},
		}
	default:
		return CallbackVerification{
			Verified: false,
			Reason:   fmt.Sprintf("Unsupported client %q.", client),
		}
	}
}

// PreflightLocalClients validates task/worktree/change identity, explicit session binding
// (rejecting discovery-only fallbacks), context freshness, installed executables, and
// required harness callback verification.
func PreflightLocalClients(origin TaskOrigin, opts PreflightOptions) PreflightReport {
	report := PreflightReport{Origin: origin}
	origin.WorkDir = CanonicalPath(origin.WorkDir)
	origin.ChangeName = strings.TrimSpace(origin.ChangeName)
	report.Origin = origin

	// 1. Validate canonical worktree and exact change directory membership.
	if origin.WorkDir == "" {
		report.SessionReason = "Task worktree path is missing."
		report.Remediation = "Select a valid task worktree before launching a local client."
	} else if origin.ChangeName == "" {
		report.SessionReason = "No exact OpenSpec change is selected for this task."
		report.Remediation = "Create or select a specific OpenSpec change and bind it via Sync context or Switch phase."
	} else {
		changeDir := filepath.Join(origin.WorkDir, "openspec", "changes", origin.ChangeName)
		if info, err := os.Stat(changeDir); err != nil || !info.IsDir() {
			report.SessionReason = fmt.Sprintf("Change %q does not belong to worktree %s.", origin.ChangeName, origin.WorkDir)
			report.Remediation = "Refresh tasks or scaffold the OpenSpec change in this worktree."
		} else {
			// 2. Require explicit session binding in .context/session.json.
			// Discovery guesses from branch name or recency never authorize handoff.
			sess, err := ctxclient.LoadSessionBinding(origin.WorkDir)
			switch {
			case err != nil:
				report.SessionReason = "Missing or unreadable .context/session.json binding; discovery inference cannot authorize launch."
				report.Remediation = "Run Sync context or Switch phase to bind this worktree and exact change explicitly."
			case CanonicalPath(sess.WorktreeRoot) != origin.WorkDir:
				report.SessionReason = fmt.Sprintf("Session worktree binding mismatch (bound to %q, selected %q).", sess.WorktreeRoot, origin.WorkDir)
				report.Remediation = "Run Sync context in the selected worktree to repair the session binding."
			case strings.TrimSpace(sess.SpecSlug) == "":
				report.SessionReason = "Session has no explicit change binding (spec_slug is empty); discovery fallback is blocked."
				report.Remediation = fmt.Sprintf("Run Sync context or Switch phase to bind %q explicitly.", origin.ChangeName)
			case strings.TrimSpace(sess.SpecSlug) != origin.ChangeName:
				report.SessionReason = fmt.Sprintf("Session is bound to %q, not selected change %q.", sess.SpecSlug, origin.ChangeName)
				report.Remediation = fmt.Sprintf("Reconcile or switch session binding to %q before launching a local client.", origin.ChangeName)
			default:
				report.SessionOK = true
			}

			// 3. Verify fresh materialized context (.context/brief.md present and not drifted).
			briefExists, drifted := worktreeBriefDrifted(origin.WorkDir, sess)
			switch {
			case !briefExists:
				report.ContextReason = "Materialized context (.context/brief.md) is missing."
				if report.Remediation == "" {
					report.Remediation = "Run Sync context to materialize .context/brief.md before launch."
				}
			case drifted:
				report.ContextReason = "Worktree context has specification drift."
				if report.Remediation == "" {
					report.Remediation = "Run Sync context to refresh drifted specification context."
				}
			default:
				report.ContextFresh = true
			}
		}
	}

	verifier := opts.CallbackVerifier
	if verifier == nil {
		verifier = DefaultCallbackVerifier
	}

	// 4. Evaluate each supported client independently.
	for _, client := range SupportedClients {
		st := ClientStatus{
			Client:    client,
			Label:     clientDisplayName(client),
			IsDefault: client == opts.DefaultAgent,
		}
		binPath, err := resolveClientBinary(client, opts.LookPath)
		if err != nil || strings.TrimSpace(binPath) == "" {
			st.Installed = false
			st.Eligible = false
			st.Reason = fmt.Sprintf("Executable for %s is not installed on PATH.", st.Label)
			st.Remediation = fmt.Sprintf("Install %s or choose another eligible client.", st.Label)
			report.Clients = append(report.Clients, st)
			continue
		}
		st.Installed = true
		st.BinaryPath = binPath

		if opts.RequireContextCallbacks {
			cb := verifier(client, binPath, origin.WorkDir)
			if !cb.Verified {
				st.Eligible = false
				st.Reason = cb.Reason
				if st.Reason == "" {
					st.Reason = "Required harness callbacks are not verified for this client."
				}
				st.Remediation = "Use a client with verified SessionStart and BeforeTurn hook support, or verify hook integration."
				report.Clients = append(report.Clients, st)
				continue
			}
		}

		if !report.SessionOK {
			st.Eligible = false
			st.Reason = report.SessionReason
			st.Remediation = report.Remediation
		} else if !report.ContextFresh {
			st.Eligible = false
			st.Reason = report.ContextReason
			st.Remediation = report.Remediation
		} else {
			st.Eligible = true
			st.Reason = "Ready (explicit binding, fresh context, verified hooks)"
		}
		report.Clients = append(report.Clients, st)
	}
	return report
}

// PrepareClientLaunch re-runs preflight immediately before process handoff, prepares
// worktree hooks/MCP/harnessd via existing ctxclient operations, and returns the child
// command scoped to origin.WorkDir without copying prompts or secrets into arguments.
func PrepareClientLaunch(origin TaskOrigin, client string, preflightOpts PreflightOptions, launchOpts ctxclient.AgentLaunchOptions) (*exec.Cmd, error) {
	report := PreflightLocalClients(origin, preflightOpts)
	if !report.SessionOK {
		return nil, errors.New(report.SessionReason)
	}
	if !report.ContextFresh {
		return nil, errors.New(report.ContextReason)
	}
	var chosen *ClientStatus
	for i := range report.Clients {
		if report.Clients[i].Client == client {
			chosen = &report.Clients[i]
			break
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("unsupported local client %q", client)
	}
	if !chosen.Eligible {
		return nil, errors.New(chosen.Reason)
	}

	launchOpts.Agent = client
	launchOpts.WorkDir = report.Origin.WorkDir
	builder := preflightOpts.BuildCommand
	if builder == nil {
		builder = ctxclient.BuildAgentCommand
	}
	cmd, err := builder(launchOpts)
	if err != nil {
		return nil, fmt.Errorf("prepare %s hooks/harness: %w", client, err)
	}
	if cmd == nil {
		return nil, fmt.Errorf("prepare %s command: nil command returned", client)
	}
	// Ensure resolved executable and worktree root are explicit without adding prompt args.
	if chosen.BinaryPath != "" && (cmd.Path == client || filepath.Base(cmd.Path) == client || (client == "pigo" && filepath.Base(cmd.Path) == "pi-go")) {
		cmd.Path = chosen.BinaryPath
		if len(cmd.Args) > 0 {
			cmd.Args[0] = chosen.BinaryPath
		}
	}
	cmd.Dir = report.Origin.WorkDir
	return cmd, nil
}
