package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestTaskSpecLinksAndAdmissionsPostgres(t *testing.T) {
	pg, pool := openIsolatedPostgresStoreWithPool(t)
	ctx := context.Background()

	if err := pg.UpsertActor(ctx, Actor{
		ID:        "alice",
		Name:      "Alice",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("alice-tsl-tok"),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	mat1, _, err := pg.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey:   "openspec/specs/s1/spec.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/specs/s1/spec.md",
		Title:         "Spec One",
		BodyText:      "# Spec One",
		SourceVersion: "c1",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial s1: %v", err)
	}
	spec1, _, err := pg.UpsertSpecForRepo(ctx, "org/repo-a", "cross-links", "Spec One", mat1.ID, mat1.BlobSHA256, "internal")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo s1: %v", err)
	}

	mat2, _, err := pg.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey:   "openspec/specs/s2/spec.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/specs/s2/spec.md",
		Title:         "Spec Two",
		BodyText:      "# Spec Two",
		SourceVersion: "c2",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial s2: %v", err)
	}
	spec2, _, err := pg.UpsertSpecForRepo(ctx, "org/repo-b", "cross-links", "Spec Two", mat2.ID, mat2.BlobSHA256, "internal")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo s2: %v", err)
	}

	t1, err := pg.CreateTask(ctx, CreateTaskInput{
		Title:     "Task One",
		CreatedBy: "alice",
		SpecID:    spec1.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask t1: %v", err)
	}
	t2, err := pg.CreateTask(ctx, CreateTaskInput{
		Title:     "Task Two",
		CreatedBy: "alice",
		SpecID:    spec1.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask t2: %v", err)
	}

	// 1. Upsert two links for t1 (spec1, spec2) and one for t2 (spec1).
	l1, err := pg.UpsertTaskSpecLink(ctx, TaskSpecLink{
		TaskID:          t1.ID,
		SpecID:          spec1.ID,
		SpecRevision:    int(spec1.Revision),
		SpecSHA256:      spec1.CurrentSHA256,
		RequirementRefs: []string{"REQ-2", "REQ-1", "REQ-1"},
		ScenarioIDs:     []string{"links/b", "links/a"},
		LinkRole:        TaskSpecLinkRoleImplements,
	})
	if err != nil {
		t.Fatalf("UpsertTaskSpecLink t1->spec1: %v", err)
	}
	if len(l1.RequirementRefs) != 2 || l1.RequirementRefs[0] != "REQ-1" || len(l1.ScenarioIDs) != 2 || l1.ScenarioIDs[0] != "links/a" {
		t.Fatalf("expected normalized sorted refs/scenarios, got %+v", l1)
	}

	// Idempotent update on UNIQUE (task_id, spec_id) preserves link ID and updates revision/refs.
	l1Updated, err := pg.UpsertTaskSpecLink(ctx, TaskSpecLink{
		TaskID:          t1.ID,
		SpecID:          spec1.ID,
		SpecRevision:    2,
		SpecSHA256:      "sha-v2",
		RequirementRefs: []string{"REQ-1", "REQ-3"},
		ScenarioIDs:     []string{"links/a", "links/c"},
		LinkRole:        TaskSpecLinkRoleVerifies,
	})
	if err != nil {
		t.Fatalf("UpsertTaskSpecLink update: %v", err)
	}
	if l1Updated.ID != l1.ID || l1Updated.SpecRevision != 2 || l1Updated.LinkRole != TaskSpecLinkRoleVerifies {
		t.Fatalf("unexpected updated link: %+v (orig id=%s)", l1Updated, l1.ID)
	}

	if _, err := pg.UpsertTaskSpecLink(ctx, TaskSpecLink{
		TaskID:       t1.ID,
		SpecID:       spec2.ID,
		SpecRevision: int(spec2.Revision),
		SpecSHA256:   spec2.CurrentSHA256,
		LinkRole:     TaskSpecLinkRoleDocuments,
	}); err != nil {
		t.Fatalf("UpsertTaskSpecLink t1->spec2: %v", err)
	}
	if _, err := pg.UpsertTaskSpecLink(ctx, TaskSpecLink{
		TaskID:       t2.ID,
		SpecID:       spec1.ID,
		SpecRevision: int(spec1.Revision),
		SpecSHA256:   spec1.CurrentSHA256,
	}); err != nil {
		t.Fatalf("UpsertTaskSpecLink t2->spec1: %v", err)
	}

	t1Links, err := pg.ListTaskSpecLinks(ctx, t1.ID)
	if err != nil || len(t1Links) != 2 {
		t.Fatalf("ListTaskSpecLinks(t1): len=%d err=%v", len(t1Links), err)
	}
	s1Links, err := pg.ListSpecTaskLinks(ctx, spec1.ID)
	if err != nil || len(s1Links) != 2 {
		t.Fatalf("ListSpecTaskLinks(spec1): len=%d err=%v", len(s1Links), err)
	}

	// Missing spec_id fails closed with ErrNotFound (FK 23503).
	if _, err := pg.UpsertTaskSpecLink(ctx, TaskSpecLink{
		TaskID: t1.ID,
		SpecID: "nonexistent-spec-id",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing spec_id, got %v", err)
	}

	// 2. Task-scoped admissions and ListTaskAdmissions.
	a1, err := pg.RecordAdmission(ctx, contracts.Admission{
		TaskID:       t1.ID,
		SessionID:    "sess-1",
		ActorID:      "alice",
		RepoName:     "org/repo-a",
		BranchName:   "feat/one",
		CommitSHA:    "commit-111",
		SpecID:       spec1.ID,
		SpecSHA256:   spec1.CurrentSHA256,
		ChecksPassed: true,
		CreatedAt:    time.Now().UTC().Add(-time.Minute),
	})
	if err != nil {
		t.Fatalf("RecordAdmission a1: %v", err)
	}
	if _, err := pg.RecordAdmission(ctx, contracts.Admission{
		TaskID:       t2.ID,
		SessionID:    "sess-2",
		ActorID:      "alice",
		RepoName:     "org/repo-a",
		BranchName:   "feat/two",
		CommitSHA:    "commit-222",
		SpecID:       spec1.ID,
		SpecSHA256:   spec1.CurrentSHA256,
		ChecksPassed: true,
	}); err != nil {
		t.Fatalf("RecordAdmission a2: %v", err)
	}
	t1Adms, err := pg.ListTaskAdmissions(ctx, t1.ID, 10)
	if err != nil || len(t1Adms) != 1 || t1Adms[0].ID != a1.ID || t1Adms[0].TaskID != t1.ID {
		t.Fatalf("ListTaskAdmissions(t1): err=%v adms=%+v", err, t1Adms)
	}

	// 3. Multi-revision scenario evidence persisted in task_assignments.coverage_json.
	ev1, err := pg.RecordTaskScenarioEvidence(ctx, t1.ID, ScenarioEvidenceEntry{
		SpecID:         spec1.ID,
		SpecRevision:   1,
		SpecSHA256:     spec1.CurrentSHA256,
		ScenarioID:     "links/a",
		RequirementRef: "REQ-1",
		Status:         ScenarioEvidenceStatusPassing,
		EvidenceHash:   "evhash-rev1",
		CommitSHA:      "commit-111",
		AdmissionID:    a1.ID,
		ActorID:        "alice",
	})
	if err != nil {
		t.Fatalf("RecordTaskScenarioEvidence rev1: %v", err)
	}
	if len(ev1.History) != 1 || ev1.LatestStatus != ScenarioEvidenceStatusPassing {
		t.Fatalf("unexpected ev1: %+v", ev1)
	}

	ev2, err := pg.RecordTaskScenarioEvidence(ctx, t1.ID, ScenarioEvidenceEntry{
		SpecID:         spec1.ID,
		SpecRevision:   2,
		SpecSHA256:     "sha-v2",
		ScenarioID:     "links/a",
		RequirementRef: "REQ-1",
		Status:         ScenarioEvidenceStatusPassing,
		EvidenceHash:   "evhash-rev2",
		CommitSHA:      "commit-112",
		ActorID:        "alice",
	})
	if err != nil {
		t.Fatalf("RecordTaskScenarioEvidence rev2: %v", err)
	}
	if len(ev2.History) != 2 || ev2.History[0].EvidenceHash != "evhash-rev1" || ev2.History[1].EvidenceHash != "evhash-rev2" {
		t.Fatalf("expected both revision entries preserved in history, got %+v", ev2.History)
	}

	taskEv, err := pg.ListTaskScenarioEvidence(ctx, t1.ID)
	if err != nil || len(taskEv) != 1 || len(taskEv[0].History) != 2 {
		t.Fatalf("ListTaskScenarioEvidence: err=%v list=%+v", err, taskEv)
	}
	specEv, err := pg.ListSpecScenarioEvidence(ctx, spec1.ID)
	if err != nil || len(specEv) != 1 || specEv[0].TaskID != t1.ID {
		t.Fatalf("ListSpecScenarioEvidence: err=%v list=%+v", err, specEv)
	}

	// 4. DeleteTaskSpecLink removes only the targeted link.
	deleted, err := pg.DeleteTaskSpecLink(ctx, t1.ID, spec2.ID)
	if err != nil || !deleted {
		t.Fatalf("DeleteTaskSpecLink: deleted=%v err=%v", deleted, err)
	}
	t1LinksAfter, err := pg.ListTaskSpecLinks(ctx, t1.ID)
	if err != nil || len(t1LinksAfter) != 1 {
		t.Fatalf("expected 1 link after delete, got %d (err=%v)", len(t1LinksAfter), err)
	}

	// 5. Cascade delete on task removes task_spec_links and sets admissions.task_id = NULL.
	if _, err := pool.Exec(ctx, `DELETE FROM tasks WHERE id = $1::uuid`, t1.ID); err != nil {
		t.Fatalf("delete t1: %v", err)
	}
	t1LinksGone, err := pg.ListTaskSpecLinks(ctx, t1.ID)
	if err != nil || len(t1LinksGone) != 0 {
		t.Fatalf("expected 0 links after task delete cascade, got %d (err=%v)", len(t1LinksGone), err)
	}
	var nullTaskID *string
	if err := pool.QueryRow(ctx, `SELECT task_id::text FROM admissions WHERE id = $1`, a1.ID).Scan(&nullTaskID); err != nil {
		t.Fatalf("query admission after task delete: %v", err)
	}
	if nullTaskID != nil {
		t.Fatalf("expected admissions.task_id to be NULL after ON DELETE SET NULL, got %q", *nullTaskID)
	}
	if _, err := pg.RecordAdmission(ctx, contracts.Admission{
		TaskID:    uuid.NewString(),
		SessionID: "sess-x",
		ActorID:   "alice",
		RepoName:  "org/repo-a",
		CommitSHA: "c-bad",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing admission task_id, got %v", err)
	}
}
