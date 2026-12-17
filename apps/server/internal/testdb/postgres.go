package testdb

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// go test ./... 并行跑各个包，而 ListDueBots 这类查询面向所有用户；共用一个库时，
	// bots 包的 tick 测试会清掉 store 包测试里刚到期的助手闹钟。每个测试进程改用自己的库。
	if name := processDatabase(cfg); name != "" {
		cfg.Database = name
	}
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

var (
	processDBOnce sync.Once
	processDBName string
)

// processDatabase 返回本测试进程专用的数据库名（按测试二进制名区分包），不存在时创建。
// 数据库会保留并在下次运行复用，因此这里不删库。角色没有 CREATEDB 权限时返回空串，退回共用库。
func processDatabase(cfg *pgx.ConnConfig) string {
	processDBOnce.Do(func() {
		base := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
		base = strings.TrimSuffix(base, ".test")
		var b strings.Builder
		for _, r := range strings.ToLower(base) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			} else {
				b.WriteByte('_')
			}
		}
		name := "autoai_tp_" + b.String()
		if len(name) > 63 {
			name = name[:63]
		}
		if name == cfg.Database {
			processDBName = name
			return
		}
		admin := stdlib.OpenDB(*cfg)
		defer admin.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		exists := func() bool {
			var ok bool
			err := admin.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&ok)
			return err == nil && ok
		}
		if !exists() {
			if _, err := admin.ExecContext(ctx, `CREATE DATABASE "`+name+`"`); err != nil && !exists() {
				// 没有 CREATEDB 权限：沿用配置的库，保持原来的行为。
				return
			}
		}
		processDBName = name
	})
	return processDBName
}
