package store

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func runMultirepoEntityScopingParity(t *testing.T, repo Repository) {
	t.Helper()
	ctx := context.Background()

	actorID := "parity-actor-" + uuid.NewString()[:8]
	if err := repo.UpsertActor(ctx, Actor{
		ID:        actorID,
		Name:      "Parity Actor",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("tok-" + actorID),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	repoA := "repo-a-" + uuid.NewString()[:8]
	repoB := "repo-b-" + uuid.NewString()[:8]
	for _, r := range []string{repoA, repoB} {
		if _, err := repo.UpsertRepository(ctx, RepositoryRecord{RepoID: r, DisplayName: r}); err != nil {
			t.Fatalf("UpsertRepository(%s): %v", r, err)
		}
	}

	taskA, err := repo.CreateTask(ctx, CreateTaskInput{
		Title:     "Parity Task A",
		CreatedBy: actorID,
	})
	if err != nil {
		t.Fatalf("CreateTask A: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, taskA.ID, []TaskRepositoryLink{{RepoID: repoA, Role: "primary"}}); err != nil {
		t.Fatalf("SetTaskRepositories A: %v", err)
	}

	taskB, err := repo.CreateTask(ctx, CreateTaskInput{
		Title:     "Parity Task B",
		CreatedBy: actorID,
	})
	if err != nil {
		t.Fatalf("CreateTask B: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, taskB.ID, []TaskRepositoryLink{{RepoID: repoB, Role: "primary"}}); err != nil {
		t.Fatalf("SetTaskRepositories B: %v", err)
	}

	// Task filtering by RepoID.
	tasksA, err := repo.ListTasks(ctx, TaskFilter{RepoID: repoA})
	if err != nil {
		t.Fatalf("ListTasks(repoA): %v", err)
	}
	if len(tasksA) != 1 || tasksA[0].ID != taskA.ID {
		t.Fatalf("ListTasks(repoA): got %+v, want [%s]", tasksA, taskA.ID)
	}

	// Proposal persistence and filtering by RepoName.
	propA, err := repo.CreateProposalForRepo(ctx, repoA, "", actorID, contracts.ProposalNote, "Prop A", "Body A", taskA.ID)
	if err != nil {
		t.Fatalf("CreateProposalForRepo A: %v", err)
	}
	if propA.RepoName != repoA {
		t.Fatalf("propA.RepoName = %q, want %q", propA.RepoName, repoA)
	}
	if _, err := repo.CreateProposalForRepo(ctx, repoB, "", actorID, contracts.ProposalNote, "Prop B", "Body B", taskB.ID); err != nil {
		t.Fatalf("CreateProposalForRepo B: %v", err)
	}
	propsA, err := repo.ListProposalsFiltered(ctx, ProposalFilter{RepoName: repoA})
	if err != nil {
		t.Fatalf("ListProposalsFiltered(repoA): %v", err)
	}
	if len(propsA) != 1 || propsA[0].ID != propA.ID || propsA[0].RepoName != repoA {
		t.Fatalf("ListProposalsFiltered(repoA): got %+v, want [%s]", propsA, propA.ID)
	}

	// ActionPage persistence and filtering by RepoName.
	pageA, _, err := repo.CreateActionPage(ctx, ActionPage{
		RepoName:     repoA,
		TaskID:       taskA.ID,
		CreatedBy:    actorID,
		Title:        "Page A",
		BodyMarkdown: "Body A",
		Mode:         ActionPageModeSingle,
		Options:      []ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage A: %v", err)
	}
	if pageA.RepoName != repoA {
		t.Fatalf("pageA.RepoName = %q, want %q", pageA.RepoName, repoA)
	}
	if _, _, err := repo.CreateActionPage(ctx, ActionPage{
		RepoName:     repoB,
		TaskID:       taskB.ID,
		CreatedBy:    actorID,
		Title:        "Page B",
		BodyMarkdown: "Body B",
		Mode:         ActionPageModeSingle,
		Options:      []ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatalf("CreateActionPage B: %v", err)
	}
	pagesA, err := repo.ListActionPages(ctx, ActionPageFilter{RepoName: repoA})
	if err != nil {
		t.Fatalf("ListActionPages(repoA): %v", err)
	}
	if len(pagesA) != 1 || pagesA[0].ID != pageA.ID || pagesA[0].RepoName != repoA {
		t.Fatalf("ListActionPages(repoA): got %+v, want [%s]", pagesA, pageA.ID)
	}
}

func TestMemoryStoreMultirepoEntityScopingParity(t *testing.T) {
	runMultirepoEntityScopingParity(t, NewMemoryStore())
}

func TestPGStoreMultirepoEntityScopingParityAndIndexes(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	// Verify composite indexes exist.
	for _, idxName := range []string{
		"idx_proposals_repo_status_created",
		"idx_action_pages_repo_status_created",
	} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = $1)`, idxName).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", idxName, err)
		}
		if !exists {
			t.Errorf("expected index %q to exist in pg_indexes", idxName)
		}
	}

	runMultirepoEntityScopingParity(t, NewPGStore(pool))
}
