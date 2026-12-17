package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeCursorAskQuestion(t *testing.T) {
	flat := normalizeCursorAskQuestion(map[string]any{
		"toolCallId": "call_1",
		"title":      "Need input",
		"questions": []any{
			map[string]any{
				"id":     "q1",
				"prompt": "Which mode?",
				"options": []any{
					map[string]any{"id": "agent", "label": "Agent"},
					map[string]any{"id": "plan", "label": "Plan"},
				},
				"allowMultiple": false,
			},
			map[string]any{
				"id":     "q2",
				"prompt": "Pick tags",
				"options": []any{
					map[string]any{"id": "a", "label": "A"},
					map[string]any{"id": "b", "label": "B"},
				},
				"allowMultiple": true,
			},
		},
	})
	if flat["toolCallId"] != "call_1" {
		t.Fatalf("toolCallId=%v", flat["toolCallId"])
	}
	if _, ok := flat["requestId"].(string); !ok || flat["requestId"] == "" {
		t.Fatalf("missing requestId")
	}
	input, _ := flat["input"].(map[string]any)
	if input["title"] != "Need input" {
		t.Fatalf("title=%v", input["title"])
	}
	questions, _ := input["questions"].([]any)
	if len(questions) != 2 {
		t.Fatalf("questions len=%d", len(questions))
	}
	q0, _ := questions[0].(map[string]any)
	if q0["question"] != "Which mode?" || q0["header"] != "Need input" || q0["multiSelect"] != false {
		t.Fatalf("q0=%v", q0)
	}
	q1, _ := questions[1].(map[string]any)
	if q1["multiSelect"] != true {
		t.Fatalf("q1 multiSelect=%v", q1["multiSelect"])
	}
}

func TestBuildCursorAskQuestionResultAnswered(t *testing.T) {
	params := map[string]any{
		"questions": []any{
			map[string]any{
				"id":     "q1",
				"prompt": "Which mode?",
				"options": []any{
					map[string]any{"id": "agent", "label": "Agent"},
					map[string]any{"id": "plan", "label": "Plan"},
				},
			},
			map[string]any{
				"id":     "q2",
				"prompt": "Pick tags",
				"options": []any{
					map[string]any{"id": "a", "label": "A"},
					map[string]any{"id": "b", "label": "B"},
				},
			},
		},
	}
	result := buildCursorAskQuestionResult(params, "allow", map[string]any{
		"answers": map[string]any{
			"Which mode?": "Agent",
			"Pick tags":   "A, B",
		},
	})
	outcome, _ := result["outcome"].(map[string]any)
	if outcome["outcome"] != "answered" {
		t.Fatalf("outcome=%v", outcome["outcome"])
	}
	answers, _ := outcome["answers"].([]any)
	if len(answers) != 2 {
		t.Fatalf("answers len=%d", len(answers))
	}
	a0, _ := answers[0].(map[string]any)
	if a0["questionId"] != "q1" || !sameStringSlice(a0["selectedOptionIds"], []string{"agent"}) {
		t.Fatalf("a0=%v", a0)
	}
	a1, _ := answers[1].(map[string]any)
	if a1["questionId"] != "q2" || !sameStringSlice(a1["selectedOptionIds"], []string{"a", "b"}) {
		t.Fatalf("a1=%v", a1)
	}
}

func TestBuildCursorAskQuestionResultCancelled(t *testing.T) {
	result := buildCursorAskQuestionResult(map[string]any{}, "deny", nil)
	outcome, _ := result["outcome"].(map[string]any)
	if outcome["outcome"] != "cancelled" {
		t.Fatalf("outcome=%v", outcome)
	}
}

func testCursorProcess(buf *bytes.Buffer) (*Process, *cursorDialect) {
	d := newCursorDialect("", "")
	p := &Process{
		stdin:              bufio.NewWriter(buf),
		pendingPermissions: map[string]any{},
		cursor:             d,
	}
	return p, d
}

func (d *cursorDialect) pendingAskCount() int {
	if d == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.asks)
}

func TestConsumeACPFrameCursorAskQuestionEmitsQuestionRequest(t *testing.T) {
	var buf bytes.Buffer
	p, d := testCursorProcess(&buf)
	line, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      42,
		"method":  "cursor/ask_question",
		"params": map[string]any{
			"toolCallId": "call_ask",
			"title":      "Need input",
			"questions": []any{
				map[string]any{
					"id":     "q1",
					"prompt": "Which mode?",
					"options": []any{
						map[string]any{"id": "agent", "label": "Agent"},
						map[string]any{"id": "plan", "label": "Plan"},
					},
				},
			},
		},
	})
	var got Event
	done, events, err := p.consumeACPFrame(line, "prompt-1", func(ev Event) error {
		got = ev
		return nil
	}, nil)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if done {
		t.Fatalf("ask_question should not complete prompt")
	}
	if len(events) != 1 || events[0].Type != "question.request" {
		t.Fatalf("events=%v", events)
	}
	if got.Type != "question.request" {
		t.Fatalf("onEvent type=%s", got.Type)
	}
	if got.Data["acpRequestId"] == "" || got.Data["toolCallId"] != "call_ask" {
		t.Fatalf("data=%v", got.Data)
	}
	if buf.Len() != 0 {
		t.Fatalf("should not auto-answer, got stdin %s", buf.String())
	}
	if d.pendingAskCount() == 0 {
		t.Fatalf("expected pending cursor asks")
	}
	var replayed []Event
	d.ReplayPendingPermissions(func(ev Event) error { replayed = append(replayed, ev); return nil })
	if len(replayed) != 0 {
		t.Fatalf("plugin-answered questions must not replay as permission forms: %v", replayed)
	}
}

func TestSendPermissionResponseCursorAskAnswered(t *testing.T) {
	var buf bytes.Buffer
	p, d := testCursorProcess(&buf)
	businessID := "biz-ask-1"
	d.rememberAsk(businessID, float64(7), map[string]any{
		"questions": []any{
			map[string]any{
				"id":     "q1",
				"prompt": "Which mode?",
				"options": []any{
					map[string]any{"id": "agent", "label": "Agent"},
					map[string]any{"id": "plan", "label": "Plan"},
				},
			},
		},
	}, "ask", nil)
	err := p.SendPermissionResponse(map[string]any{
		"requestId": businessID,
		"behavior":  "allow",
		"updatedInput": map[string]any{
			"answers": map[string]any{
				"Which mode?": "Plan",
			},
		},
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	_ = p.stdin.Flush()
	var frame map[string]any
	if err := json.Unmarshal(buf.Bytes(), &frame); err != nil {
		// writeFrame 可能带换行
		raw := bytes.TrimSpace(buf.Bytes())
		if err := json.Unmarshal(raw, &frame); err != nil {
			t.Fatalf("decode %q: %v", buf.String(), err)
		}
	}
	if frame["id"] != float64(7) && frame["id"] != 7 {
		// json number
		if n, ok := frame["id"].(float64); !ok || n != 7 {
			t.Fatalf("id=%v", frame["id"])
		}
	}
	result, _ := frame["result"].(map[string]any)
	outcome, _ := result["outcome"].(map[string]any)
	if outcome["outcome"] != "answered" {
		t.Fatalf("result=%v", result)
	}
	answers, _ := outcome["answers"].([]any)
	if len(answers) != 1 {
		t.Fatalf("answers=%v", answers)
	}
	a0, _ := answers[0].(map[string]any)
	if a0["questionId"] != "q1" || !sameStringSlice(a0["selectedOptionIds"], []string{"plan"}) {
		t.Fatalf("a0=%v", a0)
	}
	if d.pendingAskCount() != 0 {
		t.Fatalf("pending should be cleared")
	}
}

func sameStringSlice(got any, want []string) bool {
	switch ids := got.(type) {
	case []string:
		if len(ids) != len(want) {
			return false
		}
		for i := range want {
			if ids[i] != want[i] {
				return false
			}
		}
		return true
	case []any:
		if len(ids) != len(want) {
			return false
		}
		for i := range want {
			if fmt.Sprint(ids[i]) != want[i] {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func TestConsumeACPFrameCursorCreatePlanEmitsPermissionRequest(t *testing.T) {
	var buf bytes.Buffer
	p, d := testCursorProcess(&buf)
	cwd := t.TempDir()
	p.acpCwd = cwd
	p.writeFile = func(_ context.Context, path string, data []byte) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o644)
	}
	line, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      9,
		"method":  "cursor/create_plan",
		"params": map[string]any{
			"toolCallId": "call_plan",
			"name":       "接入 lcs",
			"overview":   "wire lcs",
			"plan":       "# 接入 lcs\n\n1. do thing",
			"todos":      []any{},
		},
	})
	var got Event
	done, events, err := p.consumeACPFrame(line, "prompt-1", func(ev Event) error {
		got = ev
		return nil
	}, nil)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if done {
		t.Fatalf("create_plan should not complete prompt")
	}
	if len(events) != 1 || events[0].Type != "permission.request" {
		t.Fatalf("events=%v", events)
	}
	if got.Type != "permission.request" {
		t.Fatalf("onEvent type=%s", got.Type)
	}
	if got.Data["title"] != "CreatePlan" {
		t.Fatalf("title=%v", got.Data["title"])
	}
	input, _ := got.Data["input"].(map[string]any)
	if input["planFilePath"] == nil || input["planFilePath"] == "" {
		t.Fatalf("missing planFilePath in %v", input)
	}
	if buf.Len() != 0 {
		t.Fatalf("should not auto-accept, got stdin %s", buf.String())
	}
	if d.pendingAskCount() == 0 {
		t.Fatalf("expected pending create_plan")
	}
}

func TestSendPermissionResponseCursorCreatePlanAccepted(t *testing.T) {
	var buf bytes.Buffer
	p, d := testCursorProcess(&buf)
	d.rememberAsk("biz-plan", "acp-plan", map[string]any{}, "plan", nil)
	if err := p.SendPermissionResponse(map[string]any{
		"requestId": "biz-plan",
		"behavior":  "allow",
	}); err != nil {
		t.Fatalf("err=%v", err)
	}
	_ = p.stdin.Flush()
	var frame map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &frame); err != nil {
		t.Fatalf("decode %q: %v", buf.String(), err)
	}
	result, _ := frame["result"].(map[string]any)
	outcome, _ := result["outcome"].(map[string]any)
	if outcome["outcome"] != "accepted" {
		t.Fatalf("want accepted, got %v", result)
	}
}

func TestSendPermissionResponseCursorAskCancelled(t *testing.T) {
	var buf bytes.Buffer
	p, d := testCursorProcess(&buf)
	d.rememberAsk("biz-2", "acp-9", map[string]any{}, "ask", nil)
	if err := p.SendPermissionResponse(map[string]any{
		"requestId": "biz-2",
		"behavior":  "deny",
	}); err != nil {
		t.Fatalf("err=%v", err)
	}
	_ = p.stdin.Flush()
	var frame map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &frame); err != nil {
		t.Fatalf("decode %q: %v", buf.String(), err)
	}
	result, _ := frame["result"].(map[string]any)
	outcome, _ := result["outcome"].(map[string]any)
	if outcome["outcome"] != "cancelled" {
		t.Fatalf("result=%v", result)
	}
}
