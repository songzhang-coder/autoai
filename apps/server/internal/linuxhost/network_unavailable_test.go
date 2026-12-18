package linuxhost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stubWorkspaceChownForTest 用 lchown seam 模拟 chown 成功，让没有 CAP_CHOWN 的非 root
// CI 用户也能走到 fake docker 的报错解释路径；生产代码仍使用 os.Lchown。
func stubWorkspaceChownForTest(t *testing.T) {
	t.Helper()
	prev := lchown
	lchown = func(string, int, int) error { return nil }
	t.Cleanup(func() { lchown = prev })
}

func fakeDocker(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if script != "" {
		if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	deskNetwork.mu.Lock()
	deskNetwork.gatewayIP = ""
	deskNetwork.mu.Unlock()
	t.Cleanup(func() {
		deskNetwork.mu.Lock()
		deskNetwork.gatewayIP = ""
		deskNetwork.mu.Unlock()
	})
}

func TestEnsureDeskNetworkExplainsUnavailableDocker(t *testing.T) {
	cases := []struct {
		name, script, want string
	}{
		{"missing", "", "找不到 docker 命令"},
		{"daemon stopped", `echo "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?" >&2; exit 1`, "连接不上 Docker 服务"},
		{"no permission", `echo "permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock: Get \"http://%2Fvar%2Frun%2Fdocker.sock/v1.45/networks/autoai-desk\": dial unix /var/run/docker.sock: connect: permission denied" >&2; exit 1`, "没有权限连接 Docker"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fakeDocker(t, c.script)
			_, err := EnsureDeskNetwork(context.Background())
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "添加本机") {
				t.Fatalf("got %q, want %q and 添加本机", err, c.want)
			}
		})
	}
}

func TestEnsureDeskNetworkKeepsOtherDockerErrors(t *testing.T) {
	fakeDocker(t, `echo "Error response from daemon: could not find an available, non-overlapping IPv4 address pool" >&2; exit 1`)
	_, err := EnsureDeskNetwork(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "docker network create autoai-desk") {
		t.Fatalf("unexpected error: %v", err)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected wrapped exit error: %v", err)
	}
}

func TestStartOrReuseExplainsMissingDesktopImage(t *testing.T) {
	stubWorkspaceChownForTest(t)
	fakeDocker(t, `case "$1" in
network) echo "1450|false|172.20.0.1" ;;
inspect) exit 1 ;;
run) echo "Unable to find image 'autoai/user-desktop:latest' locally" >&2; echo "docker: Error response from daemon: pull access denied for autoai/user-desktop, repository does not exist or may require 'docker login'" >&2; exit 125 ;;
esac
exit 0`)
	root := t.TempDir()
	_, err := startOrReuseContainer(context.Background(), "u1", "ubuntu", filepath.Join(root, "desk-ubuntu"), root, 8765, "tok", "", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "找不到云桌面镜像") || !strings.Contains(err.Error(), "添加本机") {
		t.Fatalf("got %q", err)
	}
}

func TestStartOrReuseExplainsDockerStoppedAfterNetworkCached(t *testing.T) {
	stubWorkspaceChownForTest(t)
	fakeDocker(t, `case "$1" in
inspect) exit 1 ;;
run) echo "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?" >&2; exit 1 ;;
esac
exit 0`)
	deskNetwork.mu.Lock()
	deskNetwork.gatewayIP = "172.20.0.1"
	deskNetwork.mu.Unlock()
	root := t.TempDir()
	_, err := startOrReuseContainer(context.Background(), "u1", "ubuntu", filepath.Join(root, "desk-ubuntu"), root, 8765, "tok", "", nil)
	if err == nil || !strings.Contains(err.Error(), "连接不上 Docker 服务") || !strings.Contains(err.Error(), "添加本机") {
		t.Fatalf("got %v", err)
	}
}
