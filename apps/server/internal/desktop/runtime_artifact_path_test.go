package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 制品缺失时给用户中文、可执行的指引（含文件名与目录），且不包含任何设备令牌。
func TestRuntimeArtifactPathMissingHasActionableChineseMessage(t *testing.T) {
	m := &Manager{artifactsDir: t.TempDir()}
	_, err := m.RuntimeArtifactPath("linux", "x64")
	if err == nil {
		t.Fatal("expected error for missing runtime artifact")
	}
	msg := err.Error()
	for _, want := range []string{
		"未找到 linux/x64 的 runtime 制品",
		"autoai-runtime-linux-x64",
		"bun run build:runtime",
		"GitHub Release",
		"放入",
		"同名 .json",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing %q in %q", want, msg)
		}
	}
	if strings.Contains(msg, "token=") {
		t.Fatalf("error must not contain device token: %q", msg)
	}
}

func TestRuntimeArtifactPathUnsupportedPlatformStaysReadable(t *testing.T) {
	m := &Manager{artifactsDir: t.TempDir()}
	_, err := m.RuntimeArtifactPath("plan9", "x64")
	if err == nil || !strings.Contains(err.Error(), "unsupported os") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// 制品缺失时提示当前已就位的平台，避免用户不知道目录里有哪些平台可用。
func TestRuntimeArtifactPathMissingListsAvailablePlatforms(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"autoai-runtime-darwin-arm64", "autoai-runtime-linux-x64", "autoai-runtime-windows-x64.exe", "autoai-runtime-darwin-arm64.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "autoai-runtime-linux-arm64"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Manager{artifactsDir: dir}
	_, err := m.RuntimeArtifactPath("linux", "arm64")
	if err == nil {
		t.Fatal("expected error for missing runtime artifact")
	}
	msg := err.Error()
	if !strings.Contains(msg, "当前已就位：darwin-arm64, linux-x64, windows-x64") {
		t.Fatalf("expected available platforms in message, got %q", msg)
	}
	if strings.Contains(msg, ".json") && !strings.Contains(msg, "同名 .json") {
		t.Fatalf("manifest files must not be listed as platforms: %q", msg)
	}
}

func TestAvailableRuntimePlatformsEmptyDir(t *testing.T) {
	if got := availableRuntimePlatforms(t.TempDir()); len(got) != 0 {
		t.Fatalf("expected no platforms, got %v", got)
	}
	if got := availableRuntimePlatforms(filepath.Join(t.TempDir(), "missing")); got != nil {
		t.Fatalf("expected nil for missing dir, got %v", got)
	}
}

func TestAvailableRuntimePlatformsDedupesExeAndPlain(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"autoai-runtime-windows-x64", "autoai-runtime-windows-x64.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := availableRuntimePlatforms(dir)
	if len(got) != 1 || got[0] != "windows-x64" {
		t.Fatalf("unexpected platforms: %v", got)
	}
}

func TestNormalizeRuntimePlatformAliases(t *testing.T) {
	cases := []struct {
		os, arch         string
		wantOS, wantArch string
	}{
		{"macos", "aarch64", "darwin", "arm64"},
		{"Mac", "arm64", "darwin", "arm64"},
		{"WIN32", "x86_64", "windows", "x64"},
		{"linux", "AMD64", "linux", "x64"},
		{"android", "arm64", "android", "arm64"},
	}
	for _, tc := range cases {
		gotOS, gotArch, err := normalizeRuntimePlatform(tc.os, tc.arch)
		if err != nil {
			t.Fatalf("normalizeRuntimePlatform(%q, %q) error: %v", tc.os, tc.arch, err)
		}
		if gotOS != tc.wantOS || gotArch != tc.wantArch {
			t.Fatalf("normalizeRuntimePlatform(%q, %q) = %q/%q, want %q/%q", tc.os, tc.arch, gotOS, gotArch, tc.wantOS, tc.wantArch)
		}
	}
	if _, _, err := normalizeRuntimePlatform("plan9", "x64"); err == nil {
		t.Fatal("expected unsupported os error")
	}
	if _, _, err := normalizeRuntimePlatform("linux", "mips"); err == nil {
		t.Fatal("expected unsupported arch error")
	}
}
