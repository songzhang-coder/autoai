package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"autoai/agent/internal/common/config"
)

// TestUsageMatchesDefaultListen 帮助文本里的默认监听方式必须与未设置 WS_PORT / WS_TLS 时的实际默认值一致。
func TestUsageMatchesDefaultListen(t *testing.T) {
	t.Setenv("WS_PORT", "")
	t.Setenv("WS_TLS", "")
	t.Setenv("WS_TLS_CERT", "")
	t.Setenv("WS_TLS_KEY", "")
	cfg := config.Load()
	if cfg.Port != 8765 {
		t.Fatalf("default port = %d, want 8765", cfg.Port)
	}
	if cfg.TLS.Enabled {
		t.Fatal("TLS should be off by default")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	printUsage()
	os.Stdout = old
	w.Close()
	out, _ := io.ReadAll(r)
	text := string(out)
	if strings.Contains(text, "默认 WS_PORT=443") {
		t.Fatalf("usage claims default WS_PORT=443, but the default is %d without TLS:\n%s", cfg.Port, text)
	}
	if !strings.Contains(text, "WS_PORT=8765") {
		t.Fatalf("usage should state the default WS_PORT=8765:\n%s", text)
	}
}
