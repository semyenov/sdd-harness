package store

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

func TestAuditEventsPostgresMigration00013AndSQLACL(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		if os.Getenv("SDD_TEST_POSTGRES_CONTAINER") != "1" {
			t.Skip("set SDD_TEST_POSTGRES_DSN or run make test-postgres-container")
		}
		container, err := postgres.Run(ctx, "postgres:17", postgres.BasicWaitStrategies())
		if container != nil {
			t.Cleanup(func() {
				if err := testcontainers.TerminateContainer(container); err != nil {
					t.Errorf("terminate PostgreSQL test container: %v", err)
				}
			})
		}
		if err != nil {
			t.Fatalf("start PostgreSQL test container: %v", err)
		}
		dsn, err = container.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			t.Fatal("could not resolve PostgreSQL test container connection string")
		}
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("could not initialize PostgreSQL test pool from the connection string")
	}
	defer pool.Close()

	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	pg := NewPGStore(pool)

	suffix := uuid.NewString()[:8]
	dev1 := "aud-dev1-" + suffix
	dev2 := "aud-dev2-" + suffix
	sessPrefix := "aud-sess-" + suffix

	oldAt := time.Now().UTC().Add(-2 * time.Hour)
	if err := pg.InsertAuditEvents(ctx, []contracts.AuditEvent{
		{
			OccurredAt: oldAt,
			ActorID:    dev1,
			AgentKind:  "api",
			SessionID:  sessPrefix,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "action_page.created",
			Decision:   "allow",
			Audience:   AudienceRestricted,
			Reason:     "mode=single",
			FilePath:   "/pages/pg-own-restricted-" + suffix,
		},
		{
			OccurredAt: oldAt.Add(time.Second),
			ActorID:    dev2,
			AgentKind:  "api",
			SessionID:  sessPrefix,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "pre_tool",
			Decision:   "allow",
			Audience:   AudienceTeam,
			Reason:     "literal text audience=restricted inside team reason",
			FilePath:   "/pages/pg-team-visible-" + suffix,
		},
	}); err != nil {
		t.Fatalf("InsertAuditEvents own: %v", err)
	}

	// Проверяем CHECK constraint на недопустимое значение audience.
	if _, err := pool.Exec(ctx, `
		INSERT INTO audit_events (occurred_at, actor_id, agent_kind, session_id, phase, hook_event, decision, audience)
		VALUES (NOW(), $1, 'api', $2, 'spec', 'pre_tool', 'allow', 'invalid_aud')
	`, dev1, sessPrefix); err == nil {
		t.Fatalf("expected CHECK constraint error for invalid audit_events.audience")
	}

	fillers := make([]contracts.AuditEvent, 0, 205)
	baseAt := time.Now().UTC().Add(-5 * time.Minute)
	for i := 0; i < 205; i++ {
		fillers = append(fillers, contracts.AuditEvent{
			OccurredAt: baseAt.Add(time.Duration(i) * time.Second),
			ActorID:    dev2,
			AgentKind:  "api",
			SessionID:  sessPrefix,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "task_message.posted",
			Decision:   "allow",
			Audience:   AudienceRestricted,
			Reason:     "kind=question",
			FilePath:   fmt.Sprintf("/tasks/pg-hidden-%s-%d", suffix, i),
		})
	}
	if err := pg.InsertAuditEvents(ctx, fillers); err != nil {
		t.Fatalf("InsertAuditEvents fillers: %v", err)
	}

	// SQL ACL до LIMIT: 205 чужих restricted записей НЕ вытесняют видимые записи dev1 (собственная restricted + team).
	dev1Rows, err := pg.ListAuditEvents(ctx, AuditFilter{
		SessionID:     sessPrefix,
		ViewerActorID: dev1,
		EnforceACL:    true,
		Limit:         10,
	})
	if err != nil {
		t.Fatalf("ListAuditEvents dev1: %v", err)
	}
	if len(dev1Rows) != 2 {
		t.Fatalf("PG SQL ACL before LIMIT failed: expected 2 visible rows for dev1, got %d: %+v", len(dev1Rows), dev1Rows)
	}

	// Fail-closed EnforceACL с пустым ViewerActorID возвращает только team-событие и скрывает все restricted.
	emptyRows, err := pg.ListAuditEvents(ctx, AuditFilter{
		SessionID:  sessPrefix,
		EnforceACL: true,
		Limit:      10,
	})
	if err != nil {
		t.Fatalf("ListAuditEvents empty viewer: %v", err)
	}
	if len(emptyRows) != 1 || emptyRows[0].FilePath != "/pages/pg-team-visible-"+suffix {
		t.Fatalf("PG EnforceACL fail-closed failed: expected only team row, got %+v", emptyRows)
	}

	// Admin видит все 10 новейших записей.
	adminRows, err := pg.ListAuditEvents(ctx, AuditFilter{
		SessionID:     sessPrefix,
		ViewerActorID: "admin",
		ViewerIsAdmin: true,
		EnforceACL:    true,
		Limit:         10,
	})
	if err != nil {
		t.Fatalf("ListAuditEvents admin: %v", err)
	}
	if len(adminRows) != 10 {
		t.Fatalf("expected 10 rows for admin, got %d", len(adminRows))
	}
}
