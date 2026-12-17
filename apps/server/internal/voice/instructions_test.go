package voice

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBuildVoiceInstructionsIncludesPersonaAndConstraint(t *testing.T) {
	got := BuildVoiceInstructions("你是小助。", "负责值班告警。", "用户喜欢简短回答。")
	for _, want := range []string{"你是小助。", "负责值班告警。", "用户喜欢简短回答。", "ask_bot"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}

func TestBuildVoiceInstructionsTruncatesMemory(t *testing.T) {
	mem := strings.Repeat("记", maxVoiceMemoryRunes+200)
	got := BuildVoiceInstructions("基线", "岗位", mem)
	if utf8.RuneCountInString(got) > maxVoiceInstructionsRunes {
		t.Fatalf("len=%d", utf8.RuneCountInString(got))
	}
	if !strings.Contains(got, "基线") || !strings.Contains(got, "岗位") {
		t.Fatalf("%q", got)
	}
}
