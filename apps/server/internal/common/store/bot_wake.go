package store

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// ParseWakeBlocks 读 wake_text：JSON 块表；旧纯文本视为 assistant 一块。
func ParseWakeBlocks(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	out := map[string]string{}
	if raw == "" {
		return out
	}
	if raw[0] == '{' {
		var decoded map[string]string
		if err := json.Unmarshal([]byte(raw), &decoded); err == nil {
			for k, v := range decoded {
				k, v = strings.TrimSpace(k), strings.TrimSpace(v)
				if k == "" || v == "" {
					continue
				}
				out[k] = v
			}
			return out
		}
	}
	out[WakeBlockAssistant] = raw
	return out
}

// EncodeWakeBlocks 编码块表；空表为 ""。
func EncodeWakeBlocks(blocks map[string]string) string {
	clean := map[string]string{}
	for k, v := range blocks {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		clean[k] = v
	}
	if len(clean) == 0 {
		return ""
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return ""
	}
	return string(raw)
}

// DueWakeParts 拆用户开口要带走的到期块。
// 非 assistant 块到期；assistant 块仅在工作钟已到时到期。
func DueWakeParts(raw string, workDue bool) (due, kept map[string]string) {
	due = map[string]string{}
	kept = map[string]string{}
	for k, v := range ParseWakeBlocks(raw) {
		if k == WakeBlockAssistant && !workDue {
			kept[k] = v
			continue
		}
		due[k] = v
	}
	return due, kept
}

// RenderWakeBlocks 拼接展示 / 入队焦点：assistant 优先，其余按 key 排序。
func RenderWakeBlocks(blocks map[string]string) string {
	if len(blocks) == 0 {
		return ""
	}
	var parts []string
	if a := strings.TrimSpace(blocks[WakeBlockAssistant]); a != "" {
		parts = append(parts, a)
	}
	keys := make([]string, 0, len(blocks))
	for k := range blocks {
		if k == WakeBlockAssistant {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := strings.TrimSpace(blocks[k]); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "\n")
}

// BotWakeFocus 从原始 wake_text 拼出焦点正文。
func BotWakeFocus(raw string) string {
	return RenderWakeBlocks(ParseWakeBlocks(raw))
}

// MergeWakeFocus 按非空行追加去重，保序。
func MergeWakeFocus(existing, add string) string {
	var out []string
	seen := map[string]bool{}
	addLine := func(line string) {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			return
		}
		seen[line] = true
		out = append(out, line)
	}
	for _, line := range strings.Split(existing, "\n") {
		addLine(line)
	}
	for _, line := range strings.Split(add, "\n") {
		addLine(line)
	}
	return strings.Join(out, "\n")
}

func earlierRFC3339(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	ta, ea := time.Parse(time.RFC3339Nano, a)
	if ea != nil {
		ta, ea = time.Parse(time.RFC3339, a)
	}
	tb, eb := time.Parse(time.RFC3339Nano, b)
	if eb != nil {
		tb, eb = time.Parse(time.RFC3339, b)
	}
	if ea != nil {
		return b
	}
	if eb != nil {
		return a
	}
	if tb.Before(ta) {
		return b
	}
	return a
}

// WakeAtDue 判断 RFC3339 / RFC3339Nano 闹钟是否已到期。
func WakeAtDue(raw string, now time.Time) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return false
	}
	return !t.After(now.UTC())
}
