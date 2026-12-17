package migrate

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed agent/*.sql taskindex/*.sql
var migrationFS embed.FS

type schemaSpec struct {
	name     string
	prefix   string
	versions int
}

// 安装态仅保留单版本终态 schema；存量库已写入更高 version 时直接跳过。
var schemas = []schemaSpec{
	{name: "agent", prefix: "agent", versions: 1},
	{name: "taskindex", prefix: "taskindex", versions: 1},
}

// migrationLockKey 是迁移期间持有的 PostgreSQL 会话级 advisory lock 键（"autoai" 的 ASCII）。
const migrationLockKey int64 = 0x6175746f6169

// Up applies embedded PostgreSQL migrations for agent and taskindex schemas.
//
// 迁移全程在同一条连接上持有 advisory lock：多个进程（或多组测试）同时对一个空库执行迁移时，
// 后来者会等前者提交后再检查版本，而不是并发执行 CREATE TABLE / 写入 schema_migrations，
// 从而避免 duplicate key、deadlock 之类的启动失败。
func Up(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrationLockKey); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	// 解锁要用独立的 context：调用方的 ctx 取消后仍要把锁释放，否则连接回到池里时锁还在。
	defer func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, migrationLockKey)
	}()
	if _, err := conn.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS agent`); err != nil {
		return fmt.Errorf("create agent schema: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS taskindex`); err != nil {
		return fmt.Errorf("create taskindex schema: %w", err)
	}
	for _, spec := range schemas {
		if err := applySchemaMigrations(ctx, conn, spec); err != nil {
			return err
		}
	}
	return nil
}

func applySchemaMigrations(ctx context.Context, db *sql.Conn, spec schemaSpec) error {
	table := spec.name + ".schema_migrations"
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		version INTEGER PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`, table)); err != nil {
		return fmt.Errorf("ensure %s: %w", table, err)
	}
	current := 0
	row := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COALESCE(MAX(version), 0) FROM %s`, table))
	if err := row.Scan(&current); err != nil {
		return fmt.Errorf("read %s version: %w", table, err)
	}
	entries, err := migrationFS.ReadDir(spec.prefix)
	if err != nil {
		return err
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		files = append(files, entry.Name())
	}
	sort.Strings(files)
	maxVersion := spec.versions
	for _, name := range files {
		version, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err == nil && version > maxVersion {
			maxVersion = version
		}
	}
	if current >= maxVersion {
		return nil
	}
	for _, name := range files {
		version, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil || version <= current || version > maxVersion {
			continue
		}
		raw, err := migrationFS.ReadFile(path.Join(spec.prefix, name))
		if err != nil {
			return err
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, scopedSearchPath(string(raw))); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %s/%s: %w", spec.prefix, name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO %s (version, applied_at) VALUES ($1, $2)`, table), version, time.Now().UTC()); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		current = version
	}
	return nil
}

// scopedSearchPath 把迁移 SQL 里的 `SET search_path TO <schema>` 改写成事务级 `SET LOCAL`。
//
// 连接是池化的：普通 SET 在 commit 之后仍留在该连接上（PostgreSQL 的会话级 GUC），
// 迁移结束时最后一条 `SET search_path TO taskindex` 会让后续业务查询在错误 schema 里找表
// —— 表现就是首次启动（空库刚迁完）报 `relation "users" does not exist`，重启一次又好了。
func scopedSearchPath(raw string) string {
	return strings.ReplaceAll(raw, "SET search_path TO ", "SET LOCAL search_path TO ")
}
