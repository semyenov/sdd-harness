package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store/dbgen"
)

func TestSQLCAdoptionRemainingTablesFitness(t *testing.T) {
	for _, genFile := range []string{
		"multirepo.sql.go",
		"action_pages.sql.go",
		"task_mail.sql.go",
		"specs.sql.go",
	} {
		path := filepath.Join("dbgen", genFile)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("expected generated sqlc file %s: %v", path, err)
		}
		if info.Size() == 0 {
			t.Fatalf("expected non-empty generated sqlc file %s", path)
		}
	}

	// multirepo_postgres.go must be 100% dbgen (no manual pgx queries or Scan).
	multirepoRaw, err := os.ReadFile("multirepo_postgres.go")
	if err != nil {
		t.Fatalf("read multirepo_postgres.go: %v", err)
	}
	multirepoSrc := string(multirepoRaw)
	for _, forbidden := range []string{
		"s.pool.Query(",
		"s.pool.QueryRow(",
		"s.pool.Exec(",
		"tx.Query(",
		"tx.QueryRow(",
		"tx.Exec(",
		".Scan(",
	} {
		if strings.Contains(multirepoSrc, forbidden) {
			t.Errorf("multirepo_postgres.go still contains manual pgx call %q", forbidden)
		}
	}

	// action_pages_postgres.go and task_mail_postgres.go must not contain manual DML;
	// only dynamic ListActionPages / ListTaskMessages and pg_advisory_xact_lock remain on pgx.
	for _, file := range []string{"action_pages_postgres.go", "task_mail_postgres.go"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		src := string(raw)
		for _, forbidden := range []string{"INSERT INTO ", "UPDATE action_pages", "UPDATE task_messages", "DELETE FROM "} {
			if strings.Contains(src, forbidden) {
				t.Errorf("%s still contains manual DML %q", file, forbidden)
			}
		}
	}

	// Verify advisory locks remain intact in task_mail_postgres.go.
	mailRaw, err := os.ReadFile("task_mail_postgres.go")
	if err != nil {
		t.Fatalf("read task_mail_postgres.go: %v", err)
	}
	if strings.Count(string(mailRaw), "pg_advisory_xact_lock") < 2 {
		t.Errorf("task_mail_postgres.go must preserve both pg_advisory_xact_lock calls")
	}
}

func TestDBGenDomainMappers(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)

	repoRow := dbgen.Repository{
		RepoID:             "org/svc",
		ProjectID:          "org",
		RepoSlug:           "svc",
		DisplayName:        "Service",
		DefaultBranch:      "main",
		Kind:               "service",
		Stack:              "go",
		RemoteUrls:         json.RawMessage(`["github.com/org/svc"]`),
		ArchitectureJson:   json.RawMessage(`{"nodes":[]}`),
		ArchitectureSha256: "abc123",
		UpdatedAt:          now,
	}
	repo := repositoryFromDB(repoRow)
	if repo.RepoID != "org/svc" || repo.ProjectID != "org" || repo.RepoSlug != "svc" || len(repo.RemoteURLs) != 1 || repo.RemoteURLs[0] != "github.com/org/svc" {
		t.Fatalf("unexpected repositoryFromDB result: %+v", repo)
	}

	pageID := uuid.New()
	taskID := uuid.New()
	parentID := uuid.New()
	recipient := "bob"
	closedBy := "alice"
	pageRow := dbgen.ActionPage{
		ID:               pageID,
		TaskID:           &taskID,
		CreatedBy:        "alice",
		CreatedByKind:    "",
		RecipientActorID: &recipient,
		ParentMessageID:  &parentID,
		Title:            "Confirm",
		BodyMarkdown:     "Body",
		Mode:             ActionPageModeConfirm,
		OptionsJson:      json.RawMessage(`[{"id":"ok","label":"OK"}]`),
		SourcesJson:      json.RawMessage(`[]`),
		AllowComment:     true,
		ContentSha256:    "sha",
		Status:           ActionPageStatusAnswered,
		ResponseJson:     []byte(`{"actor_id":"bob","selected_ids":["ok"]}`),
		AnnotationsJson:  json.RawMessage(`[{"file_path":"a.go","line_range":"1-2","comment":"note"}]`),
		CreatedAt:        now,
		ClosedBy:         &closedBy,
	}
	page, err := actionPageFromDB(pageRow)
	if err != nil {
		t.Fatalf("actionPageFromDB: %v", err)
	}
	if page.ID != pageID.String() || page.TaskID != taskID.String() || page.ParentMessageID != parentID.String() {
		t.Fatalf("UUID mapping mismatch: %+v", page)
	}
	if page.Kind != ActionPageKindQuestion || page.GateLevel != GateLevelL2 || page.Audience != AudienceTeam || page.CreatedByKind != contracts.ExecutorHuman {
		t.Fatalf("defaults not applied: %+v", page)
	}
	if page.Response == nil || len(page.Response.Annotations) != 1 || page.Response.Annotations[0].Comment != "note" {
		t.Fatalf("response annotations fallback failed: %+v", page.Response)
	}

	msgID := uuid.New()
	rootID := uuid.New()
	msgRow := dbgen.TaskMessage{
		ID:               msgID,
		TaskID:           taskID,
		ParentID:         &parentID,
		AuthorActorID:    "alice",
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: &recipient,
		HopCount:         2,
		DelegationRootID: &rootID,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "Hello",
		ContentSha256:    "msha",
		CreatedAt:        now,
	}
	msg := taskMessageFromDB(msgRow)
	if msg.ID != msgID.String() || msg.DelegationRootID != rootID.String() || msg.Audience != AudienceTeam || msg.HopCount != 2 {
		t.Fatalf("unexpected taskMessageFromDB result: %+v", msg)
	}
}
