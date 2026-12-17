package migrate

import (
	"strings"
	"testing"
)

// TestScopedSearchPath 迁移 SQL 必须改成事务级 SET LOCAL，否则 search_path 会留在池化连接上。
func TestScopedSearchPath(t *testing.T) {
	raw := "SET search_path TO taskindex;\n\nCREATE TABLE IF NOT EXISTS foo (id TEXT);\n"
	got := scopedSearchPath(raw)
	if !strings.Contains(got, "SET LOCAL search_path TO taskindex;") {
		t.Fatalf("SET LOCAL missing: %q", got)
	}
	if strings.Contains(got, "\nSET search_path TO ") || strings.HasPrefix(got, "SET search_path TO ") {
		t.Fatalf("session-level SET search_path remains: %q", got)
	}
}

// TestEmbeddedMigrationsUseSearchPath 内嵌迁移文件仍以 search_path 声明目标 schema。
func TestEmbeddedMigrationsUseSearchPath(t *testing.T) {
	for _, spec := range schemas {
		entries, err := migrationFS.ReadDir(spec.prefix)
		if err != nil {
			t.Fatalf("read %s migrations: %v", spec.prefix, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
				continue
			}
			raw, err := migrationFS.ReadFile(spec.prefix + "/" + entry.Name())
			if err != nil {
				t.Fatalf("read %s/%s: %v", spec.prefix, entry.Name(), err)
			}
			if !strings.Contains(scopedSearchPath(string(raw)), "SET LOCAL search_path TO "+spec.name+";") {
				t.Fatalf("%s/%s must scope search_path to %s", spec.prefix, entry.Name(), spec.name)
			}
		}
	}
}
