package channel

import (
	"errors"
	"testing"

	"autoai/agent/internal/runner"
)

func TestShouldRetryCursorPromptOnDeadRunner(t *testing.T) {
	cases := []struct {
		name       string
		dispatched bool
		kind       runner.BackendKind
		err        error
		ctxDone    bool
		want       bool
	}{
		{"首帧没送达就重发", false, runner.BackendCursorACP, runner.ErrProcessGone, false, true},
		{"已派发事件不重发", true, runner.BackendCursorACP, runner.ErrProcessGone, false, false},
		{"上下文已取消不重发", false, runner.BackendCursorACP, runner.ErrProcessGone, true, false},
		{"AgentLoop 不走这条重试", false, runner.BackendAgentLoop, runner.ErrProcessGone, false, false},
		{"其他错误不重发", false, runner.BackendCursorACP, errors.New("boom"), false, false},
		{"无错误不重发", false, runner.BackendCursorACP, nil, false, false},
	}
	for _, tc := range cases {
		got := shouldRetryCursorPromptOnDeadRunner(tc.dispatched, tc.kind, tc.err, tc.ctxDone)
		if got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}
