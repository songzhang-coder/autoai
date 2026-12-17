package linuxhost

import (
	"path/filepath"
	"testing"
	"time"
)

func TestNodeStoreJoinAndPick(t *testing.T) {
	dir := t.TempDir()
	store, err := NewNodeStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	jt, err := store.IssueJoinToken("site-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PeekJoinToken(jt.Token); err != nil {
		t.Fatal(err)
	}
	site, err := store.ConsumeJoinToken(jt.Token)
	if err != nil || site != "site-a" {
		t.Fatalf("site=%q err=%v", site, err)
	}
	n, err := store.Register(NodeRecord{
		NodeID:      "w1",
		Site:        site,
		Addr:        "http://10.0.0.2:9876",
		PublishHost: "10.0.0.2",
		MaxDesks:    2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n.Status != NodeReady {
		t.Fatalf("status %s", n.Status)
	}
	_, err = store.Heartbeat("w1", n.Token, 1, "autoai/user-desktop:latest", "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	picked, ok := store.PickReady("site-a")
	if !ok || picked.NodeID != "w1" {
		t.Fatalf("pick=%v ok=%v", picked, ok)
	}
	if store.HasRemoteNodes() != true {
		t.Fatal("expected remote nodes")
	}
	_ = filepath.Join(dir, "desk-nodes")
}

func TestNodeHeartbeatStale(t *testing.T) {
	dir := t.TempDir()
	store, err := NewNodeStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Register(NodeRecord{NodeID: "w2", Site: "default", Addr: "http://x:1", Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.nodes["w2"].LastHeartbeat = time.Now().Add(-2 * time.Minute)
	store.mu.Unlock()
	n, ok := store.Get("w2")
	if !ok || n.Status != NodeOffline {
		t.Fatalf("want offline got %+v", n)
	}
}
