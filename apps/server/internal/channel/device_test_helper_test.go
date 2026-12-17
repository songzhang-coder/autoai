package channel

import (
	"context"

	"autoai/agent/internal/common/store"
	"testing"

	"autoai/agent/internal/desktop"
)

// claimClientTerminal 像真实客户端一样先领安装票、绑定到 want，再记住这台本机终端。
// 没有签发令牌的设备不会写进终端列表，会话随后会退回平台桌面并依赖 docker。
func claimClientTerminal(t *testing.T, desk *desktop.Manager, user, want, hostname, osName, workspaceRoot string) {
	t.Helper()
	rec, err := desk.CreateUserDevice(user, "工作环境", osName)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := desk.ClaimUserDevice(user, rec.Token, want)
	if err != nil {
		t.Fatal(err)
	}
	if bound.DeviceID != want {
		t.Fatalf("bound device=%q want %q", bound.DeviceID, want)
	}
	if err := desk.RememberClientTerminal(desktop.DeviceInfo{
		DeviceID: want, UserID: user, Hostname: hostname, OS: osName,
		WorkspaceRoot: workspaceRoot,
	}); err != nil {
		t.Fatal(err)
	}
}

// useLocalTerminal 给用户登记一台已绑定的本机终端，并把它写成 sessionID 的工作环境。
// 默认的 docker 占位会被换成 Ubuntu 云桌面，那一步需要 docker。
func useLocalTerminal(t *testing.T, st *store.Store, desk *desktop.Manager, user, sessionID string) string {
	t.Helper()
	id := "rt-10ca1de71ce00002"
	if !desk.HasTerminalRecord(user, id) {
		claimClientTerminal(t, desk, user, id, "mbp", "darwin", t.TempDir())
	}
	ctx := context.Background()
	if err := st.EnsureSessionOverrideEnv(ctx, user, sessionID); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSessionOverrideEnv(ctx, user, sessionID, map[string]string{
		desktop.EnvWorkspaceDevice: id, "WS_WORKSPACE_DEVICE_LABEL": "本机",
	}); err != nil {
		t.Fatal(err)
	}
	return id
}
