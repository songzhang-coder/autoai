package desktop

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"
)

// RuntimeManifest 制品 sidecar：与二进制同目录的 autoai-runtime-{os}-{arch}[.exe].json。
type RuntimeManifest struct {
	ClientKind  string `json:"clientKind"`
	Version     string `json:"version"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	PublishedAt string `json:"publishedAt"`
}

// RuntimeArtifactManifestPath 清单路径（二进制路径 + ".json"）。
func RuntimeArtifactManifestPath(binPath string) string {
	return strings.TrimSpace(binPath) + ".json"
}

// LoadRuntimeManifest 读 sidecar；不存在或损坏返回 ok=false。
func LoadRuntimeManifest(binPath string) (RuntimeManifest, bool) {
	raw, err := os.ReadFile(RuntimeArtifactManifestPath(binPath))
	if err != nil {
		return RuntimeManifest{}, false
	}
	var m RuntimeManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return RuntimeManifest{}, false
	}
	m.Version = strings.TrimSpace(m.Version)
	m.SHA256 = strings.ToLower(strings.TrimSpace(m.SHA256))
	if m.Version == "" {
		return RuntimeManifest{}, false
	}
	return m, true
}

// RuntimeLatestFor 解析 os/arch 对应制品的最新版本（有 sidecar 用清单，否则只有 size/mtime）。
func (m *Manager) RuntimeLatestFor(osName, arch string) (binPath string, man RuntimeManifest, st os.FileInfo, err error) {
	binPath, err = m.RuntimeArtifactPath(osName, arch)
	if err != nil {
		return "", RuntimeManifest{}, nil, err
	}
	st, err = os.Stat(binPath)
	if err != nil {
		return "", RuntimeManifest{}, nil, err
	}
	if man, ok := LoadRuntimeManifest(binPath); ok {
		if man.Size == 0 {
			man.Size = st.Size()
		}
		if man.OS == "" {
			man.OS = osName
		}
		if man.Arch == "" {
			man.Arch = arch
		}
		return binPath, man, st, nil
	}
	return binPath, RuntimeManifest{
		ClientKind:  "autoai-runtime",
		OS:          osName,
		Arch:        arch,
		Size:        st.Size(),
		PublishedAt: st.ModTime().UTC().Format(time.RFC3339),
	}, st, nil
}

// NormalizeRuntimeArch 把客户端上报的 arch 归一成 x64/arm64。
func NormalizeRuntimeArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "amd64", "x86_64", "x64":
		return "x64"
	case "arm64", "aarch64":
		return "arm64"
	default:
		return strings.ToLower(strings.TrimSpace(arch))
	}
}

// NormalizeRuntimeOS 把客户端上报的 os 归一成制品目录用的名字。
func NormalizeRuntimeOS(osName string) string {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "darwin", "macos", "mac":
		return "darwin"
	case "linux":
		return "linux"
	case "android":
		return "android"
	case "windows", "win32", "win":
		return "windows"
	default:
		return strings.ToLower(strings.TrimSpace(osName))
	}
}

// SemverCmp 比较 a、b（可带可选 v 前缀）。返回 -1/0/1；解析失败时按字符串比较。
func SemverCmp(a, b string) int {
	ap := parseSemver(a)
	bp := parseSemver(b)
	if ap == nil || bp == nil {
		as := strings.TrimPrefix(strings.TrimSpace(strings.ToLower(a)), "v")
		bs := strings.TrimPrefix(strings.TrimSpace(strings.ToLower(b)), "v")
		return strings.Compare(as, bs)
	}
	for i := 0; i < 3; i++ {
		if ap[i] < bp[i] {
			return -1
		}
		if ap[i] > bp[i] {
			return 1
		}
	}
	return 0
}

func parseSemver(s string) []int {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" {
		return nil
	}
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return nil
	}
	out := []int{0, 0, 0}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	return out
}

// UpdateAvailable 客户端 version 是否落后于 latest（任一方空则否）。
func UpdateAvailable(current, latest string) bool {
	current = strings.TrimSpace(current)
	latest = strings.TrimSpace(latest)
	if latest == "" || current == "" {
		return false
	}
	return SemverCmp(current, latest) < 0
}
