package harness

import (
	"slices"
	"testing"
)

func TestCheckOneShotEscalation_CriticalPaths(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
	}{
		{
			name:  "internal/store",
			paths: []string{"internal/store/db.go"},
		},
		{
			name:  "internal/store/migrations",
			paths: []string{"internal/store/migrations/001_init.sql"},
		},
		{
			name:  "internal/security",
			paths: []string{"internal/security/redact.go"},
		},
		{
			name:  "internal/harness",
			paths: []string{"internal/harness/policy.go"},
		},
		{
			name:  "normalized leading dot-slash and windows separators",
			paths: []string{`.\internal\security\scanner.go`},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := CheckOneShotEscalation(tc.paths, 2)
			if !res.Escalate {
				t.Fatalf("expected Escalate=true for %v, got false", tc.paths)
			}
			if res.Reason != ReasonOneShotCriticalPath {
				t.Fatalf("expected Reason=%q, got %q", ReasonOneShotCriticalPath, res.Reason)
			}
			if len(res.CriticalPaths) != 1 {
				t.Fatalf("expected 1 critical path, got %v", res.CriticalPaths)
			}
		})
	}
}

func TestCheckOneShotEscalation_CriticalPathTakesPriorityOverScope(t *testing.T) {
	paths := []string{
		"cmd/ctx/main.go",
		"internal/cli/run.go",
		"internal/render/page.go",
		"internal/harness/oneshot_escalation.go",
	}

	res := CheckOneShotEscalation(paths, 2)
	if !res.Escalate {
		t.Fatal("expected Escalate=true")
	}
	if res.Reason != ReasonOneShotCriticalPath {
		t.Fatalf("expected Reason=%q, got %q", ReasonOneShotCriticalPath, res.Reason)
	}
}

func TestCheckOneShotEscalation_SimilarPrefixDoesNotFalsePositive(t *testing.T) {
	paths := []string{
		"internal/harness2/helper.go",
		"internal/storefront/view.go",
	}

	res := CheckOneShotEscalation(paths, 2)
	if res.Escalate {
		t.Fatalf("expected Escalate=false, got true with reason=%q", res.Reason)
	}
	if res.Reason != "" {
		t.Fatalf("expected empty reason, got %q", res.Reason)
	}
}

func TestCheckOneShotEscalation_ScopeExceeded(t *testing.T) {
	t.Run("default maxComponents when zero or negative", func(t *testing.T) {
		paths := []string{
			"cmd/ctx/main.go",
			"internal/cli/run.go",
			"internal/render/page.go",
		}

		res := CheckOneShotEscalation(paths, 0)
		if !res.Escalate {
			t.Fatal("expected Escalate=true")
		}
		if res.Reason != ReasonOneShotScopeExceeded {
			t.Fatalf("expected Reason=%q, got %q", ReasonOneShotScopeExceeded, res.Reason)
		}
		if res.MaxComponents != DefaultOneShotMaxComponents {
			t.Fatalf("expected MaxComponents=%d, got %d", DefaultOneShotMaxComponents, res.MaxComponents)
		}
		wantComponents := []string{"cmd/ctx", "internal/cli", "internal/render"}
		if !slices.Equal(res.Components, wantComponents) {
			t.Fatalf("expected Components=%v, got %v", wantComponents, res.Components)
		}
	})

	t.Run("custom maxComponents", func(t *testing.T) {
		paths := []string{
			"internal/cli/a.go",
			"internal/render/b.go",
		}

		res := CheckOneShotEscalation(paths, 1)
		if !res.Escalate {
			t.Fatal("expected Escalate=true")
		}
		if res.Reason != ReasonOneShotScopeExceeded {
			t.Fatalf("expected Reason=%q, got %q", ReasonOneShotScopeExceeded, res.Reason)
		}
		if res.MaxComponents != 1 {
			t.Fatalf("expected MaxComponents=1, got %d", res.MaxComponents)
		}
	})
}

func TestCheckOneShotEscalation_WithinScope(t *testing.T) {
	paths := []string{
		"cmd/ctx/main.go",
		"cmd/ctx/sub/helper.go",
		"internal/cli/run.go",
		"internal/cli/flags.go",
		"README.md",
		"openspec/changes/demo/proposal.md",
		"   ",
	}

	res := CheckOneShotEscalation(paths, 2)
	if res.Escalate {
		t.Fatalf("expected Escalate=false, got true with reason=%q", res.Reason)
	}
	if res.Reason != "" {
		t.Fatalf("expected empty reason, got %q", res.Reason)
	}
	wantComponents := []string{"cmd/ctx", "internal/cli"}
	if !slices.Equal(res.Components, wantComponents) {
		t.Fatalf("expected Components=%v, got %v", wantComponents, res.Components)
	}
}

func TestCheckOneShotEscalation_EmptyPaths(t *testing.T) {
	res := CheckOneShotEscalation(nil, 2)
	if res.Escalate {
		t.Fatalf("expected Escalate=false, got true with reason=%q", res.Reason)
	}
	if res.Reason != "" {
		t.Fatalf("expected empty reason, got %q", res.Reason)
	}
	if res.MaxComponents != 2 {
		t.Fatalf("expected MaxComponents=2, got %d", res.MaxComponents)
	}
}
