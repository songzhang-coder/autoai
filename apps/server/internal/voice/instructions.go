package voice

import (
	"strings"

	"autoai/agent/internal/common/textutil"
)

const (
	maxVoiceInstructionsRunes = 6000
	maxVoiceMemoryRunes       = 2500
	voiceCallConstraint       = "你正在与用户进行实时语音通话。用简短口语回答。" +
		"你无法直接查文件、跑命令或改系统；需要动手或外部信息时调用工具 ask_bot（参数 request 写清诉求），" +
		"用工具返回的结论继续口语回答，不要让用户去点按钮。"
	voiceIMConstraint = "用户发来一条语音消息。听懂后用简短口语直接回答（会以文本发回当前对话）。" +
		"不要转写原文；不要写长文或列表；一句话说清即可。"
)

// BuildVoiceInstructions 拼 Omni 快聊用人设：基线 + 岗位 + 记忆摘要 + 通话约束。
func BuildVoiceInstructions(baseline, duty, memory string) string {
	return buildVoiceInstructions(baseline, duty, memory, voiceCallConstraint)
}

// BuildVoiceIMInstructions IM 语音气泡一轮：同人设，约束改为短口播回条。
func BuildVoiceIMInstructions(baseline, duty, memory string) string {
	return buildVoiceInstructions(baseline, duty, memory, voiceIMConstraint)
}

func buildVoiceInstructions(baseline, duty, memory, constraint string) string {
	var parts []string
	if b := strings.TrimSpace(baseline); b != "" {
		parts = append(parts, b)
	}
	if d := strings.TrimSpace(duty); d != "" {
		parts = append(parts, "# 岗位\n"+d)
	}
	if m := strings.TrimSpace(memory); m != "" {
		m = textutil.TruncateRunes(m, maxVoiceMemoryRunes)
		parts = append(parts, "# 记忆\n"+m)
	}
	if c := strings.TrimSpace(constraint); c != "" {
		parts = append(parts, "# 场景\n"+c)
	}
	out := strings.Join(parts, "\n\n")
	return textutil.TruncateRunes(out, maxVoiceInstructionsRunes)
}
