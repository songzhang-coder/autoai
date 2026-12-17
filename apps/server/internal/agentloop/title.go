package agentloop

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"autoai/agent/internal/agentloop/llm"
)

// 会话标题约束：短、单行、无 markdown/编号痕迹。
// 业务语义：拿不到合格标题时宁可回退到首条提问的清洗截断，
// 也不能把模型的思考草稿（"1. **分析请求：** …"）写进 sessions.title。
const (
	sessionTitleMinRunes = 2
	sessionTitleMaxRunes = 24
	// sessionTitleMarker 是标题模型必须输出的结论前缀，便于从思考/解释里稳定提取。
	sessionTitleMarker   = "标题："
	sessionTitleFallback = 18
	// 标题调用不设 max_tokens：GLM-5.x 等思考型模型要求 max_tokens 大于思考预算，
	// 给 64/96 之类的上限会让调用报错或只吐思考、拿不到正文，标题就退化成首条原文。
	// 正文用「标题：」标记稳定提取，思考再长也不影响结果。
	titleCallTimeout = 60 * time.Second
	// 标题来源：与 store.TitleSource* 对齐（ai=模型生成，fallback=首条提问清洗截断）。
	titleSourceAI       = "ai"
	titleSourceFallback = "fallback"
)

// 提示词里不出现任何占位符模板：模型会把 <标题> 这类占位符原样吐回来当标题。
const sessionTitleSystemPrompt = "你是会话标题生成器。把用户的第一条消息概括成 6 到 12 个字的简短中文标题。" +
	"只输出标题本身，一行，不要输出任何前缀、引号、书名号、编号、列表或 markdown，" +
	"也不要解释、复述原文或输出格式说明。"

const sessionTitleRetrySystemPrompt = "只输出标题本身：一行 6 到 12 个字的中文概括。" +
	"不要输出前缀、格式说明、占位符、思考过程、编号、列表或 markdown。"

// 编号/列表开头：模型思考草稿的典型特征（"1. **分析请求：**"、"- 先看…"）。
var titleListMarkerPattern = regexp.MustCompile(`^\s*(?:\d+[.、)）]|[-*•·])\s*`)

// titleJob 是一次标题生成所需的全部输入，发起时从会话捕获，可在独立 goroutine 里跑。
type titleJob struct {
	sessionID string
	model     string
	streamer  llm.Streamer
	onAiTitle func(sessionID, title, source string)
}

func (s *Session) newTitleJob() (titleJob, bool) {
	if s == nil || s.onAiTitle == nil || s.config().streamer == nil {
		return titleJob{}, false
	}
	return titleJob{sessionID: s.sessionID, model: s.config().model, streamer: s.config().streamer, onAiTitle: s.onAiTitle}, true
}

// startTitle 在首条提问写入上下文后并行生成会话标题：标题只取决于首条提问，与回合同时进行。
// 每个会话进程内发起一次；已有合格标题时写库侧不覆盖。
func (s *Session) startTitle() {
	if s.titleStarted {
		return
	}
	prompt := firstUserPromptText(s.messages)
	if prompt == "" {
		return
	}
	job, ok := s.newTitleJob()
	if !ok {
		return
	}
	s.titleStarted = true
	go job.run(context.Background(), prompt)
}

// maybeGenerateTitle 按会话上下文里的首条提问同步生成标题。
func (s *Session) maybeGenerateTitle(ctx context.Context, messages []Message) {
	job, ok := s.newTitleJob()
	if !ok {
		return
	}
	prompt := firstUserPromptText(messages)
	if prompt == "" {
		return
	}
	job.run(ctx, prompt)
}

// run 生成标题并回调 onAiTitle 写库+推事件。
// 生成失败或输出不合格时退回首条提问的清洗截断；两者都拿不到就保持空标题。
func (j titleJob) run(ctx context.Context, prompt string) {
	if ctx == nil {
		ctx = context.Background()
	}
	title := parseGeneratedTitle(j.stream(ctx, prompt, false))
	if title == "" {
		title = parseGeneratedTitle(j.stream(ctx, prompt, true))
	}
	source := titleSourceAI
	if title == "" {
		// 模型不可用/输出不合格：先用首条提问的清洗截断兜底，
		// 标记 fallback 让后续正式 AI 标题可以覆盖。
		title = fallbackTitleFromPrompt(prompt)
		source = titleSourceFallback
	}
	if title == "" {
		return
	}
	j.onAiTitle(j.sessionID, title, source)
}

// stream 调一次标题模型：只收集正文 text_delta，thinking_delta 一律忽略。
// 失败静默返回空串，由调用方决定重试或回退，不影响 turn 本身。
func (j titleJob) stream(ctx context.Context, prompt string, retry bool) string {
	callCtx, cancel := context.WithTimeout(ctx, titleCallTimeout)
	defer cancel()
	system := sessionTitleSystemPrompt
	if retry {
		system = sessionTitleRetrySystemPrompt
	}
	ch, err := j.streamer.Stream(callCtx, llm.StreamRequest{
		Model:  j.model,
		System: system,
		Messages: []llm.Message{{
			Role:    "user",
			Content: []llm.Block{{Type: "text", Text: prompt}},
		}},
	})
	if err != nil {
		slog.Debug("ai title", "sessionId", j.sessionID, "err", err)
		return ""
	}
	var b strings.Builder
	for ev := range ch {
		switch ev.Kind {
		case "text_delta":
			b.WriteString(ev.Text)
		case "error":
			if ev.Err != nil {
				slog.Debug("ai title stream", "sessionId", j.sessionID, "err", ev.Err)
			}
		}
	}
	return b.String()
}

// parseGeneratedTitle 从模型输出提取合格标题；不合格返回空串。
// 1) 模型仍按「标题：xxx」输出时，取最后一个标记后的内容（思考可能排在结论前）；
// 2) 否则只有单行输出才可能是标题，多行一律视为分析草稿；
// 3) 编号/列表开头、含占位符模板（<标题>）的候选一律判不合格。
func parseGeneratedTitle(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	if idx := strings.LastIndex(text, sessionTitleMarker); idx >= 0 {
		candidate := text[idx+len(sessionTitleMarker):]
		if nl := strings.IndexAny(candidate, "\r\n"); nl >= 0 {
			candidate = candidate[:nl]
		}
		if cleaned := cleanTitleCandidate(candidate, true); cleaned != "" {
			return cleaned
		}
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	nonEmpty := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			nonEmpty = append(nonEmpty, line)
		}
	}
	if len(nonEmpty) != 1 {
		return ""
	}
	return cleanTitleCandidate(nonEmpty[0], false)
}

// cleanTitleCandidate 规范化候选标题并做长度校验。
// fromMarker=false 时，编号/列表开头的行直接判为思考草稿丢弃。
func cleanTitleCandidate(raw string, fromMarker bool) string {
	line := normalizeTitleText(raw, fromMarker)
	if line == "" {
		return ""
	}
	runes := utf8.RuneCountInString(line)
	if runes < sessionTitleMinRunes || runes > sessionTitleMaxRunes {
		return ""
	}
	return line
}

// normalizeTitleText 只做清洗（去 markdown/编号/包裹符号/收尾标点），不做长度校验，
// 便于兜底路径先清洗再按更短的上限截断。
func normalizeTitleText(raw string, fromMarker bool) string {
	line := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(raw))
	if line == "" {
		return ""
	}
	if !fromMarker && titleListMarkerPattern.MatchString(line) {
		return ""
	}
	line = titleListMarkerPattern.ReplaceAllString(line, "")
	line = strings.NewReplacer("**", "", "__", "", "`", "", "#", "", "|", "", "*", "").Replace(line)
	line = strings.TrimSpace(line)
	line = strings.Trim(line, `"'“”‘’「」『』【】《》()（）[]`)
	line = strings.TrimSpace(line)
	line = strings.TrimRight(line, "。．.,，;；:：、!！?？~～-")
	// 占位符/模板残留（模型照抄提示词，例如 "<标题>」 这是标题"）一律不合格。
	if strings.ContainsAny(line, "<>「」《》【】") {
		return ""
	}
	line = strings.Join(strings.Fields(line), " ")
	return line
}

// fallbackTitleFromPrompt 标题模型不可用时的兜底：首条提问的清洗截断。
// 跳过注入型上下文（以 "<" 开头的 IDE/hook 文本），避免把系统提示当标题。
func fallbackTitleFromPrompt(prompt string) string {
	lines := strings.Split(strings.ReplaceAll(prompt, "\r\n", "\n"), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "<") {
			continue
		}
		candidate := normalizeTitleText(trimmed, true)
		if candidate == "" {
			continue
		}
		candidate = stripTitleLabelPrefix(candidate)
		runes := []rune(candidate)
		if len(runes) > sessionTitleFallback {
			candidate = strings.TrimRight(string(runes[:sessionTitleFallback]), " ，,、。.：:")
		}
		length := utf8.RuneCountInString(candidate)
		if length < sessionTitleMinRunes || length > sessionTitleMaxRunes {
			continue
		}
		return candidate
	}
	return ""
}

// stripTitleLabelPrefix 兜底时剥掉模板式短标签：「分析请求：正文」「输入：正文」→「正文」。
// 只处理冒号前不超过 8 个字的前缀，避免误伤正常标题。
func stripTitleLabelPrefix(candidate string) string {
	rest := candidate
	for {
		idx := strings.IndexAny(rest, "：:")
		if idx <= 0 {
			return rest
		}
		head := strings.TrimSpace(rest[:idx])
		if utf8.RuneCountInString(head) > 8 {
			return rest
		}
		// 「：」是 3 字节，必须按 rune 宽度跳过，否则会切出非法 UTF-8。
		_, size := utf8.DecodeRuneInString(rest[idx:])
		tail := strings.TrimSpace(rest[idx+size:])
		if utf8.RuneCountInString(tail) < sessionTitleMinRunes {
			return rest
		}
		rest = tail
	}
}

// firstUserPromptText 取第一条有正文的用户消息；跳过注入型上下文。
func firstUserPromptText(messages []Message) string {
	for _, m := range messages {
		if m.Type != "user" {
			continue
		}
		for _, block := range m.Message.Content {
			if block.Type != "text" {
				continue
			}
			text := strings.TrimSpace(unwrapChannelWrappedPrompt(block.Text))
			if text == "" || strings.HasPrefix(text, "<") {
				continue
			}
			return text
		}
	}
	return ""
}

// unwrapChannelWrappedPrompt 与 channel 入站包裹语义一致：解开 <channel …>正文</channel>。
func unwrapChannelWrappedPrompt(text string) string {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "<channel ") {
		return text
	}
	open := strings.Index(trimmed, ">")
	close := strings.LastIndex(lower, "</channel>")
	if open < 0 || close <= open {
		return text
	}
	return trimmed[open+1 : close]
}
