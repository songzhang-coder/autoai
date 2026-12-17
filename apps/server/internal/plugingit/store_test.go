package plugingit

import (
	"context"
	"testing"
)

func TestStoreFiltersPagesAndReadsManifests(t *testing.T) {
	repos := map[string]*storeRepo{
		"alpha":  manifestRepo("alpha", shaA, DefaultTopic, ""),
		"files":  manifestRepo("files", shaA, "", ""),
		"shell":  manifestRepo("shell", shaA, "", ""),
		"broken": {commit: shaA, files: map[string]string{".codex-plugin/plugin.json": "{"}},
	}
	s, _ := newSyncService(t, repos)
	ctx := context.Background()

	page, err := s.Store(ctx, "", 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 4 || len(page.Items) != 2 || page.Items[0].Name != "alpha" || page.Items[1].Name != "broken" {
		t.Fatalf("page1=%+v", page)
	}
	if page.Items[0].Version == "" || page.Items[0].Error != "" {
		t.Fatalf("alpha item=%+v", page.Items[0])
	}
	if page.Items[1].Error == "" {
		t.Fatalf("broken manifest not reported: %+v", page.Items[1])
	}

	page, err = s.Store(ctx, "", 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].Name != "files" || page.Items[1].Name != "shell" {
		t.Fatalf("page2=%+v", page)
	}

	page, err = s.Store(ctx, "SHE", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || page.Items[0].Name != "shell" {
		t.Fatalf("search=%+v", page)
	}

	if page, _ = s.Store(ctx, "", 9, 20); page.Total != 4 || len(page.Items) != 0 {
		t.Fatalf("past end=%+v", page)
	}
}
