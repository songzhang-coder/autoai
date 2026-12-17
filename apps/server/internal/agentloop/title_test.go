package agentloop

import (
	"context"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/agentloop/llm"
)

// fakeTitleStreamer 按调用次序返回预设的流式输出，用于端到端验证标题生成链路。
type fakeTitleStreamer struct {
	outputs [][]llm.StreamEvent
	calls   int
}

func (f *fakeTitleStreamer) Stream(_ context.Context, _ llm.StreamRequest) (<-chan llm.StreamEvent, error) {
	ch := make(chan llm.StreamEvent, 16)
	var out []llm.StreamEvent
	if len(f.outputs) > 0 {
		out = f.outputs[0]
		f.outputs = f.outputs[1:]
	}
	f.calls++
	go func() {
		defer close(ch)
		for _, ev := range out {
			ch <- ev
		}
	}()
	return ch, nil
}

func textEvents(text string) []llm.StreamEvent {
	return []llm.StreamEvent{{Kind: "text_delta", Text: text}}
}

func runTitlePipeline(t *testing.T, outputs [][]llm.StreamEvent) (string, string) {
	t.Helper()
	s := &Session{sessionID: "s-title"}
	s.cfg.Store(&runtimeConfig{model: "test-model", streamer: &fakeTitleStreamer{outputs: outputs}})
	var title, source string
	s.onAiTitle = func(_ string, gotTitle, gotSource string) {
		title, source = gotTitle, gotSource
	}
	s.maybeGenerateTitle(context.Background(), []Message{{
		Type: "user",
		Message: Payload{
			Role:    "user",
			Content: []Block{{Type: "text", Text: "1. **分析请求：** 为什么左侧 session 标题展示的不对"}},
		},
	}})
	return title, source
}

func TestStartTitleRunsOncePerUnsettledSession(t *testing.T) {
	firstPrompt := []Message{{
		Type:    "user",
		Message: Payload{Role: "user", Content: []Block{{Type: "text", Text: "整理本周的会议纪要"}}},
	}}
	newSession := func(settled bool) (*Session, *fakeTitleStreamer, chan string) {
		streamer := &fakeTitleStreamer{outputs: [][]llm.StreamEvent{textEvents("会议纪要整理")}}
		titles := make(chan string, 2)
		s := &Session{
			sessionID:    "s-title",
			runID:        "main",
			messages:     firstPrompt,
			titleStarted: settled,
			onAiTitle:    func(_ string, title, _ string) { titles <- title },
		}
		s.cfg.Store(&runtimeConfig{model: "test-model", streamer: streamer})
		return s, streamer, titles
	}

	settled, settledStreamer, _ := newSession(true)
	settled.startTitle()
	if settledStreamer.calls != 0 {
		t.Fatalf("settled session called title model %d times", settledStreamer.calls)
	}

	open, _, titles := newSession(false)
	open.startTitle()
	open.startTitle()
	select {
	case title := <-titles:
		if title != "会议纪要整理" {
			t.Fatalf("title=%q", title)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("title not generated")
	}
	select {
	case title := <-titles:
		t.Fatalf("title generated twice: %q", title)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestMaybeGenerateTitleRecoversFromPlaceholderEcho(t *testing.T) {
	// 第一次输出照抄提示词占位符（线上实际出现过），第二次给出合格标题。
	title, source := runTitlePipeline(t, [][]llm.StreamEvent{
		textEvents("**<标题>」 这是标题**"),
		textEvents("会话标题修复"),
	})
	if title != "会话标题修复" || source != titleSourceAI {
		t.Fatalf("title=%q source=%q", title, source)
	}
}

func TestMaybeGenerateTitleFallsBackWhenModelKeepsEchoing(t *testing.T) {
	// 两次都照抄占位符：不能把占位符写进标题，必须回落到清洗后的首条提问。
	title, source := runTitlePipeline(t, [][]llm.StreamEvent{
		textEvents("**<标题>」 这是标题**"),
		textEvents("标题：<标题>」 这是标题"),
	})
	if source != titleSourceFallback {
		t.Fatalf("source=%q want fallback", source)
	}
	if title != "为什么左侧 session 标题展示" {
		t.Fatalf("title=%q", title)
	}
	if strings.ContainsAny(title, "<>「」") {
		t.Fatalf("fallback leaked placeholder: %q", title)
	}
}

func TestMaybeGenerateTitleSkipsThinkingOnlyReply(t *testing.T) {
	// 模型只吐思考、正文为空：判定无合格标题并回落兜底。
	title, source := runTitlePipeline(t, [][]llm.StreamEvent{
		{{Kind: "thinking_delta", Text: "1. **分析请求：** 先想标题"}},
		{{Kind: "thinking_delta", Text: "再想标题"}},
	})
	if source != titleSourceFallback || title != "为什么左侧 session 标题展示" {
		t.Fatalf("title=%q source=%q", title, source)
	}
}

func TestParseGeneratedTitleUsesMarkerAfterThinking(t *testing.T) {
	raw := "1. **分析请求：** 用户想要一个标题。\n2. **生成标题：** 会话标题修复\n\n标题：会话标题修复"
	if got := parseGeneratedTitle(raw); got != "会话标题修复" {
		t.Fatalf("got %q", got)
	}
}

func TestParseGeneratedTitleRejectsThinkingDraft(t *testing.T) {
	// 模型把思考当正文输出：没有「标题：」标记、以编号开头、含 markdown → 必须判为不合格。
	raw := "1. **分析请求：** ** **输入**：为什么左侧 session 标题展示的不对"
	if got := parseGeneratedTitle(raw); got != "" {
		t.Fatalf("draft must be rejected, got %q", got)
	}
}

func TestParseGeneratedTitleRejectsPlaceholderEcho(t *testing.T) {
	// 模型照抄提示词占位符（线上实际出现过）：必须判不合格，不能写进左栏。
	for _, raw := range []string{
		"**<标题>」 这是标题**",
		"标题：<标题>」 这是标题",
		"「<标题>」",
	} {
		if got := parseGeneratedTitle(raw); got != "" {
			t.Fatalf("placeholder echo must be rejected, got %q", got)
		}
	}
}

func TestParseGeneratedTitleRejectsMultiLineWithoutMarker(t *testing.T) {
	raw := "先看用户的诉求。\n再看上下文。"
	if got := parseGeneratedTitle(raw); got != "" {
		t.Fatalf("multi-line draft must be rejected, got %q", got)
	}
}

func TestParseGeneratedTitleAcceptsWrappedTitle(t *testing.T) {
	if got := parseGeneratedTitle("「会话标题修复」"); got != "会话标题修复" {
		t.Fatalf("got %q", got)
	}
}

func TestParseGeneratedTitleAcceptsPlainSingleLine(t *testing.T) {
	if got := parseGeneratedTitle("会话标题修复"); got != "会话标题修复" {
		t.Fatalf("got %q", got)
	}
}

func TestParseGeneratedTitleStripsMarkdownAndPunctuation(t *testing.T) {
	raw := "标题：**修复会话标题**。"
	if got := parseGeneratedTitle(raw); got != "修复会话标题" {
		t.Fatalf("got %q", got)
	}
}

func TestParseGeneratedTitleRejectsTooLong(t *testing.T) {
	raw := "标题：这是一个非常长的标题它已经超过了二十四个字的上限所以必须被丢掉否则左栏会被撑爆"
	if got := parseGeneratedTitle(raw); got != "" {
		t.Fatalf("long title must be rejected, got %q", got)
	}
}

func TestFallbackTitleFromPromptCleansNumberedMarkdown(t *testing.T) {
	prompt := "1. **分析请求：** ** **输入**：为什么左侧 session 标题展示的不对"
	got := fallbackTitleFromPrompt(prompt)
	if got != "为什么左侧 session 标题展示" {
		t.Fatalf("got %q", got)
	}
	if len([]rune(got)) > sessionTitleFallback {
		t.Fatalf("fallback too long: %q", got)
	}
}

func TestFallbackTitleKeepsPlainPrompt(t *testing.T) {
	if got := fallbackTitleFromPrompt("把左侧会话标题修好"); got != "把左侧会话标题修好" {
		t.Fatalf("got %q", got)
	}
}

func TestFirstUserPromptTextSkipsInjectedContext(t *testing.T) {
	messages := []Message{
		{
			Type: "user",
			Message: Payload{
				Role:    "user",
				Content: []Block{{Type: "text", Text: "<system-reminder>context</system-reminder>"}},
			},
		},
		{
			Type: "user",
			Message: Payload{
				Role:    "user",
				Content: []Block{{Type: "text", Text: "把左侧会话标题修好"}},
			},
		},
	}
	if got := firstUserPromptText(messages); got != "把左侧会话标题修好" {
		t.Fatalf("got %q", got)
	}
}

func TestFirstUserPromptTextUnwrapsChannelMessage(t *testing.T) {
	messages := []Message{{
		Type: "user",
		Message: Payload{
			Role:    "user",
			Content: []Block{{Type: "text", Text: `<channel channel_type="im">标题不对</channel>`}},
		},
	}}
	if got := firstUserPromptText(messages); got != "标题不对" {
		t.Fatalf("got %q", got)
	}
}
