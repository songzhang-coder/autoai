package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RuntimeArtifactPath 解析制品路径：autoai-runtime-{os}-{arch}[.exe]。
func (m *Manager) RuntimeArtifactPath(osName, arch string) (string, error) {
	osName, arch, err := normalizeRuntimePlatform(osName, arch)
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(m.artifactsDir)
	if dir == "" {
		return "", errors.New("runtime artifacts directory not configured")
	}
	name := "autoai-runtime-" + osName + "-" + arch
	if osName == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		hint := "（制品目录里还没有任何平台制品）"
		if avail := availableRuntimePlatforms(dir); len(avail) > 0 {
			hint = "（当前已就位：" + strings.Join(avail, ", ") + "）"
		}
		return "", fmt.Errorf("未找到 %s/%s 的 runtime 制品（%s）：请执行 bun run build:runtime，或从 GitHub Release 下载该文件及同名 .json 放入 %s%s", osName, arch, name, dir, hint)
	}
	return path, nil
}

// availableRuntimePlatforms 列出制品目录里已就位的平台（形如 linux-x64、darwin-arm64、windows-x64），
// 供「制品缺失」错误提示用户当前有哪些平台可用；忽略 .json 清单与目录，结果按字典序去重。
func availableRuntimePlatforms(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "autoai-runtime-") || strings.HasSuffix(name, ".json") {
			continue
		}
		rest := strings.TrimPrefix(name, "autoai-runtime-")
		rest = strings.TrimSuffix(rest, ".exe")
		idx := strings.LastIndex(rest, "-")
		if idx <= 0 || idx == len(rest)-1 {
			continue
		}
		platform := rest[:idx] + "-" + rest[idx+1:]
		if _, ok := seen[platform]; ok {
			continue
		}
		seen[platform] = struct{}{}
		out = append(out, platform)
	}
	sort.Strings(out)
	return out
}

func normalizeRuntimePlatform(osName, arch string) (string, string, error) {
	osName = strings.ToLower(strings.TrimSpace(osName))
	arch = strings.ToLower(strings.TrimSpace(arch))
	switch osName {
	case "darwin", "macos", "mac":
		osName = "darwin"
	case "linux":
		osName = "linux"
	case "android":
		osName = "android"
	case "windows", "win32", "win":
		osName = "windows"
	default:
		return "", "", fmt.Errorf("unsupported os: %s", osName)
	}
	switch arch {
	case "amd64", "x86_64", "x64":
		arch = "x64"
	case "arm64", "aarch64":
		arch = "arm64"
	default:
		return "", "", fmt.Errorf("unsupported arch: %s", arch)
	}
	return osName, arch, nil
}
