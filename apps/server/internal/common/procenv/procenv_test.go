package procenv

import (
	"strings"
	"testing"
)

func envValue(environ []string, key string) string {
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}
	return ""
}

func TestEnsureFillsHomeWhenMissing(t *testing.T) {
	// systemd 服务只给最小环境：HOME 缺失时 Cursor CLI 直接 exit 1，go 也找不到模块缓存。
	got := Ensure([]string{"PATH=/usr/bin"}, "")
	if envValue(got, "HOME") == "" {
		t.Fatalf("HOME must be filled, got %v", got)
	}
	if envValue(got, "PATH") != "/usr/bin" {
		t.Fatalf("explicit PATH must win, got %v", got)
	}
}

func TestEnsureKeepsExplicitValues(t *testing.T) {
	got := Ensure([]string{"HOME=/custom/home", "USER=someone", "PATH=/opt/bin"}, "someone")
	if envValue(got, "HOME") != "/custom/home" {
		t.Fatalf("explicit HOME must win, got %q", envValue(got, "HOME"))
	}
	if envValue(got, "PATH") != "/opt/bin" {
		t.Fatalf("explicit PATH must win, got %q", envValue(got, "PATH"))
	}
}

func TestEnsureAddsUserAndLognameForSessionUser(t *testing.T) {
	got := Ensure([]string{"HOME=/home/alice"}, "alice")
	if envValue(got, "USER") != "alice" || envValue(got, "LOGNAME") != "alice" {
		t.Fatalf("expected USER/LOGNAME for session user, got %v", got)
	}
	if envValue(got, "PATH") == "" {
		t.Fatalf("expected PATH default, got %v", got)
	}
}

func TestUserHomePrefersUserRecord(t *testing.T) {
	// 会话用户有 home 时不要退回服务账户 HOME。
	home := UserHome("root")
	if home == "" {
		t.Fatal("expected a home dir")
	}
	if !strings.HasPrefix(home, "/") {
		t.Fatalf("home should be absolute, got %q", home)
	}
}
