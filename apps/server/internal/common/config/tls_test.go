package config

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
)

// TestCertFilesGeneratesSelfSignedCert 覆盖单镜像部署的关键路径：没有外部证书时自签一份可用的 443 证书。
func TestCertFilesGeneratesSelfSignedCert(t *testing.T) {
	dir := t.TempDir()
	cfg := TLS{Enabled: true, Dir: dir, Hosts: []string{"autoai.example.com", "127.0.0.1"}}

	certFile, keyFile, err := cfg.CertFiles()
	if err != nil {
		t.Fatalf("CertFiles: %v", err)
	}
	if certFile != filepath.Join(dir, "autoai.crt") || keyFile != filepath.Join(dir, "autoai.key") {
		t.Fatalf("unexpected cert paths: %s %s", certFile, keyFile)
	}

	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatalf("LoadX509KeyPair: %v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatalf("ParseCertificate: %v", err)
	}
	if leaf.Subject.CommonName != "autoai.example.com" {
		t.Fatalf("common name = %q", leaf.Subject.CommonName)
	}
	foundDNS := false
	for _, name := range leaf.DNSNames {
		if name == "autoai.example.com" {
			foundDNS = true
		}
	}
	if !foundDNS {
		t.Fatalf("dns names = %v", leaf.DNSNames)
	}
	if len(leaf.IPAddresses) != 1 || leaf.IPAddresses[0].String() != "127.0.0.1" {
		t.Fatalf("ip addresses = %v", leaf.IPAddresses)
	}
	if err := leaf.VerifyHostname("autoai.example.com"); err != nil {
		t.Fatalf("VerifyHostname: %v", err)
	}

	info, err := os.Stat(keyFile)
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("key perm = %o", perm)
	}

	// 已存在时复用，不再重新生成。
	before, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatalf("read cert: %v", err)
	}
	if _, _, err := cfg.CertFiles(); err != nil {
		t.Fatalf("CertFiles reuse: %v", err)
	}
	after, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatalf("read cert again: %v", err)
	}
	if string(before) != string(after) {
		t.Fatal("cert was regenerated although it exists")
	}
}

// TestCertFilesRejectsPartialPair 只配一半证书路径时必须报错，避免静默回落到自签。
func TestCertFilesRejectsPartialPair(t *testing.T) {
	cfg := TLS{Enabled: true, CertFile: filepath.Join(t.TempDir(), "only.crt")}
	if _, _, err := cfg.CertFiles(); err == nil {
		t.Fatal("want error for cert without key")
	}
}

// TestLoadTLSUsesEnvAndPublicHost 覆盖开关与 SAN 来源：WS_TLS=1 + AUTH_PUBLIC_URL 主机名。
func TestLoadTLSUsesEnvAndPublicHost(t *testing.T) {
	t.Setenv("WS_TLS", "1")
	t.Setenv("WS_TLS_SAN", "")
	t.Setenv("AUTH_PUBLIC_URL", "https://autoai.example.com/app")

	cfg := loadTLS()
	if !cfg.Enabled {
		t.Fatal("tls should be enabled by WS_TLS=1")
	}
	if len(cfg.Hosts) != 1 || cfg.Hosts[0] != "autoai.example.com" {
		t.Fatalf("hosts = %v", cfg.Hosts)
	}

	t.Setenv("WS_TLS_SAN", " autoai.example.com , 10.0.0.7 ,")
	cfg = loadTLS()
	if len(cfg.Hosts) != 2 || cfg.Hosts[0] != "autoai.example.com" || cfg.Hosts[1] != "10.0.0.7" {
		t.Fatalf("hosts = %v", cfg.Hosts)
	}
}

// TestLoadTLSDisabledByDefault 未设置开关时保持明文 HTTP。
func TestLoadTLSDisabledByDefault(t *testing.T) {
	t.Setenv("WS_TLS", "")
	t.Setenv("WS_TLS_CERT", "")
	t.Setenv("WS_TLS_KEY", "")
	if cfg := loadTLS(); cfg.Enabled {
		t.Fatal("tls should be disabled by default")
	}
}
