package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/tui/workbench"
	"github.com/sdd-harness/sdd-harness/internal/workspacebridge"
)

func (c *TuiCmd) runOpenTUI(cli *CLI, cfg ctxclient.UserConfig, stdin, stdout *os.File) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	server, err := workspacebridge.New(workspacebridge.Config{
		RepoDir: c.Repo, Agent: cfg.DefaultAgent, ManagedRepos: cfg.ManagedRepos,
		WorktreeParentDir: cfg.WorktreeParentDir, ControlPlaneURL: cfg.ControlPlaneURL, Token: cli.Token,
		SocketPath: c.Sock, HarnessDBin: c.HarnessD, HookBin: c.HookBin, NoAutoDaemon: c.NoAutoD,
	})
	if err != nil {
		return err
	}
	if c.BridgeStdio {
		return server.Serve(ctx, stdin, cli.stdout())
	}
	if !workbench.IsTerminal(stdin) || !workbench.IsTerminal(stdout) {
		return workbench.ErrNoTTY
	}
	bun, err := exec.LookPath("bun")
	if err != nil {
		return errors.New("the OpenTUI preview requires Bun. Install Bun, then run make opentui-install")
	}
	uiDir, err := openTUIDirectory(c.OpenTUIDir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(uiDir, "node_modules", "@opentui", "solid")); err != nil {
		return errors.New("OpenTUI dependencies are missing. Run make opentui-install")
	}

	// Keep the socket path below the Unix sockaddr length limit on macOS and Linux.
	socketDir, err := os.MkdirTemp("/tmp", "sdd-tui-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(socketDir)
	socket := filepath.Join(socketDir, "bridge.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	var worker sync.WaitGroup
	worker.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			closeOnExit := context.AfterFunc(ctx, func() { _ = conn.Close() })
			_ = server.Serve(ctx, conn, timedSocket{conn})
			closeOnExit()
			_ = conn.Close()
		}
	})
	defer func() {
		stop()
		_ = listener.Close()
		worker.Wait()
	}()

	cmd := exec.CommandContext(ctx, bun, "src/index.tsx")
	cmd.Dir = uiDir
	cmd.Env = openTUIEnvironment(socket, os.Environ())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, cli.stderr()
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("OpenTUI exited: %w", err)
	}
	return nil
}

type timedSocket struct{ net.Conn }

func (w timedSocket) Write(data []byte) (int, error) {
	if err := w.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return 0, err
	}
	return w.Conn.Write(data)
}

func openTUIDirectory(override string) (string, error) {
	var candidates []string
	if override != "" {
		candidates = append(candidates, override)
	} else {
		if exe, err := os.Executable(); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), "..", "ui", "opentui"))
		}
		candidates = append(candidates, filepath.Join("ui", "opentui"))
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "src", "index.tsx")); err == nil {
			return filepath.Abs(dir)
		}
	}
	return "", errors.New("OpenTUI client not found. Launch from the sdd-harness checkout or set --opentui-dir")
}

func openTUIEnvironment(socket string, parent []string) []string {
	env := []string{"SDD_WORKSPACE_SOCKET=" + socket}
	for _, entry := range parent {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "HOME", "PATH", "USER", "TMPDIR", "LANG", "TERM", "COLORTERM", "TERM_PROGRAM", "TERMINFO", "TERMINFO_DIRS", "NO_COLOR", "COLORFGBG", "SSH_TTY", "TMUX", "WT_SESSION", "XDG_CONFIG_HOME":
			env = append(env, entry)
		default:
			if strings.HasPrefix(key, "LC_") {
				env = append(env, entry)
			}
		}
	}
	return env
}
