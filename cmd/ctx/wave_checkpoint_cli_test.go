package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initCLITestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runCLITestGit(t, dir, "init", "-b", "main")
	runCLITestGit(t, dir, "config", "user.email", "test@example.com")
	runCLITestGit(t, dir, "config", "user.name", "Test User")
	runCLITestGit(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\n\nfunc Version() string { return \"v1\" }\n"), 0o644); err != nil {
		t.Fatalf("write app.go: %v", err)
	}
	runCLITestGit(t, dir, "add", "app.go")
	runCLITestGit(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "initial")
	return dir
}

func runCLITestGit(t *testing.T, dir string, args ...string) string {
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

func writeCLIOpenSpecChange(t *testing.T, repoDir, slug string, wave int, dependsOn, ownedPaths []string) (proposal, design, tasks, spec string) {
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

	var fm strings.Builder
	if wave > 0 || len(dependsOn) > 0 || len(ownedPaths) > 0 {
		fm.WriteString("---\n")
		if wave > 0 {
			fmt.Fprintf(&fm, "wave: %d\n", wave)
		}
		if len(dependsOn) == 0 {
			fm.WriteString("depends_on: []\n")
		} else {
			fm.WriteString("depends_on:\n")
			for _, d := range dependsOn {
				fmt.Fprintf(&fm, "  - %s\n", d)
			}
		}
		if len(ownedPaths) == 0 {
			fm.WriteString("owned_paths: []\n")
		} else {
			fm.WriteString("owned_paths:\n")
			for _, p := range ownedPaths {
				fmt.Fprintf(&fm, "  - %s\n", p)
			}
		}
		fm.WriteString("---\n\n")
	}

	proposal = fm.String() + "# Proposal: " + slug + "\n\n## Why\n\nFull proposal text " + strings.Repeat("word ", 50) + "PROPOSAL_TAIL\n"
	design = "# Design: " + slug + "\n\n## Architecture\n\n```go\nvar Marker = \"DESIGN_CODE_BLOCK\"\n```\n\nDESIGN_TAIL\n"
	tasks = "# Tasks: " + slug + "\n\n- [ ] 1. First checklist task\n- [ ] 2. Second checklist task\n\nTASKS_TAIL\n"
	spec = "# Capability Delta: tui-cli\n\n## ADDED Requirements\n\n### Requirement: " + slug + "\nThe system SHALL satisfy " + slug + ".\n\n#### Scenario: Primary\n- **GIVEN** setup\n- **WHEN** executed\n- **THEN** verified\n\nSPEC_TAIL\n"

	for rel, body := range map[string]string{
		"proposal.md":         proposal,
		"design.md":           design,
		"tasks.md":            tasks,
		"specs/tui-cli/spec.md": spec,
	} {
		if err := os.WriteFile(filepath.Join(changeDir, rel), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return proposal, design, tasks, spec
}

func TestAgentCheckpointCreatePlanReviewAndWaitSSE(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	wtDir := initCLITestGitRepo(t)
	proposal, design, tasks, spec := writeCLIOpenSpecChange(t, wtDir, "demo", 0, nil, nil)

	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	taskRec, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ID:         uuid.NewString(),
		ChangeSlug: "demo",
		Title:      "Demo task",
		Status:     contracts.TaskStatusInProgress,
		Phase:      contracts.PhaseSpec,
		CreatedBy:  "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := ctxclient.SaveSessionBinding(wtDir, harness.SessionBinding{
		SessionID:    uuid.NewString(),
		ActorID:      "dev-1",
		WorktreeRoot: wtDir,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "demo",
		TaskID:       taskRec.ID,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, Scanner: scanner})
	srv := httptest.NewServer(router)
	defer srv.Close()

	// 1. CHECKPOINT 1 (plan) --json: полные неусеченные документы OpenSpec + A/B/C + task_id.
	var stdout, stderr bytes.Buffer
	err = runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "checkpoint", "create",
		"--stage", "plan",
		"--change", "demo",
		"--dir", wtDir,
		"--json",
	}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("checkpoint create plan failed: %v\nstderr=%s", err, stderr.String())
	}
	var planOut ctxclient.CheckpointPublishResult
	if err := json.Unmarshal(stdout.Bytes(), &planOut); err != nil {
		t.Fatalf("decode plan output: %v\nout=%s", err, stdout.String())
	}
	if planOut.ID == "" || planOut.Stage != "plan" || planOut.Change != "demo" || !strings.HasPrefix(planOut.IdempotencyKey, "checkpoint:plan:demo:") {
		t.Fatalf("unexpected plan output: %+v", planOut)
	}
	storedPlan, err := repo.GetActionPage(ctx, planOut.ID)
	if err != nil {
		t.Fatalf("GetActionPage plan: %v", err)
	}
	if storedPlan.TaskID != taskRec.ID || storedPlan.CreatedByKind != contracts.ExecutorAgent {
		t.Fatalf("expected task_id=%s and created_by_kind=agent, got task=%s kind=%s", taskRec.ID, storedPlan.TaskID, storedPlan.CreatedByKind)
	}
	for name, exact := range map[string]string{
		"proposal.md":           proposal,
		"design.md":             design,
		"tasks.md":              tasks,
		"specs/tui-cli/spec.md": spec,
	} {
		if !strings.Contains(storedPlan.BodyMarkdown, exact) {
			t.Fatalf("stored plan page missing full untruncated %s", name)
		}
	}
	if len(storedPlan.Options) != 3 || storedPlan.Options[0].ID != "A" || storedPlan.Options[1].ID != "B" || storedPlan.Options[2].ID != "C" {
		t.Fatalf("unexpected plan options: %+v", storedPlan.Options)
	}

	// 2. CHECKPOINT 2 (review) с --checks-summary и --wait (живой SSE ответ человека).
	if err := os.WriteFile(filepath.Join(wtDir, "app.go"), []byte("package app\n\nfunc Version() string { return \"v2\" }\n"), 0o644); err != nil {
		t.Fatalf("update app.go: %v", err)
	}

	// Логиним админа для ответа по /p/{id}/respond.
	loginBody, _ := json.Marshal(map[string]string{"token": "admin-tok"})
	loginResp, err := http.Post(srv.URL+"/api/v1/auth/session", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	var loginOut struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(loginResp.Body).Decode(&loginOut)
	loginResp.Body.Close()
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == api.SessionCookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatalf("missing session cookie")
	}

	// Горутина ждет появления новой открытой страницы review и отвечает на нее вариантом A.
	var wg sync.WaitGroup
	respondErrCh := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			pages, listErr := repo.ListActionPages(ctx, store.ActionPageFilter{Status: store.ActionPageStatusOpen, Limit: 10})
			if listErr == nil {
				for _, p := range pages {
					if p.ID != planOut.ID && strings.Contains(p.Title, "CHECKPOINT 2") {
						form := url.Values{
							"_csrf":       {loginOut.CSRFToken},
							"page_sha256": {p.ContentSHA256},
							"option_id":   {"A"},
							"comment":     {"Все отлично, можно сливать"},
						}
						noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
						req, _ := http.NewRequest(http.MethodPost, srv.URL+"/p/"+p.ID+"/respond", strings.NewReader(form.Encode()))
						req.AddCookie(sessCookie)
						req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
						resp, rErr := noRedirect.Do(req)
						if rErr != nil {
							respondErrCh <- rErr
							return
						}
						resp.Body.Close()
						if resp.StatusCode != http.StatusSeeOther {
							respondErrCh <- fmt.Errorf("expected 303, got %d", resp.StatusCode)
						}
						return
					}
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		respondErrCh <- fmt.Errorf("timed out waiting for review checkpoint page to appear")
	}()

	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{
		"--url", srv.URL,
		"--token", "dev-tok",
		"agent", "checkpoint", "create",
		"--stage", "review",
		"--change", "demo",
		"--dir", wtDir,
		"--checks-summary", "go-test PASS",
		"--wait",
		"--timeout", "5s",
		"--json",
	}, nil, &stdout, &stderr)
	wg.Wait()
	select {
	case rErr := <-respondErrCh:
		t.Fatalf("background respond failed: %v", rErr)
	default:
	}
	if err != nil {
		t.Fatalf("checkpoint create review --wait failed: %v\nstderr=%s", err, stderr.String())
	}

	var reviewOut struct {
		ctxclient.CheckpointPublishResult
		Response *store.ActionPageResponse `json:"response"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &reviewOut); err != nil {
		t.Fatalf("decode review wait output: %v\nout=%s", err, stdout.String())
	}
	if reviewOut.Status != store.ActionPageStatusAnswered || reviewOut.Response == nil || len(reviewOut.Response.SelectedIDs) != 1 || reviewOut.Response.SelectedIDs[0] != "A" {
		t.Fatalf("unexpected review wait response: %+v", reviewOut)
	}
	if len(reviewOut.SnapshotSHA256) != 64 {
		t.Fatalf("expected 64-char snapshot_sha256, got %q", reviewOut.SnapshotSHA256)
	}
	storedReview, err := repo.GetActionPage(ctx, reviewOut.ID)
	if err != nil {
		t.Fatalf("GetActionPage review: %v", err)
	}
	for _, needle := range []string{proposal, design, tasks, spec, "go-test PASS", reviewOut.SnapshotSHA256, "app.go"} {
		if !strings.Contains(storedReview.BodyMarkdown, needle) {
			t.Fatalf("stored review page missing expected substring %q", needle[:min(40, len(needle))])
		}
	}
}

func TestAgentDiffCompactModesAndChecklistAlias(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	wtDir := initCLITestGitRepo(t)
	writeCLIOpenSpecChange(t, wtDir, "compact-demo", 0, nil, nil)
	if err := os.WriteFile(filepath.Join(wtDir, "app.go"), []byte("package app\n\nfunc Version() string { return \"v2-secret-patch-line\" }\n"), 0o644); err != nil {
		t.Fatalf("update app.go: %v", err)
	}

	// 1. --sha-only записывает .ctx/review-snapshot.json и выводит только 64-символьный SHA-256.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir, "--sha-only"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("diff --sha-only failed: %v\nstderr=%s", err, stderr.String())
	}
	shaOnly := strings.TrimSpace(stdout.String())
	if len(shaOnly) != 64 || strings.ContainsAny(shaOnly, " \t\n") {
		t.Fatalf("expected single 64-char SHA, got %q", stdout.String())
	}
	savedSnap, err := ctxclient.LoadReviewSnapshot(wtDir)
	if err != nil {
		t.Fatalf("LoadReviewSnapshot: %v", err)
	}
	if savedSnap.SnapshotSHA256 != shaOnly {
		t.Fatalf("saved snapshot %s != --sha-only %s", savedSnap.SnapshotSHA256, shaOnly)
	}

	// 2. --stat выводит список файлов и короткий SHA без текста патча.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir, "--stat"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("diff --stat failed: %v\nstderr=%s", err, stderr.String())
	}
	statOut := stdout.String()
	if !strings.Contains(statOut, "app.go") || !strings.Contains(statOut, "# Review snapshot: "+shaOnly[:12]) {
		t.Fatalf("unexpected --stat output:\n%s", statOut)
	}
	if strings.Contains(statOut, "v2-secret-patch-line") || strings.Contains(statOut, "@@") {
		t.Fatalf("--stat must not dump patch text:\n%s", statOut)
	}

	// 3. --json выводит валидный JSON ReviewDiffReport с совпадающим SHA.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("diff --json failed: %v\nstderr=%s", err, stderr.String())
	}
	var report ctxclient.ReviewDiffReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode diff --json: %v\nout=%s", err, stdout.String())
	}
	if !report.HasChanges || report.SnapshotSHA256 != shaOnly || report.ChangedCount == 0 {
		t.Fatalf("unexpected diff --json report: %+v", report)
	}

	// 4. Комбинация взаимоисключающих флагов отклоняется.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir, "--stat", "--sha-only"}, nil, &stdout, &stderr); err == nil {
		t.Fatalf("expected error for mutually exclusive --stat --sha-only")
	}

	// 5. Алиас `ctx agent checklist list|done` работает с tasks.md.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "checklist", "list", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("checklist list failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "First checklist task") || !strings.Contains(stdout.String(), "(0/2)") {
		t.Fatalf("unexpected checklist list output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "checklist", "done", "1", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("checklist done 1 failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "(1/2)") {
		t.Fatalf("unexpected checklist done output:\n%s", stdout.String())
	}
}

func TestWaveCLIPlanStatusUpAndMerge(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	repoDir := initCLITestGitRepo(t)
	writeCLIOpenSpecChange(t, repoDir, "wave-a", 1, nil, []string{"pkg/a/"})
	writeCLIOpenSpecChange(t, repoDir, "wave-b", 1, nil, []string{"pkg/b/"})
	writeCLIOpenSpecChange(t, repoDir, "wave-conflict", 1, nil, []string{"pkg/a/shared.go"})
	runCLITestGit(t, repoDir, "add", "openspec")
	runCLITestGit(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-m", "add wave openspec plans")

	// 1. ctx wave plan --json и ctx agent wave plan --json возвращают граф готовности и пересечение owned_paths.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{"wave", "plan", "--dir", repoDir, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("wave plan failed: %v\nstderr=%s", err, stderr.String())
	}
	var plan openspec.WavePlanReport
	if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
		t.Fatalf("decode wave plan: %v\nout=%s", err, stdout.String())
	}
	if len(plan.Waves) != 3 || len(plan.PathOverlaps) != 1 {
		t.Fatalf("expected 3 waves and 1 overlap, got %+v", plan)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "wave", "plan", "--dir", repoDir, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent wave plan failed: %v\nstderr=%s", err, stderr.String())
	}

	// 2. Попытка поднять 5 волн одновременно отклоняется по лимиту concurrency (4).
	stdout.Reset()
	stderr.Reset()
	err := runCLI([]string{"wave", "up", "w1", "w2", "w3", "w4", "w5", "--repo", repoDir}, nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "максимум 4") {
		t.Fatalf("expected 5-wave concurrency rejection, got %v", err)
	}

	// 3. Попытка поднять пересекающиеся по owned_paths волны отклоняется fail-closed.
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{"wave", "up", "wave-a", "wave-conflict", "--repo", repoDir}, nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "owned_paths") {
		t.Fatalf("expected owned_paths overlap rejection, got %v", err)
	}

	// 4. Поднятие новой волны wave-c создает связанный worktree feat/wave-c в phase=spec.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"wave", "up", "wave-c", "--repo", repoDir, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("wave up wave-c failed: %v\nstderr=%s", err, stderr.String())
	}
	var upC ctxclient.WaveUpResult
	if err := json.Unmarshal(stdout.Bytes(), &upC); err != nil {
		t.Fatalf("decode wave up wave-c: %v\nout=%s", err, stdout.String())
	}
	if len(upC.Waves) != 1 || upC.Waves[0].Branch != "feat/wave-c" {
		t.Fatalf("unexpected wave-c result: %+v", upC)
	}
	sessC, err := ctxclient.LoadSessionBinding(upC.Waves[0].WorktreeDir)
	if err != nil || sessC.Phase != contracts.PhaseSpec {
		t.Fatalf("expected wave-c worktree in phase=spec, got sess=%+v err=%v", sessC, err)
	}

	// 5. ctx wave status --json и ctx agent wave status --json видят все волны и живой worktree wave-c.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "wave", "status", "--dir", repoDir, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent wave status failed: %v\nstderr=%s", err, stderr.String())
	}
	var status ctxclient.WaveStatusReport
	if err := json.Unmarshal(stdout.Bytes(), &status); err != nil {
		t.Fatalf("decode wave status: %v\nout=%s", err, stdout.String())
	}
	foundC := false
	for _, w := range status.Waves {
		if w.Change == "wave-c" && w.HasWorktree && w.Branch == "feat/wave-c" && w.Phase == "spec" {
			foundC = true
		}
	}
	if !foundC {
		t.Fatalf("expected wave-c worktree in wave status, got %+v", status.Waves)
	}

	// 6. Поднимаем две независимые волны (wave-d и wave-e), реализуем файлы, фиксируем снимки и сливаем через `ctx wave merge`.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"wave", "up", "wave-d", "wave-e", "--repo", repoDir, "--json"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("wave up wave-d wave-e failed: %v\nstderr=%s", err, stderr.String())
	}
	var upDE ctxclient.WaveUpResult
	if err := json.Unmarshal(stdout.Bytes(), &upDE); err != nil {
		t.Fatalf("decode wave up wave-d wave-e: %v", err)
	}
	for i, slug := range []string{"wave-d", "wave-e"} {
		wt := upDE.Waves[i].WorktreeDir
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, slug); err != nil {
			t.Fatalf("phase implement %s: %v", slug, err)
		}
		if _, err := ctxclient.UpdateWorktreePhase(wt, contracts.PhaseReview); err != nil {
			t.Fatalf("phase review %s: %v", slug, err)
		}
		pkgDir := filepath.Join(wt, "pkg", string(slug[len(slug)-1]))
		if err := os.MkdirAll(pkgDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", pkgDir, err)
		}
		if err := os.WriteFile(filepath.Join(pkgDir, "impl.go"), []byte("package "+string(slug[len(slug)-1])+"\n"), 0o644); err != nil {
			t.Fatalf("write impl.go: %v", err)
		}
		stdout.Reset()
		stderr.Reset()
		if err := runCLI([]string{"agent", "diff", "--dir", wt, "--sha-only"}, nil, &stdout, &stderr); err != nil {
			t.Fatalf("diff --sha-only %s: %v", slug, err)
		}
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"wave", "merge", "wave-d", "wave-e",
		"--repo", repoDir,
		"--commit-prefix", "feat",
		"--cleanup",
		"--no-sync",
		"--json",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("wave merge failed: %v\nstdout=%s\nstderr=%s", err, stdout.String(), stderr.String())
	}
	var mergeOut ctxclient.WaveMergeResult
	if err := json.Unmarshal(stdout.Bytes(), &mergeOut); err != nil {
		t.Fatalf("decode wave merge: %v\nout=%s", err, stdout.String())
	}
	if mergeOut.MergedCount != 2 || len(mergeOut.Waves) != 2 || !mergeOut.Waves[0].CleanedUp || !mergeOut.Waves[1].CleanedUp {
		t.Fatalf("unexpected wave merge output: %+v", mergeOut)
	}
	for _, rel := range []string{"pkg/d/impl.go", "pkg/e/impl.go"} {
		if _, err := os.Stat(filepath.Join(repoDir, rel)); err != nil {
			t.Fatalf("expected merged file %s in main repo: %v", rel, err)
		}
	}
}

func TestWaveAndCheckpointCLIAdversarialRegressions(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	t.Run("agent wave namespace rejects mutating up and merge subcommands", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := runCLI([]string{"agent", "wave", "up", "w1"}, nil, &stdout, &stderr); err == nil {
			t.Fatalf("expected Kong error for mutating `ctx agent wave up`")
		}
		stdout.Reset()
		stderr.Reset()
		if err := runCLI([]string{"agent", "wave", "merge", "w1"}, nil, &stdout, &stderr); err == nil {
			t.Fatalf("expected Kong error for mutating `ctx agent wave merge`")
		}
	})

	t.Run("wave plan subdir, wave status ParseError without worktree, and wave up json error envelope", func(t *testing.T) {
		repoDir := initCLITestGitRepo(t)
		writeCLIOpenSpecChange(t, repoDir, "good-wave", 1, nil, []string{"pkg/good/"})
		// Волна с битым YAML frontmatter без worktree.
		badDir := filepath.Join(repoDir, "openspec", "changes", "broken-wave")
		if err := os.MkdirAll(filepath.Join(badDir, "specs", "tui-cli"), 0o755); err != nil {
			t.Fatalf("mkdir broken-wave: %v", err)
		}
		if err := os.WriteFile(filepath.Join(badDir, "proposal.md"), []byte("---\nwave: not-an-int\n---\n# Broken\n"), 0o644); err != nil {
			t.Fatalf("write broken proposal: %v", err)
		}

		subDir := filepath.Join(repoDir, "sub", "nested")
		if err := os.MkdirAll(subDir, 0o755); err != nil {
			t.Fatalf("mkdir subdir: %v", err)
		}

		var stdout, stderr bytes.Buffer
		if err := runCLI([]string{"wave", "plan", "--dir", subDir, "--json"}, nil, &stdout, &stderr); err != nil {
			t.Fatalf("wave plan from subdir failed: %v\nstderr=%s", err, stderr.String())
		}
		var plan openspec.WavePlanReport
		if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
			t.Fatalf("decode wave plan: %v\nout=%s", err, stdout.String())
		}
		if len(plan.Waves) != 2 {
			t.Fatalf("expected 2 waves discovered from subdir, got %+v", plan.Waves)
		}

		// wave status должен отображать ParseError (frontmatter_error=...) даже при !HasWorktree.
		stdout.Reset()
		stderr.Reset()
		if err := runCLI([]string{"wave", "status", "--dir", repoDir}, nil, &stdout, &stderr); err != nil {
			t.Fatalf("wave status failed: %v\nstderr=%s", err, stderr.String())
		}
		if !strings.Contains(stdout.String(), "frontmatter_error=") {
			t.Fatalf("expected wave status to display ParseError without worktree, got:\n%s", stdout.String())
		}

		// Несуществующий каталог отклоняется fail-closed.
		stdout.Reset()
		stderr.Reset()
		if err := runCLI([]string{"wave", "status", "--dir", filepath.Join(t.TempDir(), "missing")}, nil, &stdout, &stderr); err == nil {
			t.Fatalf("expected wave status to fail on nonexistent dir")
		}

		// wave up --json при ошибке выводит JSON с полем error.
		stdout.Reset()
		stderr.Reset()
		upErr := runCLI([]string{"wave", "up", "broken-wave", "--repo", repoDir, "--json"}, nil, &stdout, &stderr)
		if upErr == nil {
			t.Fatalf("expected wave up broken-wave to fail")
		}
		var errEnv struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &errEnv); err != nil || errEnv.Error == "" {
			t.Fatalf("expected JSON error envelope from wave up --json, got err=%v out=%s", err, stdout.String())
		}
	})

	t.Run("agent diff rejects --base option injection and preserves symbolic base ref in --stat", func(t *testing.T) {
		wtDir := initCLITestGitRepo(t)
		runCLITestGit(t, wtDir, "branch", "origin/release-2026")
		if err := os.WriteFile(filepath.Join(wtDir, "app.go"), []byte("package app\n\nfunc Version() string { return \"v3\" }\n"), 0o644); err != nil {
			t.Fatalf("update app.go: %v", err)
		}

		var stdout, stderr bytes.Buffer
		if err := runCLI([]string{"agent", "diff", "--dir", wtDir, "--base", "--output=/tmp/pwn"}, nil, &stdout, &stderr); err == nil {
			t.Fatalf("expected plain agent diff to reject --base option injection")
		}

		stdout.Reset()
		stderr.Reset()
		if err := runCLI([]string{"agent", "diff", "--dir", wtDir, "--base", "origin/release-2026", "--stat"}, nil, &stdout, &stderr); err != nil {
			t.Fatalf("agent diff --stat symbolic base failed: %v\nstderr=%s", err, stderr.String())
		}
		if !strings.Contains(stdout.String(), "base=origin/release-2026") {
			t.Fatalf("expected full symbolic base ref preserved in --stat, got:\n%s", stdout.String())
		}
	})

	t.Run("checkpoint --change other does not leak session task_id and --wait timeout preserves page_url in JSON with dir session header", func(t *testing.T) {
		wtDir := initCLITestGitRepo(t)
		writeCLIOpenSpecChange(t, wtDir, "demo", 0, nil, nil)
		writeCLIOpenSpecChange(t, wtDir, "other", 0, nil, nil)

		ctx := context.Background()
		repo := store.NewMemoryStore()
		_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})
		taskRec, err := repo.CreateTask(ctx, store.CreateTaskInput{
			ID:         uuid.NewString(),
			ChangeSlug: "demo",
			Title:      "Demo task",
			Status:     contracts.TaskStatusInProgress,
			Phase:      contracts.PhaseSpec,
			CreatedBy:  "dev-1",
		})
		if err != nil {
			t.Fatalf("CreateTask: %v", err)
		}
		expectedSession := uuid.NewString()
		if err := ctxclient.SaveSessionBinding(wtDir, harness.SessionBinding{
			SessionID:    expectedSession,
			ActorID:      "dev-1",
			WorktreeRoot: wtDir,
			Phase:        contracts.PhaseSpec,
			SpecSlug:     "demo",
			TaskID:       taskRec.ID,
		}); err != nil {
			t.Fatalf("SaveSessionBinding: %v", err)
		}

		scanner, err := harness.NewScanner()
		if err != nil {
			t.Fatalf("NewScanner: %v", err)
		}
		router, _ := api.NewRouter(api.Dependencies{Repo: repo, Scanner: scanner})

		var mu sync.Mutex
		var waitSessions []string
		wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/v1/pages/") || r.URL.Path == "/api/v1/events" {
				mu.Lock()
				waitSessions = append(waitSessions, r.Header.Get("X-Agent-Session"))
				mu.Unlock()
			}
			router.ServeHTTP(w, r)
		})
		srv := httptest.NewServer(wrapped)
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		waitErr := runCLI([]string{
			"--url", srv.URL,
			"--token", "dev-tok",
			"agent", "checkpoint", "create",
			"--stage", "plan",
			"--change", "other",
			"--dir", wtDir,
			"--wait",
			"--timeout", "150ms",
			"--json",
		}, nil, &stdout, &stderr)
		if waitErr == nil {
			t.Fatalf("expected timeout error when nobody responds")
		}

		var out struct {
			ID      string `json:"id"`
			PageURL string `json:"page_url"`
			Error   string `json:"error"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("expected valid JSON error envelope on wait timeout, got err=%v out=%s", err, stdout.String())
		}
		if out.ID == "" || out.PageURL == "" || out.Error == "" {
			t.Fatalf("expected id, page_url and error preserved on wait timeout, got %+v", out)
		}

		stored, err := repo.GetActionPage(ctx, out.ID)
		if err != nil {
			t.Fatalf("GetActionPage: %v", err)
		}
		if stored.TaskID != "" {
			t.Fatalf("expected empty TaskID for --change other (must not leak demo TaskID %s), got %q", taskRec.ID, stored.TaskID)
		}

		mu.Lock()
		sessionsCopy := append([]string(nil), waitSessions...)
		mu.Unlock()
		if len(sessionsCopy) == 0 {
			t.Fatalf("expected wait requests to hit server")
		}
		for _, s := range sessionsCopy {
			if s != expectedSession {
				t.Fatalf("expected wait request X-Agent-Session=%q from --dir, got %q", expectedSession, s)
			}
		}
	})
}
