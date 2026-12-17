package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var (
	errCursorProtocol = errors.New("cursor 协议由 Go Cursor ACP 基座承接，不在本仓 Transport 中实现")
	// ErrPromptTooLong 表示上下文超窗（413 / prompt_too_long / context_length_exceeded）。
	ErrPromptTooLong = errors.New("prompt_too_long")
	// ErrRateLimited 表示重试耗尽后的 429/529。
	ErrRateLimited = errors.New("rate_limited")
	// ErrEmptyOutput 模型正常结束但没有返回正文，调用方按可恢复错误续跑。
	ErrEmptyOutput = errors.New("empty_output")
	// ErrUnavailable 上游 503 / RetriableError，调用方按可恢复错误续跑。
	ErrUnavailable = errors.New("unavailable")
)

func unsupportedProtocol(p string) error {
	return fmt.Errorf("unsupported llm protocol: %s", p)
}

const maxRateLimitRetries = 3
const maxRetryAfter = 30 * time.Second

func newHTTPClient() *http.Client {
	return &http.Client{Timeout: 0}
}

func doStreamPOST(ctx context.Context, url string, headers map[string]string, body any) (io.ReadCloser, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		for k, v := range headers {
			if strings.TrimSpace(k) != "" && v != "" {
				req.Header.Set(k, v)
			}
		}
		resp, err := newHTTPClient().Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == 429 || resp.StatusCode == 529 {
			retryAfter, hasRetry := parseRetryAfter(resp.Header.Get("Retry-After"))
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
			_ = resp.Body.Close()
			if attempt == maxRateLimitRetries {
				return nil, classifyHTTPError(resp.StatusCode, b)
			}
			wait := retryAfter
			if !hasRetry {
				wait = time.Duration(1<<attempt) * time.Second
			}
			if wait > maxRetryAfter {
				wait = maxRetryAfter
			}
			if err := sleepCtx(ctx, wait); err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			defer resp.Body.Close()
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
			return nil, classifyHTTPError(resp.StatusCode, b)
		}
		return resp.Body, nil
	}
}

func classifyHTTPError(status int, body []byte) error {
	text := strings.TrimSpace(string(body))
	msg := fmt.Sprintf("llm http %d: %s", status, text)
	if isPromptTooLong(status, text) {
		return fmt.Errorf("%w: %s", ErrPromptTooLong, msg)
	}
	if status == 429 || status == 529 {
		return fmt.Errorf("%w: %s", ErrRateLimited, msg)
	}
	return errors.New(msg)
}

func isPromptTooLong(status int, body string) bool {
	if status == 413 {
		return true
	}
	lower := strings.ToLower(body)
	// 兼容 OpenAI / Anthropic / DeepSeek / glm / Cursor 网关等多家返回：
	// - "prompt_too_long" / "context_length_exceeded"
	// - "context length"（空格）+ "longer than" / "exceed(s)" / "exceeded"
	// - "maximum context length"
	// - "exceeds the context window"（Cursor / zyuncs 网关 502）
	if strings.Contains(lower, "prompt_too_long") ||
		strings.Contains(lower, "context_length_exceeded") {
		return true
	}
	if strings.Contains(lower, "context length") &&
		(strings.Contains(lower, "longer than") ||
			strings.Contains(lower, "exceed") ||
			strings.Contains(lower, "maximum context length")) {
		return true
	}
	if strings.Contains(lower, "context window") && strings.Contains(lower, "exceed") {
		return true
	}
	// glm / 部分网关：Prompt exceeds max length
	if strings.Contains(lower, "exceed") && strings.Contains(lower, "max length") {
		return true
	}
	if strings.Contains(lower, "prompt exceeds") {
		return true
	}
	return false
}

func parseRetryAfter(raw string) (time.Duration, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(raw); err == nil {
		if n < 0 {
			n = 0
		}
		return time.Duration(n) * time.Second, true
	}
	if when, err := http.ParseTime(raw); err == nil {
		d := time.Until(when)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func readSSE(ctx context.Context, r io.Reader, onData func(eventType string, data []byte) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
	var eventType string
	var data bytes.Buffer
	flush := func() error {
		if data.Len() == 0 {
			eventType = ""
			return nil
		}
		payload := append([]byte(nil), data.Bytes()...)
		typ := eventType
		data.Reset()
		eventType = ""
		if string(payload) == "[DONE]" {
			return io.EOF
		}
		return onData(typ, payload)
	}
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := sc.Text()
		if line == "" {
			if err := flush(); err != nil {
				if errors.Is(err, io.EOF) {
					return nil
				}
				return err
			}
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			chunk := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(chunk)
		}
	}
	if err := flush(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return sc.Err()
}

func authHeaders(cfg Config, anthropic bool) map[string]string {
	h := map[string]string{}
	if anthropic {
		if cfg.APIKey != "" {
			h["x-api-key"] = cfg.APIKey
		}
		if cfg.AuthToken != "" {
			h["Authorization"] = "Bearer " + cfg.AuthToken
		}
		h["anthropic-version"] = "2023-06-01"
		return h
	}
	bearer := cfg.AuthToken
	if bearer == "" {
		bearer = cfg.APIKey
	}
	if bearer != "" {
		h["Authorization"] = "Bearer " + bearer
	}
	return h
}

func maxTokensOr(n, fallback int) int {
	if n > 0 {
		return n
	}
	return fallback
}

func emitErr(ch chan StreamEvent, err error) {
	ch <- StreamEvent{Kind: "error", Err: err}
}

// intFromAny 读取 JSON 数字。encoding/json 解到 map[string]any 时是 float64，
// 手工构造的 map 里也可能是整型，两者都接受。
func intFromAny(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case float32:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}
