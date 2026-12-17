package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func openDSN(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse database url: %v", err)
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestUpConcurrentOnEmptyDatabase 多个调用方同时迁移一个空库时都应成功。
// 使用单独创建的临时数据库，避免删掉其它并行测试包正在使用的 schema。
func TestUpConcurrentOnEmptyDatabase(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is required for database tests")
	}
	ctx := context.Background()
	admin := openDSN(t, dsn)
	name := fmt.Sprintf("autoai_migrate_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+name); err != nil {
		t.Skipf("cannot create a scratch database (needs CREATEDB): %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
	})

	var fresh string
	if u, err := url.Parse(dsn); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		u.Path = "/" + name
		fresh = u.String()
	} else {
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			t.Fatalf("parse database url: %v", err)
		}
		cfg.Database = name
		fresh = stdlib.RegisterConnConfig(cfg)
		t.Cleanup(func() { stdlib.UnregisterConnConfig(fresh) })
	}

	const workers = 8
	dbs := make([]*sql.DB, workers)
	for i := range dbs {
		dbs[i] = openDSN(t, fresh)
	}
	var wg sync.WaitGroup
	errs := make([]error, workers)
	start := make(chan struct{})
	for i := range dbs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = Up(ctx, dbs[i])
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("worker %d: Up on empty database: %v", i, err)
		}
	}
	var versions int
	if err := dbs[0].QueryRowContext(ctx, `SELECT count(*) FROM agent.schema_migrations`).Scan(&versions); err != nil {
		t.Fatalf("read agent.schema_migrations: %v", err)
	}
	if versions == 0 {
		t.Fatal("agent.schema_migrations is empty after Up")
	}
	var held int
	if err := dbs[0].QueryRowContext(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&held); err != nil {
		t.Fatalf("read pg_locks: %v", err)
	}
	if held != 0 {
		t.Fatalf("advisory locks still held after Up: %d", held)
	}
}
