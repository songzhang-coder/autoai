package tools

import (
	"context"
	"testing"
)

func TestLiveStartsBoundDesktop(t *testing.T) {
	t.Parallel()
	var got string
	tc := &Context{StartLive: func(_ context.Context, text string) error {
		got = text
		return nil
	}}
	res := liveTool{}.Call(context.Background(), map[string]any{"text": "打开浏览器访问百度"}, tc)
	if res.IsError {
		t.Fatalf("err=%s", res.Content)
	}
	if got != "打开浏览器访问百度" {
		t.Fatalf("task=%q", got)
	}
}

func TestLiveRequiresStarter(t *testing.T) {
	t.Parallel()
	res := liveTool{}.Call(context.Background(), map[string]any{"text": "打开百度"}, &Context{})
	if !res.IsError {
		t.Fatal("expected error")
	}
}
