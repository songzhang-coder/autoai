package channel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

type ingressRuntime struct {
	app.RuntimeManager
	prompts []app.PromptEnqueueRequest
	attach  app.SessionAttachResult
}

func (r *ingressRuntime) EnqueuePrompt(_ context.Context, req app.PromptEnqueueRequest) (string, error) {
	r.prompts = append(r.prompts, req)
	return "run-1", nil
}

func (r *ingressRuntime) AttachSession(_ context.Context, req app.SessionAttachRequest) (app.SessionAttachResult, error) {
	if r.attach.SessionID == "" {
		r.attach = app.SessionAttachResult{SessionID: "attached-1", UserID: req.UserID}
	}
	return r.attach, nil
}

func ingressPluginFiles(name string, caps string) map[string][]byte {
	body := `{"name":"` + name + `","version":"1.0.0","autoai":{"apiVersion":"3","capabilities":{"session":[` + caps + `]}}}`
	return map[string][]byte{".codex-plugin/plugin.json": []byte(body)}
}

func TestIngressHTTP(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "ingress-alice"
	sid := "ingress-alice-session-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := st.EnsureSessionOverrideEnv(ctx, user, sid); err != nil {
		t.Fatal(err)
	}
	bot, err := st.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, bot.ID, sid); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSessionBotID(ctx, user, sid, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.PutBotPlugin(ctx, user, bot.ID, store.UserPlugin{Name: "demo", Version: "1.0.0", Commit: "c1", Files: ingressPluginFiles("demo", `"ingress"`)}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutBotPlugin(ctx, user, bot.ID, store.UserPlugin{Name: "plain", Version: "1.0.0", Commit: "c1", Files: ingressPluginFiles("plain", `"model"`)}); err != nil {
		t.Fatal(err)
	}
	rt := &ingressRuntime{}
	k := kernel.New(st, st, nil, config.Model{})
	mod := NewIngressModule(k)
	appCtx := &app.AppContext{Store: st, Runtime: rt}
	if err := mod.Init(appCtx); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := mod.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "ws_auth", Value: auth.CreateWebSessionWithProvider(user, "")}

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/channel/ingress", strings.NewReader(body))
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}

	rr := post(`{"channel":"demo","text":"你好","attrs":{"peer":"zhangsan"},"sessionId":"` + sid + `"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if len(rt.prompts) != 1 {
		t.Fatalf("prompts=%d", len(rt.prompts))
	}
	got := rt.prompts[0]
	if got.Beat != "" || got.ChannelType != "demo" || got.SessionID != sid {
		t.Fatalf("prompt=%+v", got)
	}
	if got.Text != `<channel channel_type="demo" peer="zhangsan">你好</channel>` {
		t.Fatalf("text=%q", got.Text)
	}

	if rr := post(`{"channel":"demo","text":"原文进助手","plain":true,"sessionId":"` + sid + `"}`); rr.Code != http.StatusOK {
		t.Fatalf("plain status=%d body=%s", rr.Code, rr.Body.String())
	}
	if len(rt.prompts) != 2 || rt.prompts[1].Text != "原文进助手" {
		t.Fatalf("plain prompt=%+v", rt.prompts)
	}

	if rr := post(`{"channel":"web","text":"网页开口","sessionId":"` + sid + `"}`); rr.Code != http.StatusOK {
		t.Fatalf("web ingress status=%d body=%s", rr.Code, rr.Body.String())
	}
	if len(rt.prompts) != 3 || rt.prompts[2].ChannelType != "web" || rt.prompts[2].Text != "网页开口" {
		t.Fatalf("web prompt=%+v", rt.prompts)
	}

	if rr := post(`{"channel":"plain","text":"x","sessionId":"` + sid + `"}`); rr.Code != http.StatusForbidden {
		t.Fatalf("plain plugin status=%d body=%s", rr.Code, rr.Body.String())
	}
	if rr := post(`{"channel":"missing","text":"x","sessionId":"` + sid + `"}`); rr.Code != http.StatusForbidden {
		t.Fatalf("missing plugin status=%d body=%s", rr.Code, rr.Body.String())
	}

	bob := &http.Cookie{Name: "ws_auth", Value: auth.CreateWebSessionWithProvider("ingress-bob", "")}
	req := httptest.NewRequest(http.MethodPost, "/api/channel/ingress", strings.NewReader(`{"channel":"demo","text":"x","sessionId":"`+sid+`"}`))
	req.AddCookie(bob)
	cross := httptest.NewRecorder()
	mux.ServeHTTP(cross, req)
	if cross.Code != http.StatusNotFound {
		t.Fatalf("cross-user status=%d body=%s", cross.Code, cross.Body.String())
	}

	var env struct {
		OK   bool           `json:"ok"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil || env.Data["runId"] != "run-1" {
		t.Fatalf("envelope=%s err=%v", rr.Body.String(), err)
	}
}

func TestIngressUsesLatestAssistant(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "ingress-latest-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	oldSID, newSID := "sess-old-"+user, "sess-new-"+user
	rt := &ingressRuntime{}
	k := kernel.New(st, st, nil, config.Model{})
	mod := NewIngressModule(k)
	appCtx := &app.AppContext{Store: st, Runtime: rt}
	if err := mod.Init(appCtx); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := mod.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "ws_auth", Value: auth.CreateWebSessionWithProvider(user, "")}
	post := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/channel/ingress", strings.NewReader(`{"channel":"demo","text":"你好"}`))
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	if rr := post(); rr.Code != http.StatusBadRequest {
		t.Fatalf("no assistant status=%d body=%s", rr.Code, rr.Body.String())
	}
	older, err := st.InsertBot(ctx, user, "旧")
	if err != nil {
		t.Fatal(err)
	}
	newer, err := st.InsertBot(ctx, user, "新")
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ botID, sid string }{
		{older.ID, oldSID},
		{newer.ID, newSID},
	} {
		if err := st.EnsureSessionOverrideEnv(ctx, user, pair.sid); err != nil {
			t.Fatal(err)
		}
		if _, err := st.BindBotSession(ctx, user, pair.botID, pair.sid); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PutBotPlugin(ctx, user, newer.ID, store.UserPlugin{Name: "demo", Version: "1.0.0", Commit: "c1", Files: ingressPluginFiles("demo", `"ingress"`)}); err != nil {
		t.Fatal(err)
	}
	rr := post()
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if len(rt.prompts) != 1 || rt.prompts[0].SessionID != newSID {
		t.Fatalf("prompts=%+v", rt.prompts)
	}
}

func TestIngressUsesSelectedAssistant(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "ingress-pick-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	oldSID, newSID := "sess-old-"+user, "sess-new-"+user
	rt := &ingressRuntime{}
	k := kernel.New(st, st, nil, config.Model{})
	mod := NewIngressModule(k)
	appCtx := &app.AppContext{Store: st, Runtime: rt}
	if err := mod.Init(appCtx); err != nil {
		t.Fatal(err)
	}
	older, err := st.InsertBot(ctx, user, "旧")
	if err != nil {
		t.Fatal(err)
	}
	newer, err := st.InsertBot(ctx, user, "新")
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ botID, sid string }{
		{older.ID, oldSID},
		{newer.ID, newSID},
	} {
		if err := st.EnsureSessionOverrideEnv(ctx, user, pair.sid); err != nil {
			t.Fatal(err)
		}
		if _, err := st.BindBotSession(ctx, user, pair.botID, pair.sid); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PutBotPlugin(ctx, user, older.ID, store.UserPlugin{Name: "demo", Version: "1.0.0", Commit: "c1", Files: ingressPluginFiles("demo", `"ingress"`)}); err != nil {
		t.Fatal(err)
	}
	sid, err := mod.botSession(ctx, user, older.ID)
	if err != nil || sid != oldSID {
		t.Fatalf("selected=%q err=%v", sid, err)
	}
	sid, err = mod.botSession(ctx, user, "")
	if err != nil || sid != newSID {
		t.Fatalf("default=%q err=%v", sid, err)
	}
	sid, err = mod.botSession(ctx, user, "missing")
	if err != nil || sid != newSID {
		t.Fatalf("missing=%q err=%v", sid, err)
	}

	mux := http.NewServeMux()
	if err := mod.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "ws_auth", Value: auth.CreateWebSessionWithProvider(user, "")}
	req := httptest.NewRequest(http.MethodPost, "/api/channel/ingress", strings.NewReader(`{"channel":"demo","text":"你好","botId":"`+older.ID+`"}`))
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if len(rt.prompts) != 1 || rt.prompts[0].SessionID != oldSID {
		t.Fatalf("prompts=%+v", rt.prompts)
	}
}

func TestListenRestarts(t *testing.T) {
	prev := listenRestartWait
	listenRestartWait = time.Millisecond
	t.Cleanup(func() { listenRestartWait = prev })

	starts := make(chan struct{}, 8)
	mod := NewIngressModule(nil)
	mod.SetListenStarter(func(ctx context.Context, req ListenStartRequest) (ListenHandle, error) {
		starts <- struct{}{}
		wait := make(chan error, 1)
		close(wait)
		return listenStub{wait: wait}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		mod.keepListen(ctx, listenKey{user: "u", plugin: "p"}, listenWanted{action: "listen", session: "s1"})
	}()
	<-starts
	<-starts
	cancel()
	// 等监听循环退出再恢复 listenRestartWait；否则 cleanup 的写入与循环里的读取构成数据竞争。
	deadline := time.After(2 * time.Second)
	for {
		select {
		case <-done:
			return
		case <-starts:
			// 循环可能正卡在向 starts 发送，排空以免它看不到取消。
		case <-deadline:
			t.Fatal("keepListen did not return after cancel")
		}
	}
}

func TestKeepListenCancelWaitsForProcessExit(t *testing.T) {
	prev := listenRestartWait
	listenRestartWait = time.Millisecond
	t.Cleanup(func() { listenRestartWait = prev })

	var kills atomic.Int32
	started := make(chan struct{})
	holdWait := make(chan struct{})
	mod := NewIngressModule(nil)
	mod.SetListenStarter(func(ctx context.Context, req ListenStartRequest) (ListenHandle, error) {
		close(started)
		wait := make(chan error, 1)
		return listenStub{
			wait: wait,
			onKill: func() {
				kills.Add(1)
				go func() {
					<-holdWait
					wait <- nil
				}()
			},
		}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		mod.keepListen(ctx, listenKey{user: "u", plugin: "p"}, listenWanted{action: "listen", session: "s1"})
	}()
	<-started
	cancel()
	select {
	case <-done:
		t.Fatal("keepListen returned before process Wait finished")
	case <-time.After(30 * time.Millisecond):
	}
	if kills.Load() != 1 {
		t.Fatalf("kills=%d want 1", kills.Load())
	}
	close(holdWait)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("keepListen did not return after Wait")
	}
}

type listenStub struct {
	wait   chan error
	onKill func()
}

func (s listenStub) Wait() error {
	return <-s.wait
}

func (s listenStub) Kill() error {
	if s.onKill != nil {
		s.onKill()
	}
	return nil
}
