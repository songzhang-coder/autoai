package linuxhost

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const (
	defaultSitePublishPortBase = 19080
	defaultSitePublishPortSpan = 2000
	chromeCDPPortBase          = 17080 // 仅兼容旧容器占用扫描；新云桌不再映射宿主 CDP
	chromeCDPPortSpan          = 500
)

// sitePublishPortRange 看板预览对外端口池：BASE + SPAN，可用环境变量覆盖。
func sitePublishPortRange() (base, span int) {
	base = defaultSitePublishPortBase
	span = defaultSitePublishPortSpan
	if v := strings.TrimSpace(os.Getenv("AUTOAI_DESK_PUBLISH_PORT_BASE")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 65535 {
			base = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("AUTOAI_DESK_PUBLISH_PORT_SPAN")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 10000 {
			span = n
		}
	}
	return base, span
}

// sitePublishHost 预览分享 URL 的宿主机可达地址。
func sitePublishHost() string {
	if h := strings.TrimSpace(os.Getenv("AUTOAI_DESK_PUBLISH_HOST")); h != "" {
		if h != "127.0.0.1" && h != "localhost" && h != "::1" {
			return h
		}
	}
	for _, key := range []string{"AUTOAI_HTTP_ORIGIN", "AUTH_PUBLIC_URL"} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		host := strings.TrimSpace(u.Hostname())
		if host == "" || host == "127.0.0.1" || host == "localhost" || host == "::1" {
			continue
		}
		return host
	}
	return ""
}

// occupiedDesktopPorts 扫本机所有云桌已占用的宿主机端口（CDP + 看板预览 + HostPort）。
func occupiedDesktopPorts() map[int]struct{} {
	used := map[int]struct{}{}
	out, err := exec.Command("docker", "ps", "-a",
		"--filter", "label=autoai.desktop=1",
		"--format", "{{.Names}}").CombinedOutput()
	if err != nil {
		return used
	}
	for _, name := range strings.Split(string(out), "\n") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		env, ok := inspectContainerEnv(name)
		if ok {
			for _, p := range env.sitePublishPorts {
				if p > 0 {
					used[p] = struct{}{}
				}
			}
			if env.sitePublishPort > 0 {
				used[env.sitePublishPort] = struct{}{}
			}
			if env.chromeCDPPort > 0 {
				used[env.chromeCDPPort] = struct{}{}
			}
		}
		for _, p := range inspectPublishedHostPorts(name) {
			used[p] = struct{}{}
		}
	}
	return used
}

// inspectPublishedHostPorts 读容器 HostPort 映射。
func inspectPublishedHostPorts(name string) []int {
	out, err := exec.Command("docker", "inspect", "-f",
		`{{range $p, $conf := .NetworkSettings.Ports}}{{range $conf}}{{.HostPort}} {{end}}{{end}}`,
		name).CombinedOutput()
	if err != nil {
		return nil
	}
	var ports []int
	for _, tok := range strings.Fields(string(out)) {
		n, err := strconv.Atoi(strings.TrimSpace(tok))
		if err == nil && n > 0 {
			ports = append(ports, n)
		}
	}
	return ports
}

func portFreeOn(host string, port int) bool {
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// allocateCDPPort 为云桌选空闲的本机环回 CDP 口（避开其它云桌已占端口）。
func allocateCDPPort() (int, error) {
	used := occupiedDesktopPorts()
	for p := chromeCDPPortBase; p < chromeCDPPortBase+chromeCDPPortSpan; p++ {
		if _, hit := used[p]; hit {
			continue
		}
		if !portFreeOn("127.0.0.1", p) {
			continue
		}
		return p, nil
	}
	return 0, fmt.Errorf("no free chrome CDP port near %d", chromeCDPPortBase)
}

// allocateSitePublishPort 在端口池中选口；prefer>0 且空闲则固定用它（库绑定复用）。
// extraUsed 合并 DB 已占用等额外集合。
func allocateSitePublishPort(prefer int, extraUsed map[int]struct{}) (int, error) {
	base, span := sitePublishPortRange()
	used := occupiedDesktopPorts()
	for p := range extraUsed {
		if p > 0 {
			used[p] = struct{}{}
		}
	}
	try := func(p int) (int, bool) {
		if p < base || p >= base+span {
			return 0, false
		}
		if _, hit := used[p]; hit {
			return 0, false
		}
		if !portFreeOn("0.0.0.0", p) {
			return 0, false
		}
		return p, true
	}
	if prefer > 0 {
		if p, ok := try(prefer); ok {
			return p, nil
		}
	}
	for p := base; p < base+span; p++ {
		if out, ok := try(p); ok {
			return out, nil
		}
	}
	return 0, fmt.Errorf("no free site publish port in [%d, %d)", base, base+span)
}

func isDockerPortConflict(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "port is already allocated") ||
		strings.Contains(m, "address already in use") ||
		strings.Contains(m, "bind: address already in use") ||
		strings.Contains(m, "failed to set up container networking")
}

// containerStartable 容器是否处于可 docker start 的健康状态（排除 Created/Dead 且带组网错误）。
func containerStartable(name string) bool {
	out, err := exec.Command("docker", "inspect", "-f",
		"{{.State.Status}}|{{.State.Error}}", name).CombinedOutput()
	if err != nil {
		return false
	}
	raw := strings.TrimSpace(string(out))
	status, errMsg, _ := strings.Cut(raw, "|")
	status = strings.TrimSpace(status)
	errMsg = strings.TrimSpace(errMsg)
	switch status {
	case "running", "exited", "paused":
		return true
	case "created", "dead":
		// 创建时端口冲突留下的半拉子，不能 start，须删掉重建。
		if errMsg != "" || isDockerPortConflict(errMsg) {
			return false
		}
		return false
	default:
		return false
	}
}
