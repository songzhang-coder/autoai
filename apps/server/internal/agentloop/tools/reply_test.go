package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/desktop"
)

type replyDesk struct {
	desktop.Desktop
	root string
}

func (d replyDesk) Stat(_ context.Context, path string) (desktop.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return desktop.FileInfo{}, err
	}
	return desktop.FileInfo{Size: info.Size(), ModTime: info.ModTime().UnixMilli(), IsDir: info.IsDir()}, nil
}

func TestReplyTextPushesChannelReply(t *testing.T) {
	t.Parallel()
	var got map[string]any
	tc := &Context{
		EmitChannelReply: func(data map[string]any) { got = data },
	}
	res := replyTool{}.Call(context.Background(), map[string]any{"type": "text", "text": "你好"}, tc)
	if res.IsError {
		t.Fatalf("err=%s", res.Content)
	}
	if got["kind"] != ReplyKindText || got["text"] != "你好" {
		t.Fatalf("got=%v", got)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(res.Content), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["text"] != "你好" {
		t.Fatalf("content=%s", res.Content)
	}
}

func TestSchedulerSecondTextReplyIsNotPushed(t *testing.T) {
	t.Parallel()
	var n int
	var replies int
	tc := &Context{
		EmitChannelReply: func(data map[string]any) { n++ },
		TakeTextReply: func() bool {
			replies++
			return replies == 1
		},
	}
	first := replyTool{}.Call(context.Background(), map[string]any{"type": "text", "text": "已派工"}, tc)
	second := replyTool{}.Call(context.Background(), map[string]any{"type": "text", "text": "已打开"}, tc)
	if first.IsError || second.IsError {
		t.Fatalf("first=%v second=%v", first, second)
	}
	if n != 1 {
		t.Fatalf("pushed=%d", n)
	}
	if second.Content == "" || second.Content == first.Content {
		t.Fatalf("second content=%q", second.Content)
	}
}

func TestReplyImageResolvesPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "a.png")
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	tc := &Context{
		CWD:              dir,
		Desktop:          replyDesk{root: dir},
		EmitChannelReply: func(data map[string]any) { got = data },
	}
	res := replyTool{}.Call(context.Background(), map[string]any{"type": "image", "path": "a.png", "title": "图"}, tc)
	if res.IsError {
		t.Fatalf("err=%s", res.Content)
	}
	if got["kind"] != ReplyKindImage || got["path"] != "a.png" || got["title"] != "图" {
		t.Fatalf("got=%v", got)
	}
	if got["mime"] != "image/png" {
		t.Fatalf("mime=%v", got["mime"])
	}
}

func TestReplyFileWithTextPushesCaptionThenMedia(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "deck.pdf")
	if err := os.WriteFile(path, []byte("%PDF"), 0o644); err != nil {
		t.Fatal(err)
	}
	var replies []map[string]any
	tc := &Context{
		CWD:     dir,
		Desktop: replyDesk{root: dir},
		EmitChannelReply: func(data map[string]any) {
			cp := map[string]any{}
			for k, v := range data {
				cp[k] = v
			}
			replies = append(replies, cp)
		},
	}
	res := replyTool{}.Call(context.Background(), map[string]any{
		"type": "file",
		"path": "deck.pdf",
		"text": "第 1 页改成产品介绍了",
	}, tc)
	if res.IsError {
		t.Fatalf("err=%s", res.Content)
	}
	if len(replies) != 2 {
		t.Fatalf("replies=%d want 2: %v", len(replies), replies)
	}
	if replies[0]["kind"] != ReplyKindText || replies[0]["text"] != "第 1 页改成产品介绍了" {
		t.Fatalf("caption=%v", replies[0])
	}
	if replies[1]["kind"] != ReplyKindFile || replies[1]["path"] != "deck.pdf" {
		t.Fatalf("media=%v", replies[1])
	}
}

func TestReplyFormWithTextPushesCaptionThenForm(t *testing.T) {
	t.Parallel()
	var replies []map[string]any
	tc := &Context{
		EmitChannelReply: func(data map[string]any) {
			cp := map[string]any{}
			for k, v := range data {
				cp[k] = v
			}
			replies = append(replies, cp)
		},
		EmitEvent: func(_ context.Context, event string, payload map[string]any, mode string) (EventOutcome, error) {
			return EventOutcome{
				Delivered: 1,
				Result: map[string]any{
					"added": []any{"420"},
					"form": map[string]any{
						"items": []any{map[string]any{
							"id": "420", "title": "示例方案 v7 是否要调整",
						}},
					},
				},
			}, nil
		},
	}
	res := replyTool{}.Call(context.Background(), map[string]any{
		"type":  "form",
		"text":  "08:30 早报：P1-1 已合并",
		"title": "请拍板",
		"questions": []any{map[string]any{
			"question": "示例方案 v7 是否要调整",
			"options":  []any{map[string]any{"label": "纠"}, map[string]any{"label": "不纠"}},
		}},
	}, tc)
	if res.IsError {
		t.Fatalf("err=%s", res.Content)
	}
	if len(replies) != 2 {
		t.Fatalf("replies=%d want 2: %v", len(replies), replies)
	}
	if replies[0]["kind"] != ReplyKindText || replies[0]["text"] != "08:30 早报：P1-1 已合并" {
		t.Fatalf("caption=%v", replies[0])
	}
	if replies[1]["kind"] != ReplyKindForm {
		t.Fatalf("form=%v", replies[1])
	}
}

func TestReplyFormRegistersDecide(t *testing.T) {
	t.Parallel()
	var replies []map[string]any
	var gotEvent string
	var gotPayload map[string]any
	tc := &Context{
		EmitChannelReply: func(data map[string]any) { replies = append(replies, data) },
		EmitEvent: func(_ context.Context, event string, payload map[string]any, mode string) (EventOutcome, error) {
			gotEvent = event
			gotPayload = payload
			return EventOutcome{
				Delivered: 1,
				Result: map[string]any{
					"added":   []any{"3"},
					"updated": []any{},
					"form": map[string]any{
						"items": []any{map[string]any{
							"id": "3", "title": "部署环境", "options": []any{map[string]any{"label": "测试"}},
						}},
					},
				},
			}, nil
		},
	}
	res := replyTool{}.Call(context.Background(), map[string]any{
		"type":  "form",
		"title": "确认",
		"questions": []any{map[string]any{
			"question": "部署环境",
			"options":  []any{map[string]any{"label": "测试"}},
		}},
	}, tc)
	if res.IsError {
		t.Fatalf("err=%s", res.Content)
	}
	if gotEvent != "decide.add" {
		t.Fatalf("event=%s", gotEvent)
	}
	var title string
	switch items := gotPayload["items"].(type) {
	case []map[string]any:
		if len(items) == 1 {
			title, _ = items[0]["title"].(string)
		}
	case []any:
		if len(items) == 1 {
			if row, ok := items[0].(map[string]any); ok {
				title, _ = row["title"].(string)
			}
		}
	}
	if title != "部署环境" {
		t.Fatalf("payload=%v", gotPayload)
	}
	if len(replies) != 1 || replies[0]["kind"] != ReplyKindForm {
		t.Fatalf("replies=%v", replies)
	}
	if replies[0]["callId"] == nil || replies[0]["callId"] == "" {
		t.Fatalf("missing callId: %v", replies[0])
	}
	qs, _ := replies[0]["questions"].([]any)
	if len(qs) != 1 {
		t.Fatalf("questions=%v", replies[0]["questions"])
	}
	q0, _ := qs[0].(map[string]any)
	if q0["itemId"] != "3" || q0["question"] != "部署环境" {
		t.Fatalf("q0=%v", q0)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(res.Content), &parsed); err != nil {
		t.Fatal(err)
	}
	added, _ := parsed["added"].([]any)
	if len(added) != 1 || added[0] != "3" {
		t.Fatalf("content=%s", res.Content)
	}
	if Find(HostTools(), plugins.ReplyTool) == nil {
		t.Fatal("Reply missing from HostTools")
	}
}

func TestQuestionsToDecideItems(t *testing.T) {
	t.Parallel()
	got := questionsToDecideItems([]any{
		map[string]any{"question": "版本号", "header": "正式会覆盖", "options": []any{"1.0", "1.1"}, "recommend": "1.0"},
		map[string]any{"title": "密码已换？"},
		map[string]any{"question": ""},
	})
	if len(got) != 2 {
		t.Fatalf("len=%d got=%v", len(got), got)
	}
	if got[0]["title"] != "版本号" || got[0]["detail"] != "正式会覆盖" || got[0]["recommend"] != "1.0" {
		t.Fatalf("got[0]=%v", got[0])
	}
	if got[1]["title"] != "密码已换？" {
		t.Fatalf("got[1]=%v", got[1])
	}
}
