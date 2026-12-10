package store_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestLayeredContextGraphMigrationAndConstraints(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SDD_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN is not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	if err := store.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	_ = store.NewPGStore(pool)

	// Verify columns exist on repositories, sources, materials, specs.
	for _, tc := range []struct {
		table string
		col   string
	}{
		{"repositories", "project_id"},
		{"sources", "project_id"},
		{"sources", "repo_id"},
		{"sources", "trust_level"},
		{"materials", "project_id"},
		{"materials", "repo_id"},
		{"materials", "trust_level"},
		{"specs", "project_id"},
		{"specs", "repo_id"},
		{"specs", "trust_level"},
	} {
		var exists bool
		err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2
			)`, tc.table, tc.col).Scan(&exists)
		if err != nil {
			t.Fatalf("check column %s.%s: %v", tc.table, tc.col, err)
		}
		if !exists {
			t.Fatalf("expected column %s.%s to exist after migration", tc.table, tc.col)
		}
	}

	// Verify CHECK constraint rejects invalid trust_level on materials.
	_, err = pool.Exec(ctx, `
		INSERT INTO materials (id, external_key, zone, viking_uri, project_id, repo_id, trust_level)
		VALUES ('mat-invalid-trust', 'ext-invalid', 'confirmed', 'viking://resources/projects/default/docs/a.md', 'default', 'org/repo', 'untrusted')
	`)
	if err == nil {
		t.Fatal("expected check constraint error for invalid trust_level on materials")
	}
}
