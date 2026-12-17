package voice

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Upstream 上游语音推理适配器。
type Upstream interface {
	WriteAudio(pcm []byte)
	Commit()
	BargeIn()
	SpeakText(text string)
	UpdateInstructions(instructions string)
	SubmitToolOutput(callID, output string)
	// CompleteAskBot 把慢机结论当 ask_bot 工具结果回灌；callID 空则补一条 function_call。
	CompleteAskBot(callID, request, output string)
	Close()
}

// UpstreamCallbacks 上游事件回调。
type UpstreamCallbacks struct {
	OnAudio      func(chunk []byte)
	OnTranscript func(role, text string, final bool)
	OnToolCall   func(callID, name, arguments string)
	OnError      func(err error)
	// OnResponseDone 一轮 response 结束。status 为 completed / cancelled 等。
	OnResponseDone func(status string)
	// OnResponseStarted 上游已经有一轮 response 在进行。
	OnResponseStarted func()
	// OnImageItem 服务端确认收到一张 input_image 后的 item id。
	OnImageItem func(id string)
	// OnAudioCommitted 上游已经提交一段语音。活会话据此把最新画面放进下一轮。
	OnAudioCommitted func()
}

// ImageSession 在语音上游上追加静图与桌面工具结果。语音通话不使用这些方法。
type ImageSession interface {
	Upstream
	WriteImage(jpeg []byte) error
	WriteText(text string) error
	CreateResponse() error
	CommitAudio() error
	SubmitToolResult(callID, output string) error
	DeleteItem(id string) error
}

// ErrDuplexBusy 是上游拒绝第二路通话。旧连接关掉后，名额要等它退出才空出来。
var ErrDuplexBusy = errors.New("语音通道已被占用（上游仅允许 1 路通话），请先挂断其它通话后重试")

const (
	// 与快模式 realtimeDriver.dial 同一预算：挂断后按间隔重拨，直到名额放开。
	duplexBusyBudget = 40 * time.Second
	duplexBusyGap    = 500 * time.Millisecond
)

// OpenUpstream 按协议打开上游。realtime-sts / openai-realtime / xai-realtime 走 Realtime WS；
// stt-tts 当前复用同一 Realtime 形态（端点自行解释），无 baseUrl 时失败。
// 名额仍被上一路占用时，在 duplexBusyBudget 内按间隔重拨。
func OpenUpstream(ctx context.Context, cfg Config, cb UpstreamCallbacks) (Upstream, error) {
	protocol := strings.ToLower(strings.TrimSpace(cfg.Protocol))
	switch protocol {
	case "realtime-sts", "openai-realtime", "xai-realtime", "stt-tts", "":
		return retryWhileDuplexBusy(ctx, duplexBusyBudget, duplexBusyGap, func() (Upstream, error) {
			return openRealtimeUpstream(ctx, cfg, cb)
		})
	default:
		return nil, fmt.Errorf("unsupported realtime protocol %q", cfg.Protocol)
	}
}

// retryWhileDuplexBusy 在唯一 duplex 名额还被上一路占用时重拨。其它错误原样返回。
func retryWhileDuplexBusy[T any](ctx context.Context, budget, gap time.Duration, dial func() (T, error)) (T, error) {
	var zero T
	deadline := time.Now().Add(budget)
	announced := false
	for {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		got, err := dial()
		if err == nil || !errors.Is(err, ErrDuplexBusy) {
			return got, err
		}
		if !announced {
			announced = true
			slog.Info("realtime duplex busy, waiting for the previous call to release")
		}
		if !time.Now().Before(deadline) {
			return zero, err
		}
		timer := time.NewTimer(gap)
		select {
		case <-ctx.Done():
			timer.Stop()
			return zero, ctx.Err()
		case <-timer.C:
		}
	}
}

type realtimeUpstream struct {
	conn *websocket.Conn
	cb   UpstreamCallbacks
	mu   sync.Mutex
	done chan struct{}
	// pendingArgs 聚合 response.function_call_arguments.delta。
	pendingArgs map[string]*toolCallDraft
	// emittedCalls 避免 arguments.done 与 output_item.done 双发。
	emittedCalls map[string]struct{}
	// openCalls 已交给 Host、尚未 CompleteAskBot 的 call（含 name/args，取消后可重建）。
	openCalls map[string]toolCallDraftSnapshot
	// cancelledCalls barge-in / response.cancel 后失效的 call_id。
	cancelledCalls map[string]struct{}
}

type toolCallDraft struct {
	name string
	args strings.Builder
}

type toolCallDraftSnapshot struct {
	name string
	args string
}

func openRealtimeUpstream(ctx context.Context, cfg Config, cb UpstreamCallbacks) (*realtimeUpstream, error) {
	dialURL, err := realtimeDialURL(cfg.BaseURL, cfg.Model)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("OpenAI-Beta", "realtime=v1")
	if cfg.APIKey != "" {
		header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
		TLSClientConfig:  &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	}
	conn, _, err := dialer.DialContext(ctx, dialURL, header)
	if err != nil {
		return nil, fmt.Errorf("dial voice upstream: %w", err)
	}

	// 握手同步完成：先吃 session.created / capacity 错误，再 session.update，失败不占死连接。
	if err := awaitRealtimeEvent(conn, 8*time.Second, "session.created"); err != nil {
		closeRealtimeSocket(conn)
		return nil, err
	}

	inRate := codecSampleRate(cfg.InputCodec, 16000)
	outRate := codecSampleRate(cfg.OutputCodec, 24000)
	sess := map[string]any{
		"modalities":          []string{"text", "audio"},
		"input_audio_format":  codecFormat(cfg.InputCodec),
		"output_audio_format": codecFormat(cfg.OutputCodec),
		"turn_detection":      turnDetection(cfg),
		"tools":               sessionTools(cfg),
		"tool_choice":         "auto",
		"audio": map[string]any{
			"input": map[string]any{
				"format": map[string]any{
					"type": "audio/pcm",
					"rate": inRate,
				},
				"sample_rate_hz": inRate,
			},
			"output": map[string]any{
				"format": map[string]any{
					"type": "audio/pcm",
					"rate": outRate,
				},
			},
		},
	}
	if voice := strings.TrimSpace(cfg.Voice); voice != "" {
		sess["voice"] = voice
	}
	if model := strings.TrimSpace(cfg.Model); model != "" {
		sess["model"] = model
	}
	if instructions := strings.TrimSpace(cfg.Instructions); instructions != "" {
		sess["instructions"] = instructions
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(map[string]any{"type": "session.update", "session": sess}); err != nil {
		closeRealtimeSocket(conn)
		return nil, fmt.Errorf("session.update: %w", err)
	}
	if err := awaitRealtimeEvent(conn, 8*time.Second, "session.updated"); err != nil {
		closeRealtimeSocket(conn)
		return nil, err
	}
	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Time{})

	up := &realtimeUpstream{
		conn:           conn,
		cb:             cb,
		done:           make(chan struct{}),
		pendingArgs:    map[string]*toolCallDraft{},
		emittedCalls:   map[string]struct{}{},
		openCalls:      map[string]toolCallDraftSnapshot{},
		cancelledCalls: map[string]struct{}{},
	}
	go up.readLoop()
	return up, nil
}

func turnDetection(cfg Config) map[string]any {
	td := map[string]any{"type": "server_vad"}
	if cfg.HoldResponse {
		td["create_response"] = false
	}
	return td
}

func sessionTools(cfg Config) []map[string]any {
	if len(cfg.Tools) > 0 {
		return cfg.Tools
	}
	return []map[string]any{askBotToolSchema()}
}

func askBotToolSchema() map[string]any {
	return map[string]any{
		"type":        "function",
		"name":        AskBotToolName,
		"description": "需要查文件、跑命令、改系统或超出快聊记忆时，把诉求交给 Host Bot。返回文字结论后继续口语回答。",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"request": map[string]any{
					"type":        "string",
					"description": "交给 Bot 的具体请求（一句完整口语诉求）",
				},
			},
			"required": []string{"request"},
		},
	}
}

// awaitRealtimeEvent 同步读上游事件，直到拿到 want 或 error。
func awaitRealtimeEvent(conn *websocket.Conn, timeout time.Duration, want string) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("等待 %s: %w", want, err)
		}
		var msg map[string]any
		if err := json.Unmarshal(payload, &msg); err != nil {
			continue
		}
		typ, _ := msg["type"].(string)
		switch typ {
		case "error":
			return formatUpstreamError(msg["error"])
		case want:
			return nil
		default:
			// session.created 前偶发其它事件：继续等。
		}
	}
	return fmt.Errorf("等待 %s 超时", want)
}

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

func (u *realtimeUpstream) WriteAudio(pcm []byte) {
	if len(pcm) == 0 {
		return
	}
	msg := map[string]any{
		"type":  "input_audio_buffer.append",
		"audio": base64.StdEncoding.EncodeToString(pcm),
	}
	_ = u.writeJSON(msg)
}

func (u *realtimeUpstream) CommitAudio() error {
	return u.writeJSON(map[string]any{"type": "input_audio_buffer.commit"})
}

func (u *realtimeUpstream) Commit() {
	_ = u.CommitAudio()
	_ = u.CreateResponse()
}

func (u *realtimeUpstream) CreateResponse() error {
	return u.writeJSON(map[string]any{"type": "response.create"})
}

func (u *realtimeUpstream) WriteText(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	return u.writeJSON(map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type": "message",
			"role": "user",
			"content": []map[string]any{{
				"type": "input_text",
				"text": text,
			}},
		},
	})
}

func (u *realtimeUpstream) WriteImage(jpeg []byte) error {
	if len(jpeg) == 0 {
		return errors.New("empty image")
	}
	return u.writeJSON(map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type": "message",
			"role": "user",
			"content": []map[string]any{{
				"type":      "input_image",
				"image_url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg),
			}},
		},
	})
}

func (u *realtimeUpstream) DeleteItem(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	return u.writeJSON(map[string]any{"type": "conversation.item.delete", "item_id": id})
}

func (u *realtimeUpstream) BargeIn() {
	u.mu.Lock()
	if u.cancelledCalls == nil {
		u.cancelledCalls = map[string]struct{}{}
	}
	for id := range u.openCalls {
		u.cancelledCalls[id] = struct{}{}
	}
	u.mu.Unlock()
	_ = u.writeJSON(map[string]any{"type": "response.cancel"})
	_ = u.writeJSON(map[string]any{"type": "input_audio_buffer.clear"})
}

// SpeakText 让上游用口语播报一段文字（Bot 交接结果）。
func (u *realtimeUpstream) SpeakText(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	prompt := "请用口语简短播报以下内容，不要额外发挥：\n" + text
	_ = u.writeJSON(map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type": "message",
			"role": "user",
			"content": []map[string]any{{
				"type": "input_text",
				"text": prompt,
			}},
		},
	})
	_ = u.writeJSON(map[string]any{"type": "response.create"})
}

// UpdateInstructions 通话中更新人设/交接摘要。
func (u *realtimeUpstream) UpdateInstructions(instructions string) {
	instructions = strings.TrimSpace(instructions)
	if instructions == "" {
		return
	}
	_ = u.writeJSON(map[string]any{
		"type": "session.update",
		"session": map[string]any{
			"instructions": instructions,
		},
	})
}

// SubmitToolResult 回写 function_call_output，不另开 response。
func (u *realtimeUpstream) SubmitToolResult(callID, output string) error {
	callID = strings.TrimSpace(callID)
	output = strings.TrimSpace(output)
	if callID == "" {
		return errors.New("empty call id")
	}
	if output == "" {
		output = "(empty)"
	}
	u.mu.Lock()
	cancelled := false
	if u.cancelledCalls != nil {
		_, cancelled = u.cancelledCalls[callID]
	}
	draft, hasDraft := u.openCalls[callID]
	u.mu.Unlock()
	if cancelled {
		u.writeFunctionCall(callID, draftOrAskBot(draft, hasDraft, ""))
	}
	err := u.writeJSON(map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type":    "function_call_output",
			"call_id": callID,
			"output":  output,
		},
	})
	u.mu.Lock()
	delete(u.openCalls, callID)
	delete(u.cancelledCalls, callID)
	u.mu.Unlock()
	return err
}

// SubmitToolOutput 回写 function_call_output 并触发下一轮口语。
func (u *realtimeUpstream) SubmitToolOutput(callID, output string) {
	_ = u.SubmitToolResult(callID, output)
	_ = u.CreateResponse()
}

func draftOrAskBot(draft toolCallDraftSnapshot, ok bool, request string) toolCallDraftSnapshot {
	if ok && strings.TrimSpace(draft.name) != "" {
		if strings.TrimSpace(draft.args) == "" {
			draft.args = "{}"
		}
		return draft
	}
	args, _ := json.Marshal(map[string]string{"request": request})
	if len(args) == 0 {
		args = []byte(`{"request":""}`)
	}
	return toolCallDraftSnapshot{name: AskBotToolName, args: string(args)}
}

func (u *realtimeUpstream) writeFunctionCall(callID string, draft toolCallDraftSnapshot) {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return
	}
	if strings.TrimSpace(draft.name) == "" {
		draft.name = AskBotToolName
	}
	if strings.TrimSpace(draft.args) == "" {
		draft.args = "{}"
	}
	_ = u.writeJSON(map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type":      "function_call",
			"call_id":   callID,
			"name":      draft.name,
			"arguments": draft.args,
		},
	})
}

// CompleteAskBot 快慢机回灌：结论走 ask_bot 工具结果，由快机自己组织说法。
func (u *realtimeUpstream) CompleteAskBot(callID, request, output string) {
	callID = strings.TrimSpace(callID)
	request = strings.TrimSpace(request)
	output = strings.TrimSpace(output)
	if output == "" {
		output = "(empty)"
	}
	u.mu.Lock()
	cancelled := false
	if callID != "" && u.cancelledCalls != nil {
		_, cancelled = u.cancelledCalls[callID]
	}
	draft, hasDraft := toolCallDraftSnapshot{}, false
	if callID != "" {
		draft, hasDraft = u.openCalls[callID]
	}
	u.mu.Unlock()
	if callID == "" || cancelled {
		if callID == "" {
			callID = "ask_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		}
		snap := draftOrAskBot(draft, hasDraft, request)
		u.writeFunctionCall(callID, snap)
		u.mu.Lock()
		delete(u.cancelledCalls, callID)
		u.mu.Unlock()
	}
	u.SubmitToolOutput(callID, output)
}

func (u *realtimeUpstream) Close() {
	u.mu.Lock()
	select {
	case <-u.done:
	default:
		close(u.done)
	}
	conn := u.conn
	u.conn = nil
	u.mu.Unlock()
	if conn != nil {
		closeRealtimeSocket(conn)
	}
}

// closeRealtimeSocket 先发关闭帧再断开 TCP，让上游把这一路 duplex 名额放出来。
func closeRealtimeSocket(conn *websocket.Conn) {
	if conn == nil {
		return
	}
	_ = conn.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		time.Now().Add(time.Second),
	)
	_ = conn.Close()
}

func (u *realtimeUpstream) writeJSON(v any) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.conn == nil {
		return errors.New("upstream closed")
	}
	_ = u.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return u.conn.WriteJSON(v)
}

func (u *realtimeUpstream) readLoop() {
	defer u.Close()
	u.mu.Lock()
	conn := u.conn
	u.mu.Unlock()
	if conn == nil {
		return
	}
	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			select {
			case <-u.done:
			default:
				if u.cb.OnError != nil {
					u.cb.OnError(err)
				}
			}
			return
		}
		u.handleEvent(payload)
	}
}

func (u *realtimeUpstream) handleEvent(payload []byte) {
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		return
	}
	typ, _ := msg["type"].(string)
	switch typ {
	case "response.audio.delta", "response.output_audio.delta":
		raw, _ := msg["delta"].(string)
		if raw == "" {
			return
		}
		chunk, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(chunk) == 0 {
			return
		}
		if u.cb.OnAudio != nil {
			u.cb.OnAudio(chunk)
		}
	case "conversation.item.input_audio_transcription.completed":
		text, _ := msg["transcript"].(string)
		if u.cb.OnTranscript != nil {
			u.cb.OnTranscript("user", text, true)
		}
	case "response.audio_transcript.done", "response.output_audio_transcript.done":
		text, _ := msg["transcript"].(string)
		if u.cb.OnTranscript != nil {
			u.cb.OnTranscript("assistant", text, true)
		}
	case "response.audio_transcript.delta", "response.output_audio_transcript.delta":
		// 流式字只给播报面，不进会话气泡。
	case "response.function_call_arguments.delta":
		u.onFunctionArgsDelta(msg)
	case "response.function_call_arguments.done":
		u.onFunctionArgsDone(msg)
	case "response.output_item.done":
		u.onOutputItemDone(msg)
	case "response.created":
		if u.cb.OnResponseStarted != nil {
			u.cb.OnResponseStarted()
		}
	case "response.done", "response.completed":
		u.onResponseDone(msg)
		if u.cb.OnResponseDone != nil {
			u.cb.OnResponseDone(responseStatus(msg))
		}
	case "input_audio_buffer.committed":
		if u.cb.OnAudioCommitted != nil {
			u.cb.OnAudioCommitted()
		}
	case "conversation.item.added", "conversation.item.created":
		if id, ok := imageItemID(msg); ok && u.cb.OnImageItem != nil {
			u.cb.OnImageItem(id)
		}
	case "error":
		err := formatUpstreamError(msg["error"])
		if isSoftUpstreamError(err) {
			return
		}
		if u.cb.OnError != nil {
			u.cb.OnError(err)
		}
	}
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

func (u *realtimeUpstream) onResponseDone(msg map[string]any) {
	resp, _ := msg["response"].(map[string]any)
	if resp == nil {
		return
	}
	status := strings.ToLower(strings.TrimSpace(fmt.Sprint(resp["status"])))
	if status != "cancelled" && status != "canceled" {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.cancelledCalls == nil {
		u.cancelledCalls = map[string]struct{}{}
	}
	for id := range u.openCalls {
		u.cancelledCalls[id] = struct{}{}
	}
	if outs, ok := resp["output"].([]any); ok {
		for _, raw := range outs {
			item, _ := raw.(map[string]any)
			if item == nil || fmt.Sprint(item["type"]) != "function_call" {
				continue
			}
			callID, _ := item["call_id"].(string)
			if callID == "" {
				callID, _ = item["id"].(string)
			}
			callID = strings.TrimSpace(callID)
			if callID != "" {
				u.cancelledCalls[callID] = struct{}{}
			}
		}
	}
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

func (u *realtimeUpstream) onFunctionArgsDelta(msg map[string]any) {
	callID, _ := msg["call_id"].(string)
	if callID == "" {
		callID, _ = msg["item_id"].(string)
	}
	delta, _ := msg["delta"].(string)
	if callID == "" || delta == "" {
		return
	}
	u.mu.Lock()
	d := u.pendingArgs[callID]
	if d == nil {
		d = &toolCallDraft{}
		u.pendingArgs[callID] = d
	}
	if name, _ := msg["name"].(string); name != "" {
		d.name = name
	}
	d.args.WriteString(delta)
	u.mu.Unlock()
}

func (u *realtimeUpstream) onFunctionArgsDone(msg map[string]any) {
	callID, _ := msg["call_id"].(string)
	if callID == "" {
		callID, _ = msg["item_id"].(string)
	}
	name, _ := msg["name"].(string)
	args, _ := msg["arguments"].(string)
	u.mu.Lock()
	if d := u.pendingArgs[callID]; d != nil {
		if name == "" {
			name = d.name
		}
		if args == "" {
			args = d.args.String()
		}
		delete(u.pendingArgs, callID)
	}
	u.mu.Unlock()
	if name == "" {
		name = AskBotToolName
	}
	u.emitToolCall(callID, name, args)
}

func (u *realtimeUpstream) onOutputItemDone(msg map[string]any) {
	item, _ := msg["item"].(map[string]any)
	if item == nil {
		return
	}
	typ, _ := item["type"].(string)
	if typ != "function_call" {
		return
	}
	callID, _ := item["call_id"].(string)
	if callID == "" {
		callID, _ = item["id"].(string)
	}
	name, _ := item["name"].(string)
	args, _ := item["arguments"].(string)
	if name == "" {
		name = AskBotToolName
	}
	u.emitToolCall(callID, name, args)
}

func (u *realtimeUpstream) emitToolCall(callID, name, args string) {
	callID = strings.TrimSpace(callID)
	if callID == "" || u.cb.OnToolCall == nil {
		return
	}
	u.mu.Lock()
	if u.emittedCalls == nil {
		u.emittedCalls = map[string]struct{}{}
	}
	if _, ok := u.emittedCalls[callID]; ok {
		u.mu.Unlock()
		return
	}
	u.emittedCalls[callID] = struct{}{}
	delete(u.pendingArgs, callID)
	if u.openCalls == nil {
		u.openCalls = map[string]toolCallDraftSnapshot{}
	}
	u.openCalls[callID] = toolCallDraftSnapshot{name: strings.TrimSpace(name), args: args}
	delete(u.cancelledCalls, callID)
	u.mu.Unlock()
	u.cb.OnToolCall(callID, name, args)
}
