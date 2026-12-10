package contracts

import (
	"strings"
	"testing"
)

func TestFormatExecutionReportMarkdown_Full(t *testing.T) {
	md := FormatExecutionReportMarkdown(ExecutionReport{
		CommitSHA:    "abc1234",
		Summary:      "Implemented mechanical execution reports",
		FilesChanged: []string{"internal/api/tasks.go", "cmd/ctx/agent_close.go", "internal/api/tasks.go"},
		ChecksPassed: []string{"go test -race", "arch check"},
	})

	for _, want := range []string{
		"### Execution Report",
		"**Commit:** `abc1234`",
		"**Summary:** Implemented mechanical execution reports",
		"**Files Changed:**",
		"- `internal/api/tasks.go`",
		"- `cmd/ctx/agent_close.go`",
		"**Checks Passed:**",
		"- go test -race",
		"- arch check",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected markdown to contain %q, got:\n%s", want, md)
		}
	}
	if strings.Count(md, "internal/api/tasks.go") != 1 {
		t.Fatalf("expected duplicate file to be deduplicated, got:\n%s", md)
	}
}

func TestFormatExecutionReportMarkdown_Empty(t *testing.T) {
	if got := FormatExecutionReportMarkdown(ExecutionReport{}); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
	if got := FormatExecutionReportMarkdown(ExecutionReport{
		CommitSHA:    "   ",
		Summary:      "\t",
		FilesChanged: []string{"", "  "},
		ChecksPassed: []string{" "},
	}); got != "" {
		t.Fatalf("expected empty string for whitespace-only report, got %q", got)
	}
}
