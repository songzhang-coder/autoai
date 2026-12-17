package install

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultLayout(t *testing.T) {
	opts := Default(ScopeSystem)
	// 自包含：程序/配置/数据全在 /opt/autoai 下。
	if opts.Prefix != "/opt/autoai" || opts.ConfDir != "/opt/autoai/etc" || opts.StateDir != "/opt/autoai/data" {
		t.Fatalf("unexpected defaults: %+v", opts)
	}
	if opts.UnitPath() != SystemUnitPath {
		t.Fatalf("unexpected unit path: %s", opts.UnitPath())
	}
}

func TestEnvFileWritesHTTPOrigin(t *testing.T) {
	t.Setenv("AUTH_PUBLIC_URL", "https://autoai.example.com")
	t.Setenv("WS_LOOPBACK_PORT", "8765")
	body := Default(ScopeSystem).EnvFile()
	if !strings.Contains(body, "AUTOAI_HTTP_ORIGIN=http://autoai.example.com:8765") {
		t.Fatalf("env file missing gateway origin:\n%s", body)
	}
	if strings.Contains(body, "@AUTOAI_HTTP_ORIGIN@") {
		t.Fatal("placeholder not replaced")
	}
}

// TestUserScopeDefaults 普通用户安装：路径落在 $HOME 下，端口避让低端口，单元走 systemd --user。
func TestUserScopeDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")

	opts, err := ParseArgs([]string{"--scope", "user"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if opts.Scope != ScopeUser {
		t.Fatalf("scope = %s", opts.Scope)
	}
	if opts.Prefix != filepath.Join(home, ".local/share/autoai") {
		t.Fatalf("prefix = %s", opts.Prefix)
	}
	if opts.ConfDir != filepath.Join(home, ".local/share/autoai/etc") {
		t.Fatalf("conf dir = %s", opts.ConfDir)
	}
	if opts.StateDir != filepath.Join(home, ".local/share/autoai/data") {
		t.Fatalf("state dir = %s", opts.StateDir)
	}
	if opts.UnitPath() != filepath.Join(home, ".config/systemd/user/autoai.service") {
		t.Fatalf("unit path = %s", opts.UnitPath())
	}
	if opts.Port() != 8443 {
		t.Fatalf("user scope port = %d", opts.Port())
	}
	unit := opts.UnitFile()
	if !strings.Contains(unit, "WantedBy=default.target") {
		t.Fatalf("user unit must hook default.target:\n%s", unit)
	}
	if strings.Contains(unit, "AmbientCapabilities") || strings.Contains(unit, "\nUser=") {
		t.Fatalf("user unit must not declare User/AmbientCapabilities:\n%s", unit)
	}
	if !strings.Contains(opts.EnvFile(), "WS_PORT=8443") {
		t.Fatal("user env template must avoid the privileged port")
	}
}

// TestUserScopeKeepsExplicitPaths 显式路径优先于作用域默认值。
func TestUserScopeKeepsExplicitPaths(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	opts, err := ParseArgs([]string{"--scope", "user", "--prefix", "/srv/autoai", "--conf-dir", "/srv/autoai/conf"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if opts.Prefix != "/srv/autoai" || opts.ConfDir != "/srv/autoai/conf" {
		t.Fatalf("explicit paths overridden: %+v", opts)
	}
	if opts.StateDir != filepath.Join("/srv/autoai", "data") {
		t.Fatalf("state dir should fall back to prefix/data, got %s", opts.StateDir)
	}
}

// TestUnknownScopeRejected 作用域拼错时直接报错。
func TestUnknownScopeRejected(t *testing.T) {
	if _, err := ParseArgs([]string{"--scope", "root"}); err == nil {
		t.Fatal("unknown scope must be rejected")
	}
}

func TestParseArgsOverrides(t *testing.T) {
	opts, err := ParseArgs([]string{
		"--prefix", "/srv/autoai/",
		"--conf-dir", "/srv/autoai/conf",
		"--state-dir", "/srv/autoai/data",
		"--no-systemd",
		"--no-start",
	})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if opts.Prefix != "/srv/autoai" || opts.ConfDir != "/srv/autoai/conf" || opts.StateDir != "/srv/autoai/data" {
		t.Fatalf("paths not normalized: %+v", opts)
	}
	if !opts.NoSystemd || !opts.NoStart {
		t.Fatalf("flags not applied: %+v", opts)
	}
	if _, err := ParseArgs([]string{"extra"}); err == nil {
		t.Fatal("positional args must be rejected")
	}
}

func TestEnvFileRendersLayout(t *testing.T) {
	opts := Default(ScopeSystem)
	opts.ConfDir = "/opt/autoai/etc"
	opts.StateDir = "/opt/autoai/data"
	text := opts.EnvFile()
	if strings.Contains(text, "@CONF_DIR@") || strings.Contains(text, "@STATE_DIR@") || strings.Contains(text, "@PREFIX@") {
		t.Fatalf("placeholders left in env template: %s", text)
	}
	for _, want := range []string{"WS_PORT=443", "WS_TLS=1", "WS_TLS_DIR=/opt/autoai/etc/certs", "WS_AGENTS_ROOT=/opt/autoai/data/.ws-agents", "WS_DOWNLOAD_DIR=/opt/autoai/data/downloads", "WS_STATIC_DIR=/opt/autoai/dist/web", "DATABASE_URL="} {
		if !strings.Contains(text, want) {
			t.Fatalf("env template missing %q", want)
		}
	}
}

func TestUnitFileRendersLayout(t *testing.T) {
	opts, err := ParseArgs([]string{"--prefix", "/srv/autoai", "--conf-dir", "/srv/autoai/conf", "--state-dir", "/srv/autoai/data"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	unit := opts.UnitFile()
	for _, want := range []string{
		"ExecStart=/srv/autoai/bin/agent-go",
		"EnvironmentFile=/srv/autoai/conf/agent.env",
		"WorkingDirectory=/srv/autoai/data",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	// 服务直接以 root 运行：不声明 User=/Group=，也不需要任何能力字段。
	for _, banned := range []string{"AmbientCapabilities", "CapabilityBoundingSet", "\nUser=", "\nGroup=", "WS_RUN_AS_USER"} {
		if strings.Contains(unit, banned) {
			t.Fatalf("unit must not set %s:\n%s", banned, unit)
		}
	}
}

// TestRunWithoutSystemdLaysOutFiles 覆盖 --no-systemd 路径：只铺程序、配置与前端。
func TestRunWithoutSystemdLaysOutFiles(t *testing.T) {
	base := t.TempDir()
	webSrc := filepath.Join(base, "web-src")
	if err := os.MkdirAll(webSrc, 0o755); err != nil {
		t.Fatalf("mkdir web: %v", err)
	}
	if err := os.WriteFile(filepath.Join(webSrc, "index.html"), []byte("<html>ok</html>\n"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}

	opts := Default(ScopeSystem)
	opts.Prefix = filepath.Join(base, "opt", "autoai")
	opts.ConfDir = filepath.Join(base, "etc", "autoai")
	opts.StateDir = filepath.Join(base, "var", "lib", "autoai")
	opts.WebPackage = webSrc
	opts.NoSystemd = true

	if err := Run(opts, io.Discard); err != nil {
		t.Fatalf("Run: %v", err)
	}

	binary := filepath.Join(opts.Prefix, "bin", "agent-go")
	info, err := os.Stat(binary)
	if err != nil {
		t.Fatalf("stat binary: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("binary not executable: %v", info.Mode())
	}
	if info.Size() == 0 {
		t.Fatal("binary is empty")
	}

	envFile := filepath.Join(opts.ConfDir, "agent.env")
	envInfo, err := os.Stat(envFile)
	if err != nil {
		t.Fatalf("stat env file: %v", err)
	}
	if envInfo.Mode().Perm() != 0o600 {
		t.Fatalf("env file perm = %o", envInfo.Mode().Perm())
	}
	body, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read env file: %v", err)
	}
	if !strings.Contains(string(body), "DATABASE_URL=") {
		t.Fatal("env file must contain DATABASE_URL")
	}
	if _, err := os.Stat(filepath.Join(opts.ConfDir, "certs")); err != nil {
		t.Fatalf("certs dir: %v", err)
	}
	webIndex := filepath.Join(opts.Prefix, "dist", "web", "index.html")
	if _, err := os.Stat(webIndex); err != nil {
		t.Fatalf("web index: %v", err)
	}

	// 重复安装保留已有配置与前端（未再传新包时）。
	if err := os.WriteFile(envFile, []byte("DATABASE_URL=custom\n"), 0o600); err != nil {
		t.Fatalf("seed env file: %v", err)
	}
	opts.WebPackage = ""
	if err := Run(opts, io.Discard); err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	again, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read env file again: %v", err)
	}
	if string(again) != "DATABASE_URL=custom\n" {
		t.Fatalf("reinstall must keep existing env file, got %q", string(again))
	}
	if _, err := os.Stat(webIndex); err != nil {
		t.Fatalf("reinstall must keep web index: %v", err)
	}
}
