package testdb

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"autoai/agent/internal/migrate"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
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
	// search_path 作为连接启动参数，池里每条连接都带上；只在一条连接上 SET 时，
	// 并发查询拿到的新连接会落在默认 schema，报 relation does not exist。
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test database url: %v", err)
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	cfg.RuntimeParams["search_path"] = "agent,taskindex,public"
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(10)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		t.Fatalf("ping test database: %v", err)
	}
	if err := migrate.Up(ctx, db); err != nil {
		_ = db.Close()
		t.Fatalf("migrate test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
