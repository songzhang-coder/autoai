package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"autoai/agent/internal/migrate"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const pgSearchPath = "agent,taskindex,public"

// Store 封装 Go 服务的 PostgreSQL 连接和通用持久化操作。
type Store struct {
	db *sql.DB
}

// Open 打开 PostgreSQL 连接并执行 schema 迁移。
func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := openDB(dsn)
	if err != nil {
		return nil, fmt.Errorf("连接 PostgreSQL 失败（请检查 DATABASE_URL 或 PG_* 配置）：%w", err)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("无法连接 PostgreSQL（请确认数据库已启动、端口与账号正确）：%w", err)
	}
	if err := migrate.Up(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("数据库迁移失败（请检查数据库账号权限与 schema）：%w", err)
	}
	st := &Store{db: db}
	return st, nil
}

func openDB(dsn string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	cfg.RuntimeParams["search_path"] = pgSearchPath
	return stdlib.OpenDB(*cfg), nil
}

// DB 返回底层连接池，供 taskindex 等模块复用。
func (s *Store) DB() *sql.DB {
	if s == nil {
		return nil
	}
	return s.db
}

// Close 关闭数据库连接。
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Exec 执行业务模块已经参数化的 SQL 语句。
func (s *Store) Exec(ctx context.Context, query string, args ...any) error {
	_, err := s.db.ExecContext(ctx, query, args...)
	return err
}

// QueryRows 执行业务查询并返回原始 rows，由领域模块负责扫描成响应结构。
func (s *Store) QueryRows(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return s.db.QueryContext(ctx, query, args...)
}

// queryRow is used by store methods that need direct access.
func (s *Store) queryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return s.db.QueryRowContext(ctx, query, args...)
}

// query is used by store methods that need direct access.
func (s *Store) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return s.db.QueryContext(ctx, query, args...)
}

// exec is used by store methods that need direct access.
func (s *Store) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return s.db.ExecContext(ctx, query, args...)
}

// beginTx starts a transaction.
func (s *Store) beginTx(ctx context.Context) (*sql.Tx, error) {
	return s.db.BeginTx(ctx, nil)
}

func (s *Store) execTx(ctx context.Context, tx *sql.Tx, query string, args ...any) (sql.Result, error) {
	return tx.ExecContext(ctx, query, args...)
}

// NewFromDB wraps an existing PostgreSQL pool. Migrations must already be applied.
func NewFromDB(db *sql.DB) *Store {
	return &Store{db: db}
}
