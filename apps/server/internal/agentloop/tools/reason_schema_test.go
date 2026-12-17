package tools

import "testing"

func TestFlattenMCPEnvelope(t *testing.T) {
	t.Parallel()
	flat := FlattenMCPEnvelope(map[string]any{
		"args": map[string]any{
			"type": "text",
			"text": "hi",
		},
		"toolName":           "Reply",
		"providerIdentifier": "autoai-host",
	})
	if flat["type"] != "text" || flat["text"] != "hi" {
		t.Fatalf("envelope => %#v", flat)
	}
	if _, ok := flat["toolName"]; ok {
		t.Fatal("envelope keys must be dropped")
	}
	// Skill 等自带 args 字符串：不拆
	skill := FlattenMCPEnvelope(map[string]any{"skill": "x", "args": "foo"})
	if skill["args"] != "foo" || skill["skill"] != "x" {
		t.Fatalf("skill => %#v", skill)
	}
	// 本机 writeToolCall：有 toolName 但无信封 args object
	write := FlattenMCPEnvelope(map[string]any{
		"toolName":    "writeToolCall",
		"target_file": "/a.ts",
		"contents":    "x",
	})
	if write["target_file"] != "/a.ts" {
		t.Fatalf("write => %#v", write)
	}
}

func TestWithReasonPropOptionalAndIdempotent(t *testing.T) {
	t.Parallel()
	base := objectSchema(map[string]any{
		"path": map[string]any{"type": "string"},
	}, []string{"path"})
	once := WithReasonProp(base)
	props, _ := once["properties"].(map[string]any)
	if props == nil || props["reason"] == nil {
		t.Fatalf("reason missing: %#v", once)
	}
	if props["path"] == nil {
		t.Fatal("original props must stay")
	}
	req, _ := once["required"].([]string)
	for _, k := range req {
		if k == "reason" {
			t.Fatal("reason must stay optional")
		}
	}
	twice := WithReasonProp(once)
	props2, _ := twice["properties"].(map[string]any)
	if len(props2) != len(props) {
		t.Fatalf("idempotent props: once=%d twice=%d", len(props), len(props2))
	}
	nilSchema := WithReasonProp(nil)
	if nilSchema["properties"].(map[string]any)["reason"] == nil {
		t.Fatal("nil schema should still get reason")
	}
}
