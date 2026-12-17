package plugingit

import "testing"

func TestUsername(t *testing.T) {
	for in, want := range map[string]string{"alice": "alice", "Zhang.Song": "zhang.song", "a b@c": "a-b-c", "..": "user"} {
		if got := Username(in); got != want {
			t.Fatalf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestRepoPath(t *testing.T) {
	for name, repo := range map[string]string{"files": "files-plugin", "git": "git", "plugin": "plugin"} {
		if got := RepoPath(name); got != repo {
			t.Fatalf("RepoPath(%q)=%q want %q", name, got, repo)
		}
		if got := PluginName(repo); got != name {
			t.Fatalf("PluginName(%q)=%q want %q", repo, got, name)
		}
	}
	if PluginName("my-plugin") != "my-plugin" {
		t.Fatal("non-reserved -plugin suffix must stay")
	}
}
