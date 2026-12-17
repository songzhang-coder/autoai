package channel

import "testing"

func TestSessionPlanFields(t *testing.T) {
	plan := SessionPlan{
		UserSessionID: "s1",
		ChannelType:   "web",
	}
	if plan.UserSessionID != "s1" || plan.ChannelType != "web" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}
