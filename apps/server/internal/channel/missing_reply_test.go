package channel

import (
	"context"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/testdb"
)

func TestChannelReplyDelivers(t *testing.T) {
	t.Parallel()
	if !channelReplyDelivers(map[string]any{"kind": "text", "text": "hi"}) {
		t.Fatal("text with body must deliver")
	}
	if channelReplyDelivers(map[string]any{"kind": "text", "text": "  "}) {
		t.Fatal("blank text must not deliver")
	}
	if !channelReplyDelivers(map[string]any{"kind": "file", "path": "a.pdf"}) {
		t.Fatal("file with path must deliver")
	}
	if !channelReplyDelivers(map[string]any{"kind": "form", "callId": "c1"}) {
		t.Fatal("form must deliver")
	}
	if channelReplyDelivers(map[string]any{"kind": "other"}) {
		t.Fatal("unknown kind must not deliver")
	}
}

func TestSealOrphanACPToolsClearsActiveAndMarksError(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "orphan-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sid := "sess-orphan" + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := st.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	m := &Manager{
		store:       st,
		sessions:    map[string]app.SessionAttachResult{sid: {UserID: user}},
		turnStreams: map[string]*turnStreamState{},
		seq:         map[string]int{},
	}
	m.markACPToolStarted(sid, "tu-reply", "autoai-host/Reply")
	m.markACPToolStarted(sid, "tu-tool", "tool")
	m.sealOrphanACPTools(sid, user)
	if snaps := m.snapshotACPActiveTools(sid); len(snaps) != 0 {
		t.Fatalf("active tools after seal=%d", len(snaps))
	}
	m.mu.RLock()
	slots := m.turnStreams[sid].ToolResultSlot
	m.mu.RUnlock()
	if len(slots) != 2 {
		t.Fatalf("tool result slots=%d want 2", len(slots))
	}
}

func TestSpeakMissingReplyForAssistantUserTurn(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "miss-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sid := "sess-miss" + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := st.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	bot, err := st.InsertBot(ctx, user, "值班")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	m := &Manager{
		store:       st,
		sessions:    map[string]app.SessionAttachResult{sid: {UserID: user}},
		turnStreams: map[string]*turnStreamState{},
		seq:         map[string]int{},
	}
	m.resetPromptReplyState(sid, "")
	m.speakMissingReplyIfNeeded(sid, user)
	m.mu.RLock()
	ok := m.turnStreams[sid].ChannelReplyOK
	m.mu.RUnlock()
	if !ok {
		t.Fatal("fallback Reply must mark ChannelReplyOK")
	}
	page, err := st.ListBotImPage(ctx, sid, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) == 0 || page.Messages[0].Text != missingReplyText {
		t.Fatalf("im=%+v want fallback text", page.Messages)
	}
}

func TestSpeakMissingReplySkipsWhenAlreadyRepliedOrWake(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "skip-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sid := "sess-skip" + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := st.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	bot, err := st.InsertBot(ctx, user, "值班")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	m := &Manager{
		store:       st,
		sessions:    map[string]app.SessionAttachResult{sid: {UserID: user}},
		turnStreams: map[string]*turnStreamState{},
		seq:         map[string]int{},
	}
	m.resetPromptReplyState(sid, "")
	m.pushChannelReply(sid, user, map[string]any{"kind": tools.ReplyKindText, "text": "已算完"})
	m.speakMissingReplyIfNeeded(sid, user)
	page, err := st.ListBotImPage(ctx, sid, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || page.Messages[0].Text != "已算完" {
		t.Fatalf("after real reply im=%+v", page.Messages)
	}

	m.resetPromptReplyState(sid, "wake")
	m.speakMissingReplyIfNeeded(sid, user)
	page, err = st.ListBotImPage(ctx, sid, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("wake must stay silent, im=%+v", page.Messages)
	}
}

// Cursor session.sleep：acp.response 先 resetPromptTurnStream 再 finalize speakMissing；
// 已 Reply 的标记必须跨 reset 保留，否则会误发「请再发一句」。
func TestSpeakMissingReplySurvivesTurnStreamResetAfterReply(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "reset-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sid := "sess-reset-reply" + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := st.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	bot, err := st.InsertBot(ctx, user, "值班")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	m := &Manager{
		store:       st,
		sessions:    map[string]app.SessionAttachResult{sid: {UserID: user}},
		turnStreams: map[string]*turnStreamState{},
		seq:         map[string]int{},
	}
	m.resetPromptReplyState(sid, "")
	m.pushChannelReply(sid, user, map[string]any{"kind": tools.ReplyKindText, "text": "结论已发"})
	m.markPromptTurnTerminal(sid)
	m.resetPromptTurnStream(sid)
	m.mu.RLock()
	ok := m.turnStreams[sid].ChannelReplyOK
	beat := m.turnStreams[sid].PromptBeat
	term := m.turnStreams[sid].TerminalEmitted
	m.mu.RUnlock()
	if !ok || beat != "" || !term {
		t.Fatalf("after reset replyOK=%v beat=%q terminal=%v", ok, beat, term)
	}
	m.speakMissingReplyIfNeeded(sid, user)
	page, err := st.ListBotImPage(ctx, sid, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || page.Messages[0].Text != "结论已发" {
		t.Fatalf("must not inject fallback after reset, im=%+v", page.Messages)
	}
}
