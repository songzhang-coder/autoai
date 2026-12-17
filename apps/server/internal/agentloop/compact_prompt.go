package agentloop

import "autoai/agent/internal/kernel"

func getCompactPrompt(policy kernel.CompactPolicy, customInstructions string) string {
	return kernel.CompactPromptFor(policy, customInstructions)
}

func formatCompactSummary(summary string) string {
	return kernel.FormatCompactSummary(summary)
}

func getCompactUserSummaryMessage(policy kernel.CompactPolicy, summary string, suppressFollowUpQuestions bool) string {
	return kernel.CompactContinuationFor(policy, summary, suppressFollowUpQuestions)
}
