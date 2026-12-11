package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestResolveInsideWorktreeSymlinkHardening(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	worktree := filepath.Join(base, "wt")
	outside := filepath.Join(base, "outside")
	outsideSub := filepath.Join(outside, "sub")
	for _, dir := range []string{
		filepath.Join(worktree, "sub", "dir"),
		outsideSub,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("top-secret"), 0o600); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}

	// 1. Dangling relative symlink pointing outside worktree.
	if err := os.Symlink("../../outside/new_dangling.txt", filepath.Join(worktree, "dangling_rel")); err != nil {
		t.Fatalf("symlink dangling_rel: %v", err)
	}
	// 2. Dangling absolute symlink pointing outside worktree.
	if err := os.Symlink(filepath.Join(outside, "missing_abs.txt"), filepath.Join(worktree, "dangling_abs")); err != nil {
		t.Fatalf("symlink dangling_abs: %v", err)
	}
	// 3. Dangling symlink to nonexistent outside directory, accessed with child path.
	if err := os.Symlink(filepath.Join(outside, "missing_dir"), filepath.Join(worktree, "dangling_dir")); err != nil {
		t.Fatalf("symlink dangling_dir: %v", err)
	}
	// 4. Existing symlink to outside/sub, accessed with "../secret.txt" (lexical Clean would hide the escape!).
	if err := os.Symlink(outsideSub, filepath.Join(worktree, "escape_dir")); err != nil {
		t.Fatalf("symlink escape_dir: %v", err)
	}
	// 5. Symlink loop.
	if err := os.Symlink("loopB", filepath.Join(worktree, "loopA")); err != nil {
		t.Fatalf("symlink loopA: %v", err)
	}
	if err := os.Symlink("loopA", filepath.Join(worktree, "loopB")); err != nil {
		t.Fatalf("symlink loopB: %v", err)
	}
	// 6. Valid internal symlink.
	if err := os.Symlink("sub/dir", filepath.Join(worktree, "internal_link")); err != nil {
		t.Fatalf("symlink internal_link: %v", err)
	}
	// 7. Valid internal dangling symlink (target does not exist yet, stays inside worktree).
	if err := os.Symlink("sub/future.go", filepath.Join(worktree, "internal_dangling")); err != nil {
		t.Fatalf("symlink internal_dangling: %v", err)
	}
	// 8. Internal dangling symlink to sensitive file (.env) must resolve to .env so isSensitiveFile blocks it.
	if err := os.Symlink(".env", filepath.Join(worktree, "innocent_alias")); err != nil {
		t.Fatalf("symlink innocent_alias: %v", err)
	}

	deniedCases := []struct {
		name   string
		target string
	}{
		{name: "dangling relative symlink outside", target: "dangling_rel"},
		{name: "dangling absolute symlink outside", target: "dangling_abs"},
		{name: "dangling dir symlink outside with child", target: "dangling_dir/child.go"},
		{name: "symlink followed by dotdot escape", target: "escape_dir/../secret.txt"},
		{name: "symlink followed by dotdot to missing outside file", target: "escape_dir/../new_outside.txt"},
		{name: "symlink loop", target: "loopA"},
		{name: "plain dotdot escape", target: "../outside/secret.txt"},
	}

	engine := newTestPolicyEngine(t)
	for _, tc := range deniedCases {
		t.Run("deny_"+tc.name, func(t *testing.T) {
			if rel, err := resolveInsideWorktree(worktree, tc.target); err == nil {
				t.Fatalf("resolveInsideWorktree(%q) = %q, nil; want error", tc.target, rel)
			}
			resp := engine.Evaluate(ToolCheckInput{
				Phase:        contracts.PhaseImplement,
				WorktreeRoot: worktree,
				SpecSHA256:   "deadbeef",
				ToolName:     "write_file",
				ToolArgs:     map[string]any{"path": tc.target},
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Fatalf("Evaluate(write %q) = %s, want deny", tc.target, resp.Decision)
			}
		})
	}

	allowedCases := []struct {
		name    string
		target  string
		wantRel string
	}{
		{name: "missing nested local file", target: "newdir/sub/file.go", wantRel: "newdir/sub/file.go"},
		{name: "internal symlink plus dotdot staying inside", target: "internal_link/../local.go", wantRel: "sub/local.go"},
		{name: "internal dangling symlink staying inside", target: "internal_dangling", wantRel: "sub/future.go"},
		{name: "absolute path inside worktree", target: filepath.Join(worktree, "sub", "dir", "a.go"), wantRel: "sub/dir/a.go"},
	}
	for _, tc := range allowedCases {
		t.Run("allow_"+tc.name, func(t *testing.T) {
			rel, err := resolveInsideWorktree(worktree, tc.target)
			if err != nil {
				t.Fatalf("resolveInsideWorktree(%q) error = %v, want %q", tc.target, err, tc.wantRel)
			}
			if filepath.ToSlash(rel) != tc.wantRel {
				t.Fatalf("resolveInsideWorktree(%q) = %q, want %q", tc.target, filepath.ToSlash(rel), tc.wantRel)
			}
		})
	}

	t.Run("deny_dangling_symlink_to_sensitive_file", func(t *testing.T) {
		resp := engine.Evaluate(ToolCheckInput{
			Phase:        contracts.PhaseReview,
			WorktreeRoot: worktree,
			ToolName:     "read_file",
			ToolArgs:     map[string]any{"path": "innocent_alias"},
		})
		if resp.Decision != hookwire.DecisionDeny {
			t.Fatalf("Evaluate(read innocent_alias -> .env) = %s, want deny", resp.Decision)
		}
	})
}

func TestExtractWritePathsAndPolicyMultiFileDeny(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	engine := newTestPolicyEngine(t)

	patchPayload := strings.Join([]string{
		"*** Begin Patch",
		"*** Update File: openspec/changes/demo/proposal.md",
		"@@",
		"-old",
		"+new",
		"*** Update File: internal/harness/policy.go",
		"@@",
		"-a",
		"+b",
		"*** Add File: internal/harness/new_file.go",
		"+package harness",
		"*** Delete File: internal/harness/old_file.go",
		"*** Update File: internal/harness/src.go",
		"*** Move to: openspec/specs/auth/spec.md",
		"*** End Patch",
	}, "\n")

	gotPaths := extractWritePaths("apply_patch", map[string]any{"input": patchPayload})
	wantPaths := []string{
		"openspec/changes/demo/proposal.md",
		"internal/harness/policy.go",
		"internal/harness/new_file.go",
		"internal/harness/old_file.go",
		"internal/harness/src.go",
		"openspec/specs/auth/spec.md",
	}
	if len(gotPaths) != len(wantPaths) {
		t.Fatalf("extractWritePaths len = %d (%v), want %d (%v)", len(gotPaths), gotPaths, len(wantPaths), wantPaths)
	}
	for i := range wantPaths {
		if gotPaths[i] != wantPaths[i] {
			t.Fatalf("extractWritePaths[%d] = %q, want %q (all=%v)", i, gotPaths[i], wantPaths[i], gotPaths)
		}
	}

	denyCases := []struct {
		name       string
		in         ToolCheckInput
		wantStatus string
	}{
		{
			name: "spec_phase_apply_patch_disallowed_second_file",
			in: ToolCheckInput{
				Phase:        contracts.PhaseSpec,
				WorktreeRoot: root,
				ToolName:     "apply_patch",
				ToolArgs: map[string]any{
					"input": "*** Begin Patch\n*** Update File: openspec/changes/demo/proposal.md\n@@\n+ok\n*** Update File: internal/harness/policy.go\n@@\n+bad\n*** End Patch\n",
				},
			},
		},
		{
			name: "implement_phase_apply_patch_move_to_frozen_spec",
			in: ToolCheckInput{
				Phase:        contracts.PhaseImplement,
				SpecSHA256:   "deadbeef",
				WorktreeRoot: root,
				ToolName:     "apply_patch",
				ToolArgs: map[string]any{
					"patch": "*** Begin Patch\n*** Update File: internal/harness/policy.go\n*** Move to: openspec/specs/auth/spec.md\n@@\n+bad\n*** End Patch\n",
				},
			},
		},
		{
			name: "implement_phase_apply_patch_protected_control_plane_path",
			in: ToolCheckInput{
				Phase:        contracts.PhaseImplement,
				SpecSHA256:   "deadbeef",
				WorktreeRoot: root,
				ToolName:     "apply_patch",
				ToolArgs: map[string]any{
					"input": "*** Begin Patch\n*** Update File: internal/harness/policy.go\n@@\n+ok\n*** Update File: .agents/skills/ctx/SKILL.md\n@@\n+bad\n*** End Patch\n",
				},
			},
			wantStatus: RuleOversightProtectedPath,
		},
		{
			name: "implement_phase_apply_patch_sensitive_file",
			in: ToolCheckInput{
				Phase:        contracts.PhaseImplement,
				SpecSHA256:   "deadbeef",
				WorktreeRoot: root,
				ToolName:     "apply_patch",
				ToolArgs: map[string]any{
					"input": "*** Begin Patch\n*** Update File: internal/harness/policy.go\n@@\n+ok\n*** Add File: credentials.json\n+{}\n*** End Patch\n",
				},
			},
		},
		{
			name: "implement_phase_partial_merge_conflict_still_denies_non_conflicted_frozen_spec",
			in: ToolCheckInput{
				Phase:           contracts.PhaseImplement,
				SpecSHA256:      "deadbeef",
				WorktreeRoot:    root,
				InMergeConflict: true,
				MergeConflictPaths: map[string]struct{}{
					"openspec/specs/conflict/spec.md": {},
				},
				ToolName: "apply_patch",
				ToolArgs: map[string]any{
					"input": "*** Begin Patch\n*** Update File: openspec/specs/conflict/spec.md\n@@\n+ok\n*** Update File: openspec/specs/other/spec.md\n@@\n+bad\n*** End Patch\n",
				},
			},
		},
	}

	for _, tc := range denyCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := engine.Evaluate(tc.in)
			if resp.Decision != hookwire.DecisionDeny {
				t.Fatalf("expected DecisionDeny, got %+v", resp)
			}
			if tc.wantStatus != "" && resp.Status != tc.wantStatus {
				t.Fatalf("Status = %q, want %q (reason=%q)", resp.Status, tc.wantStatus, resp.Reason)
			}
		})
	}
}

func TestMultiFileUnifiedDiffAndSliceGuards(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	engine := newTestPolicyEngine(t)

	escapeDiff := "--- a/internal/harness/policy.go\n+++ b/internal/harness/policy.go\n@@ -1 +1 @@\n-a\n+b\n--- /dev/null\n+++ b/../outside.txt\n@@ -0,0 +1 @@\n+bad\n"
	respEscape := engine.Evaluate(ToolCheckInput{
		Phase:             contracts.PhaseImplement,
		SpecSHA256:        "deadbeef",
		WorktreeRoot:      root,
		AllowedWritePaths: []string{"internal/harness"},
		ToolName:          "patch",
		ToolArgs:          map[string]any{"diff": escapeDiff},
	})
	if respEscape.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected unified diff worktree escape to be denied, got %+v", respEscape)
	}

	outOfScopeDiff := "--- a/internal/harness/policy.go\n+++ b/internal/harness/policy.go\n@@ -1 +1 @@\n-a\n+b\n--- a/cmd/ctx/main.go\n+++ b/cmd/ctx/main.go\n@@ -1 +1 @@\n-a\n+b\n"
	respC3 := engine.Evaluate(ToolCheckInput{
		Phase:             contracts.PhaseImplement,
		SpecSHA256:        "deadbeef",
		WorktreeRoot:      root,
		AllowedWritePaths: []string{"internal/harness"},
		ToolName:          "patch",
		ToolArgs:          map[string]any{"diff": outOfScopeDiff},
	})
	if respC3.Decision != hookwire.DecisionDeny || respC3.Status != StatusC3WriteScopeViolation {
		t.Fatalf("expected unified diff C3 out-of-scope deny, got %+v", respC3)
	}

	respSlice := engine.Evaluate(ToolCheckInput{
		Phase:             contracts.PhaseImplement,
		SpecSHA256:        "deadbeef",
		WorktreeRoot:      root,
		AllowedWritePaths: []string{"internal/harness"},
		ToolName:          "edit_file",
		ToolArgs:          map[string]any{"paths": []any{"internal/harness/policy.go", "cmd/ctx/main.go"}},
	})
	if respSlice.Decision != hookwire.DecisionDeny || respSlice.Status != StatusC3WriteScopeViolation {
		t.Fatalf("expected slice paths C3 out-of-scope deny, got %+v", respSlice)
	}
}

func TestApplyPatchAllowedMultiFilePasses(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	engine := newTestPolicyEngine(t)

	resp := engine.Evaluate(ToolCheckInput{
		Phase:             contracts.PhaseImplement,
		SpecSHA256:        "deadbeef",
		WorktreeRoot:      root,
		AllowedWritePaths: []string{"internal/harness"},
		ToolName:          "apply_patch",
		ToolArgs: map[string]any{
			"input": "*** Begin Patch\n*** Update File: internal/harness/policy.go\n@@\n+ok\n*** Update File: internal/harness/policy_paths.go\n@@\n+ok\n*** End Patch\n",
		},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected valid multi-file apply_patch to be allowed, got %+v", resp)
	}
}

func TestExtractPatchPayloadEdgeCasesAndAntiBypass(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	engine := newTestPolicyEngine(t)

	t.Run("apply_patch_hunk_dashes_do_not_false_positive", func(t *testing.T) {
		payload := strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: openspec/changes/demo/proposal.md",
			"@@",
			"--- +goose Up",
			"+++ added line",
			"--- ",
			"*** End Patch",
		}, "\n")
		got := extractWritePaths("apply_patch", map[string]any{"input": payload})
		if len(got) != 1 || got[0] != "openspec/changes/demo/proposal.md" {
			t.Fatalf("extractWritePaths = %v, want [openspec/changes/demo/proposal.md]", got)
		}
		resp := engine.Evaluate(ToolCheckInput{
			Phase:        contracts.PhaseSpec,
			WorktreeRoot: root,
			ToolName:     "apply_patch",
			ToolArgs:     map[string]any{"input": payload},
		})
		if resp.Decision != hookwire.DecisionAllow {
			t.Fatalf("expected apply_patch with hunk ---/+++ lines allowed in spec phase, got %+v", resp)
		}
	})

	t.Run("unified_diff_hunk_dashes_do_not_false_positive", func(t *testing.T) {
		diff := strings.Join([]string{
			"--- a/openspec/changes/demo/proposal.md",
			"+++ b/openspec/changes/demo/proposal.md",
			"@@ -1,2 +1,2 @@",
			"--- +goose Up",
			"+++ not/a/file.go",
			" keep",
		}, "\n")
		got := extractWritePaths("patch", map[string]any{"diff": diff})
		if len(got) != 1 || got[0] != "openspec/changes/demo/proposal.md" {
			t.Fatalf("extractWritePaths = %v, want [openspec/changes/demo/proposal.md]", got)
		}
	})

	t.Run("git_rename_copy_and_diff_git_headers", func(t *testing.T) {
		diff := strings.Join([]string{
			"diff --git a/internal/harness/a.go b/openspec/specs/auth/spec.md",
			"similarity index 100%",
			"rename from internal/harness/a.go",
			"rename to openspec/specs/auth/spec.md",
			"diff --git a/internal/harness/b.go b/cmd/ctx/main.go",
			"copy from internal/harness/b.go",
			"copy to cmd/ctx/main.go",
		}, "\n")
		got := extractWritePaths("patch", map[string]any{"diff": diff})
		want := []string{
			"internal/harness/a.go",
			"openspec/specs/auth/spec.md",
			"internal/harness/b.go",
			"cmd/ctx/main.go",
		}
		if len(got) != len(want) {
			t.Fatalf("extractWritePaths = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("extractWritePaths[%d] = %q, want %q", i, got[i], want[i])
			}
		}
		resp := engine.Evaluate(ToolCheckInput{
			Phase:        contracts.PhaseImplement,
			SpecSHA256:   "deadbeef",
			WorktreeRoot: root,
			ToolName:     "patch",
			ToolArgs:     map[string]any{"diff": diff},
		})
		if resp.Decision != hookwire.DecisionDeny {
			t.Fatalf("expected rename to frozen openspec/specs/ to be denied, got %+v", resp)
		}
	})

	t.Run("c_quoted_escapes_in_unified_diff_headers_denied", func(t *testing.T) {
		archDiff := "--- /dev/null\n+++ \"b/openspec/\\141rchitecture.yaml\"\n@@ -0,0 +1 @@\n+x\n"
		respArch := engine.Evaluate(ToolCheckInput{
			Phase:        contracts.PhaseImplement,
			SpecSHA256:   "deadbeef",
			WorktreeRoot: root,
			ToolName:     "patch",
			ToolArgs:     map[string]any{"diff": archDiff},
		})
		if respArch.Decision != hookwire.DecisionDeny || respArch.Status != RuleOversightProtectedPath {
			t.Fatalf("expected C-quoted architecture.yaml denied with %q, got %+v", RuleOversightProtectedPath, respArch)
		}

		escapeDiff := "--- /dev/null\n+++ \"b/\\056\\056/outside.txt\"\n@@ -0,0 +1 @@\n+x\n"
		respEsc := engine.Evaluate(ToolCheckInput{
			Phase:        contracts.PhaseImplement,
			SpecSHA256:   "deadbeef",
			WorktreeRoot: root,
			ToolName:     "patch",
			ToolArgs:     map[string]any{"diff": escapeDiff},
		})
		if respEsc.Decision != hookwire.DecisionDeny {
			t.Fatalf("expected C-quoted worktree escape denied, got %+v", respEsc)
		}
	})

	t.Run("timestamped_and_space_suffixed_diff_headers_and_dev_null_and_files_slice", func(t *testing.T) {
		tabDiff := "--- a/cmd/ctx/main.go\t2026-12-11 10:00:00 +0000\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n"
		gotTab := extractWritePaths("patch", map[string]any{"diff": tabDiff})
		if len(gotTab) != 1 || gotTab[0] != "cmd/ctx/main.go" {
			t.Fatalf("tab timestamped diff paths = %v, want [cmd/ctx/main.go]", gotTab)
		}

		spaceDiff := "--- a/cmd/ctx/main.go 2026-12-11\n+++ b/cmd/ctx/main.go _test.go\n@@ -1 +1 @@\n-a\n+b\n"
		gotSpace := extractWritePaths("patch", map[string]any{"diff": spaceDiff})
		if len(gotSpace) != 1 || gotSpace[0] != "cmd/ctx/main.go" {
			t.Fatalf("space-suffixed diff paths = %v, want [cmd/ctx/main.go]", gotSpace)
		}
		respSpace := engine.Evaluate(ToolCheckInput{
			Phase:          contracts.PhaseImplement,
			WorktreeRoot:   root,
			EnforceSDDGate: true,
			ToolName:       "patch",
			ToolArgs:       map[string]any{"diff": spaceDiff},
		})
		if respSpace.Decision != hookwire.DecisionDeny || respSpace.Status != StatusSDDGateRequired {
			t.Fatalf("expected space-suffixed cmd/ctx/main.go denied by SDD gate, got %+v", respSpace)
		}

		gotFiles := extractWritePaths("edit_file", map[string]any{
			"files": []string{"internal/harness/policy.go", "cmd/ctx/main.go"},
		})
		if len(gotFiles) != 2 || gotFiles[0] != "internal/harness/policy.go" || gotFiles[1] != "cmd/ctx/main.go" {
			t.Fatalf("files []string slice = %v, want [internal/harness/policy.go cmd/ctx/main.go]", gotFiles)
		}
	})
}
