package voice

import (
	"context"
	"strings"

	"autoai/agent/internal/common/textutil"

	"github.com/google/uuid"
)

// HandoffJob 一次语音→Bot 交接。
type HandoffJob struct {
	ID         string
	Request    string
	Source     string
	RunID      string
	ToolCallID string
	Conclusion string
}

// StatusSnapshot 会话语音桥只读快照（VoiceStatus）。
type StatusSnapshot struct {
	Live           bool   `json:"live"`
	CallID         string `json:"callId,omitempty"`
	HandoffActive  bool   `json:"handoffActive"`
	HandoffID      string `json:"handoffId,omitempty"`
	HandoffSource  string `json:"handoffSource,omitempty"`
	HandoffRequest string `json:"handoffRequest,omitempty"`
	ProviderID     string `json:"providerId,omitempty"`
	Protocol       string `json:"protocol,omitempty"`
	Model          string `json:"model,omitempty"`
	BaseURLOK      bool   `json:"baseUrlConfigured"`
	ClientCount    int    `json:"clientCount"`
}

// RequestHandoff 统一交接入口：Omni ask_bot / 测试与其它程序入口。
// 快慢机：快机=通话媒体面，慢机=voice_handoff 回合；交接不打断通话。
// 已有交接时合并最新诉求，等当前收口后再开；开回合走 wake 语义（不 Steer）。
func (h *Hub) RequestHandoff(ctx context.Context, sessionID, text, source string) error {
	return h.requestHandoff(ctx, sessionID, text, source, "")
}

// RequestHandoffTool Omni Realtime ask_bot：带 tool call id，收口时回 function_call_output。
func (h *Hub) RequestHandoffTool(ctx context.Context, sessionID, text, toolCallID string) error {
	return h.requestHandoff(ctx, sessionID, text, HandoffSourceOmniTool, toolCallID)
}

func (h *Hub) requestHandoff(ctx context.Context, sessionID, text, source, toolCallID string) error {
	sessionID = strings.TrimSpace(sessionID)
	text = strings.TrimSpace(text)
	source = strings.TrimSpace(source)
	toolCallID = strings.TrimSpace(toolCallID)
	if h == nil || sessionID == "" {
		return errHandoff("sessionId required")
	}
	if source == "" {
		source = HandoffSourceUI
	}
	h.mu.Lock()
	br := h.byID[sessionID]
	h.mu.Unlock()
	if br == nil {
		return errHandoff("voice bridge not live")
	}
	return br.requestHandoff(ctx, text, source, toolCallID)
}

func (b *Bridge) requestHandoff(ctx context.Context, text, source, toolCallID string) error {
	if text == "" {
		b.mu.Lock()
		text = strings.TrimSpace(b.lastUserFinal)
		b.mu.Unlock()
	}
	if text == "" {
		msg := "没有可交接的请求：请先说完一句，或在 ask_bot 里带上 request"
		b.broadcastJSON(map[string]any{"type": "voice.error", "message": msg})
		return errHandoff(msg)
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return errHandoff("voice bridge closed")
	}
	if b.activeHandoff != nil {
		// 合并最新诉求；收口后自动开下一轮。
		b.pendingHandoff = &pendingHandoff{text: text, source: source, toolCallID: toolCallID}
		callID := b.callID
		hid := b.activeHandoff.ID
		b.mu.Unlock()
		data := map[string]any{"callId": callID, "handoffId": hid, "merged": true, "text": text, "source": source}
		b.hooks.PushVoiceEvent(b.sessionID, b.userID, TypeHandoffProgress, data)
		b.broadcastJSON(map[string]any{"type": TypeHandoffProgress, "data": data})
		return nil
	}
	job := &HandoffJob{
		ID:         uuid.NewString(),
		Request:    text,
		Source:     source,
		ToolCallID: toolCallID,
	}
	b.activeHandoff = job
	up := b.up
	callID := b.callID
	b.mu.Unlock()

	// 快慢机：慢机（Bot）在后台开跑；不 BargeIn，快机通话继续听说。
	prompt := handoffPrompt(text)
	data := map[string]any{
		"callId":    callID,
		"handoffId": job.ID,
		"text":      text,
		"source":    source,
	}
	b.hooks.PushVoiceEvent(b.sessionID, b.userID, TypeHandoffStarted, data)
	b.broadcastJSON(map[string]any{"type": TypeHandoffStarted, "data": data})

	runID, err := b.hooks.IngestHandoff(ctx, b.sessionID, prompt)
	if err != nil {
		b.mu.Lock()
		if b.activeHandoff != nil && b.activeHandoff.ID == job.ID {
			b.activeHandoff = nil
		}
		b.mu.Unlock()
		if toolCallID != "" && up != nil {
			up.SubmitToolOutput(toolCallID, "交给 Bot 失败: "+err.Error())
		}
		b.broadcastJSON(map[string]any{
			"type":    "voice.error",
			"message": "交给 Bot 失败: " + err.Error(),
		})
		return err
	}
	b.mu.Lock()
	if b.activeHandoff != nil && b.activeHandoff.ID == job.ID {
		b.activeHandoff.RunID = strings.TrimSpace(runID)
	}
	b.mu.Unlock()
	return nil
}

func handoffPrompt(text string) string {
	return "【语音通话交接】用户在通话中把下面这件事交给你处理。" +
		"查完用一次 Reply(text) 发简短口语化结论（一两段即可）；过程可用工具，少发中间 Reply。\n\n" + text
}

type pendingHandoff struct {
	text       string
	source     string
	toolCallID string
}

func errHandoff(msg string) error {
	return &handoffError{msg: msg}
}

type handoffError struct{ msg string }

func (e *handoffError) Error() string { return e.msg }

// SpeakHandoffReply 仅当 Reply 属于当前交接 runId 时，把结论当 ask_bot 工具结果回灌快机。
func (h *Hub) SpeakHandoffReply(sessionID, text, runID string) {
	sessionID = strings.TrimSpace(sessionID)
	text = strings.TrimSpace(text)
	runID = strings.TrimSpace(runID)
	if h == nil || sessionID == "" || text == "" {
		return
	}
	h.mu.Lock()
	br := h.byID[sessionID]
	h.mu.Unlock()
	if br == nil {
		return
	}
	br.speakHandoffReply(text, runID)
}

func (b *Bridge) speakHandoffReply(text, runID string) {
	b.mu.Lock()
	job := b.activeHandoff
	if b.closed || job == nil {
		b.mu.Unlock()
		return
	}
	if runID != "" && job.RunID != "" && job.RunID != runID {
		b.mu.Unlock()
		return
	}
	up := b.up
	base := b.baseInstruct
	job.Conclusion = text
	toolCallID := job.ToolCallID
	request := job.Request
	callID := b.callID
	hid := job.ID
	b.mu.Unlock()
	if up == nil {
		return
	}
	// 写入人设摘要，便于后续轮次引用；结论本身走工具回传，由快机接话。
	next := strings.TrimSpace(base)
	if next != "" {
		next += "\n\n"
	}
	next += "# 刚才 Bot 交接结论\n" + text
	next = truncateInstruct(next)
	up.UpdateInstructions(next)
	b.mu.Lock()
	b.baseInstruct = next
	b.mu.Unlock()
	up.CompleteAskBot(toolCallID, request, text)
	data := map[string]any{"callId": callID, "handoffId": hid, "text": text}
	b.hooks.PushVoiceEvent(b.sessionID, b.userID, TypeHandoffProgress, data)
	b.broadcastJSON(map[string]any{"type": TypeHandoffProgress, "data": data})
}

func truncateInstruct(s string) string {
	return textutil.TruncateRunes(s, maxVoiceInstructionsRunes)
}

// EndHandoff 仅在交接对应 run 收口时调用；runID 空则强制结束当前交接。
func (h *Hub) EndHandoff(sessionID, runID string) {
	sessionID = strings.TrimSpace(sessionID)
	runID = strings.TrimSpace(runID)
	if h == nil || sessionID == "" {
		return
	}
	h.mu.Lock()
	br := h.byID[sessionID]
	h.mu.Unlock()
	if br == nil {
		return
	}
	br.endHandoff(runID)
}

func (b *Bridge) endHandoff(runID string) {
	b.mu.Lock()
	job := b.activeHandoff
	if job == nil {
		b.mu.Unlock()
		return
	}
	if runID != "" && job.RunID != "" && job.RunID != runID {
		b.mu.Unlock()
		return
	}
	pending := b.pendingHandoff
	b.pendingHandoff = nil
	b.activeHandoff = nil
	callID := b.callID
	hid := job.ID
	conclusion := strings.TrimSpace(job.Conclusion)
	toolCallID := job.ToolCallID
	up := b.up
	source := job.Source
	b.mu.Unlock()

	// Omni tool 未收到 Reply 时仍回一条 tool output，避免上游挂起。
	if toolCallID != "" && conclusion == "" && up != nil {
		up.SubmitToolOutput(toolCallID, "Bot 未返回文字结论")
	}

	data := map[string]any{"callId": callID, "handoffId": hid, "source": source}
	if conclusion != "" {
		data["conclusion"] = conclusion
	}
	b.hooks.PushVoiceEvent(b.sessionID, b.userID, TypeHandoffEnded, data)
	b.broadcastJSON(map[string]any{"type": TypeHandoffEnded, "data": data})

	if pending != nil && strings.TrimSpace(pending.text) != "" {
		go func() {
			_ = b.requestHandoff(context.Background(), pending.text, pending.source, pending.toolCallID)
		}()
	}
}

// Speak 通话中口述一段文字（不依赖交接门闩）。
func (h *Hub) Speak(sessionID, text string) error {
	sessionID = strings.TrimSpace(sessionID)
	text = strings.TrimSpace(text)
	if h == nil || sessionID == "" {
		return errHandoff("sessionId required")
	}
	if text == "" {
		return errHandoff("text required")
	}
	h.mu.Lock()
	br := h.byID[sessionID]
	h.mu.Unlock()
	if br == nil {
		return errHandoff("voice bridge not live")
	}
	br.mu.Lock()
	up := br.up
	closed := br.closed
	br.mu.Unlock()
	if closed || up == nil {
		return errHandoff("voice upstream not ready")
	}
	up.BargeIn()
	up.SpeakText(text)
	return nil
}

// Status 只读快照。
func (h *Hub) Status(sessionID string) StatusSnapshot {
	sessionID = strings.TrimSpace(sessionID)
	out := StatusSnapshot{}
	if h == nil || sessionID == "" {
		return out
	}
	h.mu.Lock()
	br := h.byID[sessionID]
	h.mu.Unlock()
	if br == nil {
		return out
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	out.Live = !br.closed && br.up != nil
	out.CallID = br.callID
	out.ProviderID = br.cfg.ProviderID
	out.Protocol = br.cfg.Protocol
	out.Model = br.cfg.Model
	out.BaseURLOK = strings.TrimSpace(br.cfg.BaseURL) != ""
	out.ClientCount = len(br.clients)
	if br.activeHandoff != nil {
		out.HandoffActive = true
		out.HandoffID = br.activeHandoff.ID
		out.HandoffSource = br.activeHandoff.Source
		out.HandoffRequest = br.activeHandoff.Request
	}
	return out
}
