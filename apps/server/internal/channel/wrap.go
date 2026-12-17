package channel

import (
	"sort"
	"strings"
	"unicode"

	"autoai/agent/internal/common/app"
)

// wrapInbound 人机 UI 通道（web / mobile）正文原文；其它通道包 `<channel channel_type="{name}" …>正文</channel>`。
func wrapInbound(channel, text string, attrs map[string]string) string {
	channel = strings.TrimSpace(channel)
	if app.IsUserUIChannel(channel) {
		return text
	}
	return wrapChannelMessage(channel, text, attrs)
}

// wrapChannelMessage 包一层 channel 入站：`<channel channel_type="{name}" …>正文</channel>`。
func wrapChannelMessage(plugin, text string, attrs map[string]string) string {
	plugin = sanitizeAttr(plugin)
	var b strings.Builder
	b.WriteString(`<channel channel_type="`)
	b.WriteString(plugin)
	b.WriteString(`"`)
	keys := make([]string, 0, len(attrs))
	for key := range attrs {
		if sanitizeAttrKey(key) == "" || key == "channel_type" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		val := sanitizeAttr(attrs[key])
		if val == "" {
			continue
		}
		b.WriteString(" ")
		b.WriteString(sanitizeAttrKey(key))
		b.WriteString(`="`)
		b.WriteString(val)
		b.WriteString(`"`)
	}
	b.WriteString(">")
	b.WriteString(text)
	b.WriteString("</channel>")
	return b.String()
}

func sanitizeAttrKey(key string) string {
	var b strings.Builder
	for i, r := range strings.TrimSpace(key) {
		if i == 0 {
			if r != '_' && !unicode.IsLetter(r) {
				continue
			}
		} else if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func sanitizeAttr(val string) string {
	val = strings.TrimSpace(val)
	val = strings.ReplaceAll(val, `"`, "")
	val = strings.ReplaceAll(val, "\n", " ")
	val = strings.ReplaceAll(val, "\r", " ")
	return strings.TrimSpace(val)
}
