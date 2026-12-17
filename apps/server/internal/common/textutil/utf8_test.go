package textutil

import (
	"testing"
	"unicode/utf8"
)

func TestTruncateRunesDoesNotSplitUTF8(t *testing.T) {
	text := "中文测试" + string([]byte{0xe4, 0xb8}) // truncated char tail
	got := TruncateRunes(text, 4)
	if !utf8.ValidString(got) {
		t.Fatalf("invalid utf8: %q", got)
	}
	if len([]rune(got)) > 4 {
		t.Fatalf("expected <=4 runes, got %d (%q)", len([]rune(got)), got)
	}
}

func TestSanitizeUTF8(t *testing.T) {
	raw := "a" + string([]byte{0xff}) + "b"
	got := SanitizeUTF8(raw)
	if got != "ab" {
		t.Fatalf("got %q", got)
	}
}
