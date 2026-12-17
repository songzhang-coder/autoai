package runtimepkg

import (
	"context"
	"path/filepath"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/desktop/desktoptest"
)

// testDesktopEnsurer 单测注入：Ensure 固定返回本机 Desktop。
type testDesktopEnsurer struct {
	desk desktop.Desktop
	// online 按终端事件测试的在线终端；nil 时终端级投递会判定为离线。
	online []desktop.TerminalView
}

func (t *testDesktopEnsurer) Ensure(_ context.Context, _, _ string) (desktop.Desktop, error) {
	return t.desk, nil
}

func (t *testDesktopEnsurer) Release(_, _ string) {}

func (t *testDesktopEnsurer) OnlineTerminals(string) []desktop.TerminalView { return t.online }

func (t *testDesktopEnsurer) TerminalLabel(_, terminal string) string {
	for _, v := range t.online {
		if v.ID == terminal {
			return v.Label
		}
	}
	return terminal
}

// newTestScriptDesktop 本机脚本执行的工作区：testAgentsRoot/users/<用户>（与工作环境同一布局，插件在 autoai-plugins/ 下）。
func newTestScriptDesktop(userID string) desktopEnsurer {
	return &testDesktopEnsurer{desk: desktoptest.NewLocalDesktop(userID, filepath.Join(testAgentsRoot, "users", userID))}
}
