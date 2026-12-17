package plugins

import "strings"

// ParseSkillDescription 读取 SKILL.md 文首 YAML 的 description。
func ParseSkillDescription(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "---") {
		return ""
	}
	body := strings.TrimPrefix(raw, "---")
	body = strings.TrimLeft(body, "\r\n")
	end := strings.Index(body, "\n---")
	if end < 0 {
		return ""
	}
	fm := body[:end]
	lines := strings.Split(fm, "\n")
	var b strings.Builder
	inDesc := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "description:") {
			rest := strings.TrimSpace(strings.TrimPrefix(trim, "description:"))
			inDesc = true
			if rest == ">" || rest == ">-" || rest == "|" || rest == "|-" {
				continue
			}
			if rest != "" {
				return collapseWS(rest)
			}
			continue
		}
		if inDesc {
			if trim == "" {
				break
			}
			if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") && strings.Contains(trim, ":") && !strings.HasPrefix(trim, "-") {
				break
			}
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(strings.TrimSpace(line))
		}
	}
	return collapseWS(b.String())
}

func collapseWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
