package store

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestHandoffsMaintainersConsultAndDraftAnswerPostgres(t *testing.T) {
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
	pg := NewPGStore(pool)
	runHandoffAndDelegationSuite(t, ctx, pg)

	// Проверяем обратимость Down-миграции 20261207210000 -> 20261207200000 и повторный RunMigrations.
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	goose.SetBaseFS(migrationsFS)
	_ = goose.SetDialect("postgres")
	if err := goose.DownToContext(ctx, db, "migrations", 20261207200000); err != nil {
		t.Fatalf("goose.DownToContext(20261207200000): %v", err)
	}
	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("re-RunMigrations: %v", err)
	}
}
