package store

import (
	"encoding/json"
	"fmt"
	"strings"
)

type toolPairIndex struct {
	call   map[string]map[string]any
	result map[string]map[string]any
}

// AggregateTimelineUnits 把 compact 历史 items 聚合成可直接渲染的 units（tool / message）。
// 工具逐条展示，不做相邻折叠。
func AggregateTimelineUnits(items []map[string]any, sessionID string) []map[string]any {
	if len(items) == 0 {
		return []map[string]any{}
	}
	sessionID = strings.TrimSpace(sessionID)
	pairs := indexToolPairs(items)
	rendered := map[string]struct{}{}
	flat := make([]map[string]any, 0, len(items))

	for _, item := range items {
		if item == nil {
			continue
		}
		msgRoot, _ := item["message"].(map[string]any)
		if msgRoot == nil {
			continue
		}
		inner := msgRoot
		if nested, ok := msgRoot["message"].(map[string]any); ok && nested != nil {
			inner = nested
		}
		msgType := strings.TrimSpace(stringFromAny(msgRoot["type"]))
		if msgType == "" {
			msgType = strings.TrimSpace(stringFromAny(inner["role"]))
		}
		scheduled := boolFromAny(item["scheduledTrigger"])
		beat := strings.TrimSpace(stringFromAny(item["beat"]))
		cursor := strings.TrimSpace(stringFromAny(item["cursor"]))
		summary := item["summary"] == true
		at := strings.TrimSpace(stringFromAny(item["ts"]))
		blocks := contentBlocksOf(inner)

		if beat != "" {
			title := beatTitleForUnit(beat)
			body := historyMessagePlainText(msgRoot)
			text := body
			if title != "" && body != "" {
				text = title + "\n" + body
			} else if title != "" {
				text = title
			}
			if text != "" {
				flat = append(flat, map[string]any{
					"kind":             "message",
					"type":             "beat",
					"label":            title,
					"text":             text,
					"html":             "",
					"renderAsMarkdown": false,
					"scheduled":        scheduled,
					"pending":          false,
					"channelInbound":   false,
					"at":               at,
				})
			}
		}

		switch msgType {
		case "user":
			for _, tr := range filterBlocks(blocks, "tool_result") {
				tid := strings.TrimSpace(stringFromAny(tr["tool_use_id"]))
				if tid == "" {
					continue
				}
				if _, ok := rendered[tid]; ok {
					continue
				}
				flat = append(flat, toolUnitFromPair(tid, pairs.call[tid], tr, scheduled, summary, cursor, sessionID))
				rendered[tid] = struct{}{}
			}
			nonTool := filterBlocksNot(blocks, "tool_result")
			if text := contentBlocksPlain(nonTool); text != "" {
				flat = append(flat, map[string]any{
					"kind":             "message",
					"type":             "user",
					"label":            "User",
					"text":             text,
					"html":             "",
					"renderAsMarkdown": false,
					"scheduled":        scheduled,
					"pending":          false,
					"channelInbound":   false,
					"at":               at,
				})
			}
		case "assistant":
			for _, th := range filterBlocks(blocks, "thinking") {
				thText := strings.TrimSpace(stringFromAny(th["thinking"]))
				if thText == "" {
					thText = strings.TrimSpace(stringFromAny(th["text"]))
				}
				if thText == "" {
					continue
				}
				flat = append(flat, map[string]any{
					"kind":             "message",
					"type":             "thinking",
					"label":            "Thinking",
					"text":             thText,
					"html":             "",
					"renderAsMarkdown": false,
					"scheduled":        false,
					"pending":          false,
					"channelInbound":   false,
					"at":               at,
				})
			}
			textBlocks := filterBlocksNeither(blocks, "tool_use", "thinking")
			if text := contentBlocksPlain(textBlocks); text != "" {
				flat = append(flat, map[string]any{
					"kind":             "message",
					"type":             "assistant",
					"label":            "Assistant",
					"text":             text,
					"html":             "",
					"renderAsMarkdown": true,
					"scheduled":        scheduled,
					"pending":          false,
					"channelInbound":   false,
					"at":               at,
				})
			}
			for _, tu := range filterBlocks(blocks, "tool_use") {
				tid := strings.TrimSpace(stringFromAny(tu["id"]))
				if tid == "" {
					continue
				}
				if _, ok := rendered[tid]; ok {
					continue
				}
				flat = append(flat, toolUnitFromPair(tid, tu, pairs.result[tid], scheduled, summary, cursor, sessionID))
				rendered[tid] = struct{}{}
			}
		}
	}
	return flat
}

func indexToolPairs(items []map[string]any) toolPairIndex {
	p := toolPairIndex{
		call:   map[string]map[string]any{},
		result: map[string]map[string]any{},
	}
	for _, item := range items {
		if item == nil {
			continue
		}
		msgRoot, _ := item["message"].(map[string]any)
		if msgRoot == nil {
			continue
		}
		inner := msgRoot
		if nested, ok := msgRoot["message"].(map[string]any); ok && nested != nil {
			inner = nested
		}
		for _, b := range contentBlocksOf(inner) {
			switch strings.TrimSpace(stringFromAny(b["type"])) {
			case "tool_use":
				id := strings.TrimSpace(stringFromAny(b["id"]))
				if id != "" {
					p.call[id] = b
				}
			case "tool_result":
				id := strings.TrimSpace(stringFromAny(b["tool_use_id"]))
				if id != "" {
					p.result[id] = b
				}
			}
		}
	}
	return p
}

func toolUnitFromPair(
	tid string,
	call, result map[string]any,
	scheduled, historySummary bool,
	cursor, sessionID string,
) map[string]any {
	name := "tool"
	listTitle := ""
	startedAt := ""
	if call != nil {
		if n := strings.TrimSpace(stringFromAny(call["name"])); n != "" {
			name = n
		}
		if t := strings.TrimSpace(stringFromAny(call["title"])); t != "" {
			listTitle = t
		}
		startedAt = strings.TrimSpace(stringFromAny(call["startedAt"]))
		if listTitle == "" {
			listTitle = toolListTitleFromInput(call["input"])
		}
	}
	if listTitle == "" {
		listTitle = name
	}
	statusLabel := "已结束"
	statusClass := "is-ended"
	if result != nil {
		dur := toolDurationSuffix(result["durationMs"])
		if boolFromAny(result["is_error"]) {
			statusLabel = "失败" + dur
			statusClass = "is-err"
		} else {
			statusLabel = "成功" + dur
			statusClass = "is-ok"
		}
	}
	unit := map[string]any{
		"kind":           "tool",
		"toolUseId":      tid,
		"name":           name,
		"listTitle":      listTitle,
		"summary":        listTitle,
		"statusLabel":    statusLabel,
		"statusClass":    statusClass,
		"input":          "",
		"liveOutput":     "",
		"result":         "",
		"scheduled":      scheduled,
		"defaultOpen":    false,
		"historySummary": historySummary,
	}
	if startedAt != "" {
		unit["startedAt"] = startedAt
	}
	if historySummary && cursor != "" {
		unit["historyCursor"] = cursor
	}
	if historySummary && sessionID != "" {
		unit["sessionId"] = sessionID
	}
	return unit
}

func toolDurationSuffix(raw any) string {
	ms, ok := intFromAnyOK(raw)
	if !ok {
		return ""
	}
	return " · " + formatToolDurationMs(ms)
}

func intFromAnyOK(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		var f float64
		if _, err := fmt.Sscan(s, &f); err == nil {
			return int(f), true
		}
	}
	return 0, false
}

func formatToolDurationMs(ms int) string {
	if ms < 0 {
		ms = 0
	}
	if ms < 60_000 {
		tenths := (ms + 50) / 100
		if tenths%10 == 0 {
			return fmt.Sprintf("%ds", tenths/10)
		}
		return fmt.Sprintf("%d.%ds", tenths/10, tenths%10)
	}
	totalSec := ms / 1000
	m := totalSec / 60
	s := totalSec % 60
	return fmt.Sprintf("%d:%02d", m, s)
}

func toolListTitleFromInput(raw any) string {
	input, _ := raw.(map[string]any)
	if input == nil {
		return ""
	}
	if args, ok := input["args"].(map[string]any); ok && args != nil {
		if r := strings.TrimSpace(stringFromAny(args["reason"])); r != "" {
			return r
		}
	}
	if r := strings.TrimSpace(stringFromAny(input["reason"])); r != "" {
		return r
	}
	for _, key := range historyWireToolTitleKeys {
		if key == "reason" {
			continue
		}
		if v := strings.TrimSpace(stringFromAny(input[key])); v != "" {
			return truncateRunes(v, 160)
		}
	}
	return ""
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if max <= 0 || len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func beatTitleForUnit(beat string) string {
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

func contentBlocksOf(inner map[string]any) []map[string]any {
	raw, ok := inner["content"]
	if !ok || raw == nil {
		return nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, el := range arr {
		if m, ok := el.(map[string]any); ok && m != nil {
			out = append(out, m)
		}
	}
	return out
}

func filterBlocks(blocks []map[string]any, typ string) []map[string]any {
	out := make([]map[string]any, 0)
	for _, b := range blocks {
		if strings.TrimSpace(stringFromAny(b["type"])) == typ {
			out = append(out, b)
		}
	}
	return out
}

func filterBlocksNot(blocks []map[string]any, typ string) []map[string]any {
	out := make([]map[string]any, 0)
	for _, b := range blocks {
		if strings.TrimSpace(stringFromAny(b["type"])) != typ {
			out = append(out, b)
		}
	}
	return out
}

func filterBlocksNeither(blocks []map[string]any, a, b string) []map[string]any {
	out := make([]map[string]any, 0)
	for _, bl := range blocks {
		t := strings.TrimSpace(stringFromAny(bl["type"]))
		if t != a && t != b {
			out = append(out, bl)
		}
	}
	return out
}

func contentBlocksPlain(blocks []map[string]any) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		t := strings.TrimSpace(stringFromAny(b["type"]))
		if t == "text" || t == "" {
			if s := strings.TrimSpace(stringFromAny(b["text"])); s != "" {
				parts = append(parts, s)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

