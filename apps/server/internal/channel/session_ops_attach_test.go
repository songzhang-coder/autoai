package channel

import (
	"context"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/bots"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

func managerWithBots(t *testing.T, st *store.Store) *Manager {
	m := NewManager(st, config.Config{AgentsRoot: t.TempDir()})
	life := bots.NewModule()
	if err := life.Init(&app.AppContext{Store: st, Runtime: m}); err != nil {
		panic(err)
	}
	m.SetAssistantLife(life)
	return m
}

func TestSessionOpsCreateFromAssistantTagsBot(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "ops-bot-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	localDev := "rt-10ca1de71ce00002"
	mainID := "main-" + user
	if err := st.EnsureSessionOverrideEnv(ctx, user, mainID); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSessionOverrideEnv(ctx, user, mainID, map[string]string{
		kernel.KeyCWD:                "bot-main",
		kernel.KeyTerminal:           localDev,
		kernel.KeyTerminalLabel:      "Dev",
		kernel.KeyModel:              "m-1",
		kernel.KeyModelProtocol:      "openai",
		kernel.KeyPermission:         "default",
		kernel.KeyPromptBaseline:     "assistant baseline",
		kernel.KeyPromptSessionRules: "duty",
		"REPO":                       "auto_a",
	}); err != nil {
		t.Fatal(err)
	}
	bot, err := st.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, bot.ID, mainID); err != nil {
		t.Fatal(err)
	}

	m := managerWithBots(t, st)
	claimClientTerminal(t, m.DesktopManager(), user, localDev, "Dev", "linux", t.TempDir())
	ops := m.sessionOps(mainID)
	created, err := ops.Create(ctx, user, tools.SessionCreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := created["sessionId"].(string)
	if workID == "" || created["botId"] != bot.ID {
		t.Fatalf("created=%v", created)
	}
	if keepalive, _ := created["keepalive"].(bool); !keepalive {
		t.Fatalf("keepalive=%v", created["keepalive"])
	}
	workEnv, err := st.GetSessionOverrideEnv(ctx, user, workID)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		kernel.KeyCWD:           "bot-main",
		kernel.KeyTerminal:      localDev,
		kernel.KeyTerminalLabel: "Dev",
		kernel.KeyModel:         "m-1",
		kernel.KeyModelProtocol: "openai",
		kernel.KeyPermission:    "default",
		"REPO":                  "auto_a",
	} {
		if workEnv[key] != want {
			t.Fatalf("work %s=%q want %q env=%v", key, workEnv[key], want, workEnv)
		}
	}
	if workEnv[kernel.KeyPromptBaseline] != bots.WorkerBaseline || workEnv[kernel.KeyPromptSessionRules] != "" {
		t.Fatalf("worker baseline=%q rules=%q", workEnv[kernel.KeyPromptBaseline], workEnv[kernel.KeyPromptSessionRules])
	}
	got, err := st.SessionBotID(ctx, user, workID)
	if err != nil || got != bot.ID {
		t.Fatalf("bot_id=%q err=%v", got, err)
	}
	listed, err := st.QuerySessionSummaries(ctx, user, store.SessionListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range listed {
		if row.SessionID == workID {
			t.Fatalf("work session in user list: %s", workID)
		}
	}
	fromBot, err := ops.List(ctx, user, tools.SessionListParams{})
	if err != nil || len(fromBot) != 1 || fromBot[0]["id"] != workID {
		t.Fatalf("list from bot=%v err=%v", fromBot, err)
	}
}

func TestSessionOpsListFromLongTaskIncludesAssistant(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "ops-dream-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	mainID := "main-" + user
	if err := st.EnsureSessionOverrideEnv(ctx, user, mainID); err != nil {
		t.Fatal(err)
	}
	bot, err := st.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, bot.ID, mainID); err != nil {
		t.Fatal(err)
	}
	m := managerWithBots(t, st)
	useLocalTerminal(t, st, m.DesktopManager(), user, mainID)
	created, err := m.sessionOps(mainID).Create(ctx, user, tools.SessionCreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := created["sessionId"].(string)
	dreamID := "dream-" + user
	if err := st.EnsureSessionOverrideEnv(ctx, user, dreamID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSessionBotID(ctx, user, dreamID, bot.ID); err != nil {
		t.Fatal(err)
	}
	plainID := "plain-" + user
	if err := st.EnsureSessionOverrideEnv(ctx, user, plainID); err != nil {
		t.Fatal(err)
	}

	rows, err := m.sessionOps(dreamID).List(ctx, user, tools.SessionListParams{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, row := range rows {
		id, _ := row["id"].(string)
		got[id] = true
		if id == mainID {
			if row["assistant"] != true {
				t.Fatalf("assistant flag=%v", row["assistant"])
			}
		} else if _, marked := row["assistant"]; marked {
			t.Fatalf("non-assistant marked: %v", row)
		}
	}
	if !got[mainID] || !got[workID] || got[dreamID] || got[plainID] {
		t.Fatalf("from dream=%v", rows)
	}

	fromMain, err := m.sessionOps(mainID).List(ctx, user, tools.SessionListParams{})
	if err != nil {
		t.Fatal(err)
	}
	mainGot := map[string]bool{}
	for _, row := range fromMain {
		id, _ := row["id"].(string)
		mainGot[id] = true
		if _, marked := row["assistant"]; marked {
			t.Fatalf("assistant list marks assistant: %v", row)
		}
	}
	if !mainGot[workID] || !mainGot[dreamID] || mainGot[mainID] || mainGot[plainID] {
		t.Fatalf("from assistant=%v", fromMain)
	}
}

func TestSessionOpsCreateRoundRobinsSubtaskModels(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "ops-rr-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	mainID := "main-" + user
	if err := st.EnsureSessionOverrideEnv(ctx, user, mainID); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSessionOverrideEnv(ctx, user, mainID, map[string]string{
		kernel.KeyModelProviderID:        "main",
		kernel.KeySubtaskModelProviderID: `["alpha","beta"]`,
		kernel.KeySubtaskModelProviderRR: "0",
	}); err != nil {
		t.Fatal(err)
	}
	bot, err := st.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, bot.ID, mainID); err != nil {
		t.Fatal(err)
	}
	m := managerWithBots(t, st)
	useLocalTerminal(t, st, m.DesktopManager(), user, mainID)
	ops := m.sessionOps(mainID)
	first, err := ops.Create(ctx, user, tools.SessionCreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := ops.Create(ctx, user, tools.SessionCreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	firstID, _ := first["sessionId"].(string)
	secondID, _ := second["sessionId"].(string)
	env1, err := st.GetSessionOverrideEnv(ctx, user, firstID)
	if err != nil {
		t.Fatal(err)
	}
	env2, err := st.GetSessionOverrideEnv(ctx, user, secondID)
	if err != nil {
		t.Fatal(err)
	}
	if env1[kernel.KeyModelProviderID] != "alpha" {
		t.Fatalf("first=%q", env1[kernel.KeyModelProviderID])
	}
	if env2[kernel.KeyModelProviderID] != "beta" {
		t.Fatalf("second=%q", env2[kernel.KeyModelProviderID])
	}
	parent, err := st.GetSessionOverrideEnv(ctx, user, mainID)
	if err != nil {
		t.Fatal(err)
	}
	if parent[kernel.KeySubtaskModelProviderRR] != "2" {
		t.Fatalf("rr=%q", parent[kernel.KeySubtaskModelProviderRR])
	}
}

func TestSessionOpsCreateFromOrdinaryKeepsEmptyBot(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "ops-plain-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	chatID := "chat-" + user
	if err := st.EnsureSessionOverrideEnv(ctx, user, chatID); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, config.Config{AgentsRoot: t.TempDir()})
	useLocalTerminal(t, st, m.DesktopManager(), user, chatID)
	// 新会话继承的是用户助手主会话上的工作环境；另建一个绑在本机终端上的助手主会话，避免退回需要 docker 的云桌面。
	heritBot, err := st.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	heritID := "inherit-" + user
	useLocalTerminal(t, st, m.DesktopManager(), user, heritID)
	if _, err := st.BindBotSession(ctx, user, heritBot.ID, heritID); err != nil {
		t.Fatal(err)
	}
	ops := m.sessionOps(chatID)
	created, err := ops.Create(ctx, user, tools.SessionCreateParams{})
	if err != nil {
		t.Fatal(err)
	}
	if created["botId"] != "" {
		t.Fatalf("created=%v", created)
	}
	newID, _ := created["sessionId"].(string)
	if newID == "" {
		t.Fatal("missing sessionId")
	}
	if got, err := st.SessionBotID(ctx, user, newID); err != nil || got != "" {
		t.Fatalf("bot_id=%q err=%v", got, err)
	}
	fromPlain, err := ops.List(ctx, user, tools.SessionListParams{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range fromPlain {
		if row["id"] == newID {
			found = true
		}
	}
	if !found {
		t.Fatalf("ordinary list missing created session: %v", fromPlain)
	}
}

func TestPlatformEnvSetsMemoryForBotSession(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "mem-env-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	mainID := "main-" + user
	if err := st.EnsureSessionOverrideEnv(ctx, user, mainID); err != nil {
		t.Fatal(err)
	}
	bot, err := st.InsertBot(ctx, user, "助手")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.BindBotSession(ctx, user, bot.ID, mainID); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, config.Config{AgentsRoot: t.TempDir()})
	root := "/home/dev"
	env := m.platformEnv(user, mainID, root)
	want := kernel.MemoryPath(root, bot.ID)
	if env[kernel.KeyMemory] != want {
		t.Fatalf("main memory=%q want %q", env[kernel.KeyMemory], want)
	}
	if rel := m.platformEnv(user, mainID, "")[kernel.KeyMemory]; rel != kernel.MemoryRel(bot.ID) {
		t.Fatalf("empty root memory=%q want relative %q", rel, kernel.MemoryRel(bot.ID))
	}
	plain := "plain-" + user
	if err := st.EnsureSessionOverrideEnv(ctx, user, plain); err != nil {
		t.Fatal(err)
	}
	if path := m.platformEnv(user, plain, root)[kernel.KeyMemory]; path != "" {
		t.Fatalf("plain session memory=%q", path)
	}
}
