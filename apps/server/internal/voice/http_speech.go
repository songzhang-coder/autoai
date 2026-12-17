package voice

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const speechHTTPTimeout = 120 * time.Second

// HTTPAPIBase 把 Realtime WS 地址收成 OpenAI 兼容 HTTP 根（…/v1）。
// 例：wss://host:8091/v1/realtime → https://host:8091/v1
func HTTPAPIBase(realtimeURL string) (string, error) {
	raw := strings.TrimSpace(realtimeURL)
	if raw == "" {
		return "", fmt.Errorf("realtime base URL 为空")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("realtime base URL: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "wss":
		u.Scheme = "https"
	case "ws":
		u.Scheme = "http"
	case "https", "http":
		// keep
	default:
		return "", fmt.Errorf("realtime base URL scheme %q", u.Scheme)
	}
	u.RawQuery = ""
	u.Fragment = ""
	path := strings.TrimSuffix(u.Path, "/")
	path = strings.TrimSuffix(path, "/realtime")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		path = "/v1"
	}
	u.Path = path
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/"), nil
}

// SpeechResult HTTP 合成结果。
type SpeechResult struct {
	Audio []byte
	MIME  string
	Ext   string
	Text  string
}

// Transcribe 用会话语音模型把音频转成文字（chat/completions + input_audio）。
func Transcribe(ctx context.Context, cfg Config, audio []byte, mime string) (string, error) {
	if len(audio) == 0 {
		return "", fmt.Errorf("audio empty")
	}
	base, err := HTTPAPIBase(cfg.BaseURL)
	if err != nil {
		return "", err
	}
	format := audioFormat(mime, "")
	b64 := base64.StdEncoding.EncodeToString(audio)
	body := map[string]any{
		"model": speechModel(cfg),
		"messages": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": "请把下面这段语音准确转写成文字。只输出转写结果，不要解释或加标点说明。"},
					{"type": "input_audio", "input_audio": map[string]any{"data": b64, "format": format}},
				},
			},
		},
		"modalities": []string{"text"},
		"max_tokens": 2048,
	}
	raw, err := postChatCompletions(ctx, base, cfg.APIKey, body)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(messageText(raw))
	if text == "" {
		return "", fmt.Errorf("转写结果为空")
	}
	return text, nil
}

// Synthesize 用会话语音模型把文字合成语音（chat/completions modalities 含 audio）。
func Synthesize(ctx context.Context, cfg Config, text string) (SpeechResult, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return SpeechResult{}, fmt.Errorf("text empty")
	}
	return completeSpeech(ctx, cfg, []map[string]any{
		{
			"role":    "user",
			"content": "请用自然口语朗读下面这段话，不要添加额外内容：\n" + text,
		},
	}, true)
}

// CompleteTurn IM 语音一轮：听用户音频，调语音模型 LLM 直接回答（只要文本，不做转写、不合成）。
func CompleteTurn(ctx context.Context, cfg Config, instructions string, audio []byte, mime string) (SpeechResult, error) {
	if len(audio) == 0 {
		return SpeechResult{}, fmt.Errorf("audio empty")
	}
	format := audioFormat(mime, "")
	b64 := base64.StdEncoding.EncodeToString(audio)
	userContent := []map[string]any{
		{"type": "text", "text": "请听这段语音并用口语直接回答。"},
		{"type": "input_audio", "input_audio": map[string]any{"data": b64, "format": format}},
	}
	messages := make([]map[string]any, 0, 2)
	if s := strings.TrimSpace(instructions); s != "" {
		messages = append(messages, map[string]any{"role": "system", "content": s})
	}
	messages = append(messages, map[string]any{"role": "user", "content": userContent})
	return completeSpeech(ctx, cfg, messages, false)
}

func completeSpeech(ctx context.Context, cfg Config, messages []map[string]any, wantAudio bool) (SpeechResult, error) {
	base, err := HTTPAPIBase(cfg.BaseURL)
	if err != nil {
		return SpeechResult{}, err
	}
	body := map[string]any{
		"model":      speechModel(cfg),
		"messages":   messages,
		"max_tokens": 4096,
	}
	if wantAudio {
		audioOpts := map[string]any{"format": "wav"}
		if v := strings.TrimSpace(cfg.Voice); v != "" {
			audioOpts["voice"] = v
		}
		body["modalities"] = []string{"text", "audio"}
		body["audio"] = audioOpts
	} else {
		body["modalities"] = []string{"text"}
	}
	raw, err := postChatCompletions(ctx, base, cfg.APIKey, body)
	if err != nil {
		return SpeechResult{}, err
	}
	outText := strings.TrimSpace(messageText(raw))
	msg := messageObj(raw)
	if outText == "" {
		outText = strings.TrimSpace(nestedString(msg, "audio", "transcript"))
	}
	if !wantAudio {
		if outText == "" {
			return SpeechResult{}, fmt.Errorf("语音模型未返回文本")
		}
		return SpeechResult{Text: outText}, nil
	}
	audioB64 := strings.TrimSpace(nestedString(msg, "audio", "data"))
	if audioB64 == "" {
		return SpeechResult{}, fmt.Errorf("合成响应缺少 audio.data")
	}
	bin, err := base64.StdEncoding.DecodeString(audioB64)
	if err != nil {
		return SpeechResult{}, fmt.Errorf("audio.data base64: %w", err)
	}
	if len(bin) == 0 {
		return SpeechResult{}, fmt.Errorf("合成音频为空")
	}
	format := strings.ToLower(strings.TrimSpace(nestedString(msg, "audio", "format")))
	if format == "" {
		format = "wav"
	}
	mime, ext := formatMIMEExt(format)
	return SpeechResult{Audio: bin, MIME: mime, Ext: ext, Text: outText}, nil
}

func speechModel(cfg Config) string {
	if m := strings.TrimSpace(cfg.Model); m != "" {
		return m
	}
	return "qwen3-omni"
}

func audioFormat(mime, name string) string {
	m := strings.ToLower(strings.Split(strings.TrimSpace(mime), ";")[0])
	switch m {
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "wav"
	case "audio/mpeg", "audio/mp3":
		return "mp3"
	case "audio/mp4", "audio/m4a", "audio/x-m4a":
		return "m4a"
	case "audio/ogg", "audio/opus":
		return "ogg"
	case "audio/webm":
		return "webm"
	case "audio/amr", "audio/amr-wb":
		return "amr"
	case "audio/flac":
		return "flac"
	}
	lower := strings.ToLower(name)
	for _, ext := range []string{".wav", ".mp3", ".m4a", ".ogg", ".webm", ".amr", ".flac"} {
		if strings.HasSuffix(lower, ext) {
			return strings.TrimPrefix(ext, ".")
		}
	}
	return "wav"
}

func formatMIMEExt(format string) (mime, ext string) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "mp3", "mpeg":
		return "audio/mpeg", ".mp3"
	case "m4a", "mp4":
		return "audio/mp4", ".m4a"
	case "ogg", "opus":
		return "audio/ogg", ".ogg"
	case "webm":
		return "audio/webm", ".webm"
	case "flac":
		return "audio/flac", ".flac"
	default:
		return "audio/wav", ".wav"
	}
}

func postChatCompletions(ctx context.Context, base, apiKey string, body map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if k := strings.TrimSpace(apiKey); k != "" {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	client := &http.Client{
		Timeout: speechHTTPTimeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("voice http: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("voice http %d: %s", resp.StatusCode, truncateErr(string(data)))
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("voice http json: %w", err)
	}
	if errMsg := nestedString(out, "error", "message"); errMsg != "" {
		return nil, fmt.Errorf("voice http: %s", errMsg)
	}
	return out, nil
}

func messageObj(raw map[string]any) map[string]any {
	choices, _ := raw["choices"].([]any)
	if len(choices) == 0 {
		return map[string]any{}
	}
	first, _ := choices[0].(map[string]any)
	msg, _ := first["message"].(map[string]any)
	if msg == nil {
		return map[string]any{}
	}
	return msg
}

func messageText(raw map[string]any) string {
	msg := messageObj(raw)
	switch v := msg["content"].(type) {
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, part := range v {
			row, _ := part.(map[string]any)
			if strings.TrimSpace(fmt.Sprint(row["type"])) == "text" {
				b.WriteString(fmt.Sprint(row["text"]))
			}
		}
		return b.String()
	default:
		return ""
	}
}

func nestedString(obj map[string]any, keys ...string) string {
	cur := any(obj)
	for _, key := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = m[key]
	}
	switch v := cur.(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	default:
		if v == nil {
			return ""
		}
		return fmt.Sprint(v)
	}
}

func truncateErr(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 400 {
		return s[:400]
	}
	return s
}
