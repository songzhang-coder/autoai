// Package secretbox 提供模型服务商密钥的静态加密/解密（AES-256-GCM）。
//
// 主密钥来自环境变量 AUTOBOT_SECRET_KEY（单密钥）与 AUTOBOT_SECRET_KEYS（多版本）。
// 密文格式：enc:<version>:<base64url(nonce||ciphertext||tag)>；无 enc: 前缀的值按旧明文兼容读取。
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const prefix = "enc:"

var (
	mu       sync.RWMutex
	current  *keyring
	warnOnce sync.Once
)

type keyring struct {
	keys    map[string][]byte
	current string
	warn    bool
}

// Config 是加载后的密钥环（测试可直接使用，不依赖全局状态）。
type Config struct {
	Keys         map[string][]byte
	Current      string
	Unconfigured bool
}

// LoadFromEnv 解析 AUTOBOT_SECRET_KEY / AUTOBOT_SECRET_KEYS / AUTOBOT_SECRET_KEY_VERSION。
// 未配置任何主密钥时返回 Unconfigured=true（兼容明文模式）；配置了但无法解析则返回 error（调用方应 fail closed）。
func LoadFromEnv() (Config, error) {
	keys := map[string][]byte{}
	version := strings.TrimSpace(getenv("AUTOBOT_SECRET_KEY_VERSION"))
	single := strings.TrimSpace(getenv("AUTOBOT_SECRET_KEY"))
	multi := strings.TrimSpace(getenv("AUTOBOT_SECRET_KEYS"))

	if multi != "" {
		parsed, err := parseKeys(multi)
		if err != nil {
			return Config{}, fmt.Errorf("AUTOBOT_SECRET_KEYS: %w", err)
		}
		for k, v := range parsed {
			keys[k] = v
		}
	}
	if single != "" {
		key, err := parseKey(single)
		if err != nil {
			return Config{}, fmt.Errorf("AUTOBOT_SECRET_KEY: %w", err)
		}
		v := version
		if v == "" {
			v = "v1"
		}
		keys[v] = key
	}
	if len(keys) == 0 {
		return Config{Unconfigured: true}, nil
	}
	if err := validateVersion(version); err != nil {
		return Config{}, fmt.Errorf("AUTOBOT_SECRET_KEY_VERSION: %w", err)
	}
	if version == "" {
		if _, ok := keys["v1"]; ok {
			version = "v1"
		} else {
			names := make([]string, 0, len(keys))
			for name := range keys {
				names = append(names, name)
			}
			sort.Strings(names)
			version = names[0]
		}
	}
	if _, ok := keys[version]; !ok {
		return Config{}, fmt.Errorf("AUTOBOT_SECRET_KEY_VERSION=%q 不在配置的密钥版本中（可用: %s）", version, strings.Join(sortedKeys(keys), ", "))
	}
	return Config{Keys: keys, Current: version}, nil
}

func getenv(name string) string {
	// 通过间接函数便于测试替换（默认读取 os.Getenv）。
	return envLookup(name)
}

var envLookup = os.Getenv

// SetEnvLookupForTest 允许测试注入环境变量读取函数；传 nil 恢复默认（os.Getenv）。
func SetEnvLookupForTest(fn func(string) string) {
	if fn == nil {
		envLookup = os.Getenv
		return
	}
	envLookup = fn
}

func sortedKeys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func validateVersion(v string) error {
	if v == "" {
		return nil
	}
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return fmt.Errorf("版本名 %q 含非法字符（允许字母/数字/_-）", v)
	}
	return nil
}

func parseKeys(raw string) (map[string][]byte, error) {
	out := map[string][]byte{}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]string
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return nil, fmt.Errorf("JSON 格式无效")
		}
		for name, val := range obj {
			if err := validateVersion(name); err != nil || name == "" {
				return nil, fmt.Errorf("版本名 %q 无效", name)
			}
			key, err := parseKey(val)
			if err != nil {
				return nil, fmt.Errorf("版本 %q 的密钥无效", name)
			}
			out[name] = key
		}
		if len(out) == 0 {
			return nil, errors.New("至少需要一个版本密钥")
		}
		return out, nil
	}
	// 支持 v1:<key>,v2:<key>（逗号/分号/空白分隔）
	fields := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t'
	})
	if len(fields) == 0 {
		return nil, errors.New("格式无效")
	}
	for _, item := range fields {
		name, val, ok := strings.Cut(item, ":")
		name = strings.TrimSpace(name)
		val = strings.TrimSpace(val)
		if !ok || name == "" || val == "" {
			return nil, fmt.Errorf("条目 %q 需为 <version>:<key>", item)
		}
		if err := validateVersion(name); err != nil {
			return nil, err
		}
		key, err := parseKey(val)
		if err != nil {
			return nil, fmt.Errorf("版本 %q 的密钥无效", name)
		}
		out[name] = key
	}
	if len(out) == 0 {
		return nil, errors.New("至少需要一个版本密钥")
	}
	return out, nil
}

// parseKey 接受 base64 / base64url（含或不含 padding）/ hex，或原始 32 字节字符串；结果必须为 32 字节。
func parseKey(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("密钥为空")
	}
	candidates := [][]byte{}
	if len(s) == 64 || len(s) == 32 {
		if b, err := hex.DecodeString(s); err == nil {
			candidates = append(candidates, b)
		}
	}
	if len(s) == 32 {
		candidates = append(candidates, []byte(s))
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(s); err == nil {
			candidates = append(candidates, b)
		}
	}
	for _, b := range candidates {
		if len(b) == 32 {
			return b, nil
		}
	}
	return nil, errors.New("密钥必须为 32 字节（支持 base64/base64url/hex，或 32 字符原始字符串）")
}

// InitFromEnv 加载环境变量并写入全局密钥环；密钥配置无效时返回错误（启动应 fail closed）。
// 未配置主密钥时返回 nil 并只打印一次 warning（兼容旧明文模式）。
func InitFromEnv() error {
	cfg, err := LoadFromEnv()
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if cfg.Unconfigured {
		current = nil
		warnOnce.Do(func() {
			log.Printf("WARNING: AUTOBOT_SECRET_KEY 未配置；模型服务商密钥将以明文保存（仅建议开发环境；生产请配置 32 字节主密钥）")
		})
		return nil
	}
	current = &keyring{keys: cfg.Keys, current: cfg.Current}
	return nil
}

// ResetForTest 清空全局密钥环与 warning 状态（仅测试使用）。
func ResetForTest() {
	mu.Lock()
	current = nil
	warnOnce = sync.Once{}
	mu.Unlock()
}

func global() (*keyring, error) {
	mu.RLock()
	kr := current
	mu.RUnlock()
	if kr != nil {
		return kr, nil
	}
	// 未显式 InitFromEnv 时按环境变量懒加载一次。
	cfg, err := LoadFromEnv()
	if err != nil {
		return nil, err
	}
	if cfg.Unconfigured {
		return nil, nil
	}
	kr = &keyring{keys: cfg.Keys, current: cfg.Current}
	mu.Lock()
	if current == nil {
		current = kr
	}
	cr := current
	mu.Unlock()
	return cr, nil
}

// Seal 加密明文；空串保持空串；未配置主密钥时按兼容模式返回原明文。
func Seal(plaintext, aad string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	kr, err := global()
	if err != nil {
		return "", err
	}
	if kr == nil {
		return plaintext, nil
	}
	return kr.seal(plaintext, aad)
}

// Open 解密值；空串返回空串；无 enc: 前缀按旧明文兼容返回；未知版本/认证失败返回明确错误。
func Open(value, aad string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, prefix) {
		return value, nil
	}
	kr, err := global()
	if err != nil {
		return "", err
	}
	if kr == nil {
		return "", errors.New("secretbox: 遇到加密值但未配置 AUTOBOT_SECRET_KEY")
	}
	return kr.open(value, aad)
}

func (k *keyring) seal(plaintext, aad string) (string, error) {
	block, err := aes.NewCipher(k.keys[k.current])
	if err != nil {
		return "", errors.New("secretbox: 初始化 AES 失败")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", errors.New("secretbox: 初始化 GCM 失败")
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", errors.New("secretbox: 生成 nonce 失败")
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), []byte(aad))
	buf := make([]byte, 0, len(nonce)+len(sealed))
	buf = append(buf, nonce...)
	buf = append(buf, sealed...)
	return prefix + k.current + ":" + base64.RawURLEncoding.EncodeToString(buf), nil
}

func (k *keyring) open(value, aad string) (string, error) {
	rest := strings.TrimPrefix(value, prefix)
	version, payload, ok := strings.Cut(rest, ":")
	if !ok || version == "" || payload == "" {
		return "", errors.New("secretbox: 密文格式无效")
	}
	key, ok := k.keys[version]
	if !ok {
		return "", fmt.Errorf("secretbox: 未知密钥版本 %q", version)
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", errors.New("secretbox: 密文编码无效")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", errors.New("secretbox: 初始化 AES 失败")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", errors.New("secretbox: 初始化 GCM 失败")
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return "", errors.New("secretbox: 密文长度无效")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(aad))
	if err != nil {
		return "", errors.New("secretbox: 密文认证失败（密钥版本/AAD 不匹配或密文被篡改）")
	}
	return string(plain), nil
}

// IsEncrypted 判断值是否带加密前缀。
func IsEncrypted(value string) bool { return strings.HasPrefix(value, prefix) }

// CipherVersion 解析密文里的密钥版本名；非密文返回 ok=false。
func CipherVersion(value string) (string, bool) {
	if !strings.HasPrefix(value, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(value, prefix)
	version, payload, ok := strings.Cut(rest, ":")
	if !ok || version == "" || payload == "" {
		return "", false
	}
	return version, true
}

// CurrentVersion 返回当前写入使用的密钥版本名；未配置主密钥时返回空串。
func CurrentVersion() string {
	kr, err := global()
	if err != nil || kr == nil {
		return ""
	}
	return kr.current
}

// EncryptionStatus 是可观测的加密状态；只描述配置形态，绝不包含任何密钥或密文。
type EncryptionStatus struct {
	Enabled             bool `json:"enabled"`
	KeyVersion          *int `json:"keyVersion"`
	PlaintextCompatible bool `json:"plaintextCompatible"`
}

// Status 返回当前密钥环状态：
//   - 已配置主密钥：Enabled=true、PlaintextCompatible=false，KeyVersion 为当前版本号（如 v1 → 1，非数字版本为 null）；
//   - 未配置主密钥：Enabled=false、KeyVersion=null、PlaintextCompatible=true（明文兼容模式）；
//   - 密钥配置非法：Enabled=false、KeyVersion=null、PlaintextCompatible=false（启动阶段已 fail closed，正常不会到达）。
func Status() EncryptionStatus {
	kr, err := global()
	if err != nil {
		return EncryptionStatus{Enabled: false, KeyVersion: nil, PlaintextCompatible: false}
	}
	if kr == nil {
		return EncryptionStatus{Enabled: false, KeyVersion: nil, PlaintextCompatible: true}
	}
	return EncryptionStatus{Enabled: true, KeyVersion: versionNumber(kr.current), PlaintextCompatible: false}
}

// versionNumber 把版本名转换为数字（v1 → 1、1 → 1、v12 → 12）；非数字版本返回 nil。
func versionNumber(version string) *int {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

// AAD 生成模型服务商字段的 AAD：llm_providers:<id>:<field>。
func AAD(providerID, field string) string {
	return "llm_providers:" + strings.TrimSpace(providerID) + ":" + strings.TrimSpace(field)
}
