package voice

import (
	"strings"
	"testing"
)

// responseStatus 只读 response.status，缺失或非 map 时返回空串。
func TestResponseStatusTable(t *testing.T) {
	cases := []struct {
		name string
		msg  map[string]any
		want string
	}{
		{"missing", map[string]any{}, ""},
		{"not-a-map", map[string]any{"response": "ok"}, ""},
		{"upper-trim", map[string]any{"response": map[string]any{"status": "  COMPLETED "}}, "completed"},
		{"nil-status", map[string]any{"response": map[string]any{"status": nil}}, "<nil>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := responseStatus(c.msg); got != c.want {
				t.Fatalf("responseStatus => %q, want %q", got, c.want)
			}
		})
	}
}

// imageItemID 只在 item.content 含 input_image 时返回 id。
func TestImageItemID(t *testing.T) {
	noItem := map[string]any{}
	if id, ok := imageItemID(noItem); ok || id != "" {
		t.Fatalf("no item => (%q,%v), want (\"\",false)", id, ok)
	}
	audioOnly := map[string]any{"item": map[string]any{
		"id":      "item_a",
		"content": []any{map[string]any{"type": "input_audio"}},
	}}
	if id, ok := imageItemID(audioOnly); ok || id != "" {
		t.Fatalf("audio only => (%q,%v), want (\"\",false)", id, ok)
	}
	imageNoID := map[string]any{"item": map[string]any{
		"content": []any{map[string]any{"type": "input_image"}},
	}}
	if id, ok := imageItemID(imageNoID); ok || id != "" {
		t.Fatalf("image without id => (%q,%v), want (\"\",false)", id, ok)
	}
	ok := map[string]any{"item": map[string]any{
		"id": "  item_img  ",
		"content": []any{
			map[string]any{"type": "input_text"},
			"not-a-map",
			map[string]any{"type": "input_image"},
		},
	}}
	if id, got := imageItemID(ok); !got || id != "item_img" {
		t.Fatalf("image item => (%q,%v), want (\"item_img\",true)", id, got)
	}
}

// realtimeDialURL 拒绝空地址与非 ws/wss scheme。
func TestRealtimeDialURLErrors(t *testing.T) {
	if _, err := realtimeDialURL("   ", "m"); err == nil {
		t.Fatal("empty base URL should fail")
	}
	if _, err := realtimeDialURL("ftp://example/v1/realtime", "m"); err == nil {
		t.Fatal("ftp scheme should fail")
	}
	got, err := realtimeDialURL("ws://example/v1/realtime?x=1", "m1")
	if err != nil {
		t.Fatalf("ws base URL: %v", err)
	}
	if !strings.Contains(got, "model=m1") || !strings.Contains(got, "x=1") {
		t.Fatalf("query not preserved: %s", got)
	}
}

// formatUpstreamError 在空值/无 message 时给通用文案，并保留 code 前缀。
func TestFormatUpstreamErrorEdges(t *testing.T) {
	if err := formatUpstreamError(nil); err == nil || err.Error() != "上游语音错误" {
		t.Fatalf("nil => %v, want 上游语音错误", err)
	}
	// 仅有 code、没有 message 时，原文是 fmt.Sprint(map)，其中已含 code，不再重复前缀。
	err := formatUpstreamError(map[string]any{"code": "bad_request"})
	if err == nil || err.Error() != "上游语音错误: map[code:bad_request]" {
		t.Fatalf("code-only => %v", err)
	}
	// message 不含 code 时补上 code 前缀。
	err = formatUpstreamError(map[string]any{"code": "bad_request", "message": "invalid model"})
	if err == nil || err.Error() != "上游语音错误: bad_request: invalid model" {
		t.Fatalf("code prefix => %v", err)
	}
	err = formatUpstreamError(map[string]any{"code": "bad_request", "message": "bad_request: invalid model"})
	if err == nil || err.Error() != "上游语音错误: bad_request: invalid model" {
		t.Fatalf("duplicate code should not be prefixed twice: %v", err)
	}
}

// isSoftUpstreamError 对 nil 与普通错误分别返回 false。
func TestIsSoftUpstreamErrorNilAndHard(t *testing.T) {
	if isSoftUpstreamError(nil) {
		t.Fatal("nil error should not be soft")
	}
	if isSoftUpstreamError(errPlainForTest{}) {
		t.Fatal("plain error should not be soft")
	}
}

type errPlainForTest struct{}

func (errPlainForTest) Error() string { return "upstream exploded" }
