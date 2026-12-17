package channel

import (
	"testing"

	"autoai/agent/internal/common/app"
)

func TestCountsAsUserActivity(t *testing.T) {
	cases := []struct {
		name string
		req  app.PromptEnqueueRequest
		want bool
	}{
		{"web prompt", app.PromptEnqueueRequest{ChannelType: "web"}, true},
		{"channel inbound", app.PromptEnqueueRequest{ChannelType: "im"}, true},
		{"external wake", app.PromptEnqueueRequest{ChannelType: "web", Beat: "wake"}, true},
		{"automatic wake", app.PromptEnqueueRequest{ChannelType: "scheduled", Beat: "wake"}, false},
		{"task report", app.PromptEnqueueRequest{ChannelType: "scheduled", Beat: "wake"}, false},
		{"dream", app.PromptEnqueueRequest{ChannelType: "scheduled", Beat: "dream"}, false},
		{"resume", app.PromptEnqueueRequest{ChannelType: "resume", Beat: "resume"}, false},
	}
	for _, c := range cases {
		if got := countsAsUserActivity(c.req); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
