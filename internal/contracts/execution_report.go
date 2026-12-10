package contracts

import (
	"fmt"
	"strings"
)

// ExecutionReport captures structured execution evidence attached when closing a task.
type ExecutionReport struct {
	CommitSHA    string   `json:"commit_sha,omitempty"`
	Summary      string   `json:"summary,omitempty"`
	FilesChanged []string `json:"files_changed,omitempty"`
	ChecksPassed []string `json:"checks_passed,omitempty"`
}

// IsEmpty reports whether the execution report contains no non-whitespace content.
func (r ExecutionReport) IsEmpty() bool {
	if strings.TrimSpace(r.CommitSHA) != "" || strings.TrimSpace(r.Summary) != "" {
		return false
	}
	for _, f := range r.FilesChanged {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	for _, c := range r.ChecksPassed {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// FormatExecutionReportMarkdown renders an ExecutionReport as a deterministic Markdown note.
// Returns an empty string when all fields are empty or whitespace-only.
func FormatExecutionReportMarkdown(r ExecutionReport) string {
	if r.IsEmpty() {
		return ""
	}
	var b strings.Builder
	b.WriteString("### Execution Report\n")

	if sha := strings.TrimSpace(r.CommitSHA); sha != "" {
		fmt.Fprintf(&b, "\n- **Commit:** `%s`\n", sha)
	}
	if summary := strings.TrimSpace(r.Summary); summary != "" {
		fmt.Fprintf(&b, "\n**Summary:** %s\n", summary)
	}

	files := cleanReportList(r.FilesChanged)
	if len(files) > 0 {
		b.WriteString("\n**Files Changed:**\n")
		for _, f := range files {
			fmt.Fprintf(&b, "- `%s`\n", f)
		}
	}

	checks := cleanReportList(r.ChecksPassed)
	if len(checks) > 0 {
		b.WriteString("\n**Checks Passed:**\n")
		for _, c := range checks {
			fmt.Fprintf(&b, "- %s\n", c)
		}
	}

	return strings.TrimSpace(b.String())
}

func cleanReportList(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
