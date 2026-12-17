package desktop

import (
	"context"
	"io/fs"
	"path"
	"strings"
	"testing"
)

type memDesk struct {
	files map[string][]byte
}

func newMemDesk(files map[string][]byte) *memDesk {
	if files == nil {
		files = map[string][]byte{}
	}
	return &memDesk{files: files}
}

func (m *memDesk) Read(_ context.Context, p string) ([]byte, FileInfo, error) {
	p = path.Clean(p)
	data, ok := m.files[p]
	if !ok {
		return nil, FileInfo{}, fs.ErrNotExist
	}
	return append([]byte(nil), data...), FileInfo{Name: path.Base(p), Size: int64(len(data))}, nil
}

func (m *memDesk) Write(_ context.Context, p string, data []byte) error {
	p = path.Clean(p)
	m.files[p] = append([]byte(nil), data...)
	return nil
}

func (m *memDesk) Stat(_ context.Context, p string) (FileInfo, error) {
	p = path.Clean(p)
	if _, ok := m.files[p]; ok {
		return FileInfo{Name: path.Base(p)}, nil
	}
	prefix := p + "/"
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			return FileInfo{Name: path.Base(p), IsDir: true}, nil
		}
	}
	return FileInfo{}, fs.ErrNotExist
}

func (m *memDesk) ReadDir(_ context.Context, p string, recurse bool) ([]DirEnt, error) {
	p = path.Clean(p)
	prefix := p + "/"
	var out []DirEnt
	seen := map[string]struct{}{}
	foundRoot := false
	for k := range m.files {
		if k == p {
			foundRoot = true
			continue
		}
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		foundRoot = true
		rel := strings.TrimPrefix(k, prefix)
		if !recurse {
			if i := strings.IndexByte(rel, '/'); i >= 0 {
				dir := rel[:i]
				if _, ok := seen[dir]; ok {
					continue
				}
				seen[dir] = struct{}{}
				out = append(out, DirEnt{Name: dir, IsDir: true})
				continue
			}
		}
		out = append(out, DirEnt{Name: rel, Size: int64(len(m.files[k]))})
	}
	if !foundRoot {
		return nil, fs.ErrNotExist
	}
	return out, nil
}

func (m *memDesk) Remove(context.Context, string) error { return nil }
func (m *memDesk) Mkdir(context.Context, string) error  { return nil }
func (m *memDesk) Exec(context.Context, ExecReq) (ExecResult, error) {
	return ExecResult{}, nil
}

func TestCopyWorkspaceTreeCrossDesk(t *testing.T) {
	src := newMemDesk(map[string][]byte{
		"bot-1/note.txt":                 []byte("hello"),
		"bot-1/sub/a.txt":                []byte("a"),
		".autoai/bots/1/MEMORY.md":       []byte("# Notes\n"),
		".autoai/bots/1/extra/keep.txt":  []byte("x"),
		"other/skip.txt":                 []byte("no"),
	})
	dst := newMemDesk(nil)
	n, err := CopyWorkspaceTree(context.Background(), src, dst, "bot-1")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("cwd files=%d", n)
	}
	n2, err := CopyWorkspaceTree(context.Background(), src, dst, ".autoai/bots/1")
	if err != nil {
		t.Fatal(err)
	}
	if n2 != 2 {
		t.Fatalf("memory files=%d", n2)
	}
	if string(dst.files["bot-1/note.txt"]) != "hello" {
		t.Fatalf("note=%q", dst.files["bot-1/note.txt"])
	}
	if string(dst.files[".autoai/bots/1/MEMORY.md"]) != "# Notes\n" {
		t.Fatalf("memory=%q", dst.files[".autoai/bots/1/MEMORY.md"])
	}
	if _, ok := dst.files["other/skip.txt"]; ok {
		t.Fatal("copied outside tree")
	}
}

func TestCopyWorkspaceTreeMissingRoot(t *testing.T) {
	src := newMemDesk(nil)
	dst := newMemDesk(nil)
	n, err := CopyWorkspaceTree(context.Background(), src, dst, "bot-missing")
	if err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}
