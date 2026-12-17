package linuxhost

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"sync"
)

// 内置 Linux 容器专用 bridge：容器间隔离、MTU 对齐宿主机、经网关 IP 回调明文 HTTP。
const (
	deskNetworkName = "autoai-desk"
	deskNetworkMTU  = "1450"
)

var deskNetwork struct {
	mu        sync.Mutex
	gatewayIP string
}

// EnsureDeskNetwork 保证 bridge 存在且参数正确，返回宿主机侧网关 IP。
func EnsureDeskNetwork(ctx context.Context) (string, error) {
	deskNetwork.mu.Lock()
	defer deskNetwork.mu.Unlock()
	if deskNetwork.gatewayIP != "" {
		return deskNetwork.gatewayIP, nil
	}
	mtu, icc, gateway, err := inspectDeskNetwork(ctx)
	if err != nil {
		out, createErr := exec.CommandContext(ctx, "docker", "network", "create",
			"--driver", "bridge",
			"--opt", "com.docker.network.driver.mtu="+deskNetworkMTU,
			"--opt", "com.docker.network.bridge.enable_icc=false",
			"--label", "autoai.desktop=1",
			deskNetworkName,
		).CombinedOutput()
		if createErr != nil {
			if errors.Is(createErr, exec.ErrNotFound) {
				// 没装 Docker 的机器上原始报错只有 exec: "docker": executable file not found，看不出该怎么办。
				return "", fmt.Errorf("Docker 不可用（找不到 docker 命令），无法创建 Ubuntu 云桌面；可以改用「添加本机」接入一台运行 autoai-runtime 的机器: %w", createErr)
			}
			return "", fmt.Errorf("docker network create %s: %w: %s", deskNetworkName, createErr, strings.TrimSpace(string(out)))
		}
		mtu, icc, gateway, err = inspectDeskNetwork(ctx)
		if err != nil {
			return "", err
		}
	}
	if mtu != deskNetworkMTU || icc != "false" {
		return "", fmt.Errorf("docker 网络 %s 参数不符（mtu=%q enable_icc=%q），需 docker network rm %s 后重启网关重建", deskNetworkName, mtu, icc, deskNetworkName)
	}
	if net.ParseIP(gateway) == nil {
		return "", fmt.Errorf("docker 网络 %s 缺少网关 IP", deskNetworkName)
	}
	deskNetwork.gatewayIP = gateway
	return gateway, nil
}

func inspectDeskNetwork(ctx context.Context) (mtu, icc, gateway string, err error) {
	out, err := exec.CommandContext(ctx, "docker", "network", "inspect", "-f",
		`{{index .Options "com.docker.network.driver.mtu"}}|{{index .Options "com.docker.network.bridge.enable_icc"}}|{{range .IPAM.Config}}{{.Gateway}}{{end}}`,
		deskNetworkName).CombinedOutput()
	if err != nil {
		return "", "", "", fmt.Errorf("docker network inspect %s: %w: %s", deskNetworkName, err, strings.TrimSpace(string(out)))
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
	if len(parts) != 3 {
		return "", "", "", fmt.Errorf("docker network inspect %s: unexpected output %q", deskNetworkName, string(out))
	}
	return parts[0], parts[1], parts[2], nil
}

func ensureContainerOnDeskNetwork(ctx context.Context, name string) error {
	out, err := exec.CommandContext(ctx, "docker", "inspect", "-f",
		`{{range $k,$v := .NetworkSettings.Networks}}{{$k}}={{$v.IPAddress}};{{end}}`,
		name).CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker inspect networks %s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	raw := strings.TrimSpace(string(out))
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, deskNetworkName+"=") {
			ip := strings.TrimPrefix(part, deskNetworkName+"=")
			if net.ParseIP(ip) != nil {
				return nil
			}
		}
	}
	if _, err := EnsureDeskNetwork(ctx); err != nil {
		return err
	}
	connOut, connErr := exec.CommandContext(ctx, "docker", "network", "connect", deskNetworkName, name).CombinedOutput()
	if connErr != nil {
		msg := strings.TrimSpace(string(connOut))
		if strings.Contains(msg, "already exists") || strings.Contains(msg, "already connected") {
			return nil
		}
		return fmt.Errorf("docker network connect %s %s: %w: %s", deskNetworkName, name, connErr, msg)
	}
	return nil
}
