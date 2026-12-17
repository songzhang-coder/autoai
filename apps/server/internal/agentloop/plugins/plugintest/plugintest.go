// Package plugintest 测试用：把本地插件目录当作插件仓库的一个提交收集声明文件。
package plugintest

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
)

// ClonesDir 返回仓库根下 .plugins/：插件仓库的本地克隆；未克隆时跳过测试。
func ClonesDir(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..", "..", ".plugins")
	if _, err := os.Stat(dir); err != nil {
		t.Skip(".plugins/ 未克隆")
	}
	return dir
}

// Collect 遍历 dir 得到文件树，按 plugins.Collect 收集声明文件并校验。
func Collect(dir string) (plugins.Files, plugins.Package, error) {
	var tree []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		tree = append(tree, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, plugins.Package{}, err
	}
	return plugins.Collect(tree, func(rel string) ([]byte, error) {
		return os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	})
}

// Load 收集并校验 dir，失败时终止测试。
func Load(t testing.TB, dir string) plugins.Package {
	t.Helper()
	_, pkg, err := Collect(dir)
	if err != nil {
		t.Fatalf("load plugin %s: %v", dir, err)
	}
	return pkg
}

// Write 按 包内相对路径 → 内容 在 dir 下写文件。
func Write(t testing.TB, dir string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
