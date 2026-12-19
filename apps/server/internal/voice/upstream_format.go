package voice

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

func formatUpstreamError(raw any) error {
	text := strings.TrimSpace(fmt.Sprint(raw))
	if m, ok := raw.(map[string]any); ok {
		if msg, _ := m["message"].(string); strings.TrimSpace(msg) != "" {
			text = strings.TrimSpace(msg)
		}
		if code, _ := m["code"].(string); strings.TrimSpace(code) != "" && !strings.Contains(text, code) {
			text = strings.TrimSpace(code) + ": " + text
		}
	}
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "capacity_exhausted"), strings.Contains(low, "resource_exhausted"):
		return ErrDuplexBusy
	case strings.Contains(low, "server_vad_unavailable"):
		return errors.New("上游未就绪 server_vad（请安装 vllm-omni[server-vad] 并重启）")
	default:
		if text == "" || text == "<nil>" {
			return errors.New("上游语音错误")
		}
		return fmt.Errorf("上游语音错误: %s", text)
	}
}

// realtimeDialURL 把 baseUrl 规范成 wss，并在缺省时附上 ?model=（对齐 OpenAI Realtime / Qwen3-Omni 验通 URL）。
func realtimeDialURL(baseURL, model string) (string, error) {
	raw := strings.TrimSpace(baseURL)
	if raw == "" {
		return "", errors.New("realtime base URL empty")
	}
	if strings.HasPrefix(raw, "http://") {
		raw = "ws://" + strings.TrimPrefix(raw, "http://")
	}
	if strings.HasPrefix(raw, "https://") {
		raw = "wss://" + strings.TrimPrefix(raw, "https://")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("realtime base URL: %w", err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return "", fmt.Errorf("realtime base URL scheme %q", u.Scheme)
	}
	model = strings.TrimSpace(model)
	if model != "" && u.Query().Get("model") == "" {
		q := u.Query()
		q.Set("model", model)
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

func codecFormat(codec string) string {
	c := strings.ToLower(strings.TrimSpace(codec))
	switch {
	case strings.Contains(c, "pcmu"), strings.Contains(c, "ulaw"), strings.Contains(c, "μ-law"):
		return "g711_ulaw"
	case strings.Contains(c, "pcma"), strings.Contains(c, "alaw"):
		return "g711_alaw"
	default:
		return "pcm16"
	}
}

// codecSampleRate 从 pcm16@16k / pcmu@8k 解析采样率；缺省用 fallback。
func codecSampleRate(codec string, fallback int) int {
	c := strings.ToLower(strings.TrimSpace(codec))
	if i := strings.LastIndex(c, "@"); i >= 0 && i+1 < len(c) {
		num := strings.TrimSpace(c[i+1:])
		num = strings.TrimSuffix(num, "hz")
		mult := 1
		if strings.HasSuffix(num, "k") {
			num = strings.TrimSuffix(num, "k")
			mult = 1000
		}
		var n int
		for _, ch := range num {
			if ch < '0' || ch > '9' {
				n = 0
				break
			}
			n = n*10 + int(ch-'0')
		}
		if n > 0 {
			return n * mult
		}
	}
	if fallback > 0 {
		return fallback
	}
	return 16000
}

func responseStatus(msg map[string]any) string {
	resp, _ := msg["response"].(map[string]any)
	if resp == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(fmt.Sprint(resp["status"])))
}

func imageItemID(msg map[string]any) (string, bool) {
	item, _ := msg["item"].(map[string]any)
	if item == nil {
		return "", false
	}
	content, _ := item["content"].([]any)
	image := false
	for _, raw := range content {
		part, _ := raw.(map[string]any)
		if part == nil {
			continue
		}
		if fmt.Sprint(part["type"]) == "input_image" {
			image = true
			break
		}
	}
	if !image {
		return "", false
	}
	id, _ := item["id"].(string)
	id = strings.TrimSpace(id)
	return id, id != ""
}

func isSoftUpstreamError(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "cancelled call") ||
		strings.Contains(low, "canceled call") ||
		strings.Contains(low, "belongs to a cancelled") ||
		strings.Contains(low, "belongs to a canceled") ||
		strings.Contains(low, "no active response") ||
		strings.Contains(low, "not active") ||
		strings.Contains(low, "nothing to cancel")
}
