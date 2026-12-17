package testdb

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"autoai/agent/internal/migrate"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// OpenDB opens PostgreSQL and applies migrations for integration tests.
// Skips when TEST_DATABASE_URL or DATABASE_URL is unset.
func OpenDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is required for database tests")
	}
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	db.SetMaxOpenConns(10)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		t.Fatalf("ping test database: %v", err)
	}
	if _, err := db.ExecContext(ctx, `SET search_path TO agent, taskindex, public`); err != nil {
		_ = db.Close()
		t.Fatalf("set search_path: %v", err)
	}
	if err := migrate.Up(ctx, db); err != nil {
		_ = db.Close()
		t.Fatalf("migrate test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
