package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// CapCursor 设备 hello 声明：runtime 能处理 runtime.cursor.ensureAgent / prepareAuth。
const CapCursor = "cursor"

const cursorAgentInstallTO = 10 * time.Minute
const cursorPrepareAuthTO = 30 * time.Second

// EnsureCursorAgent 经 runtime.cursor.ensureAgent 在执行目标内探测/安装，返回目标内可执行路径。
// 设备须声明 CapCursor；各工作环境同一条路径，平台差异只在 autoai-runtime。
func (p runtimePlane) EnsureCursorAgent(ctx context.Context) (string, error) {
	info, ok := p.reg.Get(p.deviceID)
	if !ok {
		return "", errors.New("工作环境离线，无法准备 Cursor CLI")
	}
	if !HasCapability(info.Capabilities, CapCursor) {
		return "", errors.New("工作环境 runtime 不支持 Cursor CLI，请更新该终端的 runtime 后重试")
	}
	ReportProgress(ctx, "安装 Cursor CLI（首次可能较久）")

	requestID := uuid.NewString()
	res, err := p.rpc(ctx, map[string]any{
		"type":      "runtime.cursor.ensureAgent",
		"requestId": requestID,
	}, cursorAgentInstallTO+15*time.Second)
	if err != nil {
		return "", mapCursorEnsureErr(err)
	}
	if err := rpcErr(res); err != nil {
		return "", fmt.Errorf("准备 Cursor CLI 失败: %w", err)
	}
	bin := strings.TrimSpace(asMapString(res, "bin"))
	if bin == "" {
		return "", errors.New("工作环境未返回 cursor-agent 路径")
	}
	return bin, nil
}

// PrepareCursorAuth 把已换好的 auth.json 交给执行目标 runtime 落盘，并返回启动 cursor-agent 须合并的环境变量。
// 鉴权目录与 XDG_CONFIG_HOME / APPDATA 由 runtime 按本机约定决定，网关不拼平台路径。
func (p runtimePlane) PrepareCursorAuth(ctx context.Context, authJSON []byte) (map[string]string, error) {
	info, ok := p.reg.Get(p.deviceID)
	if !ok {
		return nil, errors.New("工作环境离线，无法写入 Cursor 鉴权")
	}
	if !HasCapability(info.Capabilities, CapCursor) {
		return nil, errors.New("工作环境 runtime 不支持 Cursor 鉴权准备，请更新该终端的 runtime 后重试")
	}
	root := strings.TrimSpace(p.root)
	if root == "" {
		return nil, errors.New("设备未上报 workspaceRoot")
	}
	if len(authJSON) == 0 {
		return nil, errors.New("Cursor auth.json 为空")
	}
	ReportProgress(ctx, "写入 Cursor 鉴权")
	requestID := uuid.NewString()
	res, err := p.rpc(ctx, map[string]any{
		"type":              "runtime.cursor.prepareAuth",
		"requestId":         requestID,
		"workspaceRoot":     root,
		"authJson":          string(authJSON),
		"useHttp1ForAgent":  true,
	}, cursorPrepareAuthTO)
	if err != nil {
		return nil, mapCursorPrepareAuthErr(err)
	}
	if err := rpcErr(res); err != nil {
		return nil, fmt.Errorf("写入 Cursor 鉴权失败: %w", err)
	}
	env := map[string]string{}
	raw, _ := res["env"].(map[string]any)
	for k, v := range raw {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		switch t := v.(type) {
		case string:
			env[key] = t
		default:
			env[key] = fmt.Sprint(t)
		}
	}
	if len(env) == 0 {
		return nil, errors.New("工作环境未返回 Cursor 鉴权环境变量")
	}
	return env, nil
}

func mapCursorEnsureErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "等待设备响应超时"):
		return errors.New("工作环境未在时限内完成 Cursor CLI 准备（安装卡住或网络不通）。请检查该环境网络后重试")
	case strings.Contains(msg, "设备未在线"), strings.Contains(msg, "设备控制通道不可用"):
		return fmt.Errorf("工作环境离线，无法准备 Cursor CLI: %w", err)
	default:
		return fmt.Errorf("准备 Cursor CLI 失败: %w", err)
	}
}

func mapCursorPrepareAuthErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "等待设备响应超时"):
		return errors.New("工作环境未在时限内完成 Cursor 鉴权写入。请更新该终端的 runtime 后重试")
	case strings.Contains(msg, "设备未在线"), strings.Contains(msg, "设备控制通道不可用"):
		return fmt.Errorf("工作环境离线，无法写入 Cursor 鉴权: %w", err)
	default:
		return fmt.Errorf("写入 Cursor 鉴权失败: %w", err)
	}
}
