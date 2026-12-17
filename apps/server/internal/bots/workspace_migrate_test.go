package bots

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

type migrateDesk struct {
	desktop.Desktop
	id    string
	files map[string][]byte
}

func (d *migrateDesk) DeviceID() string { return d.id }

// Mkdir 目录由文件路径隐含，这里只需成功返回；不实现会落到内嵌的 nil desktop.Desktop 上 panic。
func (d *migrateDesk) Mkdir(_ context.Context, _ string) error { return nil }

func (d *migrateDesk) Read(_ context.Context, p string) ([]byte, desktop.FileInfo, error) {
	p = path.Clean(p)
	data, ok := d.files[p]
	if !ok {
		return nil, desktop.FileInfo{}, fs.ErrNotExist
	}
	return append([]byte(nil), data...), desktop.FileInfo{Name: path.Base(p), Size: int64(len(data))}, nil
}

func (d *migrateDesk) Write(_ context.Context, p string, data []byte) error {
	p = path.Clean(p)
	d.files[p] = append([]byte(nil), data...)
	return nil
}

func (d *migrateDesk) Stat(_ context.Context, p string) (desktop.FileInfo, error) {
	p = path.Clean(p)
	if _, ok := d.files[p]; ok {
		return desktop.FileInfo{Name: path.Base(p)}, nil
	}
	prefix := p + "/"
	for k := range d.files {
		if strings.HasPrefix(k, prefix) {
			return desktop.FileInfo{Name: path.Base(p), IsDir: true}, nil
		}
	}
	return desktop.FileInfo{}, fs.ErrNotExist
}

func (d *migrateDesk) ReadDir(_ context.Context, p string, recurse bool) ([]desktop.DirEnt, error) {
	p = path.Clean(p)
	prefix := p + "/"
	var out []desktop.DirEnt
	found := false
	for k, data := range d.files {
		if k == p {
			found = true
			continue
		}
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		found = true
		rel := strings.TrimPrefix(k, prefix)
		if !recurse {
			if i := strings.IndexByte(rel, '/'); i >= 0 {
				rel = rel[:i]
			}
		}
		out = append(out, desktop.DirEnt{Name: rel, Size: int64(len(data))})
	}
	if !found {
		return nil, fs.ErrNotExist
	}
	return out, nil
}

type migrateEnsurer struct {
	desks map[string]*migrateDesk
	fail  map[string]error
}

func (e *migrateEnsurer) EnsureWorkspace(_ context.Context, _, deviceID string) (desktop.Desktop, error) {
	if err := e.fail[deviceID]; err != nil {
		return nil, err
	}
	d := e.desks[deviceID]
	if d == nil {
		return nil, errors.New("offline")
	}
	return d, nil
}

func (e *migrateEnsurer) ReleaseWorkspace(string, string) {}

func (e *migrateEnsurer) AllocateBotPublishPort(context.Context, string, string) (int, error) {
	return 0, nil
}

type busyRuntime struct {
	attachStub
	busy string
}

func (b *busyRuntime) IsSessionTurnRunning(sessionID string) bool {
	return sessionID == b.busy
}

func TestMigrateWorkspaceSameDevice(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "mig-same-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := m.createBot(ctx, user, "助手", "值班", "", "", nil, "rt-create0000000001", "Create")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.writeSessionEnv(ctx, user, bot.SessionID, map[string]string{
		kernel.KeyTerminal:      "rt-aaaabbbbccccdddd",
		kernel.KeyTerminalLabel: "Mac",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := m.migrateWorkspace(ctx, user, bot.ID, "rt-aaaabbbbccccdddd", "Mac")
	if err != nil {
		t.Fatal(err)
	}
	if got.FilesCopied != 0 || got.WorkspaceDevice != "rt-aaaabbbbccccdddd" {
		t.Fatalf("%+v", got)
	}
}

func TestMigrateWorkspaceCopiesAndRebinds(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "mig-copy-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := m.createBot(ctx, user, "助手", "值班", "", "", nil, "rt-create0000000001", "Create")
	if err != nil {
		t.Fatal(err)
	}
	srcID := "rt-src0000000000001"
	dstID := "rt-dst0000000000001"
	cwd := kernel.AssistantCWD(bot.ID)
	mem := kernel.MemoryRel(bot.ID)
	src := &migrateDesk{id: srcID, files: map[string][]byte{
		cwd + "/note.txt": []byte("note"),
		mem:               []byte("# Notes\nhold\n"),
	}}
	dst := &migrateDesk{id: dstID, files: map[string][]byte{}}
	m.SetWorkspaceEnsurer(&migrateEnsurer{desks: map[string]*migrateDesk{srcID: src, dstID: dst}})
	if err := m.writeSessionEnv(ctx, user, bot.SessionID, map[string]string{
		kernel.KeyTerminal:      srcID,
		kernel.KeyTerminalLabel: "源机",
	}); err != nil {
		t.Fatal(err)
	}
	workID := "work-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, workID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSessionOverrideEnv(ctx, user, workID, map[string]string{
		kernel.KeyTerminal: srcID,
	}); err != nil {
		t.Fatal(err)
	}

	got, err := m.migrateWorkspace(ctx, user, bot.ID, dstID, "目标机")
	if err != nil {
		t.Fatal(err)
	}
	if got.FilesCopied != 2 {
		t.Fatalf("files=%d", got.FilesCopied)
	}
	if string(dst.files[cwd+"/note.txt"]) != "note" {
		t.Fatalf("note=%q", dst.files[cwd+"/note.txt"])
	}
	if string(dst.files[mem]) != "# Notes\nhold\n" {
		t.Fatalf("mem=%q", dst.files[mem])
	}
	for _, sid := range []string{bot.SessionID, workID} {
		env, err := s.GetSessionOverrideEnv(ctx, user, sid)
		if err != nil {
			t.Fatal(err)
		}
		if env[kernel.KeyTerminal] != dstID || env[kernel.KeyTerminalLabel] != "目标机" {
			t.Fatalf("session %s env=%v", sid, env)
		}
	}
	body := m.botJSON(ctx, bot)
	if body["workspaceDevice"] != dstID || body["workspaceDeviceLabel"] != "目标机" {
		t.Fatalf("json=%v", body)
	}
}

func TestMigrateWorkspaceRejectsBusyAndKeepsSource(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &busyRuntime{attachStub: attachStub{store: s}}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "mig-busy-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := m.createBot(ctx, user, "助手", "值班", "", "", nil, "rt-create0000000001", "Create")
	if err != nil {
		t.Fatal(err)
	}
	srcID := "rt-busy000000000001"
	if err := m.writeSessionEnv(ctx, user, bot.SessionID, map[string]string{
		kernel.KeyTerminal: srcID,
	}); err != nil {
		t.Fatal(err)
	}
	rt.busy = bot.SessionID
	m.SetWorkspaceEnsurer(&migrateEnsurer{fail: map[string]error{"rt-other0000000001": errors.New("no")}})
	_, err = m.migrateWorkspace(ctx, user, bot.ID, "rt-other0000000001", "其他")
	if !errors.Is(err, errWorkspaceBusy) {
		t.Fatalf("err=%v", err)
	}
	env := m.readSessionEnv(ctx, user, bot.SessionID)
	if env[kernel.KeyTerminal] != srcID {
		t.Fatalf("env changed: %v", env)
	}
}

func TestMigrateWorkspaceTargetFailKeepsSource(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "mig-fail-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := m.createBot(ctx, user, "助手", "值班", "", "", nil, "rt-create0000000001", "Create")
	if err != nil {
		t.Fatal(err)
	}
	srcID := "rt-ok00000000000001"
	dstID := "rt-bad0000000000001"
	src := &migrateDesk{id: srcID, files: map[string][]byte{}}
	m.SetWorkspaceEnsurer(&migrateEnsurer{
		desks: map[string]*migrateDesk{srcID: src},
		fail:  map[string]error{dstID: errors.New("该设备是远控调试机，不能作为工作环境")},
	})
	if err := m.writeSessionEnv(ctx, user, bot.SessionID, map[string]string{
		kernel.KeyTerminal: srcID,
	}); err != nil {
		t.Fatal(err)
	}
	_, err = m.migrateWorkspace(ctx, user, bot.ID, dstID, "坏机")
	if err == nil {
		t.Fatal("expected error")
	}
	env := m.readSessionEnv(ctx, user, bot.SessionID)
	if env[kernel.KeyTerminal] != srcID {
		t.Fatalf("env=%v", env)
	}
}

func TestMigrateWorkspaceRejectsBusyLongTask(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &busyRuntime{attachStub: attachStub{store: s}}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "mig-task-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := m.createBot(ctx, user, "助手", "值班", "", "", nil, "rt-create0000000001", "Create")
	if err != nil {
		t.Fatal(err)
	}
	srcID := "rt-tasksrc000000001"
	workID := "work-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, workID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.writeSessionEnv(ctx, user, bot.SessionID, map[string]string{
		kernel.KeyTerminal: srcID,
	}); err != nil {
		t.Fatal(err)
	}
	rt.busy = workID
	m.SetWorkspaceEnsurer(&migrateEnsurer{fail: map[string]error{"rt-taskdst000000001": errors.New("no")}})
	_, err = m.migrateWorkspace(ctx, user, bot.ID, "rt-taskdst000000001", "目标")
	if !errors.Is(err, errWorkspaceBusy) {
		t.Fatalf("err=%v", err)
	}
}

func TestAllowTurnBlocksWhileMigrating(t *testing.T) {
	s := store.NewFromDB(testdb.OpenDB(t))
	rt := &attachStub{store: s}
	m := NewModule()
	m.ctx = &app.AppContext{Store: s, Runtime: rt}
	ctx := context.Background()
	user := "mig-lock-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	bot, err := m.createBot(ctx, user, "助手", "值班", "", "", nil, "rt-create0000000001", "Create")
	if err != nil {
		t.Fatal(err)
	}
	workID := "work-" + user
	if err := s.EnsureSessionOverrideEnv(ctx, user, workID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionBotID(ctx, user, workID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if !m.tryBeginBotMigrate(bot.ID) {
		t.Fatal("begin migrate")
	}
	if !m.isBotMigrating(bot.ID) {
		t.Fatal("expected migrating")
	}
	if body := m.botJSON(ctx, bot); body["migrating"] != true {
		t.Fatalf("json migrating=%v", body["migrating"])
	}
	if err := m.AllowTurn(ctx, user, bot.SessionID); !errors.Is(err, errWorkspaceMigrating) {
		t.Fatalf("main allow=%v", err)
	}
	if err := m.AllowTurn(ctx, user, workID); !errors.Is(err, errWorkspaceMigrating) {
		t.Fatalf("task allow=%v", err)
	}
	if err := m.AllowWake(ctx, user, bot.SessionID); !errors.Is(err, errWorkspaceMigrating) {
		t.Fatalf("wake allow=%v", err)
	}
	if err := m.AppendWake(ctx, user, bot.SessionID, "web", "hi"); !errors.Is(err, errWorkspaceMigrating) {
		t.Fatalf("append=%v", err)
	}
	if m.tryBeginBotMigrate(bot.ID) {
		t.Fatal("second begin should fail")
	}
	m.endBotMigrate(bot.ID)
	if err := m.AllowTurn(ctx, user, bot.SessionID); err != nil {
		t.Fatalf("after end=%v", err)
	}
}
