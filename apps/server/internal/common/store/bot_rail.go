package store

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// BotRailEntry 岗位时间线一条气泡摘要：user / bot / notice；点开再用 From/Before 拉详情。
type BotRailEntry struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Lead      string `json:"lead"`
	Outcome   string `json:"outcome"`
	ToolCount int    `json:"toolCount"`
	At        string `json:"at"`
	// From 本条首条消息的时间游标（含）；Before 下一条气泡首条游标（不含）。空 Before 表示到本页末尾。
	From   string `json:"from"`
	Before string `json:"before"`
}

// BotRailPage 岗位轨一页摘要。
type BotRailPage struct {
	Entries      []BotRailEntry `json:"entries"`
	HasMore      bool           `json:"hasMore"`
	NextBefore   string         `json:"nextBefore"`
	ContextUsage any            `json:"contextUsage,omitempty"`
	MessageCount int            `json:"messageCount,omitempty"`
}

const botRailLeadMax = 88

// ProjectBotRail 把 compact 历史快照收成 IM 气泡（你 / 助手正文 / 短签）。
// 每段助手正文一颗气泡；messages 须按时间升序，且带 cursor（created_at|id）。
func ProjectBotRail(messages []map[string]any) []BotRailEntry {
	entries := make([]BotRailEntry, 0)
	var current *BotRailEntry
	push := func() {
		if current == nil {
			return
		}
		entries = append(entries, *current)
		current = nil
	}
	start := func(kind, title, lead, at, cursor string) {
		push()
		cursor = strings.TrimSpace(cursor)
		entry := BotRailEntry{
			Kind:  kind,
			Title: title,
			Lead:  botRailFirstLine(lead),
			At:    strings.TrimSpace(at),
			From:  cursor,
		}
		current = &entry
		if len(entries) > 0 {
			entries[len(entries)-1].Before = cursor
		}
	}
	ensureBot := func(at, cursor string) {
		if current != nil && current.Kind == "bot" {
			return
		}
		start("bot", "", "", at, cursor)
	}

	for _, item := range messages {
		if item == nil {
			continue
		}
		cursor := stringFromAny(item["cursor"])
		ts := stringFromAny(item["ts"])
		msg, _ := item["message"].(map[string]any)
		if msg == nil {
			continue
		}
		scheduled := boolFromAny(item["scheduledTrigger"])
		beat := strings.TrimSpace(stringFromAny(item["beat"]))
		msgType := historyMessageType(msg)
		text := historyMessagePlainText(msg)
		tools := historyMessageToolCount(msg)
		// tool_result 协议上 type 也是 user；误盖 beat 时不当成调度短签。
		if historyMessageIsToolPayload(msg) {
			continue
		}

		if scheduled || beat != "" || looksLikeWakePrompt(text) {
			// 调度短签：开工只出标题；醒来把本轮焦点（含IM append）露在 lead。
			// summary 投影若丢 beat，仍凭岗位续跑正文收成醒来短签，避免落成右侧「你」气泡。
			if beat == "" && looksLikeWakePrompt(text) {
				beat = "wake"
			}
			start("notice", botRailBeatTitle(beat), botRailBeatLead(beat, text), ts, cursor)
			continue
		}
		if msgType == "user" && historyMessageHasVisibleUserText(msg) {
			start("user", "你", text, ts, cursor)
			continue
		}
		if msgType == "system" {
			start("notice", "系统", text, ts, cursor)
			continue
		}

		assistantText := ""
		if msgType == "assistant" {
			assistantText = strings.TrimSpace(text)
		}
		if tools == 0 && assistantText == "" {
			continue
		}
		// 每段助手正文一颗气泡；同条消息上的工具记在这颗泡上。
		if assistantText != "" {
			if current != nil && current.Kind == "bot" && strings.TrimSpace(current.Lead) == "" {
				current.Lead = botRailFirstLine(assistantText)
				current.ToolCount += tools
			} else {
				start("bot", "", assistantText, ts, cursor)
				if current != nil {
					current.ToolCount += tools
				}
			}
			continue
		}
		ensureBot(ts, cursor)
		if current == nil {
			continue
		}
		current.ToolCount += tools
	}
	push()
	for i := range entries {
		entries[i].ID = botRailEntryID(&entries[i], i)
	}
	return entries
}

func botRailEntryID(e *BotRailEntry, i int) string {
	lead := e.Lead
	if utf8.RuneCountInString(lead) > 24 {
		lead = string([]rune(lead)[:24])
	}
	return e.Kind + "-" + strconv.Itoa(i) + "-" + e.Title + "-" + lead
}

func botRailBeatTitle(beat string) string {
	switch strings.TrimSpace(beat) {
	case "intro":
		return "开工"
	case "resume":
		return "Resume"
	case "dream":
		return "Dream"
	default:
		return "Wake"
	}
}

// botRailBeatLead 调度气泡副文：醒来有本轮焦点则露焦点，否则露岗位续跑句。
func botRailBeatLead(beat, text string) string {
	switch strings.TrimSpace(beat) {
	case "intro":
		return ""
	case "resume":
		return botRailFirstLine(text)
	default:
		return botRailFirstLine(botRailWakeFocus(text))
	}
}

const standingWakeLead = "继续岗位职责"

// looksLikeWakePrompt 识别岗位醒来正文（summary 丢 beat 时的兜底）。
func looksLikeWakePrompt(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	if text == standingWakeLead || text == standingWakeLead+"。" {
		return true
	}
	if strings.HasPrefix(text, standingWakeLead+"\n") {
		return true
	}
	return strings.Contains(text, "本轮焦点：")
}

// botRailWakeFocus 从醒来正文抽出给人看的副文；有焦点则取焦点，纯岗位句保留岗位句。
func botRailWakeFocus(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return standingWakeLead
	}
	const pref = "本轮焦点："
	if i := strings.Index(text, pref); i >= 0 {
		return strings.TrimSpace(text[i+len(pref):])
	}
	if text == standingWakeLead || text == standingWakeLead+"。" {
		return standingWakeLead
	}
	if strings.HasPrefix(text, standingWakeLead+"\n") {
		rest := strings.TrimSpace(strings.TrimPrefix(text, standingWakeLead))
		rest = strings.TrimPrefix(rest, "。")
		rest = strings.TrimSpace(rest)
		if rest == "" {
			return standingWakeLead
		}
		return rest
	}
	return text
}

func botRailFirstLine(text string) string {
	line := strings.TrimSpace(strings.Split(strings.TrimSpace(text), "\n")[0])
	if line == "" {
		return ""
	}
	if utf8.RuneCountInString(line) <= botRailLeadMax {
		return line
	}
	runes := []rune(line)
	return string(runes[:botRailLeadMax-1]) + "…"
}

func historyMessageType(msg map[string]any) string {
	if msg == nil {
		return ""
	}
	if t := strings.TrimSpace(stringFromAny(msg["type"])); t != "" {
		return t
	}
	return strings.TrimSpace(stringFromAny(msg["role"]))
}

func historyMessageContent(msg map[string]any) any {
	if msg == nil {
		return nil
	}
	if inner, ok := msg["message"].(map[string]any); ok && inner != nil {
		if c, exists := inner["content"]; exists {
			return c
		}
	}
	if c, exists := msg["content"]; exists {
		return c
	}
	return nil
}

func historyMessagePlainText(msg map[string]any) string {
	content := historyMessageContent(msg)
	parts := make([]string, 0)
	switch c := content.(type) {
	case string:
		return strings.TrimSpace(c)
	case []any:
		for _, raw := range c {
			block, ok := raw.(map[string]any)
			if !ok || block == nil {
				continue
			}
			typ := strings.TrimSpace(stringFromAny(block["type"]))
			if typ == "tool_use" || typ == "tool_result" || typ == "thinking" {
				continue
			}
			if text := strings.TrimSpace(stringFromAny(block["text"])); text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func historyMessageToolCount(msg map[string]any) int {
	content := historyMessageContent(msg)
	blocks, ok := content.([]any)
	if !ok {
		return 0
	}
	n := 0
	for _, raw := range blocks {
		block, ok := raw.(map[string]any)
		if !ok || block == nil {
			continue
		}
		if strings.TrimSpace(stringFromAny(block["type"])) == "tool_use" {
			n++
		}
	}
	return n
}

// historyMessageIsToolPayload：整条都是 tool_use/tool_result，没有用户可读正文。
func historyMessageIsToolPayload(msg map[string]any) bool {
	content := historyMessageContent(msg)
	blocks, ok := content.([]any)
	if !ok || len(blocks) == 0 {
		return false
	}
	sawTool := false
	for _, raw := range blocks {
		block, ok := raw.(map[string]any)
		if !ok || block == nil {
			continue
		}
		typ := strings.TrimSpace(stringFromAny(block["type"]))
		switch typ {
		case "tool_use", "tool_result":
			sawTool = true
		case "thinking":
			continue
		default:
			if strings.TrimSpace(stringFromAny(block["text"])) != "" {
				return false
			}
		}
	}
	return sawTool
}

func historyMessageHasVisibleUserText(msg map[string]any) bool {
	if historyMessageType(msg) != "user" {
		return false
	}
	if boolFromAny(msg["isMeta"]) {
		return false
	}
	content := historyMessageContent(msg)
	blocks, ok := content.([]any)
	if !ok {
		return strings.TrimSpace(historyMessagePlainText(msg)) != ""
	}
	hasText := false
	onlyTools := true
	for _, raw := range blocks {
		block, ok := raw.(map[string]any)
		if !ok || block == nil {
			continue
		}
		typ := strings.TrimSpace(stringFromAny(block["type"]))
		if typ == "tool_result" || typ == "tool_use" {
			continue
		}
		onlyTools = false
		if typ == "text" || typ == "" {
			if strings.TrimSpace(stringFromAny(block["text"])) != "" {
				hasText = true
			}
		}
	}
	if onlyTools {
		return false
	}
	return hasText || strings.TrimSpace(historyMessagePlainText(msg)) != ""
}
