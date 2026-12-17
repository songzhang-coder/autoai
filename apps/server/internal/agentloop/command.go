package agentloop

import (
	"strings"
	"unicode"
)

func extractTag(text, tag string) string {
	open := "<" + tag + ">"
	close := "</" + tag + ">"
	start := strings.Index(text, open)
	end := strings.Index(text, close)
	if start < 0 || end < 0 || end < start+len(open) {
		return ""
	}
	return strings.TrimSpace(text[start+len(open) : end])
}

// ParseSlashCommand 解析 /name args 或 command-name XML。
func ParseSlashCommand(text string) (name, args string, ok bool) {
	return parseCommand(text)
}

func parseCommand(text string) (name, args string, ok bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", false
	}
	if name, args, ok = parseCommandXML(text); ok {
		return name, args, true
	}
	return parseSlashLine(text)
}

func parseCommandXML(text string) (name, args string, ok bool) {
	raw := extractTag(text, "command-name")
	if raw == "" {
		return "", "", false
	}
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "/"))
	if raw == "" {
		return "", "", false
	}
	return raw, extractTag(text, "command-args"), true
}

func parseSlashLine(text string) (name, args string, ok bool) {
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	body := strings.TrimLeft(text[1:], " \t")
	if body == "" {
		return "", "", false
	}
	name, rest := splitOnceWS(body)
	return name, strings.TrimSpace(rest), name != ""
}

func splitOnceWS(s string) (string, string) {
	i := strings.IndexFunc(s, unicode.IsSpace)
	if i < 0 {
		return s, ""
	}
	return s[:i], s[i+1:]
}

func commandName(text string) string {
	name, _, ok := parseCommand(text)
	if !ok {
		return ""
	}
	return strings.ToLower(name)
}

func resolveSkill(text string, skillNames []string) (skill, args string, ok bool) {
	name, args, parsed := parseCommand(text)
	if !parsed {
		return "", "", false
	}
	switch strings.ToLower(name) {
	case "clear", "compact":
		return "", "", false
	}
	for _, item := range skillNames {
		if strings.EqualFold(item, name) {
			return item, args, true
		}
	}
	return "", "", false
}

func slashCommandMetadata(name, args string) string {
	var b strings.Builder
	b.WriteString("<command-message>")
	b.WriteString(name)
	b.WriteString("</command-message>\n<command-name>/")
	b.WriteString(name)
	b.WriteString("</command-name>")
	if strings.TrimSpace(args) != "" {
		b.WriteString("\n<command-args>")
		b.WriteString(args)
		b.WriteString("</command-args>")
	}
	return b.String()
}
