package desktop

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"autoai/agent/internal/common/httpx"
)

// handleRCIce 返回 WebRTC ICE/TURN 配置；无 TURN 环境变量时仍给公共 STUN。
// 环境变量：
//
//	AUTOAI_TURN_URLS      逗号分隔，如 turn:turn.example:3478?transport=udp
//	AUTOAI_TURN_USER      静态用户名（与 SECRET 二选一）
//	AUTOAI_TURN_PASS      静态密码
//	AUTOAI_TURN_SECRET    coturn 共享密钥时发时效用户名
//	AUTOAI_STUN_URLS      可选，默认 Google STUN
func (m *Module) handleRCIce(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	// 扁平 JSON（勿套 data）：插件按顶层 iceServers 读取。
	httpx.JSON(w, http.StatusOK, buildRCIcePayload())
}

// buildRCIcePayload 生成浏览器侧 ICE。远控 WS 建链时也会推 type=ice。
// 正路径：有 TURN 时浏览器只走 relay；设备侧 runtime 宣告 host，由 TURN 转到设备局域网。
func buildRCIcePayload() map[string]any {
	servers := make([]map[string]any, 0, 2)
	turnURLs := splitURLs(os.Getenv("AUTOAI_TURN_URLS"))
	policy := strings.TrimSpace(os.Getenv("AUTOAI_ICE_TRANSPORT_POLICY"))
	if len(turnURLs) > 0 {
		user := strings.TrimSpace(os.Getenv("AUTOAI_TURN_USER"))
		pass := strings.TrimSpace(os.Getenv("AUTOAI_TURN_PASS"))
		secret := strings.TrimSpace(os.Getenv("AUTOAI_TURN_SECRET"))
		if secret != "" {
			// coturn 标准时效凭证：user = expiry:autoai，password = base64(hmac-sha1(secret, user))
			exp := time.Now().Add(12 * time.Hour).Unix()
			user = strconv.FormatInt(exp, 10) + ":autoai"
			mac := hmac.New(sha1.New, []byte(secret))
			_, _ = mac.Write([]byte(user))
			pass = base64.StdEncoding.EncodeToString(mac.Sum(nil))
		}
		entry := map[string]any{"urls": turnURLs}
		if user != "" {
			entry["username"] = user
			entry["credential"] = pass
		}
		servers = append(servers, entry)
		if policy == "" {
			policy = "relay"
		}
	} else {
		stun := splitURLs(os.Getenv("AUTOAI_STUN_URLS"))
		if len(stun) == 0 {
			stun = []string{"stun:stun.l.google.com:19302"}
		}
		for _, u := range stun {
			servers = append(servers, map[string]any{"urls": u})
		}
		if policy == "" {
			policy = "all"
		}
	}
	return map[string]any{
		"ok":                 true,
		"iceServers":         servers,
		"iceTransportPolicy": policy,
	}
}

func splitURLs(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
