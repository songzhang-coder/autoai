package desktop

import (
	"errors"
	"strings"
	"testing"
)

func TestMapDesktopEnsureErrTimeout(t *testing.T) {
	err := mapDesktopEnsureErr(errors.New("等待设备响应超时: x"))
	if err == nil || !strings.Contains(err.Error(), "时限内") {
		t.Fatalf("timeout: %v", err)
	}
	err = mapDesktopEnsureErr(errors.New("其他"))
	if err == nil || !strings.Contains(err.Error(), "启用桌面失败") {
		t.Fatalf("other: %v", err)
	}
}

func TestVirtualDesktopInstallScript(t *testing.T) {
	for _, needle := range []string{
		"apt-get download", ".autoai/desktop", "dpkg-deb", "xkb-data",
		"startxfce4", "dbus-launch", "xfce4", "google-chrome-stable", "autoai-chrome",
		"dl.google.com/linux/direct", ".local/bin/autoai-chrome",
		"xclip", "xdotool", "scrot", "imagemagick", "convert",
		"x11-xserver-utils", "exo-utils", "exo-open", "ensure_prefix_bins",
		"socat", "install_bun", "install_docker_cli", "bun-linux", "docker-26.1.3",
		"dbus-run-session", "trust_desktop_files", "metadata::trusted",
		"fcitx5", "fcitx5-chinese-addons", "python3-gi", "gir1.2-atspi-2.0",
		"Atspi-2.0.typelib", ".local/bin/autoai-a11y", "fonts-noto-cjk",
		"google-chrome-cdp.desktop", "mimeapps.list", "helpers.rc",
		"start-session", "at-spi-bus-launcher", "GTK_IM_MODULE=fcitx",
		"product_logo_48.png", "hicolor", "pin_dock_launcher_icons", "restart_owned_virtual_desktop",
		"xfce4-session", "copy_fonts_to_user", "CJKSans.ttc", "AUTOAI_CJK_FONT",
		"fonts-dejavu-core", "fc-cache -f", "C.UTF-8",
		"images/user-desktop",
		"desktop-session.json", "have_bin",
		"seed_prefix_from_image", "install_linux_runtime_desktop",
		"install_core_desktop_bins", "need_core_desktop_bins",
		"is_kylin", "ukui-session", "write_ukui_session_files", "autoai-desktop-session",
		"install_kylin_ukui", "install_kylin_xvfb",
	} {
		if !strings.Contains(virtualDesktopInstallScript, needle) {
			t.Fatalf("script missing %q", needle)
		}
	}
	for _, extra := range []string{"openbox", "dnf", "yum", "apk"} {
		if strings.Contains(virtualDesktopInstallScript, extra) {
			t.Fatalf("script should not contain %q", extra)
		}
	}
}
