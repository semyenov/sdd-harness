package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initIsolatedGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runIsolatedGit(t, dir, "init", "-b", "main")
	runIsolatedGit(t, dir, "config", "user.email", "test@example.com")
	runIsolatedGit(t, dir, "config", "user.name", "Test User")
	runIsolatedGit(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runIsolatedGit(t, dir, "add", "README.md")
	runIsolatedGit(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "initial")
	return dir
}

func runIsolatedGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func writeValidOpenSpecChange(t *testing.T, repoDir, slug string, extraSpecs map[string]string) (proposal, design, tasks, primarySpec string) {
	t.Helper()
	cfgPath := filepath.Join(repoDir, "openspec", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatalf("mkdir openspec: %v", err)
	}
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		if err := os.WriteFile(cfgPath, []byte("schema: spec-driven\n"), 0o644); err != nil {
			t.Fatalf("write config.yaml: %v", err)
		}
	}

	changeDir := filepath.Join(repoDir, "openspec", "changes", slug)
	if err := os.MkdirAll(filepath.Join(changeDir, "specs", "tui-cli"), 0o755); err != nil {
		t.Fatalf("mkdir change specs: %v", err)
	}

	// Включаем большой маркер и вложенный fenced code block, чтобы проверить отсутствие обрезки и порчи Markdown.
	longSection := strings.Repeat("детальное-описание-требования-без-обрезки ", 40)
	proposal = "# Proposal: " + slug + "\n\n## Why\n\n" + longSection + "\n\nEND_PROPOSAL_MARKER\n"
	design = "# Design: " + slug + "\n\n## Architecture\n\n```go\nfunc Hello() string { return \"ok\" }\n```\n\n## Review Triage Log\n\n- Pass 1 clean\n\nEND_DESIGN_MARKER\n"
	tasks = "# Tasks: " + slug + "\n\n- [ ] 1. First task\n- [ ] 2. Second task\n\nEND_TASKS_MARKER\n"
	primarySpec = "# Capability Delta: tui-cli\n\n## ADDED Requirements\n\n### Requirement: Demo\nThe system SHALL work.\n\n#### Scenario: Works\n- **GIVEN** a repo\n- **WHEN** invoked\n- **THEN** succeeds\n\nEND_SPEC_MARKER\n"

	write := func(rel, content string) {
		full := filepath.Join(changeDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	write("proposal.md", proposal)
	write("design.md", design)
	write("tasks.md", tasks)
	write("specs/tui-cli/spec.md", primarySpec)
	for capName, body := range extraSpecs {
		write(filepath.Join("specs", capName, "spec.md"), body)
	}
	return proposal, design, tasks, primarySpec
}

func TestBuildCheckpointDocumentPlanAndReviewUntruncated(t *testing.T) {
	t.Parallel()
	repoDir := initIsolatedGitRepo(t)
	extraSpec := "# Capability Delta: action-pages\n\n## ADDED Requirements\n\n### Requirement: Extra\nThe system SHALL include alpha spec first.\n\n#### Scenario: Alpha\n- **GIVEN** alpha\n- **WHEN** built\n- **THEN** ordered\n\nEND_ALPHA_SPEC\n"
	proposal, design, tasks, primarySpec := writeValidOpenSpecChange(t, repoDir, "demo-change", map[string]string{
		"action-pages": extraSpec,
	})

	taskUUID := uuid.NewString()
	if err := SaveSessionBinding(repoDir, harness.SessionBinding{
		SessionID:    uuid.NewString(),
		ActorID:      "dev",
		WorktreeRoot: repoDir,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "demo-change",
		TaskID:       taskUUID,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	ctx := context.Background()
	planDoc, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
		WorktreeDir: repoDir,
		Stage:       CheckpointStagePlan,
	})
	if err != nil {
		t.Fatalf("BuildCheckpointDocument plan: %v", err)
	}

	// Проверяем детерминированный порядок документов (specs/* в алфавитном порядке).
	wantFiles := []string{"proposal.md", "design.md", "tasks.md", "specs/action-pages/spec.md", "specs/tui-cli/spec.md"}
	if strings.Join(planDoc.IncludedFiles, ",") != strings.Join(wantFiles, ",") {
		t.Fatalf("unexpected IncludedFiles: got %v want %v", planDoc.IncludedFiles, wantFiles)
	}
	// Проверяем полные неусеченные тексты всех документов.
	for name, expected := range map[string]string{
		"proposal.md":                proposal,
		"design.md":                  design,
		"tasks.md":                   tasks,
		"specs/action-pages/spec.md": extraSpec,
		"specs/tui-cli/spec.md":      primarySpec,
	} {
		if !strings.Contains(planDoc.BodyMarkdown, expected) {
			t.Fatalf("plan BodyMarkdown missing verbatim content of %s", name)
		}
	}
	if planDoc.Request.Kind != store.ActionPageKindCheckpoint || planDoc.Request.GateLevel != store.GateLevelL2 || planDoc.Request.Audience != "team" {
		t.Fatalf("unexpected request defaults: %+v", planDoc.Request)
	}
	if planDoc.Request.TaskID != taskUUID {
		t.Fatalf("expected auto-bound TaskID %q, got %q", taskUUID, planDoc.Request.TaskID)
	}
	if len(planDoc.Request.Options) != 3 || planDoc.Request.Options[0].ID != "A" || planDoc.Request.Options[1].ID != "B" || planDoc.Request.Options[2].ID != "C" {
		t.Fatalf("unexpected plan options: %+v", planDoc.Request.Options)
	}
	if !strings.HasPrefix(planDoc.IdempotencyKey, "checkpoint:plan:demo-change:") {
		t.Fatalf("unexpected idempotency key: %q", planDoc.IdempotencyKey)
	}

	// Повторный вызов с теми же файлами дает идентичный ключ идемпотентности.
	planDoc2, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
		WorktreeDir: repoDir,
		Stage:       CheckpointStagePlan,
	})
	if err != nil {
		t.Fatalf("BuildCheckpointDocument plan #2: %v", err)
	}
	if planDoc2.IdempotencyKey != planDoc.IdempotencyKey || planDoc2.ContentSHA256 != planDoc.ContentSHA256 {
		t.Fatalf("expected deterministic key/sha, got %s vs %s", planDoc2.IdempotencyKey, planDoc.IdempotencyKey)
	}

	// После изменения документа idempotency_key меняется.
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "changes", "demo-change", "tasks.md"), []byte(tasks+"- [x] 3. Added task\n"), 0o644); err != nil {
		t.Fatalf("update tasks.md: %v", err)
	}
	planDoc3, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
		WorktreeDir: repoDir,
		Stage:       CheckpointStagePlan,
	})
	if err != nil {
		t.Fatalf("BuildCheckpointDocument plan #3: %v", err)
	}
	if planDoc3.IdempotencyKey == planDoc.IdempotencyKey {
		t.Fatalf("expected new idempotency key after doc edit, still %q", planDoc3.IdempotencyKey)
	}

	// Режим review включает сводку diff, ReviewSnapshot SHA и ChecksSummary.
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	reviewDoc, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
		WorktreeDir:   repoDir,
		Stage:         CheckpointStageReview,
		ChecksSummary: "go-vet PASS\ngo-test-race PASS",
	})
	if err != nil {
		t.Fatalf("BuildCheckpointDocument review: %v", err)
	}
	if reviewDoc.SnapshotSHA256 == "" || len(reviewDoc.SnapshotSHA256) != 64 {
		t.Fatalf("expected 64-char SnapshotSHA256, got %q", reviewDoc.SnapshotSHA256)
	}
	if !strings.Contains(reviewDoc.BodyMarkdown, "## Сводка изменений и верификации") {
		t.Fatalf("review body missing summary heading")
	}
	if !strings.Contains(reviewDoc.BodyMarkdown, reviewDoc.SnapshotSHA256) {
		t.Fatalf("review body missing snapshot sha")
	}
	if !strings.Contains(reviewDoc.BodyMarkdown, "go-test-race PASS") {
		t.Fatalf("review body missing checks summary")
	}
	if !strings.Contains(reviewDoc.BodyMarkdown, "main.go") {
		t.Fatalf("review body missing changed file main.go")
	}
	if reviewDoc.Request.Options[0].Label != "Принять, зафиксировать и слить в main" {
		t.Fatalf("unexpected review option A: %+v", reviewDoc.Request.Options[0])
	}
}

func TestBuildReviewDiffReportMatchesCleanReviewDiffSnapshot(t *testing.T) {
	t.Parallel()
	repoDir := initIsolatedGitRepo(t)
	ctx := context.Background()

	// В чистом репозитории изменений нет и снимок пуст.
	cleanReport, err := BuildReviewDiffReport(ctx, repoDir, "")
	if err != nil {
		t.Fatalf("BuildReviewDiffReport clean: %v", err)
	}
	if cleanReport.HasChanges || cleanReport.ChangedCount != 0 || cleanReport.SnapshotSHA256 != "" {
		t.Fatalf("expected clean report, got %+v", cleanReport)
	}

	// Модифицируем отслеживаемый файл, добавляем неотслеживаемый и служебный .ctx/tmp.
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# demo updated\n"), 0o644); err != nil {
		t.Fatalf("update README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "feature.go"), []byte("package demo\n"), 0o644); err != nil {
		t.Fatalf("write feature.go: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repoDir, ".ctx"), 0o755); err != nil {
		t.Fatalf("mkdir .ctx: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".ctx", "noise.txt"), []byte("ignore\n"), 0o644); err != nil {
		t.Fatalf("write .ctx noise: %v", err)
	}

	report, err := BuildReviewDiffReport(ctx, repoDir, "")
	if err != nil {
		t.Fatalf("BuildReviewDiffReport dirty: %v", err)
	}
	if !report.HasChanges || report.ChangedCount != 2 {
		t.Fatalf("expected 2 changed files, got %+v", report)
	}
	if len(report.SnapshotSHA256) != 64 {
		t.Fatalf("expected 64-char sha, got %q", report.SnapshotSHA256)
	}
	for _, f := range report.Files {
		if strings.HasPrefix(f.Path, ".ctx") {
			t.Fatalf("harness artifact leaked into report: %+v", f)
		}
	}

	// Сверяем, что .ctx/review-snapshot.json записан и совпадает с CleanReviewDiff.
	snapFromReport, err := LoadReviewSnapshot(repoDir)
	if err != nil {
		t.Fatalf("LoadReviewSnapshot after BuildReviewDiffReport: %v", err)
	}
	if snapFromReport.SnapshotSHA256 != report.SnapshotSHA256 {
		t.Fatalf("saved snapshot sha %s != report sha %s", snapFromReport.SnapshotSHA256, report.SnapshotSHA256)
	}

	diffOut, err := CleanReviewDiff(ctx, repoDir, "")
	if err != nil {
		t.Fatalf("CleanReviewDiff: %v", err)
	}
	snapFromDiff, err := LoadReviewSnapshot(repoDir)
	if err != nil {
		t.Fatalf("LoadReviewSnapshot after CleanReviewDiff: %v", err)
	}
	if snapFromDiff.SnapshotSHA256 != report.SnapshotSHA256 {
		t.Fatalf("CleanReviewDiff snapshot %s != BuildReviewDiffReport snapshot %s", snapFromDiff.SnapshotSHA256, report.SnapshotSHA256)
	}
	if !strings.Contains(diffOut, "# Review snapshot: "+report.ShortSnapshotSHA) {
		t.Fatalf("CleanReviewDiff output missing matching short snapshot %s", report.ShortSnapshotSHA)
	}
}

func TestPublishCheckpointPostsToAPIAndPreservesProxyPrefix(t *testing.T) {
	t.Parallel()
	repoDir := initIsolatedGitRepo(t)
	writeValidOpenSpecChange(t, repoDir, "pub-demo", nil)

	var gotReq CheckpointPageRequest
	var gotExecKind string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/portal/api/v1/pages" {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		gotExecKind = r.Header.Get("X-Executor-Kind")
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		pageID := uuid.NewString()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"page": store.ActionPage{
				ID:            pageID,
				GateLevel:     gotReq.GateLevel,
				Status:        store.ActionPageStatusOpen,
				ContentSHA256: "deadbeef",
			},
			"page_path": "/pages/" + pageID,
		})
	}))
	defer srv.Close()

	cl := New(srv.URL+"/portal", "tok")
	cl.ExecutorKind = contracts.ExecutorAgent
	cl.AgentKind = "agy"

	res, err := PublishCheckpoint(context.Background(), cl, CheckpointBuildOptions{
		WorktreeDir: repoDir,
		Change:      "pub-demo",
		Stage:       CheckpointStagePlan,
	})
	if err != nil {
		t.Fatalf("PublishCheckpoint: %v", err)
	}
	if gotExecKind != contracts.ExecutorAgent {
		t.Fatalf("expected X-Executor-Kind=agent, got %q", gotExecKind)
	}
	if gotReq.Kind != store.ActionPageKindCheckpoint || gotReq.Mode != store.ActionPageModeSingle {
		t.Fatalf("unexpected page request: %+v", gotReq)
	}
	if !strings.HasPrefix(res.PageURL, srv.URL+"/portal/pages/") {
		t.Fatalf("expected preserved proxy prefix in PageURL, got %q", res.PageURL)
	}
}

func TestBuildCheckpointDocumentValidationErrors(t *testing.T) {
	t.Parallel()
	repoDir := initIsolatedGitRepo(t)
	writeValidOpenSpecChange(t, repoDir, "err-demo", nil)
	ctx := context.Background()

	if _, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{WorktreeDir: repoDir, Stage: "invalid"}); err == nil {
		t.Fatalf("expected error for invalid stage")
	}
	if _, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{WorktreeDir: repoDir, Stage: "plan", GateLevel: "L9"}); err == nil {
		t.Fatalf("expected error for invalid gate level")
	}
	if _, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{WorktreeDir: repoDir, Stage: "plan", Audience: "public"}); err == nil {
		t.Fatalf("expected error for invalid audience")
	}
	// Удаляем specs/tui-cli/spec.md -> должна быть ошибка отсутствия spec.md.
	if err := os.Remove(filepath.Join(repoDir, "openspec", "changes", "err-demo", "specs", "tui-cli", "spec.md")); err != nil {
		t.Fatalf("remove spec.md: %v", err)
	}
	if _, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{WorktreeDir: repoDir, Change: "err-demo", Stage: "plan"}); err == nil {
		t.Fatalf("expected error when specs/*/spec.md is missing")
	}
}

func TestCheckpointRegressionFixes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("task_id isolation on --change other and invalid task_id rejected", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		writeValidOpenSpecChange(t, repoDir, "change-a", nil)
		writeValidOpenSpecChange(t, repoDir, "change-b", nil)
		writeValidOpenSpecChange(t, repoDir, "change-c", nil)

		uuidA := uuid.NewString()
		uuidB := uuid.NewString()
		if err := SaveSessionBinding(repoDir, harness.SessionBinding{
			SessionID:    uuid.NewString(),
			ActorID:      "dev",
			WorktreeRoot: repoDir,
			Phase:        contracts.PhaseSpec,
			SpecSlug:     "change-a",
			TaskID:       uuidA,
		}); err != nil {
			t.Fatalf("SaveSessionBinding: %v", err)
		}
		if err := os.WriteFile(filepath.Join(repoDir, "openspec", "changes", "change-b", ".task-id"), []byte(uuidB+"\n"), 0o644); err != nil {
			t.Fatalf("write .task-id: %v", err)
		}

		// change-b имеет свой .task-id -> используется uuidB, не uuidA.
		docB, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
			WorktreeDir: repoDir,
			Change:      "change-b",
			Stage:       CheckpointStagePlan,
		})
		if err != nil {
			t.Fatalf("BuildCheckpointDocument change-b: %v", err)
		}
		if docB.Request.TaskID != uuidB {
			t.Fatalf("expected change-b TaskID %q, got %q", uuidB, docB.Request.TaskID)
		}

		// change-c не имеет .task-id, а сессия привязана к change-a -> TaskID должен быть пуст (без утечки uuidA).
		docC, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
			WorktreeDir: repoDir,
			Change:      "change-c",
			Stage:       CheckpointStagePlan,
		})
		if err != nil {
			t.Fatalf("BuildCheckpointDocument change-c: %v", err)
		}
		if docC.Request.TaskID != "" {
			t.Fatalf("expected empty TaskID for unbound change-c, got %q (leaked from change-a)", docC.Request.TaskID)
		}

		// Некорректный явный TaskID отклоняется fail-closed.
		if _, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
			WorktreeDir: repoDir,
			Change:      "change-a",
			Stage:       CheckpointStagePlan,
			TaskID:      "not-a-uuid",
		}); err == nil {
			t.Fatalf("expected error for invalid explicit TaskID")
		}
	})

	t.Run("ambiguous omitted --change fails closed listing candidates", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		writeValidOpenSpecChange(t, repoDir, "alpha-change", nil)
		writeValidOpenSpecChange(t, repoDir, "beta-change", nil)

		_, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
			WorktreeDir: repoDir,
			Stage:       CheckpointStagePlan,
		})
		if err == nil {
			t.Fatalf("expected ambiguous change error when --change is omitted")
		}
		if !strings.Contains(err.Error(), "alpha-change") || !strings.Contains(err.Error(), "beta-change") || !strings.Contains(err.Error(), "--change") {
			t.Fatalf("expected candidates and --change hint in error, got %v", err)
		}
	})

	t.Run("canonical idempotency_key changes when metadata flags change", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		writeValidOpenSpecChange(t, repoDir, "idem-demo", nil)

		base, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
			WorktreeDir: repoDir,
			Change:      "idem-demo",
			Stage:       CheckpointStagePlan,
		})
		if err != nil {
			t.Fatalf("base doc: %v", err)
		}
		wantCanonical := store.ActionPage{
			Kind:             base.Request.Kind,
			GateLevel:        base.Request.GateLevel,
			TaskID:           base.Request.TaskID,
			RecipientActorID: base.Request.RecipientActorID,
			Audience:         base.Request.Audience,
			Title:            base.Request.Title,
			Subtitle:         base.Request.Subtitle,
			BodyMarkdown:     base.Request.BodyMarkdown,
			Mode:             base.Request.Mode,
			Options:          base.Request.Options,
			AllowComment:     *base.Request.AllowComment,
		}.ComputeContentSHA256()
		if base.ContentSHA256 != wantCanonical {
			t.Fatalf("ContentSHA256 %s != canonical ActionPage SHA %s", base.ContentSHA256, wantCanonical)
		}

		variants := []struct {
			name string
			opts CheckpointBuildOptions
		}{
			{"to", CheckpointBuildOptions{WorktreeDir: repoDir, Change: "idem-demo", Stage: CheckpointStagePlan, RecipientActorID: "lead-1"}},
			{"gate", CheckpointBuildOptions{WorktreeDir: repoDir, Change: "idem-demo", Stage: CheckpointStagePlan, GateLevel: store.GateLevelL3}},
			{"audience", CheckpointBuildOptions{WorktreeDir: repoDir, Change: "idem-demo", Stage: CheckpointStagePlan, Audience: "restricted"}},
			{"title", CheckpointBuildOptions{WorktreeDir: repoDir, Change: "idem-demo", Stage: CheckpointStagePlan, Title: "Custom Title"}},
		}
		for _, v := range variants {
			got, err := BuildCheckpointDocument(ctx, v.opts)
			if err != nil {
				t.Fatalf("variant %s: %v", v.name, err)
			}
			if got.IdempotencyKey == base.IdempotencyKey {
				t.Fatalf("variant %s must generate a distinct idempotency_key, still %q", v.name, got.IdempotencyKey)
			}
		}
	})

	t.Run("markdown safety protects YAML frontmatter and closes unclosed fences", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		writeValidOpenSpecChange(t, repoDir, "md-safe", nil)
		changeDir := filepath.Join(repoDir, "openspec", "changes", "md-safe")

		fmProposal := "---\nwave: 2\ndepends_on:\n  - wave-base\nowned_paths:\n  - pkg/foo/\n---\n\n# Proposal: md-safe\n\nBody text.\n"
		unclosedDesign := "# Design: md-safe\n\n```go\nfunc Unclosed() {\n"
		if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte(fmProposal), 0o644); err != nil {
			t.Fatalf("write proposal.md: %v", err)
		}
		if err := os.WriteFile(filepath.Join(changeDir, "design.md"), []byte(unclosedDesign), 0o644); err != nil {
			t.Fatalf("write design.md: %v", err)
		}

		doc, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
			WorktreeDir:   repoDir,
			Change:        "md-safe",
			Stage:         CheckpointStageReview,
			ChecksSummary: "```text\nunclosed check output",
		})
		if err != nil {
			t.Fatalf("BuildCheckpointDocument md-safe: %v", err)
		}
		if !strings.Contains(doc.BodyMarkdown, "```yaml\n---\nwave: 2\ndepends_on:\n  - wave-base\nowned_paths:\n  - pkg/foo/\n---\n```") {
			t.Fatalf("expected YAML frontmatter wrapped cleanly in yaml code fence, got:\n%s", doc.BodyMarkdown)
		}
		if !strings.Contains(doc.BodyMarkdown, "unclosed check output\n```\n\n---\n\n## Документ: proposal.md") {
			t.Fatalf("expected unclosed fence in ChecksSummary to be closed before proposal.md, got:\n%s", doc.BodyMarkdown)
		}
		if !strings.Contains(doc.BodyMarkdown, "func Unclosed() {\n```\n\n---\n\n## Документ: tasks.md") {
			t.Fatalf("expected unclosed fence in design.md to be closed before tasks.md, got:\n%s", doc.BodyMarkdown)
		}
	})

	t.Run("empty specs capability directory fails closed", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		writeValidOpenSpecChange(t, repoDir, "empty-cap", nil)
		if err := os.MkdirAll(filepath.Join(repoDir, "openspec", "changes", "empty-cap", "specs", "orphan-cap"), 0o755); err != nil {
			t.Fatalf("mkdir orphan-cap: %v", err)
		}
		if _, err := BuildCheckpointDocument(ctx, CheckpointBuildOptions{
			WorktreeDir: repoDir,
			Change:      "empty-cap",
			Stage:       CheckpointStagePlan,
		}); err == nil || !strings.Contains(err.Error(), "orphan-cap") {
			t.Fatalf("expected error for missing specs/orphan-cap/spec.md, got %v", err)
		}
	})
}

func TestBuildReviewDiffReportSecurityAndRenames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repoDir := initIsolatedGitRepo(t)

	// 1. Инъекция флагов и некорректные --base отклоняются fail-closed.
	for _, badBase := range []string{"-n", "--output=/tmp/pwn", "HEAD..main", "main ", "does-not-exist-ref"} {
		if _, err := BuildReviewDiffReport(ctx, repoDir, badBase); err == nil {
			t.Fatalf("expected BuildReviewDiffReport to reject invalid baseRef %q", badBase)
		}
	}

	// 2. Переименование в рабочем дереве выдает D для OrigPath и R для Path (как в listCommittedDiffFiles).
	runIsolatedGit(t, repoDir, "mv", "README.md", "README_RENAMED.md")
	report, err := BuildReviewDiffReport(ctx, repoDir, "")
	if err != nil {
		t.Fatalf("BuildReviewDiffReport after rename: %v", err)
	}
	byPath := make(map[string]ReviewDiffFile, len(report.Files))
	for _, f := range report.Files {
		byPath[f.Path] = f
	}
	if byPath["README.md"].Status != "D" || byPath["README_RENAMED.md"].Status != "R" {
		t.Fatalf("expected D for README.md and R for README_RENAMED.md, got %+v", report.Files)
	}

	// 3. FormatRefDisplay сокращает только 40-символьный hex SHA и не обрезает символические ref.
	if got := FormatRefDisplay("origin/release-2026"); got != "origin/release-2026" {
		t.Fatalf("expected symbolic ref preserved, got %q", got)
	}
	fullSHA := "0123456789abcdef0123456789abcdef01234567"
	if got := FormatRefDisplay(fullSHA); got != "0123456789ab" {
		t.Fatalf("expected 40-char SHA shortened to 12 chars, got %q", got)
	}
}
