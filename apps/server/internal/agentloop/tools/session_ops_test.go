package tools

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

func TestSessionToolsCatalog(t *testing.T) {
	t.Parallel()
	list := SessionTools()
	want := []string{"ListSessions", "CreateSession", "ViewSession", "PromptSession", "WakeSession", "AppendSession"}
	if strings.Join(names(list), ",") != strings.Join(want, ",") {
		t.Fatalf("SessionTools()=%v want %v", names(list), want)
	}
	for _, tool := range list {
		schema := tool.InputSchema()
		if schema["type"] != "object" {
			t.Fatalf("%s schema type=%v", tool.Name(), schema["type"])
		}
	}
	if !Find(list, "ListSessions").ReadOnly() || !Find(list, "ViewSession").ReadOnly() {
		t.Fatal("list/view must be read-only")
	}
	if Find(list, "CreateSession").ReadOnly() || Find(list, "PromptSession").ReadOnly() || Find(list, "WakeSession").ReadOnly() || Find(list, "AppendSession").ReadOnly() {
		t.Fatal("create/prompt/wake/append must not be read-only")
	}
	if missingRequired(Find(list, "ViewSession").InputSchema(), map[string]any{}) != "sessionId" {
		t.Fatal("ViewSession requires sessionId")
	}
	if missingRequired(Find(list, "PromptSession").InputSchema(), map[string]any{"sessionId": "s"}) != "text" {
		t.Fatal("PromptSession requires text")
	}
	if missingRequired(Find(list, "WakeSession").InputSchema(), map[string]any{"sessionId": "s"}) != "text" {
		t.Fatal("WakeSession requires text")
	}
	if missingRequired(Find(list, "AppendSession").InputSchema(), map[string]any{"sessionId": "s"}) != "text" {
		t.Fatal("AppendSession requires text")
	}
}

func TestSessionToolDescriptionsNameLongTasks(t *testing.T) {
	t.Parallel()
	create := Find(SessionTools(), "CreateSession").Description()
	if !strings.Contains(create, "Create a new session") || !strings.Contains(create, "sessionId") || strings.Contains(create, "new user ask") || strings.Contains(create, "本轮派工") {
		t.Fatalf("CreateSession=%q", create)
	}
	prompt := Find(SessionTools(), "PromptSession").Description()
	if !strings.Contains(prompt, "type=prompt") || !strings.Contains(prompt, "WakeSession") {
		t.Fatalf("PromptSession=%q", prompt)
	}
	wake := Find(SessionTools(), "WakeSession").Description()
	if !strings.Contains(wake, "Continue a session") || !strings.Contains(wake, "type=wake") || !strings.Contains(wake, "append") || strings.Contains(wake, "normal end") || strings.Contains(wake, "named worker") {
		t.Fatalf("WakeSession=%q", wake)
	}
	appendDesc := Find(SessionTools(), "AppendSession").Description()
	if !strings.Contains(appendDesc, "type=append") || !strings.Contains(appendDesc, "next-wake") {
		t.Fatalf("AppendSession=%q", appendDesc)
	}
	view := Find(SessionTools(), "ViewSession").Description()
	if !strings.Contains(view, "long task") {
		t.Fatalf("ViewSession=%q", view)
	}
	list := Find(SessionTools(), "ListSessions").Description()
	if !strings.Contains(list, "List sessions") || !strings.Contains(list, "id, title, status") || strings.Contains(list, "asks to continue") || strings.Contains(list, "Use before CreateSession") {
		t.Fatalf("ListSessions=%q", list)
	}
}

func TestListSessionsUsesOps(t *testing.T) {
	t.Parallel()
	tc := &Context{
		UserID: "alice",
		SessionOps: SessionOps{
			List: func(_ context.Context, userID string, p SessionListParams) ([]map[string]any, error) {
				if userID != "alice" || p.Limit != 10 || p.Offset != 2 {
					t.Fatalf("user=%s limit=%d offset=%d", userID, p.Limit, p.Offset)
				}
				return []map[string]any{{"id": "s1"}}, nil
			},
		},
	}
	res := Find(SessionTools(), "ListSessions").Call(context.Background(), map[string]any{"limit": 10, "offset": 2}, tc)
	if res.IsError {
		t.Fatal(res.Content)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(res.Content), &body); err != nil {
		t.Fatal(err)
	}
	if int(body["count"].(float64)) != 1 {
		t.Fatalf("count=%v", body["count"])
	}
}

func TestCreateSessionUsesOps(t *testing.T) {
	t.Parallel()
	tc := &Context{
		UserID: "alice",
		SessionOps: SessionOps{
			Create: func(_ context.Context, userID string, p SessionCreateParams) (map[string]any, error) {
				if userID != "alice" || p.SessionID != "pre-id" || !p.Keepalive {
					t.Fatalf("user=%s id=%s keepalive=%v", userID, p.SessionID, p.Keepalive)
				}
				return map[string]any{"sessionId": "pre-id", "userId": "alice", "keepalive": true}, nil
			},
		},
	}
	res := Find(SessionTools(), "CreateSession").Call(context.Background(), map[string]any{"sessionId": "pre-id", "keepalive": true}, tc)
	if res.IsError || !strings.Contains(res.Content, "pre-id") {
		t.Fatalf("res=%+v", res)
	}
}

func TestViewSessionSameUser(t *testing.T) {
	t.Parallel()
	tc := &Context{
		UserID: "alice",
		SessionOps: SessionOps{
			View: func(_ context.Context, userID string, p SessionViewParams) (map[string]any, error) {
				if userID != "alice" || p.SessionID != "other" || p.Limit != 5 {
					t.Fatalf("user=%s id=%s limit=%d", userID, p.SessionID, p.Limit)
				}
				return map[string]any{
					"sessionId":    "other",
					"messages":     []map[string]any{{"index": 0, "message": map[string]any{"role": "user"}}},
					"messageCount": 1,
					"hasMore":      false,
				}, nil
			},
		},
	}
	res := Find(SessionTools(), "ViewSession").Call(context.Background(), map[string]any{"sessionId": "other", "limit": 5}, tc)
	if res.IsError {
		t.Fatal(res.Content)
	}
	if !strings.Contains(res.Content, `"sessionId":"other"`) {
		t.Fatalf("content=%s", res.Content)
	}
}

func TestViewSessionNotFound(t *testing.T) {
	t.Parallel()
	tc := &Context{
		UserID: "alice",
		SessionOps: SessionOps{
			View: func(context.Context, string, SessionViewParams) (map[string]any, error) {
				return nil, sql.ErrNoRows
			},
		},
	}
	res := Find(SessionTools(), "ViewSession").Call(context.Background(), map[string]any{"sessionId": "bob-s"}, tc)
	if !res.IsError || res.Content != "session not found" {
		t.Fatalf("res=%+v", res)
	}
}

func TestSessionToolsRequireOps(t *testing.T) {
	t.Parallel()
	tc := &Context{UserID: "alice"}
	for _, name := range []string{"ListSessions", "CreateSession", "ViewSession", "PromptSession", "WakeSession", "AppendSession"} {
		input := map[string]any{}
		if name == "ViewSession" || name == "PromptSession" || name == "WakeSession" || name == "AppendSession" {
			input["sessionId"] = "s"
		}
		if name == "PromptSession" || name == "WakeSession" || name == "AppendSession" {
			input["text"] = "do it"
		}
		res := Find(SessionTools(), name).Call(context.Background(), input, tc)
		if !res.IsError {
			t.Fatalf("%s should fail without ops: %v", name, res)
		}
	}
}

func TestPromptSessionUsesOps(t *testing.T) {
	t.Parallel()
	tc := &Context{
		UserID: "alice",
		SessionOps: SessionOps{
			Prompt: func(_ context.Context, userID string, p SessionPromptParams) (map[string]any, error) {
				if userID != "alice" || p.SessionID != "work-1" || p.Text != "fix the alert" {
					t.Fatalf("user=%s id=%s text=%q", userID, p.SessionID, p.Text)
				}
				return map[string]any{"sessionId": "work-1", "runId": "run-9"}, nil
			},
		},
	}
	res := Find(SessionTools(), "PromptSession").Call(context.Background(), map[string]any{"sessionId": "work-1", "text": "fix the alert"}, tc)
	if res.IsError || !strings.Contains(res.Content, "run-9") {
		t.Fatalf("res=%+v", res)
	}
}

func TestWakeSessionUsesOps(t *testing.T) {
	t.Parallel()
	tc := &Context{
		UserID: "alice",
		SessionOps: SessionOps{
			Wake: func(_ context.Context, userID string, p SessionPromptParams) (map[string]any, error) {
				if userID != "alice" || p.SessionID != "work-1" || p.Text != "decide A" {
					t.Fatalf("user=%s id=%s text=%q", userID, p.SessionID, p.Text)
				}
				return map[string]any{"sessionId": "work-1", "runId": "run-w"}, nil
			},
		},
	}
	res := Find(SessionTools(), "WakeSession").Call(context.Background(), map[string]any{"sessionId": "work-1", "text": "decide A"}, tc)
	if res.IsError || !strings.Contains(res.Content, "run-w") {
		t.Fatalf("res=%+v", res)
	}
}

func TestPromptSessionNotFound(t *testing.T) {
	t.Parallel()
	tc := &Context{
		UserID: "alice",
		SessionOps: SessionOps{
			Prompt: func(context.Context, string, SessionPromptParams) (map[string]any, error) {
				return nil, sql.ErrNoRows
			},
		},
	}
	res := Find(SessionTools(), "PromptSession").Call(context.Background(), map[string]any{"sessionId": "bob-s", "text": "hi"}, tc)
	if !res.IsError || res.Content != "session not found" {
		t.Fatalf("res=%+v", res)
	}
}
