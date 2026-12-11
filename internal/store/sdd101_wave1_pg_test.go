package store

import (
	"context"
	"io/fs"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func openSDD101PGStore(t *testing.T) (*PGStore, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	pg, pool, cleanup, err := openIsolatedPostgresStoreFromDSN(context.Background(), dsn, t.Name())
	if err != nil {
		t.Fatalf("openIsolatedPostgresStoreFromDSN: %v", err)
	}
	t.Cleanup(cleanup)
	return pg, pool
}

func TestPGStoreSDD101Repositories(t *testing.T) {
	pg, _ := openSDD101PGStore(t)
	runSDD101RepositorySuite(t, pg)
}

func TestPGStoreSDD101SpecRevisions(t *testing.T) {
	pg, _ := openSDD101PGStore(t)
	runSDD101SpecRevisionsSuite(t, pg)
}

func TestPGStoreSDD101TasksProjectKey(t *testing.T) {
	pg, _ := openSDD101PGStore(t)
	runSDD101TasksProjectKeySuite(t, pg)
}

func TestPGStoreSDD101CollisionAudit(t *testing.T) {
	pg, _ := openSDD101PGStore(t)
	runSDD101AuditSuite(t, pg)
}

func TestPGStoreSDD101MigrationBackfillAndRollback(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()

	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer adminPool.Close()

	pgExtInitMu.Lock()
	_, extErr := adminPool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_trgm")
	pgExtInitMu.Unlock()
	if extErr != nil {
		t.Fatalf("CREATE EXTENSION pg_trgm: %v", extErr)
	}

	schemaName := makeIsolatedSchemaName(t.Name())
	ident := pgx.Identifier{schemaName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		t.Fatalf("CREATE SCHEMA: %v", err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+ident+" CASCADE")
	})

	scopedCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if scopedCfg.ConnConfig.RuntimeParams == nil {
		scopedCfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	scopedCfg.ConnConfig.RuntimeParams["search_path"] = schemaName + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, scopedCfg)
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig: %v", err)
	}
	defer pool.Close()

	subFS, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatalf("fs.Sub: %v", err)
	}
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	provider, err := goose.NewProvider(
		goose.DialectPostgres,
		db,
		subFS,
		goose.WithAllowOutofOrder(true),
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		t.Fatalf("goose.NewProvider: %v", err)
	}

	// Migrate up to 20261210090000 (just before SDD-101 Wave 1 migration).
	if _, err := provider.UpTo(ctx, 20261210090000); err != nil {
		t.Fatalf("provider.UpTo(20261210090000): %v", err)
	}

	// Seed pre-existing actor, repo, material+version+blob, approved spec at revision=2, and task with primary repo.
	actorID := "admin-backfill"
	if _, err := pool.Exec(ctx, `INSERT INTO actors (id, name, role, token_hash, active) VALUES ($1, $1, 'admin', $2, true)`, actorID, HashToken("tok-bf")); err != nil {
		t.Fatalf("seed actor: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO repositories (repo_id, project_id, display_name) VALUES ('acme/billing', 'Finance', 'Billing')`); err != nil {
		t.Fatalf("seed repo: %v", err)
	}
	body := "approved body"
	bodySHA := HashBytes([]byte(body))
	matID := uuid.NewString()
	verID := uuid.NewString()
	specID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO blobs (sha256, content_type, byte_size, body_text) VALUES ($1, 'text/markdown', $2, $3)`, bodySHA, len(body), body); err != nil {
		t.Fatalf("seed blob: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO materials (id, external_key, zone, viking_uri) VALUES ($1, 'ext-bf', 'confirmed', 'viking://resources/repos/acme/billing/specs/pay/spec.md')`, matID); err != nil {
		t.Fatalf("seed material: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO material_versions (id, material_id, blob_sha256, title) VALUES ($1, $2, $3, 'Pay Spec')`, verID, matID, bodySHA); err != nil {
		t.Fatalf("seed material_version: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE materials SET current_version_id = $1 WHERE id = $2`, verID, matID); err != nil {
		t.Fatalf("link current_version_id: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO specs (id, project_id, repo_id, repo_name, slug, title, source_material_id, current_sha256, status, approved_sha256, approved_by, approved_at, revision)
		VALUES ($1, 'finance', 'acme/billing', 'acme/billing', 'pay', 'Pay Spec', $2, $3, 'approved', $3, $4, NOW(), 2)
	`, specID, matID, bodySHA, actorID); err != nil {
		t.Fatalf("seed spec: %v", err)
	}
	taskID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO tasks (id, project_key, ticket_key, title, created_by) VALUES ($1, '', 'SDD-900', 'Pre-migration task', $2)`, taskID, actorID); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_repositories (task_id, repo_id, role) VALUES ($1, 'acme/billing', 'primary')`, taskID); err != nil {
		t.Fatalf("seed task_repositories: %v", err)
	}

	// Apply SDD-101 Wave 1 migration.
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("provider.Up: %v", err)
	}

	pg := NewPGStore(pool)

	// Verify repositories.project_id normalized + repo_slug backfilled.
	repoRec, err := pg.GetRepositoryByProjectSlug(ctx, "finance", "billing")
	if err != nil || repoRec.RepoID != "acme/billing" {
		t.Fatalf("backfilled repo lookup = (%+v, %v)", repoRec, err)
	}

	// Verify spec_revisions backfilled with exact body, status, material_version_id, and approver.
	rev, err := pg.GetSpecRevision(ctx, specID, 2)
	if err != nil {
		t.Fatalf("GetSpecRevision(2): %v", err)
	}
	if rev.Status != contracts.SpecApproved || rev.ContentSHA256 != bodySHA || rev.MaterialVersionID != verID || rev.BodyMarkdown != body || rev.ApprovedBy != actorID {
		t.Fatalf("unexpected backfilled spec_revision: %+v", rev)
	}

	// Verify task project_key backfilled from primary repo.
	taskRec, err := pg.GetTask(ctx, taskID.String())
	if err != nil || taskRec.ProjectKey != "finance" {
		t.Fatalf("backfilled task = (%+v, %v), want project_key=finance", taskRec, err)
	}

	// Verify Down and Up again are clean and reversible.
	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("provider.Down: %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("provider.Up (re-apply): %v", err)
	}
}
