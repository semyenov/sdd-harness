package store

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestActorBootstrapPreservesRuntimeStateAndLifecyclePostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SDD_TEST_POSTGRES_DSN"))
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

	// Временно деактивируем предсуществующих активных админов из других тестов БД
	// и восстанавливаем их в Cleanup, чтобы изолированно проверить инвариант последнего admin.
	rows, err := pool.Query(ctx, `SELECT id FROM actors WHERE role = 'admin' AND active = TRUE`)
	if err != nil {
		t.Fatalf("query existing admins: %v", err)
	}
	var prevAdmins []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatalf("scan existing admin: %v", err)
		}
		prevAdmins = append(prevAdmins, id)
	}
	rows.Close()

	if len(prevAdmins) > 0 {
		if _, err := pool.Exec(ctx, `UPDATE actors SET active = FALSE WHERE id = ANY($1)`, prevAdmins); err != nil {
			t.Fatalf("pause existing admins: %v", err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `UPDATE actors SET active = TRUE WHERE id = ANY($1)`, prevAdmins)
		})
	}

	suffix := uuid.NewString()[:8]
	pg := NewPGStore(pool)
	runActorLifecycleContractTest(t, pg, suffix)
}
