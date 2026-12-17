package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// CapGit 设备 hello 声明：runtime 能处理 runtime.git.ensure。
const CapGit = "git"

const gitInstallTO = 10 * time.Minute

// EnsureGit 经 runtime.git.ensure 在执行目标内探测/安装 git，返回目标内可执行路径。
// 设备须声明 CapGit。
func (p runtimePlane) EnsureGit(ctx context.Context) (string, error) {
	info, ok := p.reg.Get(p.deviceID)
	if !ok {
		return "", errors.New("工作环境离线，无法准备 Git")
	}
	if !HasCapability(info.Capabilities, CapGit) {
		return "", errors.New("工作环境 runtime 不支持 Git 自动安装，请更新该终端的 runtime 后重试")
	}
	ReportProgress(ctx, "安装 Git（首次可能较久）")

	requestID := uuid.NewString()
	res, err := p.rpc(ctx, map[string]any{
		"type":      "runtime.git.ensure",
		"requestId": requestID,
	}, gitInstallTO+15*time.Second)
	if err != nil {
		return "", mapGitEnsureErr(err)
	}
	if err := rpcErr(res); err != nil {
		return "", fmt.Errorf("准备 Git 失败: %w", err)
	}
	bin := strings.TrimSpace(asMapString(res, "bin"))
	if bin == "" {
		return "", errors.New("工作环境未返回 git 路径")
	}
	return bin, nil
}

func mapGitEnsureErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "等待设备响应超时"):
		return errors.New("工作环境未在时限内完成 Git 安装（安装卡住或网络不通）。请检查该环境网络后重试")
	case strings.Contains(msg, "设备未在线"), strings.Contains(msg, "设备控制通道不可用"):
		return fmt.Errorf("工作环境离线，无法准备 Git: %w", err)
	default:
		return fmt.Errorf("准备 Git 失败: %w", err)
	}
}
