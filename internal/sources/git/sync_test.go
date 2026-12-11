package gitsource

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/openviking"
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

func TestSyncReconcilesDeletedSpecScopedByRepo(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")
	fixtureFile(t, dir, "openspec/specs/legacy-cap/spec.md", "# Legacy Cap\n\nInitial.\n")
	fixtureFile(t, dir, "docs/keep.md", "# Keep\n\nStill here.\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "initial")

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-a", Name: "repo-a"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{RepoName: "repo-a", LocalPath: dir}
	if _, err := Sync(ctx, repo, nil, scanner, "src-a", cfg); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	// 1. Verify open spec_approve page for repo-a is closed when legacy-cap is deleted.
	pageA, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		RepoName:       "repo-a",
		IdempotencyKey: "spec-approve:repo-a:legacy-cap",
		Kind:           store.ActionPageKindSpecApprove,
		TargetID:       "legacy-cap",
		CreatedBy:      "agent",
		Audience:       store.AudienceTeam,
		Title:          "Approve legacy-cap in repo-a",
		BodyMarkdown:   "Approve legacy-cap in repo-a",
		Mode:           store.ActionPageModeSingle,
		Options:        []store.ActionPageOption{{ID: "approve", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("create pageA: %v", err)
	}

	// Delete legacy-cap spec in repo-a.
	fixtureGit(t, dir, "rm", "openspec/specs/legacy-cap/spec.md")
	fixtureGit(t, dir, "commit", "-m", "remove legacy-cap")

	summary, err := Sync(ctx, repo, nil, scanner, "src-a", cfg)
	if err != nil {
		t.Fatalf("reconcile sync: %v", err)
	}
	if summary.RevokedMaterials != 1 {
		t.Fatalf("expected RevokedMaterials=1, got %d", summary.RevokedMaterials)
	}
	if summary.ClosedActionPages != 1 {
		t.Fatalf("expected ClosedActionPages=1, got %d", summary.ClosedActionPages)
	}

	active, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil {
		t.Fatalf("ListActiveMaterials: %v", err)
	}
	if len(active) != 1 || active[0].ExternalKey != "git:repo-a:docs/keep.md" {
		t.Fatalf("expected only docs/keep.md active, got %+v", active)
	}

	afterA, err := repo.GetActionPage(ctx, pageA.ID)
	if err != nil {
		t.Fatalf("GetActionPage(A): %v", err)
	}
	if afterA.Status != store.ActionPageStatusClosed {
		t.Fatalf("expected pageA closed, got %q", afterA.Status)
	}

	// 2. Verify deleting a spec in repo-a does NOT close an open spec_approve page belonging to repo-b.
	fixtureFile(t, dir, "openspec/specs/shared-slug/spec.md", "# Shared Slug\n\nIn repo-a.\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "add shared-slug")
	if _, err := Sync(ctx, repo, nil, scanner, "src-a", cfg); err != nil {
		t.Fatalf("sync shared-slug: %v", err)
	}
	pageB, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		RepoName:       "repo-b",
		IdempotencyKey: "spec-approve:repo-b:shared-slug",
		Kind:           store.ActionPageKindSpecApprove,
		TargetID:       "shared-slug",
		CreatedBy:      "agent",
		Audience:       store.AudienceTeam,
		Title:          "Approve shared-slug in repo-b",
		BodyMarkdown:   "Approve shared-slug in repo-b",
		Mode:           store.ActionPageModeSingle,
		Options:        []store.ActionPageOption{{ID: "approve", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("create pageB: %v", err)
	}
	fixtureGit(t, dir, "rm", "openspec/specs/shared-slug/spec.md")
	fixtureGit(t, dir, "commit", "-m", "remove shared-slug")
	s2, err := Sync(ctx, repo, nil, scanner, "src-a", cfg)
	if err != nil {
		t.Fatalf("reconcile shared-slug: %v", err)
	}
	if s2.RevokedMaterials != 1 {
		t.Fatalf("expected RevokedMaterials=1 for shared-slug, got %d", s2.RevokedMaterials)
	}
	if s2.ClosedActionPages != 0 {
		t.Fatalf("expected ClosedActionPages=0 for other repo's page, got %d", s2.ClosedActionPages)
	}
	afterB, err := repo.GetActionPage(ctx, pageB.ID)
	if err != nil {
		t.Fatalf("GetActionPage(B): %v", err)
	}
	if afterB.Status != store.ActionPageStatusOpen {
		t.Fatalf("expected pageB to remain open (other repo), got %q", afterB.Status)
	}
}

func TestSyncRevokesCtxIgnoreAndAllowlistExcludedButKeepsSecretBlockedFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")
	fixtureFile(t, dir, "docs/guide.md", "# Guide\n\nClean.\n")
	fixtureFile(t, dir, "openspec/specs/ignored-cap/spec.md", "# Ignored Cap\n\nClean.\n")
	fixtureFile(t, dir, "openspec/specs/secret-cap/spec.md", "# Secret Cap\n\nClean.\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "initial")

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-filter", Name: "repo-filter"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{RepoName: "repo-filter", LocalPath: dir}
	if _, err := Sync(ctx, repo, nil, scanner, "src-filter", cfg); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	// Next commit: all 3 files stay in git tree, but:
	// - docs/guide.md is excluded by allowlist -> MUST be revoked
	// - openspec/specs/ignored-cap/spec.md is excluded by .ctxignore -> MUST be revoked
	// - openspec/specs/secret-cap/spec.md contains a secret (fail-closed) -> MUST NOT be revoked
	fixtureFile(t, dir, ".ctxignore", "openspec/specs/ignored-cap/\n")
	fixtureFile(t, dir, "openspec/specs/secret-cap/spec.md", "# Secret Cap\n-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA...\n-----END RSA PRIVATE KEY-----\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "filter and secret")

	cfgFiltered := Config{
		RepoName:  "repo-filter",
		LocalPath: dir,
		Allowlist: []string{"openspec/"},
	}
	summary, err := Sync(ctx, repo, nil, scanner, "src-filter", cfgFiltered)
	if err != nil {
		t.Fatalf("filtered sync: %v", err)
	}
	if summary.RevokedMaterials != 2 {
		t.Fatalf("expected RevokedMaterials=2 for allowlist and .ctxignore excluded files, got %d", summary.RevokedMaterials)
	}
	if summary.BlockedSecret != 1 {
		t.Fatalf("expected BlockedSecret=1, got %d", summary.BlockedSecret)
	}

	active, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil {
		t.Fatalf("ListActiveMaterials: %v", err)
	}
	if len(active) != 1 || active[0].ExternalKey != "git:repo-filter:openspec/specs/secret-cap/spec.md" {
		t.Fatalf("expected only secret-cap to remain active (not falsely revoked), got %+v", active)
	}
}

func TestSyncRestoresSupersededSpecWithSameSHAAsNewDraft(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")
	const specBody = "# Restored Cap\n\nStable content.\n"
	fixtureFile(t, dir, "openspec/specs/restored-cap/spec.md", specBody)
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "v1")

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-restore", Name: "repo-restore"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{RepoName: "repo-restore", LocalPath: dir}
	if _, err := Sync(ctx, repo, nil, scanner, "src-restore", cfg); err != nil {
		t.Fatalf("v1 sync: %v", err)
	}

	// Commit 2: delete the spec file.
	fixtureGit(t, dir, "rm", "openspec/specs/restored-cap/spec.md")
	fixtureGit(t, dir, "commit", "-m", "v2 delete")
	s2, err := Sync(ctx, repo, nil, scanner, "src-restore", cfg)
	if err != nil {
		t.Fatalf("v2 sync: %v", err)
	}
	if s2.RevokedMaterials != 1 {
		t.Fatalf("expected RevokedMaterials=1 after delete, got %d", s2.RevokedMaterials)
	}
	activeAfterDelete, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(activeAfterDelete) != 0 {
		t.Fatalf("expected 0 active materials after delete, got %d, err=%v", len(activeAfterDelete), err)
	}

	// Commit 3: restore exact same file content (identical SHA-256).
	fixtureFile(t, dir, "openspec/specs/restored-cap/spec.md", specBody)
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "v3 restore")
	s3, err := Sync(ctx, repo, nil, scanner, "src-restore", cfg)
	if err != nil {
		t.Fatalf("v3 sync: %v", err)
	}
	if s3.SyncedFiles != 1 || s3.RevokedMaterials != 0 {
		t.Fatalf("expected SyncedFiles=1 RevokedMaterials=0 on restore, got %+v", s3)
	}
	activeAfterRestore, err := repo.ListActiveMaterials(ctx, nil)
	if err != nil || len(activeAfterRestore) != 1 {
		t.Fatalf("expected 1 active material after restore, got %d, err=%v", len(activeAfterRestore), err)
	}
}

type gitBatchPublisher struct {
	batchCalls int
	batchRoot  string
	batchItems []openviking.BatchResource
	failBatch  error
}

func (*gitBatchPublisher) Health(context.Context) error { return nil }

func (*gitBatchPublisher) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}

func (p *gitBatchPublisher) BatchPutResources(_ context.Context, rootURI string, items []openviking.BatchResource) error {
	p.batchCalls++
	p.batchRoot = rootURI
	p.batchItems = append([]openviking.BatchResource(nil), items...)
	return p.failBatch
}

func TestSyncUsesSharedPublishPendingIntentsBatch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")
	fixtureFile(t, dir, "README.md", "# Readme\n\nOverview.\n")
	fixtureFile(t, dir, "docs/arch.md", "# Arch\n\nDetails.\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "docs")

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("batch success confirms all intents", func(t *testing.T) {
		repo := store.NewMemoryStore()
		if err := repo.UpsertSource(ctx, store.Source{ID: "src-gb1", Name: "repo-gb1"}); err != nil {
			t.Fatal(err)
		}
		pub := &gitBatchPublisher{}
		summary, err := Sync(ctx, repo, pub, scanner, "src-gb1", Config{RepoName: "repo-gb1", LocalPath: dir})
		if err != nil {
			t.Fatalf("Sync: %v", err)
		}
		if summary.SyncedFiles != 2 {
			t.Fatalf("expected SyncedFiles=2, got %+v", summary)
		}
		if pub.batchCalls != 1 || pub.batchRoot != "viking://resources" || len(pub.batchItems) != 2 {
			t.Fatalf("unexpected batch call: calls=%d root=%q items=%d", pub.batchCalls, pub.batchRoot, len(pub.batchItems))
		}
		remaining, err := repo.ListPendingPublicationIntents(ctx, 10)
		if err != nil || len(remaining) != 0 {
			t.Fatalf("expected 0 remaining intents, got %+v err=%v", remaining, err)
		}
	})

	t.Run("batch failure marks all intents degraded", func(t *testing.T) {
		repo := store.NewMemoryStore()
		if err := repo.UpsertSource(ctx, store.Source{ID: "src-gb2", Name: "repo-gb2"}); err != nil {
			t.Fatal(err)
		}
		pub := &gitBatchPublisher{failBatch: errors.New("batch endpoint unavailable")}
		_, err := Sync(ctx, repo, pub, scanner, "src-gb2", Config{RepoName: "repo-gb2", LocalPath: dir})
		if err == nil || !strings.Contains(err.Error(), "batch endpoint unavailable") {
			t.Fatalf("expected wrapped batch error, got %v", err)
		}
		remaining, err := repo.ListPendingPublicationIntents(ctx, 10)
		if err != nil || len(remaining) != 2 {
			t.Fatalf("expected 2 degraded intents, got %+v err=%v", remaining, err)
		}
		for _, it := range remaining {
			if it.Status != store.PublicationDegraded {
				t.Fatalf("expected degraded status for %s, got %s", it.ID, it.Status)
			}
		}
		src, err := repo.GetSourceByName(ctx, "repo-gb2")
		if err != nil || !strings.Contains(src.LastError, "batch endpoint unavailable") {
			t.Fatalf("unexpected source error: %+v err=%v", src, err)
		}
	})
}
