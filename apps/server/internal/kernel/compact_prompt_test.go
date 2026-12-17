package kernel

import (
	"strings"
	"testing"
)

func TestFormatCompactSummaryStripsAnalysis(t *testing.T) {
	raw := "<analysis>scratch</analysis>\n<summary>keep me</summary>"
	got := FormatCompactSummary(raw)
	if strings.Contains(got, "scratch") || !strings.Contains(got, "keep me") {
		t.Fatalf("got %q", got)
	}
}

func TestCompactContinuationUsesSummary(t *testing.T) {
	got := CompactContinuation("<summary>task A</summary>", false)
	if !strings.Contains(got, "task A") || !strings.Contains(got, "continued from a previous conversation") {
		t.Fatalf("got %q", got)
	}
	auto := CompactContinuation("<summary>task A</summary>", true)
	if !strings.Contains(auto, "Resume directly") {
		t.Fatalf("auto=%q", auto)
	}
}

func TestCompactContinuationFallbackOnEmpty(t *testing.T) {
	got := CompactContinuation("   ", true)
	if got != CompactFallbackNote() {
		t.Fatalf("got %q", got)
	}
}

func TestCompactPromptIncludesCustom(t *testing.T) {
	got := CompactPrompt("keep file names")
	if !strings.Contains(got, "Additional Instructions:\nkeep file names") {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(got, "TEXT ONLY") {
		t.Fatal("missing no-tools preamble")
	}
}

func TestCompactPromptForBotUsesDutyLedger(t *testing.T) {
	got := CompactPromptFor(CompactBot, "")
	for _, want := range []string{"岗位台账", "Standing vs Current", "今日已完成", "Session rules"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in bot prompt:\n%s", want, got[:200])
		}
	}
	if strings.Contains(got, "Files and Code Sections") {
		t.Fatal("bot prompt must not use coding template sections")
	}
	normal := CompactPromptFor(CompactNormal, "")
	if !strings.Contains(normal, "Files and Code Sections") {
		t.Fatal("normal prompt missing coding sections")
	}
}

func TestCompactContinuationForBotSkipsCompleted(t *testing.T) {
	got := CompactContinuationFor(CompactBot, "<summary>2. 岗位台账:\n- 今日已完成：早报</summary>", true)
	if !strings.Contains(got, "今日已完成") || !strings.Contains(got, botCompactResumeRule) {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(got, "Skip items listed under 今日已完成") {
		t.Fatalf("auto resume missing skip rule: %q", got)
	}
	empty := CompactContinuationFor(CompactBot, "   ", true)
	if empty != CompactFallbackNoteFor(CompactBot) {
		t.Fatalf("fallback=%q", empty)
	}
}

func TestCompactContinueTextBot(t *testing.T) {
	if CompactContinueText(CompactBot) != BotCompactContinuePrompt {
		t.Fatalf("bot continue=%q", CompactContinueText(CompactBot))
	}
	if CompactContinueText(CompactNormal) != CompactContinuePrompt {
		t.Fatalf("normal continue=%q", CompactContinueText(CompactNormal))
	}
}

func TestExtractDutyLedger(t *testing.T) {
	raw := `<summary>
1. Standing vs Current:
   - Standing: 早报
   - Current window: #248

2. 岗位台账:
   - 日期：2026-11-10
   - 今日已完成：早报已发 08:40
   - 等待中：#250
   - 进行中 worker：（无）
   - 下次焦点：30 分钟后扫IM

3. User messages this window:
   - hello
</summary>`
	got := ExtractDutyLedger(raw)
	for _, want := range []string{"日期：2026-11-10", "早报已发 08:40", "等待中：#250", "下次焦点：30 分钟后扫IM"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "User messages") || strings.Contains(got, "Standing vs Current") {
		t.Fatalf("ledger leaked neighboring sections: %q", got)
	}
}

func TestMergeCompactCustom(t *testing.T) {
	if got := MergeCompactCustom("", "- 今日已完成：早报"); !strings.Contains(got, "今日已完成：早报") {
		t.Fatalf("got %q", got)
	}
	got := MergeCompactCustom("keep ids", "- 今日已完成：早报")
	if !strings.Contains(got, "keep ids") || !strings.Contains(got, "今日已完成：早报") {
		t.Fatalf("got %q", got)
	}
}
