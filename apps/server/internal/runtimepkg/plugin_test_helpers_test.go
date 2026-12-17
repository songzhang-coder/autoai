package runtimepkg

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/plugingit"
)

// testAgentsRoot 测试共用的 AgentsRoot；用户插件目录落在 users/<用户>/autoai-plugins/<插件>/。
var testAgentsRoot = func() string {
	dir, err := os.MkdirTemp("", "runtimepkg-agents-")
	if err != nil {
		panic(err)
	}
	return dir
}()

// seedOutboundPlugin 是测试辅助：写入 .codex-plugin/plugin.json + ui.json，作为用户已装插件。供 channel / plugin.action 相关测试共用。
func seedOutboundPlugin(t *testing.T, st *store.Store, user, name, uiJSON string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".codex-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{"name": name, "version": "2.0.0", "autoai": map[string]any{"apiVersion": "3", "capabilities": map[string]any{}}}
	manifestRaw, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(root, ".codex-plugin", "plugin.json"), manifestRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	var ui map[string]any
	if err := json.Unmarshal([]byte(uiJSON), &ui); err != nil {
		t.Fatal(err)
	}
	ui["apiVersion"] = "3"
	uiRaw, _ := json.Marshal(ui)
	if err := os.WriteFile(filepath.Join(root, "ui.json"), uiRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	seedRelease(t, st, user, name, root)
}

// seedRelease 把 root 登记为用户已装插件：声明文件写进数据库，文件复制成工作空间克隆 users/<owner>/autoai-plugins/<name>/。
func seedRelease(t *testing.T, st *store.Store, owner, name, root string) {
	t.Helper()
	files, pkg, err := plugintest.Collect(root)
	if err != nil {
		t.Fatal(err)
	}
	if st != nil {
		row := store.UserPlugin{Name: name, Version: pkg.Manifest.Version, Commit: testCommit, Files: files}
		if _, err := st.InsertBotID(context.Background(), owner, owner, "助手"); err != nil {
			t.Fatal(err)
		}
		if err := st.PutBotPlugin(context.Background(), owner, owner, row); err != nil {
			t.Fatal(err)
		}
	}
	dst := filepath.Join(workspaceRoot(owner), plugins.PluginCloneDir(owner, name))
	_ = os.RemoveAll(dst)
	if err := os.CopyFS(dst, os.DirFS(root)); err != nil {
		t.Fatal(err)
	}
}

// testTerminals 测试终端目录：每个用户的默认工作环境是本机 linux，工作空间根为 workspaceRoot(user)。
type testTerminals struct{}

func (testTerminals) TerminalPlace(user, _ string) (desktop.TerminalPlace, error) {
	return desktop.TerminalPlace{OS: "linux", WorkspaceRoot: workspaceRoot(user)}, nil
}

func workspaceRoot(user string) string { return filepath.Join(testAgentsRoot, "users", user) }

// testCommit 测试插件克隆的固定 commit。
const testCommit = "0123456789abcdef0123456789abcdef01234567"

// newTestModule 构造测试用模块；内核在 Init 之后按 AppContext.Store 装配。
func newTestModule(desk desktopEnsurer) *Module {
	return NewModule(desk, plugingit.New(nil, "", "", "", nil), nil)
}
