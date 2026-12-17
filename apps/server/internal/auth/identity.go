package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"

	"autoai/agent/internal/common/app"
)

const (
	// ProviderSSO 是企业 SSO。
	ProviderSSO = "sso"
	// ProviderGoogle 是 Google 账号。
	ProviderGoogle = "google"
)

// NormalizeEmail 规范化邮箱：去空白、转小写。
func NormalizeEmail(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ssoMailDomain 返回配置的企业邮局域名（含前导 @）；未配置则空串。
// 环境变量 SSO_MAIL_DOMAIN，例如 example.com 或 @example.com。
func ssoMailDomain() string {
	raw := strings.TrimSpace(os.Getenv("SSO_MAIL_DOMAIN"))
	if raw == "" {
		return ""
	}
	raw = strings.ToLower(raw)
	if !strings.HasPrefix(raw, "@") {
		raw = "@" + raw
	}
	return raw
}

// DomainAccountFromSSOEmail 从企业邮局域名取出可作工作区 ID 的域账号；否则空串。
func DomainAccountFromSSOEmail(email string) string {
	domain := ssoMailDomain()
	if domain == "" {
		return ""
	}
	email = NormalizeEmail(email)
	if !strings.HasSuffix(email, domain) {
		return ""
	}
	local := strings.TrimSuffix(email, domain)
	if local == "" {
		return ""
	}
	if _, err := app.NormalizeWorkspaceUserID(local); err != nil {
		return ""
	}
	return local
}

// WorkspaceUserIDForSSO 将 OIDC subject 映射为工作区用户 ID。
// 优先企业邮局域账号；否则若 sub 本身可作 ID 则用之；再否则 s_ + sub 短哈希。
func WorkspaceUserIDForSSO(sub, email string) (string, error) {
	if acc := DomainAccountFromSSOEmail(email); acc != "" {
		return acc, nil
	}
	sub = strings.TrimSpace(sub)
	if sub == "" {
		return "", errInvalidOIDCSubject
	}
	if id, err := app.NormalizeWorkspaceUserID(sub); err == nil {
		return id, nil
	}
	sum := sha256.Sum256([]byte("oidc:" + sub))
	return app.NormalizeWorkspaceUserID("s_" + hex.EncodeToString(sum[:8]))
}

var errInvalidOIDCSubject = errString("oidc subject is required")

// WorkspaceUserIDForGoogle 为 Google 账号生成稳定工作区 ID。
// 企业邮箱与域账号对齐，便于与企业 SSO 合并；其它账号用 g_ + sub 短哈希。
func WorkspaceUserIDForGoogle(sub, email string) (string, error) {
	if acc := DomainAccountFromSSOEmail(email); acc != "" {
		return acc, nil
	}
	sub = strings.TrimSpace(sub)
	if sub == "" {
		return "", errInvalidGoogleSubject
	}
	sum := sha256.Sum256([]byte("google:" + sub))
	id := "g_" + hex.EncodeToString(sum[:8])
	return app.NormalizeWorkspaceUserID(id)
}

var errInvalidGoogleSubject = errString("google subject is required")

type errString string

func (e errString) Error() string { return string(e) }
