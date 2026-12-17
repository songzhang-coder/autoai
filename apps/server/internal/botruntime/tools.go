package botruntime

import "autoai/agent/internal/agentloop/llm"

const (
	toolReply         = "Reply"
	toolLive          = "Live"
	toolAskWorker     = "AskWorker"
	toolListSessions  = "ListSessions"
	toolViewSession   = "ViewSession"
	toolWakeSession   = "WakeSession"
	toolAppendSession = "AppendSession"
	toolEmit          = "Emit"
)

func fastToolSpecs() []llm.ToolSpec {
	obj := func(props map[string]any, required ...string) map[string]any {
		schema := map[string]any{
			"type":       "object",
			"properties": props,
		}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	return []llm.ToolSpec{
		{
			Name:        toolReply,
			Description: "Speak to the user. kind=text (default) or form. For form, pass questions (each with question/title); optional text is a caption before the form.",
			InputSchema: obj(map[string]any{
				"text":  map[string]any{"type": "string"},
				"kind":  map[string]any{"type": "string", "description": "text or form"},
				"type":  map[string]any{"type": "string", "description": "alias of kind"},
				"title": map[string]any{"type": "string", "description": "form title"},
				"questions": map[string]any{
					"type":        "array",
					"description": "Required for form: [{question, options?, detail?}]",
					"items":       map[string]any{"type": "object"},
				},
				"fields": map[string]any{"type": "array", "description": "alias of questions"},
			}, "text"),
		},
		{
			Name:        toolLive,
			Description: "Drive the bound desktop on the realtime live session. Pass the task in text. The live session sees the current screen and uses click, type, key, and scroll.",
			InputSchema: obj(map[string]any{
				"text": map[string]any{"type": "string", "description": "What to do on the current desktop"},
			}, "text"),
		},
		{
			Name:        toolAskWorker,
			Description: "Create a new worker session for the request and return its session id.",
			InputSchema: obj(map[string]any{
				"request": map[string]any{"type": "string", "description": "Task brief and acceptance criteria"},
			}, "request"),
		},
		{
			Name:        toolListSessions,
			Description: "List this assistant's worker sessions.",
			InputSchema: obj(map[string]any{}),
		},
		{
			Name:        toolViewSession,
			Description: "Read a worker session transcript summary.",
			InputSchema: obj(map[string]any{
				"sessionId": map[string]any{"type": "string"},
			}, "sessionId"),
		},
		{
			Name:        toolWakeSession,
			Description: "Continue a session. Pass sessionId and text.",
			InputSchema: obj(map[string]any{
				"sessionId": map[string]any{"type": "string"},
				"text":      map[string]any{"type": "string"},
			}, "sessionId", "text"),
		},
		{
			Name:        toolAppendSession,
			Description: "Append text to a worker's next wake without starting a turn now.",
			InputSchema: obj(map[string]any{
				"sessionId": map[string]any{"type": "string"},
				"text":      map[string]any{"type": "string"},
			}, "sessionId", "text"),
		},
		{
			Name:        toolEmit,
			Description: "Emit session.sleep, session.cron, or session.duty.",
			InputSchema: obj(map[string]any{
				"name":    map[string]any{"type": "string"},
				"seconds": map[string]any{"type": "number"},
				"until":   map[string]any{"type": "string"},
				"text":    map[string]any{"type": "string"},
				"expr":    map[string]any{"type": "string"},
				"tz":      map[string]any{"type": "string"},
				"id":      map[string]any{"type": "string"},
				"clear":   map[string]any{"type": "boolean"},
				"duty":    map[string]any{"type": "string"},
			}, "name"),
		},
	}
}
