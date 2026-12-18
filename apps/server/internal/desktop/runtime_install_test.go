package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxInstallScriptStaysResidentAfterLogout(t *testing.T) {
	script := renderInstallSH("https://gw.example", "wss://gw.example/ws/device?userId=u1", "tok")
	for _, want := range []string{
		"loginctl enable-linger",
		"Linger=yes",
		"UnsetEnvironment=DISPLAY SSH_CONNECTION SSH_TTY",
		"loginctl show-user",
		"StandardOutput=append:",
		"nohup env DISPLAY=",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("linux install script missing %q", want)
		}
	}
	if !strings.Contains(script, "systemctl --user enable autoai-runtime.service") {
		t.Fatal("linux install script must enable user unit after linger")
	}
	if !strings.Contains(script, "systemctl --user restart autoai-runtime.service") {
		t.Fatal("linux install script must restart the resident unit to load the new binary")
	}
}

func TestAndroidInstallScriptDetectsTermux(t *testing.T) {
	script := renderInstallSH("https://gw.example", "wss://gw.example/ws/device?userId=u1", "tok")
	for _, want := range []string{
		"OS_NAME=android",
		"TERMUX_VERSION",
		"/system/bin/getprop",
		"termux-wake-lock",
		".termux/boot",
		`elif [ "$OS_NAME" = "android" ]; then`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("android install script missing %q", want)
		}
	}
}

func TestNormalizeRuntimePlatformAndroid(t *testing.T) {
	osName, arch, err := normalizeRuntimePlatform("android", "aarch64")
	if err != nil {
		t.Fatal(err)
	}
	if osName != "android" || arch != "arm64" {
		t.Fatalf("got %s/%s", osName, arch)
	}
}

// 普通用户 PATH 不含 /sbin 时，已安装的 libasound 也必须被识别，否则脚本会去调 sudo 并在无免密 sudo 时中止。
func TestLinuxInstallScriptDetectsAlsaWithoutSbinInPath(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	script := renderInstallSH("https://gw.example", "wss://gw.example/ws/device?userId=u1", "tok")
	marker := "echo \"autoai-runtime: downloading"
	end := strings.Index(script, marker)
	if end < 0 || !strings.Contains(script[:end], "HAVE_ASOUND") {
		t.Fatal("linux install script ALSA detection block not found")
	}
	// 在下载之前停下，只执行到 ALSA 检测结束。
	body := script[:end] + "echo DETECTION_DONE\nexit 0\n"

	dir := t.TempDir()
	path := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// sudo 一律失败，模拟没有免密 sudo 的机器。
	fakebin := filepath.Join(dir, "bin")
	if err := os.Mkdir(fakebin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakebin, "sudo"), []byte("#!/bin/sh\necho 'sudo: a password is required' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", path)
	cmd.Env = []string{"PATH=" + fakebin + ":/usr/bin:/bin", "HOME=" + home}
	out, err := cmd.CombinedOutput()

	hasLib := false
	for _, pattern := range []string{"/lib/libasound.so.2", "/usr/lib/libasound.so.2", "/lib64/libasound.so.2", "/usr/lib64/libasound.so.2", "/lib/*/libasound.so.2", "/usr/lib/*/libasound.so.2"} {
		if m, _ := filepath.Glob(pattern); len(m) > 0 {
			hasLib = true
		}
	}
	if !hasLib {
		t.Skip("libasound.so.2 not installed on this host")
	}
	if err != nil {
		t.Fatalf("install script stopped during ALSA detection: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "installing ALSA") {
		t.Fatalf("libasound is installed but the script tried to install it:\n%s", out)
	}
	if !strings.Contains(string(out), "DETECTION_DONE") {
		t.Fatalf("ALSA detection did not finish:\n%s", out)
	}
}

// 安装脚本不能覆盖既有配置/二进制、不能全局停服或全局 pkill 同机其它 runtime。
func TestLinuxInstallScriptBackupsAndTargetsOnlyOwnRuntime(t *testing.T) {
	script := renderInstallSH("https://gw.example", "wss://gw.example/ws/device?userId=u1", "tok")
	for _, want := range []string{
		"--no-restart",
		"--dry-run",
		"--config",
		`backup_file "${CONFIG_FILE}"`,
		`backup_file "${BIN}"`,
		`.bak.${TS}`,
		"stop_pidfile_runtime",
		`AUTOAI_CONFIG=${CONFIG_FILE}`,
		"refusing to overwrite it",
		"installing done (--no-restart)",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("linux install script missing safety feature %q", want)
		}
	}
	for _, forbidden := range []string{
		"systemctl --user stop autoai-runtime.service",
		`pkill -f "${DIR}/bin/autoai-runtime"`,
		`cat > "${DIR}/config.json"`,
	} {
		if strings.Contains(script, forbidden) {
			t.Fatalf("linux install script must not contain %q", forbidden)
		}
	}
}

func TestLinuxInstallScriptPassesBashSyntaxCheck(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	script := renderInstallSH("https://gw.example", "wss://gw.example/ws/device?userId=u1", "tok")
	path := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("bash", "-n", path).CombinedOutput(); err != nil {
		t.Fatalf("bash -n failed: %v\n%s", err, out)
	}
}

func TestLinuxInstallScriptDryRunWritesNothing(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	script := renderInstallSH("https://gw.example", "wss://gw.example/ws/device?userId=u1", "tok")
	dir := t.TempDir()
	path := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", path, "--dry-run", "--config", filepath.Join(home, "custom", "config.json"))
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("dry-run failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "dry-run: detected ") || !strings.Contains(string(out), "no files were written") {
		t.Fatalf("dry-run output missing expected summary:\n%s", out)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatalf("dry-run must not create files under HOME, got %v", entries)
	}
}

// curl -f 会丢掉网关的错误响应体；Windows 脚本要保留它，并在下载失败时打印出来。
func TestWindowsInstallScriptKeepsGatewayDownloadError(t *testing.T) {
	script := renderInstallPS1("https://gw.example", "wss://gw.example/ws/device?userId=u1", "tok")
	if strings.Contains(script, "curl.exe -kfsSL $Uri") {
		t.Fatal("windows runtime download must not use curl -f, which discards the gateway error body")
	}
	for _, want := range []string{
		"curl.exe -ksSL $Uri -o $Tmp",
		"Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $Tmp",
		"autoai-runtime: download failed: $Detail",
		"throw \"download failed: bad size\"",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("windows install script missing %q", want)
		}
	}
}

// curl -f 会丢掉网关的错误响应体；Linux/macOS 脚本要保留它，并在下载失败时打印出来。
func TestLinuxInstallScriptKeepsGatewayDownloadError(t *testing.T) {
	script := renderInstallSH("https://gw.example", "wss://gw.example/ws/device?userId=u1", "tok")
	if strings.Contains(script, "CURL=(curl -kfsSL)") || strings.Contains(script, "CURL=(curl -fsSL)") {
		t.Fatal("linux runtime download must not use curl -f, which discards the gateway error body")
	}
	for _, want := range []string{
		"CURL=(curl -ksSL)",
		"-w '%{http_code}'",
		"autoai-runtime: download failed (HTTP ${HTTP_CODE})",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("linux install script missing %q", want)
		}
	}
}
