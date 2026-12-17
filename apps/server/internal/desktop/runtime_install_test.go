package desktop

import (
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
