package desktop

import (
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
