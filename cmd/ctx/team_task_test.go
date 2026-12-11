package main

import (
	"bytes"
	"encoding/json"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTeamTaskAcrossCheckouts(t *testing.T) {
	repo := store.NewMemoryStore()
	for _, id := range []string{"alice", "bob"} {
		if err := repo.UpsertActor(t.Context(), store.Actor{ID: id, Name: id, Role: contracts.RoleMember, Active: true, TokenHash: store.HashToken(id)}); err != nil {
			t.Fatal(err)
		}
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo})
	srv := httptest.NewServer(router)
	defer srv.Close()
	invoke := func(actor string, args ...string) (string, error) {
		var out, diagnostics bytes.Buffer
		base := []string{"--url", srv.URL, "--token", actor, "agent", "team-task"}
		err := runCLI(append(base, args...), nil, &out, &diagnostics)
		return out.String(), err
	}
	var expected string
	for _, actor := range []string{"alice", "bob"} {
		dir := filepath.Join(t.TempDir(), "openspec", "changes", "demo")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		raw, err := invoke(actor, "ensure", "--project", "demo", "--ticket", "T-1", "--title", "Contract", "--change-dir", dir)
		if err != nil {
			t.Fatal(err)
		}
		var task api.ProjectTaskIdentity
		if err = json.Unmarshal([]byte(raw), &task); err != nil {
			t.Fatal(err)
		}
		bound, err := ctxclient.SharedTaskID(dir, false)
		if err != nil || bound != task.ID || (expected != "" && expected != bound) {
			t.Fatalf("binding %s %s %v", bound, expected, err)
		}
		expected = bound
		if _, err = invoke(actor, "open", "--project", "demo", "--ticket", "T-1"); err != nil {
			t.Fatal(err)
		}
		if _, err = invoke(actor, "mine", "--project", "demo"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := invoke("bob", "update", "--id", expected, "--input", `{"action":"accept"}`); err == nil {
		t.Fatal("agent accepted its own result")
	}
	srv.Close()
	if _, err := invoke("bob", "open", "--project", "demo", "--ticket", "T-1"); err == nil {
		t.Fatal("false offline success")
	}
}

func TestTeamTaskContinuityAndSyncIndexCLI(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	ctx := t.Context()
	repo := store.NewMemoryStore()
	for _, a := range []store.Actor{
		{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, Active: true, TokenHash: store.HashToken("dev-1")},
		{ID: "reviewer-1", Name: "Reviewer One", Role: contracts.RoleAdmin, Active: true, TokenHash: store.HashToken("reviewer-1")},
	} {
		if err := repo.UpsertActor(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID: "demo/payments", ProjectID: "demo", RepoSlug: "payments", DefaultBranch: "main", Kind: "service", Stack: "go",
	}); err != nil {
		t.Fatal(err)
	}
	ingest, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "sync:demo:v1",
		Material: store.UpsertMaterialInput{
			SourceID:      "src-demo",
			ExternalKey:   "git:demo/payments:openspec/specs/pay/spec.md",
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     "viking://resources/git/demo/payments/openspec/specs/pay/spec.md",
			Title:         "Pay Spec",
			BodyText:      "# Pay Spec\n",
			SourceVersion: "v1",
		},
		SpecRepoName: "demo/payments",
		SpecSlug:     "pay",
		SpecTitle:    "Pay Spec",
		EventKind:    contracts.EventSpecUpdated,
		EventSummary: "published",
	})
	if err != nil {
		t.Fatal(err)
	}

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:      "demo",
		PrimaryRepoID:   "demo/payments",
		TicketKey:       "T-42",
		Title:           "Snapshot A to B CLI test",
		Status:          contracts.TaskStatusInReview,
		Phase:           contracts.PhaseReview,
		AssigneeActorID: "dev-1",
		CreatedBy:       "dev-1",
		SpecID:          ingest.Spec.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	t0 := time.Now().UTC().Add(-10 * time.Minute)
	pageA, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindCheckpoint,
		TargetSHA256:     "snap-a1111111",
		CreatedBy:        "dev-1",
		RecipientActorID: "reviewer-1",
		Audience:         store.AudienceTeam,
		Title:            "Review A",
		BodyMarkdown:     "Snapshot A",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve", Style: "primary"}},
		Status:           store.ActionPageStatusOpen,
		CreatedAt:        t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RecordActionPageResponse(ctx, pageA.ID, pageA.ContentSHA256, store.ActionPageResponse{
		ActorID:     "reviewer-1",
		ActorName:   "Reviewer One",
		SelectedIDs: []string{"A"},
		PageSHA256:  pageA.ContentSHA256,
		RespondedAt: t0.Add(2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	pageB, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindCheckpoint,
		TargetSHA256:     "snap-b2222222",
		CreatedBy:        "dev-1",
		RecipientActorID: "reviewer-1",
		Audience:         store.AudienceTeam,
		Title:            "Review B",
		BodyMarkdown:     "Snapshot B",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve", Style: "primary"}},
		Status:           store.ActionPageStatusOpen,
		CreatedAt:        t0.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, Scanner: scanner})
	srv := httptest.NewServer(router)
	defer srv.Close()

	invoke := func(args ...string) (string, error) {
		var out, diagnostics bytes.Buffer
		base := []string{"--url", srv.URL, "--token", "dev-1", "agent", "team-task"}
		err := runCLI(append(base, args...), nil, &out, &diagnostics)
		return out.String(), err
	}

	// 1. team-task open embeds continuity JSON.
	openOut, err := invoke("open", "--project", "demo", "--ticket", "T-42")
	if err != nil {
		t.Fatalf("team-task open: %v", err)
	}
	if !strings.Contains(openOut, `"continuity"`) || !strings.Contains(openOut, "/pages/"+pageB.ID) {
		t.Fatalf("team-task open missing continuity or page B link:\n%s", openOut)
	}

	// 2. team-task continuity prints human-readable A->B and 3 completion facts.
	contOut, err := invoke("continuity", "--project", "demo", "--ticket", "T-42")
	if err != nil {
		t.Fatalf("team-task continuity: %v", err)
	}
	for _, want := range []string{
		"snapshot=snap-b222222",
		"Historical decision: approved (snapshot=snap-a111111",
		"/pages/" + pageB.ID,
		"1) git_commit:",
		"2) hub_spec_publication: confirmed",
		"3) search_index: queued",
	} {
		if !strings.Contains(contOut, want) {
			t.Fatalf("team-task continuity missing %q:\n%s", want, contOut)
		}
	}

	// 3. team-task sync-index executes idempotent retry cleanly.
	syncOut, err := invoke("sync-index", "--project", "demo", "--ticket", "T-42")
	if err != nil {
		t.Fatalf("team-task sync-index: %v", err)
	}
	if !strings.Contains(syncOut, "Sync index:") || !strings.Contains(syncOut, "Completion facts:") {
		t.Fatalf("unexpected sync-index output:\n%s", syncOut)
	}
}
