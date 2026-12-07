package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/tui/inlinehelper"
)

func TestWave4LegacyTuiRemovedAndInlineHelperPreserved(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"tui"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected removed `ctx tui` subcommand to fail, got nil error")
	}

	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"--help"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx --help failed: %v", err)
	}
	help := out.String()
	if strings.Contains(help, "\n  tui ") || strings.Contains(help, "Operator TUI") {
		t.Fatalf("expected legacy TUI absent from ctx --help:\n%s", help)
	}

	if inlinehelper.IsTerminal(nil) {
		t.Fatalf("expected inlinehelper.IsTerminal(nil) == false")
	}
}
