package agentloop

import (
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/kernel"
)

// ContextCategory 与前端 Context Usage 分项一致。
type ContextCategory struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Tokens int    `json:"tokens"`
	Color  string `json:"color"`
}

var sectionCategoryMeta = map[string]struct {
	name  string
	color string
}{
	"baseline":      {name: "System prompt", color: "rgb(156,163,175)"},
	"tools":         {name: "Tool definitions", color: "rgb(167,139,250)"},
	"session_rules": {name: "Rules", color: "rgb(74,222,128)"},
	"skills":        {name: "Skills", color: "rgb(217,119,6)"},
	"environment":   {name: "Environment", color: "rgb(96,165,250)"},
	"memory":        {name: "Memory", color: "rgb(244,114,182)"},
}

const conversationColor = "rgb(248,113,113)"

func estimateTokens(text string) int {
	n := utf8.RuneCountInString(text)
	if n <= 0 {
		return 0
	}
	return int(math.Ceil(float64(n) / 4))
}

// BuildContextCategories 按 System 分段 + Messages 粗估分项。
func BuildContextCategories(sections []SystemSection, messages []llm.Message, toolSchemaExtra int) []ContextCategory {
	out := make([]ContextCategory, 0, len(sections)+1)
	order := []string{"baseline", "tools", "session_rules", "skills", "environment", "memory"}
	byID := map[string]SystemSection{}
	for _, s := range sections {
		byID[s.ID] = s
	}
	for _, id := range order {
		sec, ok := byID[id]
		tokens := 0
		if ok {
			tokens = estimateTokens(sec.Body)
		}
		if id == "tools" && toolSchemaExtra > 0 {
			tokens += toolSchemaExtra
		}
		if tokens <= 0 {
			continue
		}
		meta := sectionCategoryMeta[id]
		out = append(out, ContextCategory{
			ID:     id,
			Name:   meta.name,
			Tokens: tokens,
			Color:  meta.color,
		})
	}
	conv := 0
	for _, msg := range messages {
		conv += estimateTokens(mustJSON(msg))
	}
	if conv > 0 {
		out = append(out, ContextCategory{
			ID:     "conversation",
			Name:   "Conversation",
			Tokens: conv,
			Color:  conversationColor,
		})
	}
	return out
}

// MergeContextUsage 用 API 总量对齐分项粗估，生成前端圆环/面板 payload。
// 已含 Conversation 时整体缩放；仅有 System 分项时差额记入 Conversation。
func MergeContextUsage(apiTotal, rawMax int, categories []ContextCategory) map[string]any {
	estSum := 0
	hasConversation := false
	for _, c := range categories {
		estSum += c.Tokens
		if c.ID == "conversation" {
			hasConversation = true
		}
	}
	total := estSum
	scaled := append([]ContextCategory(nil), categories...)
	if apiTotal > 0 {
		total = apiTotal
		if !hasConversation {
			residual := apiTotal - estSum
			if residual > 0 {
				scaled = append(scaled, ContextCategory{
					ID:     "conversation",
					Name:   "Conversation",
					Tokens: residual,
					Color:  conversationColor,
				})
			} else if estSum > 0 {
				scaleCategoriesToTotal(scaled, categories, apiTotal, estSum)
			} else {
				scaled = []ContextCategory{{
					ID:     "conversation",
					Name:   "Conversation",
					Tokens: apiTotal,
					Color:  conversationColor,
				}}
			}
		} else if estSum > 0 {
			scaleCategoriesToTotal(scaled, categories, apiTotal, estSum)
		} else {
			scaled = []ContextCategory{{
				ID:     "conversation",
				Name:   "Conversation",
				Tokens: apiTotal,
				Color:  conversationColor,
			}}
		}
	}
	return contextUsagePayload(total, rawMax, scaled)
}

func scaleCategoriesToTotal(scaled, original []ContextCategory, apiTotal, estSum int) {
	for i := range scaled {
		scaled[i].Tokens = int(math.Round(float64(scaled[i].Tokens) * float64(apiTotal) / float64(estSum)))
		if scaled[i].Tokens < 1 && original[i].Tokens > 0 {
			scaled[i].Tokens = 1
		}
	}
}

func contextUsagePayload(total, rawMax int, scaled []ContextCategory) map[string]any {
	if rawMax <= 0 {
		rawMax = modelContextWindowDefault
	}
	percentage := 0.0
	if rawMax > 0 && total > 0 {
		percentage = math.Round((float64(total)/float64(rawMax))*1000) / 10
	}
	cats := make([]any, 0, len(scaled))
	for _, c := range scaled {
		cats = append(cats, map[string]any{
			"id":     c.ID,
			"name":   c.Name,
			"tokens": c.Tokens,
			"color":  c.Color,
		})
	}
	return map[string]any{
		"totalTokens":  total,
		"rawMaxTokens": rawMax,
		"percentage":   percentage,
		"categories":   cats,
	}
}

// ContextUsageConversationOnly 判断是否只有 Conversation 单桶（Cursor ACP）。
func ContextUsageConversationOnly(usage map[string]any) bool {
	if usage == nil {
		return false
	}
	raw, ok := usage["categories"]
	if !ok {
		return false
	}
	items := categoryItems(raw)
	if len(items) == 0 {
		return false
	}
	for _, item := range items {
		cat, ok := item.(map[string]any)
		if !ok || cat == nil {
			return false
		}
		id := strings.TrimSpace(contextUsageString(cat["id"]))
		name := strings.TrimSpace(contextUsageString(cat["name"]))
		key := strings.ToLower(id)
		if key == "" {
			key = strings.ToLower(name)
		}
		if key != "conversation" {
			return false
		}
	}
	return true
}

func categoryItems(raw any) []any {
	switch typed := raw.(type) {
	case []any:
		return typed
	case []map[string]any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			if item != nil {
				out = append(out, item)
			}
		}
		return out
	default:
		return nil
	}
}

func contextUsageString(v any) string {
	s, _ := v.(string)
	return s
}

// ZeroContextUsage 压缩后清空占用状态。
func ZeroContextUsage(rawMax int) map[string]any {
	if rawMax <= 0 {
		rawMax = modelContextWindowDefault
	}
	return map[string]any{
		"totalTokens":  0,
		"rawMaxTokens": rawMax,
		"percentage":   0.0,
		"categories":   []any{},
	}
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}

func estimateToolSchemaTokens(tools []llm.ToolSpec) int {
	if len(tools) == 0 {
		return 0
	}
	return estimateTokens(mustJSON(tools))
}

func (s *Session) contextRawMaxTokens() int {
	model := s.configuredContextWindow()
	if model <= 0 {
		model = modelContextWindowDefault
	}
	return kernel.CompactRawMaxTokens(s.compactPolicy, model)
}

// buildContextUsageSnapshot 按当前真实 System + Messages + Tools schema 合成占用快照。
func (s *Session) buildContextUsageSnapshot(apiTotal int) map[string]any {
	if s == nil {
		return nil
	}
	cfg := s.config()
	sections := inspectSystemSections(
		cfg.spec.SessionContext(),
		cfg.cwd,
		cfg.wsFacts,
		cfg.memory,
		cfg.env,
		cfg.spec.Skills,
		nil,
	)
	toolExtra := estimateToolSchemaTokens(cfg.llmTools())
	cats := BuildContextCategories(sections, s.toLLMMessages(), toolExtra)
	return MergeContextUsage(apiTotal, s.contextRawMaxTokens(), cats)
}

func cloneContextUsageMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
