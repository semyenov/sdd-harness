package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestGitRepo(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	if err := os.MkdirAll(filepath.Join(dir, ".agents", "skills", "ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".agents", "skills", "ctx", "SKILL.md"), []byte("old skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
}

func addTestGitWorktree(t *testing.T, repoDir, wtDir, branch string) {
	t.Helper()
	cmd := exec.Command("git", "worktree", "add", "-b", branch, wtDir)
	cmd.Dir = repoDir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git worktree add failed: %v\n%s", err, string(out))
	}
}

func TestApplyBundleFromRepoRootIntoLinkedWorktree(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	repoDir := filepath.Join(root, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	initTestGitRepo(t, repoDir)

	wtDir := filepath.Join(repoDir, ".worktrees", "feat-demo-skill")
	addTestGitWorktree(t, repoDir, wtDir, "feat/demo-skill")

	changeDir := filepath.Join(wtDir, "openspec", "changes", "demo-skill")
	bundleDir := filepath.Join(changeDir, "bundle")
	if err := os.MkdirAll(filepath.Join(bundleDir, "evals", "case-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	proposal := "---\nowned_paths:\n  - .agents/skills/ctx\n---\n# Proposal\n"
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte(proposal), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "SKILL.md"), []byte("new skill content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "evals", "case-1", "obs.txt"), []byte("obs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	applyScript := filepath.Join(changeDir, "apply.sh")
	if err := os.WriteFile(applyScript, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run JSON must report exact plan and leave files untouched.
	var dryOut bytes.Buffer
	cli := &CLI{out: &dryOut, errOut: &bytes.Buffer{}}
	dryCmd := &ApplyCmd{Dir: repoDir, Bundle: true, DryRun: true, JSON: true}
	if err := dryCmd.Run(cli); err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	var dryResp struct {
		Status string          `json:"status"`
		Plan   BundleApplyPlan `json:"plan"`
	}
	if err := json.Unmarshal(dryOut.Bytes(), &dryResp); err != nil {
		t.Fatalf("unmarshal dry-run json: %v\n%s", err, dryOut.String())
	}
	if dryResp.Status != "dry_run" || dryResp.Plan.Slug != "demo-skill" || len(dryResp.Plan.Files) != 2 {
		t.Fatalf("unexpected dry-run plan: %+v", dryResp)
	}
	stillOld, err := os.ReadFile(filepath.Join(wtDir, ".agents", "skills", "ctx", "SKILL.md"))
	if err != nil || string(stillOld) != "old skill\n" {
		t.Fatalf("dry-run modified target file: %q err=%v", string(stillOld), err)
	}

	// 2. Real apply from repo root must copy into linked worktree and delete bundle/ + apply.sh.
	var out bytes.Buffer
	cli = &CLI{out: &out, errOut: &bytes.Buffer{}}
	cmd := &ApplyCmd{Dir: repoDir, Bundle: true}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("apply --bundle failed: %v", err)
	}
	gotSkill, err := os.ReadFile(filepath.Join(wtDir, ".agents", "skills", "ctx", "SKILL.md"))
	if err != nil || string(gotSkill) != "new skill content\n" {
		t.Fatalf("expected updated SKILL.md, got %q err=%v", string(gotSkill), err)
	}
	gotObs, err := os.ReadFile(filepath.Join(wtDir, ".agents", "skills", "ctx", "evals", "case-1", "obs.txt"))
	if err != nil || string(gotObs) != "obs\n" {
		t.Fatalf("expected copied eval fixture, got %q err=%v", string(gotObs), err)
	}
	if _, err := os.Stat(bundleDir); !os.IsNotExist(err) {
		t.Fatalf("expected bundle dir removed, stat err=%v", err)
	}
	if _, err := os.Stat(applyScript); !os.IsNotExist(err) {
		t.Fatalf("expected apply.sh removed, stat err=%v", err)
	}
	// Main repo SKILL.md must remain untouched.
	mainSkill, err := os.ReadFile(filepath.Join(repoDir, ".agents", "skills", "ctx", "SKILL.md"))
	if err != nil || string(mainSkill) != "old skill\n" {
		t.Fatalf("main repo SKILL.md was unexpectedly modified: %q err=%v", string(mainSkill), err)
	}
}

func TestApplyBundleMultipleChangesRequiresFilter(t *testing.T) {
	t.Parallel()

	wtDir := t.TempDir()
	for _, slug := range []string{"change-a", "change-b"} {
		bDir := filepath.Join(wtDir, "openspec", "changes", slug, "bundle")
		if err := os.MkdirAll(bDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bDir, "SKILL.md"), []byte(slug+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cli := &CLI{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
	err := (&ApplyCmd{Dir: wtDir, Bundle: true}).Run(cli)
	if err == nil || !strings.Contains(err.Error(), "change-a") || !strings.Contains(err.Error(), "change-b") {
		t.Fatalf("expected ambiguity error listing both slugs, got: %v", err)
	}

	// Filtering with --change selects strictly change-b.
	if err := (&ApplyCmd{Dir: wtDir, Bundle: true, Change: "change-b"}).Run(cli); err != nil {
		t.Fatalf("apply --bundle --change change-b failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(wtDir, ".agents", "skills", "ctx", "SKILL.md"))
	if err != nil || string(got) != "change-b\n" {
		t.Fatalf("unexpected SKILL.md content: %q err=%v", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "openspec", "changes", "change-a", "bundle")); err != nil {
		t.Fatalf("change-a bundle should still exist: %v", err)
	}
}

func TestApplyBundleRejectsSymlinkAndTraversal(t *testing.T) {
	t.Parallel()

	wtDir := t.TempDir()
	outsideFile := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	bDir := filepath.Join(wtDir, "openspec", "changes", "bad-sym", "bundle")
	if err := os.MkdirAll(bDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(bDir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}

	cli := &CLI{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
	err := (&ApplyCmd{Dir: wtDir, Bundle: true}).Run(cli)
	if err == nil || !strings.Contains(err.Error(), "symlink") && !strings.Contains(err.Error(), "ссылка") {
		t.Fatalf("expected symlink rejection error, got: %v", err)
	}

	// Also verify path traversal guard directly.
	if err := ensureTargetWithinWorktree(wtDir, filepath.Join(wtDir, "..", "escape.txt")); err == nil {
		t.Fatal("expected traversal rejection")
	}
}

func TestApplyBundleRepoRelativeLayout(t *testing.T) {
	t.Parallel()

	wtDir := t.TempDir()
	changeDir := filepath.Join(wtDir, "openspec", "changes", "arch-update")
	bundleFile := filepath.Join(changeDir, "bundle", "openspec", "architecture.yaml")
	if err := os.MkdirAll(filepath.Dir(bundleFile), 0o755); err != nil {
		t.Fatal(err)
	}
	proposal := "---\nowned_paths: [openspec/architecture.yaml]\n---\n"
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte(proposal), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundleFile, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cli := &CLI{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
	if err := (&ApplyCmd{Dir: wtDir, Bundle: true}).Run(cli); err != nil {
		t.Fatalf("apply repo-relative bundle failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(wtDir, "openspec", "architecture.yaml"))
	if err != nil || string(got) != "version: 1\n" {
		t.Fatalf("unexpected target content: %q err=%v", string(got), err)
	}
}
