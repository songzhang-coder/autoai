package testdb

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestOpenDBUsesProcessDatabase 同一共享库上并行的测试包不能互相看到对方的助手，
// 所以 OpenDB 应连到按测试二进制命名的专用库。
func TestOpenDBUsesProcessDatabase(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is required for database tests")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	db := OpenDB(t)
	var current string
	if err := db.QueryRowContext(context.Background(), `SELECT current_database()`).Scan(&current); err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"), ".test")
	want := "autoai_tp_" + strings.ToLower(base)
	if current == cfg.Database {
		t.Fatalf("OpenDB uses the shared database %q; parallel packages share bot rows", current)
	}
	if current != want {
		t.Fatalf("current_database=%q want %q", current, want)
	}
}
