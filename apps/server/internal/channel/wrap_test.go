package channel

import "testing"

func TestWrapInbound(t *testing.T) {
	if got := wrapInbound("web", "你好", map[string]string{"peer": "z"}); got != "你好" {
		t.Fatalf("web wrap=%q", got)
	}
	if got := wrapInbound("mobile", "你好", map[string]string{"peer": "z"}); got != "你好" {
		t.Fatalf("mobile wrap=%q", got)
	}
	if got := wrapInbound("demo", "你好", map[string]string{"peer": "z"}); got != `<channel channel_type="demo" peer="z">你好</channel>` {
		t.Fatalf("plugin wrap=%q", got)
	}
}

func TestWrapChannelMessage(t *testing.T) {
	got := wrapChannelMessage("demo", "你好", map[string]string{"peer": "zhangsan", "chat_type": "single"})
	want := `<channel channel_type="demo" chat_type="single" peer="zhangsan">你好</channel>`
	if got != want {
		t.Fatalf("got=%q want=%q", got, want)
	}
	plain := wrapChannelMessage("demo", "只正文", nil)
	if plain != `<channel channel_type="demo">只正文</channel>` {
		t.Fatalf("plain=%q", plain)
	}
	quoted := wrapChannelMessage("demo", "x", map[string]string{"peer": `a"b`})
	if quoted != `<channel channel_type="demo" peer="ab">x</channel>` {
		t.Fatalf("quoted=%q", quoted)
	}
}
