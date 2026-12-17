package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// selfSignedValidDays 自签证书有效期（与既有边缘证书一致）。
const selfSignedValidDays = 825

// TLS 描述内置 HTTPS 终止：单镜像部署时由 Go 网关自己监听 443，不再依赖反向代理。
type TLS struct {
	Enabled  bool
	CertFile string
	KeyFile  string
	// Dir 未显式配置证书时的自签目录（autoai.crt / autoai.key）。
	Dir string
	// Hosts 自签证书的 SAN 列表。
	Hosts []string
}

// CertFiles 返回实际使用的证书与私钥路径：显式配置优先，否则在 Dir 下自签一份（已存在则复用）。
func (t TLS) CertFiles() (string, string, error) {
	if (t.CertFile == "") != (t.KeyFile == "") {
		return "", "", errors.New("WS_TLS_CERT 与 WS_TLS_KEY 必须同时配置")
	}
	if t.CertFile != "" && t.KeyFile != "" {
		return t.CertFile, t.KeyFile, nil
	}
	dir := strings.TrimSpace(t.Dir)
	if dir == "" {
		dir = "certs"
	}
	certFile := filepath.Join(dir, "autoai.crt")
	keyFile := filepath.Join(dir, "autoai.key")
	if fileExists(certFile) && fileExists(keyFile) {
		return certFile, keyFile, nil
	}
	if err := writeSelfSignedCert(certFile, keyFile, t.Hosts); err != nil {
		return "", "", err
	}
	return certFile, keyFile, nil
}

// loadTLS 解析 TLS 开关：WS_TLS=1 打开；显式给了证书路径也视为打开。
func loadTLS() TLS {
	certFile := strings.TrimSpace(os.Getenv("WS_TLS_CERT"))
	keyFile := strings.TrimSpace(os.Getenv("WS_TLS_KEY"))
	enabled := isTruthy(os.Getenv("WS_TLS")) || certFile != "" || keyFile != ""
	if !enabled {
		return TLS{}
	}
	return TLS{
		Enabled:  true,
		CertFile: absPath(certFile),
		KeyFile:  absPath(keyFile),
		Dir:      absPath(firstNonEmpty(os.Getenv("WS_TLS_DIR"), "certs")),
		Hosts:    tlsHosts(),
	}
}

// tlsHosts 取自签证书 SAN：WS_TLS_SAN（逗号分隔）优先，否则取 AUTH_PUBLIC_URL 的主机名。
func tlsHosts() []string {
	hosts := make([]string, 0, 2)
	for _, raw := range strings.Split(os.Getenv("WS_TLS_SAN"), ",") {
		if host := strings.TrimSpace(raw); host != "" {
			hosts = append(hosts, host)
		}
	}
	if len(hosts) > 0 {
		return hosts
	}
	if parsed, err := url.Parse(strings.TrimSpace(os.Getenv("AUTH_PUBLIC_URL"))); err == nil {
		if host := strings.TrimSpace(parsed.Hostname()); host != "" {
			return []string{host}
		}
	}
	return []string{"localhost"}
}

// writeSelfSignedCert 生成自签证书与私钥（目录不存在会自动创建）。
func writeSelfSignedCert(certFile, keyFile string, hosts []string) error {
	if len(hosts) == 0 {
		hosts = []string{"localhost"}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return fmt.Errorf("generate serial: %w", err)
	}
	template := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: hosts[0]},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(selfSignedValidDays * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, host := range hosts {
		if ip := net.ParseIP(host); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
			continue
		}
		template.DNSNames = append(template.DNSNames, host)
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return fmt.Errorf("create certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return fmt.Errorf("marshal key: %w", err)
	}
	if dir := filepath.Dir(certFile); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create cert dir: %w", err)
		}
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return fmt.Errorf("write cert: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return fmt.Errorf("write key: %w", err)
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
