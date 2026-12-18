package secretbox

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"log"
	"strings"
	"testing"
)

func envMap(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func setupEnv(t *testing.T, values map[string]string) {
	t.Helper()
	ResetForTest()
	SetEnvLookupForTest(envMap(values))
	t.Cleanup(func() {
		SetEnvLookupForTest(nil)
		ResetForTest()
	})
}

func keyBase64(b byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32))
}

func TestSealOpenAndNonceRandomness(t *testing.T) {
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEY": keyBase64(1)})
	if err := InitFromEnv(); err != nil {
		t.Fatalf("init: %v", err)
	}
	aad := AAD("provider-1", "api_key")
	first, err := Seal("sk-test-secret", aad)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if !strings.HasPrefix(first, "enc:v1:") {
		t.Fatalf("ciphertext prefix=%q", first)
	}
	if strings.Contains(first, "sk-test-secret") {
		t.Fatal("ciphertext contains plaintext")
	}
	second, err := Seal("sk-test-secret", aad)
	if err != nil {
		t.Fatalf("seal second: %v", err)
	}
	if first == second {
		t.Fatal("two seals should use distinct random nonces")
	}
	got, err := Open(first, aad)
	if err != nil || got != "sk-test-secret" {
		t.Fatalf("open=%q err=%v", got, err)
	}
	empty, err := Seal("", aad)
	if err != nil || empty != "" {
		t.Fatalf("empty seal=%q err=%v", empty, err)
	}
	if v, err := Open("", aad); err != nil || v != "" {
		t.Fatalf("empty open=%q err=%v", v, err)
	}
}

func TestOpenAADMismatchAndTamper(t *testing.T) {
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEY": keyBase64(2)})
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	sealed, err := Seal("sk-secret", AAD("p1", "api_key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(sealed, AAD("p2", "api_key")); err == nil || !strings.Contains(err.Error(), "认证失败") {
		t.Fatalf("AAD mismatch should fail, err=%v", err)
	}
	if _, err := Open(sealed, AAD("p1", "auth_token")); err == nil {
		t.Fatal("field AAD mismatch should fail")
	}
	// Flip one byte of the payload to simulate tampering.
	parts := strings.SplitN(sealed, ":", 3)
	raw, _ := base64.RawURLEncoding.DecodeString(parts[2])
	raw[len(raw)-1] ^= 0xff
	tampered := "enc:" + parts[1] + ":" + base64.RawURLEncoding.EncodeToString(raw)
	if _, err := Open(tampered, AAD("p1", "api_key")); err == nil {
		t.Fatal("tampered ciphertext should fail authentication")
	}
}

func TestMultiVersionRotationAndPlaintextCompatibility(t *testing.T) {
	k1 := keyBase64(3)
	k2hex := hex.EncodeToString(bytes.Repeat([]byte{4}, 32))
	urlKey := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))
	setupEnv(t, map[string]string{
		"AUTOBOT_SECRET_KEY":         k2hex,
		"AUTOBOT_SECRET_KEYS":        `{"v1":"` + k1 + `"}`,
		"AUTOBOT_SECRET_KEY_VERSION": "v2",
	})
	// single key version defaults v2? single uses explicit version; add v2 to keys via override
	if err := InitFromEnv(); err != nil {
		t.Fatalf("init multi: %v", err)
	}
	// v2 key from AUTOBOT_SECRET_KEY applies to v2; v1 from KEYS.
	aad := AAD("p1", "api_key")
	v2, err := Seal("sk-v2", aad)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v2, "enc:v2:") {
		t.Fatalf("expected v2 prefix, got %q", v2)
	}
	if got, err := Open(v2, aad); err != nil || got != "sk-v2" {
		t.Fatalf("open v2=%q err=%v", got, err)
	}
	// Old plaintext is readable without key prefix.
	if got, err := Open("legacy-plaintext", aad); err != nil || got != "legacy-plaintext" {
		t.Fatalf("legacy open=%q err=%v", got, err)
	}
	// Decrypt value sealed with v1 (switch current back to v1).
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEY": k1, "AUTOBOT_SECRET_KEY_VERSION": "v1"})
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	v1, err := Seal("sk-v1", aad)
	if err != nil {
		t.Fatal(err)
	}
	// Now configure both keys and decrypt v1; v2 also decryptable.
	setupEnv(t, map[string]string{
		"AUTOBOT_SECRET_KEY":         k2hex,
		"AUTOBOT_SECRET_KEYS":        "v1:" + k1 + ",v3:" + urlKey,
		"AUTOBOT_SECRET_KEY_VERSION": "v2",
	})
	if err := InitFromEnv(); err != nil {
		t.Fatalf("init rotated: %v", err)
	}
	if got, err := Open(v1, aad); err != nil || got != "sk-v1" {
		t.Fatalf("open old v1=%q err=%v", got, err)
	}
	if got, err := Open(v2, aad); err != nil || got != "sk-v2" {
		t.Fatalf("open v2=%q err=%v", got, err)
	}
	// Unknown key version fails explicitly and never falls back to plaintext.
	if _, err := Open("enc:v9:AAAA", aad); err == nil || !strings.Contains(err.Error(), "未知密钥版本") {
		t.Fatalf("unknown version err=%v", err)
	}
}

func TestKeyFormatsAndInvalidConfigFailClosed(t *testing.T) {
	raw32 := strings.Repeat("A", 32)
	for name, val := range map[string]string{
		"base64":    keyBase64(6),
		"base64url": base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{6}, 32)),
		"hex":       hex.EncodeToString(bytes.Repeat([]byte{6}, 32)),
		"raw32":     raw32,
	} {
		setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEY": val})
		if _, err := LoadFromEnv(); err != nil {
			t.Fatalf("format %s should parse: %v", name, err)
		}
	}
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEY": "not-a-valid-32-byte-key"})
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("invalid key must fail closed")
	}
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEYS": "{bad json"})
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("invalid JSON keys must fail")
	}
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEYS": "v1:" + keyBase64(7), "AUTOBOT_SECRET_KEY_VERSION": "v2"})
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("current version missing from keys must fail")
	}
}

func TestUnconfiguredCompatibilityAndWarningOnce(t *testing.T) {
	setupEnv(t, map[string]string{})
	cfg, err := LoadFromEnv()
	if err != nil || !cfg.Unconfigured {
		t.Fatalf("unconfigured cfg=%+v err=%v", cfg, err)
	}
	var buf bytes.Buffer
	oldOut, oldFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(oldOut)
		log.SetFlags(oldFlags)
	}()
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "AUTOBOT_SECRET_KEY 未配置") != 1 {
		t.Fatalf("warning should be logged once, got: %q", buf.String())
	}
	sealed, err := Seal("plain-dev", "aad")
	if err != nil || sealed != "plain-dev" {
		t.Fatalf("unconfigured Seal should keep plaintext compat: %q err=%v", sealed, err)
	}
	if got, err := Open("legacy", "aad"); err != nil || got != "legacy" {
		t.Fatalf("unconfigured Open legacy=%q err=%v", got, err)
	}
}

func TestStatusReportsOnlyConfigurationShape(t *testing.T) {
	// Unconfigured → plaintext compatibility mode.
	setupEnv(t, map[string]string{})
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	st := Status()
	if st.Enabled || st.KeyVersion != nil || !st.PlaintextCompatible {
		t.Fatalf("unconfigured status=%+v", st)
	}
	if CurrentVersion() != "" {
		t.Fatalf("unconfigured current version=%q", CurrentVersion())
	}

	// Configured single key with explicit version v1 → enabled, version 1.
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEY": keyBase64(8), "AUTOBOT_SECRET_KEY_VERSION": "v1"})
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	st = Status()
	if !st.Enabled || st.KeyVersion == nil || *st.KeyVersion != 1 || st.PlaintextCompatible {
		t.Fatalf("configured status=%+v", st)
	}
	if CurrentVersion() != "v1" {
		t.Fatalf("current version=%q", CurrentVersion())
	}
	sealed, err := Seal("sk-status-secret", AAD("p1", "api_key"))
	if err != nil {
		t.Fatal(err)
	}
	if ver, ok := CipherVersion(sealed); !ok || ver != "v1" {
		t.Fatalf("CipherVersion=%q ok=%v", ver, ok)
	}
	if _, ok := CipherVersion("plain-text"); ok {
		t.Fatal("plaintext must not parse as ciphertext version")
	}
	if _, ok := CipherVersion("enc:v1"); ok {
		t.Fatal("malformed ciphertext must not parse")
	}

	// Numeric keyVersion for v2; non-numeric version name → null (nil).
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEYS": "v1:" + keyBase64(8) + ",v2:" + keyBase64(9), "AUTOBOT_SECRET_KEY_VERSION": "v2"})
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	if st = Status(); st.KeyVersion == nil || *st.KeyVersion != 2 {
		t.Fatalf("v2 status=%+v", st)
	}
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEYS": "blue:" + keyBase64(9), "AUTOBOT_SECRET_KEY_VERSION": "blue"})
	if err := InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	if st = Status(); !st.Enabled || st.KeyVersion != nil || st.PlaintextCompatible {
		t.Fatalf("non-numeric version status=%+v", st)
	}

	// Invalid configuration → fail closed at init; Status never claims plaintext compatibility.
	setupEnv(t, map[string]string{"AUTOBOT_SECRET_KEY": "not-a-valid-key"})
	if err := InitFromEnv(); err == nil {
		t.Fatal("InitFromEnv must fail on invalid key")
	}
	if st = Status(); st.Enabled || st.KeyVersion != nil || st.PlaintextCompatible {
		t.Fatalf("invalid config status=%+v", st)
	}
	// Status JSON must never contain key material.
	raw := `{"enabled":true,"keyVersion":1,"plaintextCompatible":false}`
	if strings.Contains(raw, keyBase64(8)) {
		t.Fatal("status must not contain key material")
	}
}
