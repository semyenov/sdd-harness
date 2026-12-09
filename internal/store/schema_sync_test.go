package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

var (
	reLineComment = regexp.MustCompile(`(?m)--[^\n]*$`)
	reCreateTable = regexp.MustCompile(`(?i)\bCREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-z_][a-z0-9_]*)\b`)
	reDropTable   = regexp.MustCompile(`(?i)\bDROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?([a-z_][a-z0-9_]*)\b`)
	reWhereClause = regexp.MustCompile(`(?i)\bWHERE\s+`)
)

func stripSQLComments(sqlText string) string {
	return reLineComment.ReplaceAllString(sqlText, "")
}

func extractGooseUpSection(sqlText string) string {
	upIdx := strings.Index(sqlText, "-- +goose Up")
	if upIdx >= 0 {
		sqlText = sqlText[upIdx:]
	}
	if downIdx := strings.Index(sqlText, "-- +goose Down"); downIdx >= 0 {
		sqlText = sqlText[:downIdx]
	}
	return stripSQLComments(sqlText)
}

func extractSchemaTables(sqlText string) map[string]struct{} {
	clean := stripSQLComments(sqlText)
	tables := make(map[string]struct{})
	for _, m := range reCreateTable.FindAllStringSubmatch(clean, -1) {
		tables[strings.ToLower(m[1])] = struct{}{}
	}
	return tables
}

func TestSchemaSQLMatchesMigrationsCatalog(t *testing.T) {
	migPaths, err := filepath.Glob(filepath.Join("migrations", "*.sql"))
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	if len(migPaths) == 0 {
		t.Fatal("expected at least one migration file")
	}
	sort.Strings(migPaths)

	expectedTables := make(map[string]struct{})
	for _, p := range migPaths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read migration %s: %v", p, err)
		}
		up := extractGooseUpSection(string(raw))
		for _, m := range reCreateTable.FindAllStringSubmatch(up, -1) {
			expectedTables[strings.ToLower(m[1])] = struct{}{}
		}
		for _, m := range reDropTable.FindAllStringSubmatch(up, -1) {
			delete(expectedTables, strings.ToLower(m[1]))
		}
	}

	schemaBytes, err := os.ReadFile(filepath.Join("schema", "schema.sql"))
	if err != nil {
		t.Fatalf("read schema.sql: %v", err)
	}
	schemaText := string(schemaBytes)
	actualTables := extractSchemaTables(schemaText)

	for tbl := range expectedTables {
		if _, ok := actualTables[tbl]; !ok {
			t.Errorf("table %q created in goose migrations is missing from internal/store/schema/schema.sql", tbl)
		}
	}
	for tbl := range actualTables {
		if _, ok := expectedTables[tbl]; !ok {
			t.Errorf("table %q declared in internal/store/schema/schema.sql is not created in goose migrations", tbl)
		}
	}

	requiredSnippets := []string{
		"UNIQUE NULLS NOT DISTINCT (source_id, external_key)",
		"idx_task_repositories_primary",
		"abstract_l0 TEXT",
		"overview_l1 TEXT",
		"tier_synced_at TIMESTAMPTZ",
		"'pending_delete'",
		"CONSTRAINT specs_repo_slug_key UNIQUE (repo_name, slug)",
		"GENERATED ALWAYS AS",
		"CREATE TABLE agent_sessions",
		"fk_materials_current_version",
		"REFERENCES agent_sessions(id)",
		"recipient_actor_id IS NOT NULL",
	}
	for _, snip := range requiredSnippets {
		if !strings.Contains(schemaText, snip) {
			t.Errorf("schema.sql is missing required synced definition %q", snip)
		}
	}
}

func TestSpecsSQLQueriesScopedByRepoName(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("queries", "specs.sql"))
	if err != nil {
		t.Fatalf("read queries/specs.sql: %v", err)
	}
	blocks := strings.Split(string(raw), "-- name:")
	checked := 0
	for _, blk := range blocks[1:] {
		lines := strings.SplitN(strings.TrimSpace(blk), "\n", 2)
		if len(lines) < 2 {
			continue
		}
		name := strings.TrimSpace(lines[0])
		body := strings.ToLower(stripSQLComments(lines[1]))
		loc := reWhereClause.FindStringIndex(body)
		if loc == nil {
			continue
		}
		whereClause := body[loc[0]:]
		if strings.Contains(whereClause, "slug") {
			checked++
			if !strings.Contains(whereClause, "repo_name") {
				t.Errorf("specs.sql query %q filters by slug without repo_name: %s", name, strings.TrimSpace(whereClause))
			}
		}
	}
	if checked < 4 {
		t.Fatalf("expected at least 4 slug-filtered queries in specs.sql, checked %d", checked)
	}
}

func TestSetTaskRepositoriesRejectsMultiplePrimary(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	if err := st.UpsertActor(ctx, Actor{ID: "alice", Name: "Alice", Role: contracts.RoleMember, TokenHash: HashToken("alice-tok"), Active: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertRepository(ctx, RepositoryRecord{RepoID: "org/repo-a", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertRepository(ctx, RepositoryRecord{RepoID: "org/repo-b", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(ctx, CreateTaskInput{
		ID:        uuid.NewString(),
		Title:     "Primary repo uniqueness check",
		CreatedBy: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetTaskRepositories(ctx, task.ID, []TaskRepositoryLink{
		{RepoID: "org/repo-a", Role: "primary"},
		{RepoID: "org/repo-b", Role: "affected"},
	}); err != nil {
		t.Fatalf("initial SetTaskRepositories: %v", err)
	}

	err = st.SetTaskRepositories(ctx, task.ID, []TaskRepositoryLink{
		{RepoID: "org/repo-a", Role: "primary"},
		{RepoID: "org/repo-b", Role: "primary"},
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for multiple primary repos, got %v", err)
	}

	links, err := st.ListTaskRepositories(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 2 || links[0].Role != "primary" || links[1].Role != "affected" {
		t.Fatalf("expected previous task repository links to remain intact, got %+v", links)
	}
}

func TestPGStoreWave1SchemaIntegrity(t *testing.T) {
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

	// 1. Verify information_schema.tables matches schema.sql (excluding goose/river internals).
	schemaBytes, err := os.ReadFile(filepath.Join("schema", "schema.sql"))
	if err != nil {
		t.Fatalf("read schema.sql: %v", err)
	}
	schemaTables := extractSchemaTables(string(schemaBytes))
	rows, err := pool.Query(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public'
		  AND table_type = 'BASE TABLE'
		  AND table_name <> 'goose_db_version'
		  AND table_name NOT LIKE 'river_%'
	`)
	if err != nil {
		t.Fatalf("query information_schema.tables: %v", err)
	}
	defer rows.Close()
	dbTables := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		dbTables[strings.ToLower(name)] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for tbl := range dbTables {
		if _, ok := schemaTables[tbl]; !ok {
			t.Errorf("PostgreSQL table %q is missing from internal/store/schema/schema.sql", tbl)
		}
	}
	for tbl := range schemaTables {
		if _, ok := dbTables[tbl]; !ok {
			t.Errorf("schema.sql table %q is missing from live PostgreSQL schema", tbl)
		}
	}

	// 2. Verify materials UNIQUE NULLS NOT DISTINCT (source_id, external_key).
	suffix := uuid.NewString()[:8]
	extKey := "proposal:dup-check-" + suffix
	mat1 := "mat-1-" + suffix
	mat2 := "mat-2-" + suffix
	_, err = pool.Exec(ctx, `
		INSERT INTO materials (id, source_id, external_key, zone, exposure, viking_uri, revision)
		VALUES ($1, NULL, $2, 'team', 'active', $3, 1)
	`, mat1, extKey, "viking://resources/team/"+mat1+".md")
	if err != nil {
		t.Fatalf("insert first NULL-source material: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM materials WHERE id IN ($1, $2)`, mat1, mat2)
	}()

	_, err = pool.Exec(ctx, `
		INSERT INTO materials (id, source_id, external_key, zone, exposure, viking_uri, revision)
		VALUES ($1, NULL, $2, 'team', 'active', $3, 1)
	`, mat2, extKey, "viking://resources/team/"+mat2+".md")
	if !isUniqueViolation(err) {
		t.Fatalf("expected SQLSTATE 23505 for duplicate (NULL, external_key), got %v", err)
	}

	// 3. Verify SetTaskRepositories and idx_task_repositories_primary enforce at most one primary repo.
	pg := NewPGStore(pool)
	actorID := "pg-w1-" + suffix
	if err := pg.UpsertActor(ctx, Actor{ID: actorID, Name: "PG W1", Role: contracts.RoleMember, TokenHash: HashToken("tok-" + suffix), Active: true}); err != nil {
		t.Fatal(err)
	}
	repoA := "org/w1-a-" + suffix
	repoB := "org/w1-b-" + suffix
	if _, err := pg.UpsertRepository(ctx, RepositoryRecord{RepoID: repoA, DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.UpsertRepository(ctx, RepositoryRecord{RepoID: repoB, DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	task, err := pg.CreateTask(ctx, CreateTaskInput{
		ID:        uuid.NewString(),
		Title:     "PG primary uniqueness check",
		CreatedBy: actorID,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM tasks WHERE id = $1::uuid`, task.ID)
		_, _ = pool.Exec(ctx, `DELETE FROM repositories WHERE repo_id IN ($1, $2)`, repoA, repoB)
		_, _ = pool.Exec(ctx, `DELETE FROM actors WHERE id = $1`, actorID)
	}()
	if err := pg.SetTaskRepositories(ctx, task.ID, []TaskRepositoryLink{
		{RepoID: repoA, Role: "primary"},
		{RepoID: repoB, Role: "affected"},
	}); err != nil {
		t.Fatalf("initial PG SetTaskRepositories: %v", err)
	}

	err = pg.SetTaskRepositories(ctx, task.ID, []TaskRepositoryLink{
		{RepoID: repoA, Role: "primary"},
		{RepoID: repoB, Role: "primary"},
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected PG SetTaskRepositories ErrConflict for multiple primary repos, got %v", err)
	}

	_, err = pool.Exec(ctx, `
		UPDATE task_repositories SET role = 'primary' WHERE task_id = $1::uuid AND repo_id = $2
	`, task.ID, repoB)
	if !isUniqueViolation(err) {
		t.Fatalf("expected SQLSTATE 23505 from idx_task_repositories_primary, got %v", err)
	}
}
