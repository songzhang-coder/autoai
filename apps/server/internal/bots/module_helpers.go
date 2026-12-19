package bots

import (
	"context"
	"net/http"
	"strings"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
)

func workSessionIDs(works map[string][]store.SessionSummaryRecord) []string {
	ids := []string{}
	for _, rows := range works {
		for _, row := range rows {
			ids = append(ids, row.SessionID)
		}
	}
	return ids
}

func rowsOwner(rows []store.Bot) string {
	for _, b := range rows {
		if owner := strings.TrimSpace(b.OwnerUserID); owner != "" {
			return owner
		}
	}
	return ""
}

func assistantEnv(botID string, seedEnv map[string]string) map[string]string {
	out := map[string]string{kernel.KeySessionKeepalive: "1"}
	if cwd := kernel.AssistantCWD(botID); cwd != "" {
		out[kernel.KeyCWD] = cwd
	}
	for k, v := range seedEnv {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func parseWakeAt(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return "", errBadUntil
	}
	return t.UTC().Format(time.RFC3339Nano), nil
}

func (m *Module) writeDuty(ctx context.Context, user, sessionID, duty string) error {
	return m.writeSessionEnv(ctx, user, sessionID, map[string]string{
		kernel.KeyPromptSessionRules: strings.TrimSpace(duty),
	})
}

func (m *Module) clearFastAppendHandles(ctx context.Context, user, sessionID string) error {
	return m.writeSessionEnv(ctx, user, sessionID, map[string]string{
		kernel.KeyFastAppendKind:         "",
		kernel.KeyFastPreviousResponseID: "",
		kernel.KeyFastConversationID:     "",
	})
}

func (m *Module) writeAssistantBaseline(ctx context.Context, user, sessionID string) error {
	if m.readSessionEnv(ctx, user, sessionID)[kernel.KeyPromptBaseline] == assistantBaseline {
		return nil
	}
	return m.writeSessionEnv(ctx, user, sessionID, map[string]string{
		kernel.KeyPromptBaseline: assistantBaseline,
	})
}

func (m *Module) writeAssistantTags(ctx context.Context, user string, b store.Bot) error {
	env := m.readSessionEnv(ctx, user, b.SessionID)
	patch := map[string]string{}
	if !kernel.EnvFlag(env, kernel.KeySessionKeepalive) {
		patch[kernel.KeySessionKeepalive] = "1"
	}
	want := kernel.AssistantCWD(b.ID)
	cwd := strings.TrimSpace(env[kernel.KeyCWD])
	// 正路径：本尊工作目录固定为 bot-{id}。
	if want != "" && cwd != want {
		patch[kernel.KeyCWD] = want
	}
	if len(patch) == 0 {
		return nil
	}
	return m.writeSessionEnv(ctx, user, b.SessionID, patch)
}

func (m *Module) readSessionEnv(ctx context.Context, user, sessionID string) map[string]string {
	sessionID = strings.TrimSpace(sessionID)
	if m.ctx == nil || m.ctx.Store == nil || sessionID == "" {
		return map[string]string{}
	}
	env, err := m.ctx.Store.GetSessionOverrideEnv(ctx, user, sessionID)
	if err != nil || env == nil {
		return map[string]string{}
	}
	return env
}

func (m *Module) writeSessionEnv(ctx context.Context, user, sessionID string, patch map[string]string) error {
	sessionID = strings.TrimSpace(sessionID)
	if m.ctx == nil || m.ctx.Store == nil || sessionID == "" || len(patch) == 0 {
		return nil
	}
	if err := m.ctx.Store.UpsertSessionOverrideEnv(ctx, user, sessionID, patch); err != nil {
		return err
	}
	if m.ctx.Runtime != nil {
		m.ctx.Runtime.BroadcastEnvChanged(sessionID, user, patch)
	}
	return nil
}

func (m *Module) readDuty(ctx context.Context, user, sessionID string) string {
	return m.readSessionEnv(ctx, user, sessionID)[kernel.KeyPromptSessionRules]
}

func (m *Module) requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := access.Require(m.ctx, w, r, access.Web, access.Runner)
	if !ok {
		return "", false
	}
	return p.UserID, true
}

func (m *Module) requireWebUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := access.Require(m.ctx, w, r, access.Web)
	if !ok {
		return "", false
	}
	return p.UserID, true
}
