package access

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// auth 模块全部是登录相关公开路由，且 access 依赖 auth，无法反向引用 access。
var directRouteAllowed = map[string]bool{"access": true, "auth": true}

var directHandleFunc = regexp.MustCompile(`\.HandleFunc\(|\.Handle\(\s*"`)

// TestRoutesDeclareScope 所有 HTTP 路由必须经 access.Handle / access.HandlePublic 注册。
func TestRoutesDeclareScope(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if directRouteAllowed[strings.Split(filepath.ToSlash(rel), "/")[0]] {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if directHandleFunc.MatchString(line) {
				t.Errorf("%s:%d registers a route without access.Handle/HandlePublic: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
