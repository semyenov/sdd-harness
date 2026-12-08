package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunHookArgsFailClosedWhenDaemonMissing(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "missing.sock")
	var stdout, stderr bytes.Buffer
	in := strings.NewReader(`{"tool_name":"run_command","tool_input":{"command":"ls"}}`)

	_ = runHookArgs([]string{"--agent=agy", "--event=pre_tool", "--sock=" + sock}, in, &stdout, &stderr)
	out := stdout.String()
	if !strings.Contains(out, `"decision":"deny"`) || !strings.Contains(out, "fail-closed") {
		t.Fatalf("expected fail-closed deny JSON, got stdout=%q stderr=%q", out, stderr.String())
	}
}
