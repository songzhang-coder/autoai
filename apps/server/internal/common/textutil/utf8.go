package textutil

import (
	"strings"
	"unicode/utf8"
)

// SanitizeUTF8 ensures PostgreSQL TEXT/JSONB fields receive valid UTF-8.
func SanitizeUTF8(raw string) string {
	if raw == "" {
		return ""
	}
	if utf8.ValidString(raw) {
		return raw
	}
	return strings.ToValidUTF8(raw, "")
}

// TruncateRunes shortens text to at most maxRunes Unicode code points.
func TruncateRunes(text string, maxRunes int) string {
	text = SanitizeUTF8(text)
	if maxRunes <= 0 || text == "" {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes])
}
