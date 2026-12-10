package gitsource

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type testPublisher struct {
	writes map[string]string
	fail   bool
}

func (*testPublisher) Health(context.Context) error { return nil }
func (p *testPublisher) PutResource(_ context.Context, uri, title, body string, _ map[string]any) error {
	if p.fail {
		return errors.New("publisher unavailable")
	}
	p.writes[uri] = body
	return nil
}

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func fixtureFile(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSyncCommittedSnapshotAndOutage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")
	files := map[string]string{
		"README.md":                       "# Guide\nContact user@example.com\n",
		"docs/private.md":                 "# Private\n-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA...\n-----END RSA PRIVATE KEY-----\n",
		"docs/ignored.txt":                "ignored",
		"outside.md":                      "# Outside\n",
		"openspec/specs/payments/spec.md": "# Baseline\n",
		"openspec/changes/proposal/specs/payments/spec.md": "# Draft\n",
		"openspec/changes/proposal/specs/search/spec.md":   "# Search\n",
		"openspec/changes/archive/old/specs/old/spec.md":   "# Archived\n",
	}
	for name, body := range files {
		fixtureFile(t, dir, name, body)
	}
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "fixture")
	sha := fixtureGit(t, dir, "rev-parse", "HEAD")
	fixtureFile(t, dir, "README.md", "# Uncommitted\n")
	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	pub := &testPublisher{writes: map[string]string{}}
	cfg := Config{RepoName: "fixture", LocalPath: dir}
	summary, err := Sync(ctx, repo, pub, scanner, "src", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if summary.CommitSHA != sha || summary.SyncedFiles != 5 || summary.UpdatedSpecs != 2 || summary.BlockedSecret != 1 {
		t.Fatalf("summary: %+v", summary)
	}
	materials, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(materials) != 5 {
		t.Fatalf("materials: %+v, %v", materials, err)
	}
	byKey := make(map[string]store.MaterialRecord)
	for _, m := range materials {
		byKey[m.ExternalKey] = m
	}
	readme := byKey["git:fixture:README.md"]
	if readme.Title != "Guide" || readme.SourceVersion != sha || readme.Provenance["commit_sha"] != sha || readme.Provenance["branch"] != "HEAD" || !strings.Contains(readme.BodyText, "[REDACTED:EMAIL]") || strings.Contains(readme.BodyText, "user@example.com") {
		t.Fatalf("readme: %+v", readme)
	}
	for key, uri := range map[string]string{
		"git:fixture:openspec/specs/payments/spec.md":                  "viking://resources/specs/payments/spec.md",
		"git:fixture:openspec/changes/proposal/specs/payments/spec.md": "viking://resources/git/fixture/openspec/changes/proposal/specs/payments/spec.md",
		"git:fixture:openspec/changes/proposal/specs/search/spec.md":   "viking://resources/specs/search/spec.md",
		"git:fixture:openspec/changes/archive/old/specs/old/spec.md":   "viking://resources/git/fixture/openspec/changes/archive/old/specs/old/spec.md",
	} {
		if byKey[key].VikingURI != uri {
			t.Errorf("%s URI: %q", key, byKey[key].VikingURI)
		}
	}
	if body := pub.writes[readme.VikingURI]; body != readme.BodyText {
		t.Fatalf("published readme: %q", body)
	}
	audits := repo.AuditEvents()
	if len(audits) != 1 || audits[0].Decision != "deny" || audits[0].FilePath != "docs/private.md" {
		t.Fatalf("audits: %+v", audits)
	}
	events, err := repo.ListEventsSince(ctx, 0, 100)
	if err != nil || len(events) != 5 {
		t.Fatalf("events: %+v, %v", events, err)
	}
	summary, err = Sync(ctx, repo, pub, scanner, "src", cfg)
	if err != nil || summary.UpdatedSpecs != 0 {
		t.Fatalf("repeat: %+v, %v", summary, err)
	}
	events, err = repo.ListEventsSince(ctx, 0, 100)
	if err != nil || len(events) != 5 {
		t.Fatalf("repeat events: %+v, %v", events, err)
	}
	cfg.Branch = "missing-ref"
	if _, err := Sync(ctx, repo, pub, scanner, "src", cfg); err == nil {
		t.Fatal("expected ref resolution error")
	}
	after, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(after) != len(materials) {
		t.Fatalf("snapshot after outage: %+v, %v", after, err)
	}
	for _, m := range after {
		if old := byKey[m.ExternalKey]; old.Revision != m.Revision || old.BodyText != m.BodyText {
			t.Fatalf("snapshot changed: %+v", m)
		}
	}
	source, err := repo.GetSourceByName(ctx, "fixture")
	if err != nil || source.LastError == "" {
		t.Fatalf("source error: %+v, %v", source, err)
	}
}

func TestSyncPublisherOutage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")
	fixtureFile(t, dir, "README.md", "# Guide\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "fixture")
	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	_, err = Sync(ctx, repo, &testPublisher{fail: true}, scanner, "src", Config{RepoName: "fixture", LocalPath: dir})
	if err == nil || !strings.Contains(err.Error(), "publisher unavailable") {
		t.Fatalf("sync error: %v", err)
	}
	source, err := repo.GetSourceByName(ctx, "fixture")
	if err != nil || !strings.Contains(source.LastError, "publisher unavailable") {
		t.Fatalf("source error: %+v, %v", source, err)
	}
	materials, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(materials) != 1 {
		t.Fatalf("persisted materials: %+v, %v", materials, err)
	}
}

func TestSyncAutoClosesStaleSpecApprovePages(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")
	fixtureFile(t, dir, "openspec/specs/action-pages/spec.md", "# Capability: action-pages\n\n## Requirements\n\n### Requirement: First\nInitial.\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "rev1")

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{RepoName: "fixture", LocalPath: dir}
	if _, err := Sync(ctx, repo, nil, scanner, "src", cfg); err != nil {
		t.Fatalf("sync rev1: %v", err)
	}
	sp1, err := repo.GetSpecBySlug(ctx, "action-pages")
	if err != nil || sp1.Revision != 1 {
		t.Fatalf("expected spec rev 1, got %+v err=%v", sp1, err)
	}
	stalePage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:           store.ActionPageKindSpecApprove,
		TargetID:       "action-pages",
		TargetSHA256:   sp1.CurrentSHA256,
		TargetRevision: sp1.Revision,
		CreatedBy:      "admin-1",
		Audience:       store.AudienceTeam,
		Title:          "Утверждение action-pages (rev 1)",
		BodyMarkdown:   "rev 1",
		Mode:           store.ActionPageModeSingle,
		Options:        []store.ActionPageOption{{ID: "approve", Label: "Утвердить"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}

	// Update spec to rev 2 and sync again.
	fixtureFile(t, dir, "openspec/specs/action-pages/spec.md", "# Capability: action-pages\n\n## Requirements\n\n### Requirement: First\nUpdated rev 2.\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "rev2")
	if _, err := Sync(ctx, repo, nil, scanner, "src", cfg); err != nil {
		t.Fatalf("sync rev2: %v", err)
	}
	sp2, err := repo.GetSpecBySlug(ctx, "action-pages")
	if err != nil || sp2.Revision != 2 {
		t.Fatalf("expected spec rev 2, got %+v err=%v", sp2, err)
	}
	afterPage, err := repo.GetActionPage(ctx, stalePage.ID)
	if err != nil {
		t.Fatalf("GetActionPage: %v", err)
	}
	if afterPage.Status != store.ActionPageStatusClosed {
		t.Fatalf("expected stale spec_approve page auto-closed on git sync, got status=%s", afterPage.Status)
	}
	if !strings.Contains(afterPage.CloseReason, "rev 2") {
		t.Fatalf("expected close reason to mention rev 2, got %q", afterPage.CloseReason)
	}
}

func TestSyncUsesArchitectureRepoIDForSpecs(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")
	fixtureFile(t, dir, "openspec/architecture.yaml", "schema_version: v1\nrepo_id: Semyenov/SDD-Harness\ndisplay_name: SDD Harness\nkind: service\nstack: go\n")
	fixtureFile(t, dir, "openspec/specs/core-api/spec.md", "# Core API\n\nSpec body.\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "init with architecture")

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-arch", Name: "arch-fixture"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{RepoName: "arch-fixture", LocalPath: dir}
	if _, err := Sync(ctx, repo, nil, scanner, "src-arch", cfg); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	sp, err := repo.GetSpecByRepoSlug(ctx, "semyenov/sdd-harness", "core-api")
	if err != nil {
		t.Fatalf("expected spec under repo_id semyenov/sdd-harness: %v", err)
	}
	if sp.RepoName != "semyenov/sdd-harness" {
		t.Fatalf("expected repo_name=semyenov/sdd-harness, got %q", sp.RepoName)
	}
}
