package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/tui/workbench"
)

func TestTuiRoutingDefaultVsExplicitOpenTUIHasNoSilentFallback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := t.TempDir()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	// Default `ctx tui` does not require Bun and returns ErrNoTTY on non-TTY pipes.
	var out, errOut bytes.Buffer
	t.Setenv("PATH", "")
	err = runCLI([]string{"tui", "--repo", repo}, r, w, &errOut)
	if !errors.Is(err, workbench.ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY for default ctx tui without Bun, got %v", err)
	}

	// Explicit `ctx tui --opentui` routes to OpenTUI launcher and returns ErrNoTTY on non-TTY pipes
	// without silently falling back to Go TUI.
	out.Reset()
	errOut.Reset()
	err = runCLI([]string{"tui", "--opentui", "--repo", repo}, r, w, &errOut)
	if !errors.Is(err, workbench.ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY for explicit ctx tui --opentui, got %v", err)
	}

	// Headless default `ctx tui --headless` succeeds without Bun on PATH.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"tui", "--headless", "--repo", repo}, r, &out, &errOut); err != nil {
		t.Fatalf("expected headless default Go TUI to run without Bun, got %v", err)
	}

	// Explicit OpenTUI directory lookup fails explicitly when missing (never silently selects Go).
	if _, err := openTUIDirectory(t.TempDir()); err == nil || !strings.Contains(err.Error(), "OpenTUI client not found") {
		t.Fatalf("expected explicit OpenTUI not-found error, got %v", err)
	}
}
