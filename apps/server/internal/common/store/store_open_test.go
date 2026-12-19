package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// 数据库不可达时给用户中文、可执行的提示，而不是裸 pgx 错误。
func TestOpenWrapsConnectionErrorsInChinese(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := Open(ctx, "postgres://autoai:secret@127.0.0.1:1/autoai?connect_timeout=1&sslmode=disable")
	if err == nil {
		t.Fatal("expected connection error")
	}
	msg := err.Error()
	for _, want := range []string{"无法连接 PostgreSQL", "数据库已启动", "端口与账号"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing %q in %q", want, msg)
		}
	}
}

func TestOpenWrapsMalformedDSNInChinese(t *testing.T) {
	_, err := Open(context.Background(), "://not-a-dsn")
	if err == nil {
		t.Fatal("expected parse error")
	}
	if !strings.Contains(err.Error(), "连接 PostgreSQL 失败") || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("unexpected error: %v", err)
	}
}
