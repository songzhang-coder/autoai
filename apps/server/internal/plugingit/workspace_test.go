package plugingit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"strings"
	"testing"

	"autoai/agent/internal/desktop"
)

type fakeDesk struct {
	desktop.Desktop
	files  map[string][]byte
	execs  [][]string
	stdout string
	// onExec 模拟命令的副作用（如 git clone 建出 .git/HEAD）；返回错误即命令失败。
	onExec func(argv []string) error
}

func (f *fakeDesk) WorkspaceRoot() string { return "/home/autoai" }

func (f *fakeDesk) Target() desktop.Target { return desktop.Target{Ref: "term-linux"} }

func (f *fakeDesk) EnsureCursorAgent(context.Context) (string, error) {
	return desktop.GuestCursorAgentRoot + "/cursor-agent", nil
}

func (f *fakeDesk) PrepareCursorAuth(context.Context, []byte) (map[string]string, error) {
	return map[string]string{"XDG_CONFIG_HOME": "/home/autoai/.autoai/cursor/config"}, nil
}

func (f *fakeDesk) EnsureGit(context.Context) (string, error) {
	return "git", nil
}

func (f *fakeDesk) Mkdir(_ context.Context, rel string) error {
	f.files[rel] = nil
	return nil
}

func (f *fakeDesk) Remove(_ context.Context, rel string) error {
	for p := range f.files {
		if p == rel || strings.HasPrefix(p, rel+"/") {
			delete(f.files, p)
		}
	}
	return nil
}

func (f *fakeDesk) Write(_ context.Context, rel string, data []byte) error {
	f.files[rel] = data
	return nil
}

func (f *fakeDesk) Exec(_ context.Context, req desktop.ExecReq) (desktop.ExecResult, error) {
	f.execs = append(f.execs, req.Argv)
	if f.onExec != nil {
		if err := f.onExec(req.Argv); err != nil {
			return desktop.ExecResult{ExitCode: 1, Stderr: err.Error()}, nil
		}
	}
	return desktop.ExecResult{Stdout: f.stdout}, nil
}

func (f *fakeDesk) Read(_ context.Context, rel string) ([]byte, desktop.FileInfo, error) {
	if b, ok := f.files[rel]; ok {
		return b, desktop.FileInfo{Name: path.Base(rel)}, nil
	}
	return nil, desktop.FileInfo{}, os.ErrNotExist
}

func (f *fakeDesk) Stat(_ context.Context, rel string) (desktop.FileInfo, error) {
	if _, ok := f.files[rel]; ok {
		return desktop.FileInfo{Name: path.Base(rel), IsDir: true}, nil
	}
	return desktop.FileInfo{}, os.ErrNotExist
}

func (f *fakeDesk) ReadDir(_ context.Context, rel string, _ bool) ([]desktop.DirEnt, error) {
	var out []desktop.DirEnt
	for p := range f.files {
		if dir, name := path.Split(p); strings.TrimSuffix(dir, "/") == rel {
			out = append(out, desktop.DirEnt{Name: name, IsDir: true})
		}
	}
	if out == nil {
		return nil, errors.New("not found")
	}
	return out, nil
}

func TestWriteCredentials(t *testing.T) {
	s := New(nil, "http://gl.local:8080", "admin", "autoai-plugins", nil)
	desk := &fakeDesk{files: map[string][]byte{}}
	if err := s.writeCredentials(context.Background(), desk, Account{Username: "alice", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	var cfg WorkspaceConfig
	if err := json.Unmarshal(desk.files[WorkspaceConfigFile], &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg != (WorkspaceConfig{GitLabURL: "http://gl.local:8080", Group: "autoai-plugins", Username: "alice", Token: "tok"}) {
		t.Fatalf("cfg=%+v", cfg)
	}
	if got := string(desk.files[workspaceCredFile]); got != "http://alice:tok@gl.local:8080\n" {
		t.Fatalf("cred=%q", got)
	}
	want := "git config --global --replace-all credential.http://gl.local:8080.helper store --file=/home/autoai/.autoai/plugins-git-credentials"
	if len(desk.execs) == 0 || strings.Join(desk.execs[len(desk.execs)-1], " ") != want {
		t.Fatalf("execs=%v", desk.execs)
	}
}

func TestExcludeCaches(t *testing.T) {
	desk := &fakeDesk{files: map[string][]byte{
		"autoai-plugins/bot/a":                   nil,
		"autoai-plugins/bot/a/.git":              nil,
		"autoai-plugins/bot/a/.git/info/exclude": []byte("# git ls-files"),
		"autoai-plugins/bot/b":                   nil,
		"autoai-plugins/bot/b/.git":              nil,
	}}
	excludeCaches(context.Background(), desk, "bot")
	excludeCaches(context.Background(), desk, "bot")
	if got := string(desk.files["autoai-plugins/bot/a/.git/info/exclude"]); got != "# git ls-files\n__pycache__/\n" {
		t.Fatalf("a=%q", got)
	}
	if got := string(desk.files["autoai-plugins/bot/b/.git/info/exclude"]); got != "__pycache__/\n" {
		t.Fatalf("b=%q", got)
	}
}
