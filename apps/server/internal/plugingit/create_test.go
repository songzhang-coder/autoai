package plugingit

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"autoai/agent/internal/common/store"
)

type createRepo struct {
	id      int64
	path    string
	commit  string
	files   map[string]string
	members map[int64]int
}

func createGitLab(t *testing.T, group string, seed map[string]*createRepo) (*httptest.Server, map[string]*createRepo) {
	t.Helper()
	var mu sync.Mutex
	nextID := int64(10)
	if seed == nil {
		seed = map[string]*createRepo{}
	}
	for _, r := range seed {
		if r.id == 0 {
			r.id = nextID
			nextID++
		}
		if r.files == nil {
			r.files = map[string]string{}
		}
		if r.members == nil {
			r.members = map[int64]int{}
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		p := r.URL.EscapedPath()
		writeJSON := func(status int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			if v != nil {
				_ = json.NewEncoder(w).Encode(v)
			}
		}
		find := func(key string) *createRepo {
			if repo, ok := seed[PluginName(key)]; ok {
				return repo
			}
			for _, repo := range seed {
				if repo.path == key {
					return repo
				}
			}
			return nil
		}
		if r.Method == http.MethodGet && p == "/api/v4/groups/"+url.PathEscape(group) {
			writeJSON(http.StatusOK, map[string]any{"id": 1, "full_path": group})
			return
		}
		if r.Method == http.MethodPost && p == "/api/v4/projects" {
			var body struct {
				Path string `json:"path"`
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if find(body.Path) != nil {
				writeJSON(http.StatusBadRequest, map[string]any{"message": "has already been taken"})
				return
			}
			repo := &createRepo{id: nextID, path: body.Path, files: map[string]string{}, members: map[int64]int{}}
			nextID++
			seed[PluginName(body.Path)] = repo
			writeJSON(http.StatusCreated, map[string]any{"id": repo.id, "path": repo.path})
			return
		}
		rest, ok := strings.CutPrefix(p, "/api/v4/projects/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		project, sub, _ := strings.Cut(rest, "/")
		project, _ = url.PathUnescape(project)
		name := PluginName(strings.TrimPrefix(project, group+"/"))
		repo := find(name)
		if repo == nil {
			http.NotFound(w, r)
			return
		}
		switch {
		case r.Method == http.MethodGet && sub == "":
			writeJSON(http.StatusOK, map[string]any{"id": repo.id, "path": repo.path})
		case r.Method == http.MethodPost && sub == "members":
			var body struct {
				UserID      int64 `json:"user_id"`
				AccessLevel int   `json:"access_level"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, ok := repo.members[body.UserID]; ok {
				writeJSON(http.StatusConflict, map[string]any{"message": "Member already exists"})
				return
			}
			repo.members[body.UserID] = body.AccessLevel
			writeJSON(http.StatusCreated, map[string]any{"id": body.UserID, "access_level": body.AccessLevel})
		case r.Method == http.MethodPut && strings.HasPrefix(sub, "members/"):
			var body struct {
				AccessLevel int `json:"access_level"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := strings.TrimPrefix(sub, "members/")
			var userID int64
			_ = json.Unmarshal([]byte(id), &userID)
			repo.members[userID] = body.AccessLevel
			writeJSON(http.StatusOK, map[string]any{"id": userID, "access_level": body.AccessLevel})
		case r.Method == http.MethodGet && sub == "repository/branches/main":
			if repo.commit == "" {
				http.NotFound(w, r)
				return
			}
			writeJSON(http.StatusOK, map[string]any{"commit": map[string]any{"id": repo.commit}})
		case r.Method == http.MethodGet && sub == "repository/tree":
			var out []map[string]any
			for rel := range repo.files {
				out = append(out, map[string]any{"path": rel, "type": "blob"})
			}
			writeJSON(http.StatusOK, out)
		case strings.HasPrefix(sub, "repository/files/"):
			rel, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(sub, "repository/files/"), "/raw"))
			if r.Method == http.MethodGet && strings.HasSuffix(sub, "/raw") {
				body, ok := repo.files[rel]
				if !ok {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write([]byte(body))
				return
			}
			raw, _ := io.ReadAll(r.Body)
			var body struct {
				Content string `json:"content"`
			}
			_ = json.Unmarshal(raw, &body)
			if r.Method == http.MethodPost {
				if _, exists := repo.files[rel]; exists {
					writeJSON(http.StatusBadRequest, map[string]any{"message": "A file with this name already exists"})
					return
				}
			}
			repo.files[rel] = body.Content
			repo.commit = shaA
			writeJSON(http.StatusOK, map[string]any{"file_path": rel})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, seed
}

func createService(t *testing.T, repos map[string]*createRepo) (*Service, *fakeRows, map[string]*createRepo) {
	t.Helper()
	srv, repos := createGitLab(t, "autoai-plugins", repos)
	rows := newFakeRows()
	if err := rows.PutUserGitLabAccount(context.Background(), "alice", store.UserGitLabAccount{
		Username: "alice", UserID: 7, Token: "tok",
	}); err != nil {
		t.Fatal(err)
	}
	return New(rows, srv.URL, "admin", "autoai-plugins", nil), rows, repos
}

func TestCreateListsAndInstallsForOwner(t *testing.T) {
	s, rows, repos := createService(t, nil)
	got, err := s.Create(context.Background(), "alice", "bot", "todo")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "todo" || got.Repo != "todo" || !strings.HasSuffix(got.CloneURL, "/autoai-plugins/todo.git") {
		t.Fatalf("created=%+v", got)
	}
	repo := repos["todo"]
	if repo == nil || repo.commit != shaA || !strings.Contains(repo.files[".codex-plugin/plugin.json"], `"name":"todo"`) {
		t.Fatalf("repo=%+v", repo)
	}
	if repo.members[7] != owner {
		t.Fatalf("members=%v", repo.members)
	}
	p, ok, err := s.installed(context.Background(), "alice", "bot", "todo")
	if err != nil || !ok || p.Version != "0.1.0" {
		t.Fatalf("installed=%+v ok=%v err=%v rows=%v", p, ok, err, rows.rows)
	}
}

func TestCreateSeedsManifestOnEmptyExistingRepo(t *testing.T) {
	s, _, repos := createService(t, map[string]*createRepo{"todo": {path: "todo"}})
	if _, err := s.Create(context.Background(), "alice", "bot", "todo"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(repos["todo"].files[".codex-plugin/plugin.json"], `"name":"todo"`) || repos["todo"].members[7] != owner {
		t.Fatalf("empty repo not published: %+v", repos["todo"])
	}
}

func TestCreateRejectsExistingStorePlugin(t *testing.T) {
	s, _, repos := createService(t, map[string]*createRepo{
		"todo": {path: "todo", commit: shaB, files: map[string]string{
			".codex-plugin/plugin.json": `{"name":"todo","version":"1.2.0","autoai":{"apiVersion":"3"}}`,
		}},
	})
	if _, err := s.Create(context.Background(), "alice", "bot", "todo"); err == nil || !strings.Contains(err.Error(), "已有插件") {
		t.Fatalf("err=%v", err)
	}
	if repos["todo"].commit != shaB || repos["todo"].members[7] != 0 {
		t.Fatalf("existing plugin rewritten: %+v", repos["todo"])
	}
}

func TestCreateUsesReservedRepoPath(t *testing.T) {
	s, _, repos := createService(t, nil)
	got, err := s.Create(context.Background(), "alice", "bot", "files")
	if err != nil || got.Repo != "files-plugin" {
		t.Fatalf("created=%+v err=%v", got, err)
	}
	if repos["files"] == nil || repos["files"].path != "files-plugin" {
		t.Fatalf("repos=%+v", repos)
	}
}
