package channel

import "testing"

func TestLiveOnlyEnvelope(t *testing.T) {
	if !liveOnlyEnvelope("turn.progress") {
		t.Fatal("query.progress must stay live-only")
	}
	if !liveOnlyEnvelope("tool.progress") {
		t.Fatal("tool.progress must stay live-only")
	}
	if liveOnlyEnvelope("conversation.delta") {
		t.Fatal("conversation.delta must persist")
	}
	if liveOnlyEnvelope("turn.terminal") {
		t.Fatal("turn.terminal must persist")
	}
	if !liveOnlyEnvelope("plugin.call.progress") {
		t.Fatal("plugin.call.progress must stay live-only")
	}
	if liveOnlyEnvelope("plugin.call") {
		t.Fatal("plugin.call must persist so tabs can replay calls")
	}
	if !liveOnlyEnvelope("channel.ingress") {
		t.Fatal("channel.ingress must stay live-only")
	}
	if !liveOnlyEnvelope("bot.wake.changed") {
		t.Fatal("bot.wake.changed must stay live-only")
	}
	if liveOnlyEnvelope("channel.reply") {
		t.Fatal("channel.reply must persist for IM history")
	}
}
