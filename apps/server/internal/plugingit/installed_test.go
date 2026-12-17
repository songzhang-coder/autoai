package plugingit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"testing"

	"autoai/agent/internal/common/store"
)

// fakeRows 内存里的已装插件表与 GitLab 账号。
type fakeRows struct {
	mu     sync.Mutex
	rows   map[string]map[string]store.UserPlugin
	seeded map[string]bool
	gitlab map[string]store.UserGitLabAccount
}

func newFakeRows() *fakeRows {
	return &fakeRows{
		rows:   map[string]map[string]store.UserPlugin{},
		seeded: map[string]bool{},
		gitlab: map[string]store.UserGitLabAccount{},
	}
}

func (f *fakeRows) ListBotPlugins(_ context.Context, _, botID string) ([]store.UserPlugin, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []store.UserPlugin
	for _, r := range f.rows[botID] {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *fakeRows) PutBotPlugin(_ context.Context, _, botID string, p store.UserPlugin) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows[botID] == nil {
		f.rows[botID] = map[string]store.UserPlugin{}
	}
	f.rows[botID][p.Name] = p
	return nil
}

func (f *fakeRows) DeleteBotPlugin(_ context.Context, _, botID, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.rows[botID][name]
	delete(f.rows[botID], name)
	return ok, nil
}

func (f *fakeRows) BotPluginsSeeded(_ context.Context, botID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seeded[botID], nil
}

func (f *fakeRows) MarkBotPluginsSeeded(_ context.Context, _, botID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seeded[botID] = true
	return nil
}

func (f *fakeRows) InheritLegacyPlugins(context.Context, string, string) (bool, error) {
	return false, nil
}

func (f *fakeRows) ListBotIDsForTerminal(context.Context, string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeRows) GetUserGitLabAccount(_ context.Context, user string) (store.UserGitLabAccount, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	acc, ok := f.gitlab[user]
	return acc, ok, nil
}

func (f *fakeRows) PutUserGitLabAccount(_ context.Context, user string, acc store.UserGitLabAccount) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gitlab[user] = acc
	return nil
}

func (f *fakeRows) DeleteUserGitLabAccount(_ context.Context, user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.gitlab, user)
	return nil
}

// storeRepo 商店里一个插件仓库 main 分支的最新提交与文件。
type storeRepo struct {
	commit string
	files  map[string]string
	topic  string
}

// fakeGitLab 只实现商店读取用到的接口：群组仓库、分支、文件树与原始文件。
func fakeGitLab(t *testing.T, group string, repos map[string]*storeRepo) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.EscapedPath()
		writeJSON := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
		if strings.HasPrefix(p, "/api/v4/groups/") && strings.HasSuffix(p, "/projects") {
			var out []map[string]any
			for name, repo := range repos {
				if topic := r.URL.Query().Get("topic"); topic == "" || topic == repo.topic {
					out = append(out, map[string]any{"path": RepoPath(name)})
				}
			}
			writeJSON(out)
			return
		}
		rest, ok := strings.CutPrefix(p, "/api/v4/projects/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		project, sub, _ := strings.Cut(rest, "/")
		project, _ = url.PathUnescape(project)
		repo := repos[PluginName(strings.TrimPrefix(project, group+"/"))]
		if repo == nil {
			http.NotFound(w, r)
			return
		}
		switch {
		case sub == "repository/branches/main":
			writeJSON(map[string]any{"commit": map[string]any{"id": repo.commit}})
		case sub == "repository/tree":
			var out []map[string]any
			for rel := range repo.files {
				out = append(out, map[string]any{"path": rel, "type": "blob"})
			}
			writeJSON(out)
		case strings.HasPrefix(sub, "repository/files/") && strings.HasSuffix(sub, "/raw"):
			rel, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(sub, "repository/files/"), "/raw"))
			body, ok := repo.files[rel]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func manifestRepo(name, commit, topic, autoaiExtra string) *storeRepo {
	return &storeRepo{commit: commit, topic: topic, files: map[string]string{
		".codex-plugin/plugin.json": `{"name":"` + name + `","version":"1.0.0","autoai":{"apiVersion":"3"` + autoaiExtra + `}}`,
		"README.md":                 "# " + name,
	}}
}

// gitWorkspace 模拟 git：clone 建出 .git/HEAD 指向仓库当前提交，reset/merge 把 HEAD 移到目标提交。
func gitWorkspace(repos map[string]*storeRepo, files map[string][]byte) *fakeDesk {
	desk := &fakeDesk{files: files}
	desk.onExec = func(argv []string) error {
		if len(argv) < 3 || argv[0] != "git" {
			return nil
		}
		switch {
		case argv[1] == "clone":
			dir := argv[len(argv)-1]
			name := path.Base(dir)
			repo := repos[name]
			if repo == nil {
				return fmt.Errorf("unknown repo %s", name)
			}
			desk.files[dir] = nil
			desk.files[dir+"/.git"] = nil
			desk.files[dir+"/.git/HEAD"] = []byte(repo.commit + "\n")
		case argv[1] == "-C" && (argv[3] == "reset" || argv[3] == "merge"):
			desk.files[argv[2]+"/.git/HEAD"] = []byte(argv[len(argv)-1] + "\n")
		}
		return nil
	}
	return desk
}

func newSyncService(t *testing.T, repos map[string]*storeRepo) (*Service, *fakeRows) {
	t.Helper()
	// SyncBot 会把对齐指纹写到 WS_AGENTS_ROOT/.plugin-sync 并在下次读取。
	// 开发者 source 了 .env（其中设置了 WS_AGENTS_ROOT）时，各测试共用同一目录，
	// 前一个测试或上一次运行留下的指纹会让后续同步被跳过。每个测试用独立的临时目录。
	t.Setenv("WS_AGENTS_ROOT", t.TempDir())
	srv := fakeGitLab(t, "autoai-plugins", repos)
	rows := newFakeRows()
	return New(rows, srv.URL, "admin", "autoai-plugins", nil), rows
}

func execLines(desk *fakeDesk) []string {
	var out []string
	for _, argv := range desk.execs {
		if argv[0] == "git" {
			out = append(out, strings.Join(argv, " "))
		}
	}
	return out
}

func TestFetchCollectsDeclarationFiles(t *testing.T) {
	repos := map[string]*storeRepo{"files": manifestRepo("files", shaA, "", `,"autoUpdate":true`)}
	s, _ := newSyncService(t, repos)
	p, err := s.Fetch(context.Background(), "files")
	if err != nil {
		t.Fatal(err)
	}
	if p.Commit != shaA || p.Version != "1.0.0" || !p.AutoUpdate {
		t.Fatalf("row=%+v", p)
	}
	if _, ok := p.Files["README.md"]; ok || len(p.Files) != 1 {
		t.Fatalf("files=%v", p.Files)
	}
	repos["other"] = manifestRepo("renamed", shaA, "", "")
	if _, err := s.Fetch(context.Background(), "other"); err == nil {
		t.Fatal("manifest name must match the plugin name")
	}
	if _, err := s.Fetch(context.Background(), "../x"); err == nil {
		t.Fatal("unsafe name accepted")
	}
}

func TestListSeedsDefaultsOnceWithoutTerminal(t *testing.T) {
	repos := map[string]*storeRepo{
		"alpha":  manifestRepo("alpha", shaA, DefaultTopic, ""),
		"legacy": manifestRepo("legacy", shaA, "", ""),
	}
	s, rows := newSyncService(t, repos)
	ctx := context.Background()
	got, err := s.ListBotPlugins(ctx, "alice", "bot")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "alpha" || got[0].Commit != shaA {
		t.Fatalf("seeded rows=%+v", got)
	}

	desk := gitWorkspace(repos, map[string][]byte{
		"autoai-plugins":                  nil,
		"autoai-plugins/legacy":           nil,
		"autoai-plugins/legacy/.git":      nil,
		"autoai-plugins/legacy/.git/HEAD": []byte(shaA + "\n"),
	})
	if err := s.SyncBot(ctx, "alice", "bot", desk); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"git clone -q " + s.CloneURL("alpha") + " autoai-plugins/bot/alpha",
		"git -C autoai-plugins/bot/alpha reset -q --hard " + shaA,
	}
	if strings.Join(execLines(desk), "\n") != strings.Join(want, "\n") {
		t.Fatalf("execs=%v", execLines(desk))
	}

	// 卸载全部后不再补装默认插件，换一个服务实例（重启）也一样。
	if err := s.Uninstall(ctx, "alice", "bot", "alpha"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListBotPlugins(ctx, "alice", "bot"); len(got) != 0 {
		t.Fatalf("rows after uninstall=%+v", got)
	}
	restarted := New(rows, s.GitLabURL(), "admin", s.Group(), nil)
	if got, _ := restarted.ListBotPlugins(ctx, "alice", "bot"); len(got) != 0 {
		t.Fatalf("rows after restart=%+v", got)
	}
}

func TestSyncAlignsCommitsAndReportsFailures(t *testing.T) {
	repos := map[string]*storeRepo{
		"demo":    manifestRepo("demo", shaB, "", ""),
		"plain":   manifestRepo("plain", shaA, "", ""),
		"winonly": manifestRepo("winonly", shaA, "", `,"platforms":["windows"]`),
	}
	s, rows := newSyncService(t, repos)
	ctx := context.Background()
	_ = rows.MarkBotPluginsSeeded(ctx, "bob", "bot")
	for _, name := range []string{"demo", "plain", "winonly"} {
		if _, err := s.Install(ctx, "bob", "bot", name); err != nil {
			t.Fatal(err)
		}
	}
	desk := gitWorkspace(repos, map[string][]byte{
		"autoai-plugins":                    nil,
		"autoai-plugins/bot":                nil,
		"autoai-plugins/bot/demo":           nil,
		"autoai-plugins/bot/demo/.git":      nil,
		"autoai-plugins/bot/demo/.git/HEAD": []byte(shaA + "\n"),
		"autoai-plugins/bot/plain":          nil,
	})
	if err := s.SyncBot(ctx, "bob", "bot", desk); err == nil || !strings.Contains(err.Error(), "plain") {
		t.Fatalf("expected sync error mentioning plain, got %v", err)
	}
	want := []string{
		"git -C autoai-plugins/bot/demo remote set-url origin " + s.CloneURL("demo"),
		"git -C autoai-plugins/bot/demo fetch -q --force origin +refs/heads/main:refs/remotes/origin/main",
		"git -C autoai-plugins/bot/demo reset -q --hard " + shaB,
	}
	if strings.Join(execLines(desk), "\n") != strings.Join(want, "\n") {
		t.Fatalf("execs=%v", execLines(desk))
	}
	failures := s.SyncFailures("bob", "bot", "term-linux")
	if len(failures) != 1 || !strings.Contains(failures["plain"], "不是 git 克隆") {
		t.Fatalf("failures=%v", failures)
	}

	// 已装集合不变：上次失败的插件到重试间隔后才再对齐，成功的不再动。
	desk.execs = nil
	if err := s.SyncBot(ctx, "bob", "bot", desk); err != nil {
		t.Fatal(err)
	}
	if len(desk.execs) != 0 {
		t.Fatalf("unchanged set re-synced: %v", desk.execs)
	}

	// 卸载后删除本终端的目录。
	if err := s.Uninstall(ctx, "bob", "bot", "demo"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveClone(ctx, desk, "bot", "demo"); err != nil {
		t.Fatal(err)
	}
	if _, ok := desk.files["autoai-plugins/bot/demo/.git/HEAD"]; ok {
		t.Fatal("clone left behind")
	}
}

func TestSyncAutoUpdateFollowsMain(t *testing.T) {
	repos := map[string]*storeRepo{"center": manifestRepo("center", shaA, "", `,"autoUpdate":true`)}
	s, rows := newSyncService(t, repos)
	ctx := context.Background()
	_ = rows.MarkBotPluginsSeeded(ctx, "carol", "bot")
	if _, err := s.Install(ctx, "carol", "bot", "center"); err != nil {
		t.Fatal(err)
	}
	repos["center"].commit = shaB
	desk := gitWorkspace(repos, map[string][]byte{})
	if err := s.SyncBot(ctx, "carol", "bot", desk); err != nil {
		t.Fatal(err)
	}
	got, _ := rows.ListBotPlugins(ctx, "carol", "bot")
	if len(got) != 1 || got[0].Commit != shaB {
		t.Fatalf("rows=%+v", got)
	}
	if head := strings.TrimSpace(string(desk.files["autoai-plugins/bot/center/.git/HEAD"])); head != shaB {
		t.Fatalf("head=%s", head)
	}
}

func TestAlignCopiesLegacyCloneWhenCommitMatches(t *testing.T) {
	repos := map[string]*storeRepo{"alpha": manifestRepo("alpha", shaA, "", "")}
	s, rows := newSyncService(t, repos)
	ctx := context.Background()
	_ = rows.MarkBotPluginsSeeded(ctx, "alice", "bot")
	if _, err := s.Install(ctx, "alice", "bot", "alpha"); err != nil {
		t.Fatal(err)
	}
	desk := gitWorkspace(repos, map[string][]byte{
		"autoai-plugins/alpha":           nil,
		"autoai-plugins/alpha/.git":      nil,
		"autoai-plugins/alpha/.git/HEAD": []byte(shaA + "\n"),
	})
	if err := s.SyncBot(ctx, "alice", "bot", desk); err != nil {
		t.Fatal(err)
	}
	want := "git clone -q --local autoai-plugins/alpha autoai-plugins/bot/alpha\n" +
		"git -C autoai-plugins/bot/alpha remote set-url origin " + s.CloneURL("alpha")
	if strings.Join(execLines(desk), "\n") != want {
		t.Fatalf("execs=%v", execLines(desk))
	}
	if _, ok := desk.files["autoai-plugins/alpha/.git/HEAD"]; !ok {
		t.Fatal("legacy clone was removed")
	}
}
