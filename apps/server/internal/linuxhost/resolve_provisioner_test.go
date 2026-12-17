package linuxhost

import (
	"context"
	"testing"
	"time"

	"autoai/agent/internal/desktop"
)

func TestResolveProvisionerPinsReadyWorker(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	_, err := host.nodes.Register(NodeRecord{
		NodeID:      "w-pin",
		Site:        "default",
		Addr:        "http://10.0.0.2:9876",
		PublishHost: "10.0.0.2",
		MaxDesks:    4,
		Token:       "tok",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = host.nodes.Heartbeat("w-pin", "tok", 0, "", "")
	if err != nil {
		t.Fatal(err)
	}

	prov, st, err := host.resolveProvisioner(context.Background(), "u1", desktop.PlatformFlavorUbuntu, hostStateFile{})
	if err != nil {
		t.Fatal(err)
	}
	if st.NodeID != "w-pin" || prov.NodeID() != "w-pin" {
		t.Fatalf("first assign: st=%q prov=%q", st.NodeID, prov.NodeID())
	}
}

func TestResolveProvisionerKeepsStickyWhenHeartbeatStale(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	_, err := host.nodes.Register(NodeRecord{
		NodeID:      "w-sticky",
		Site:        "default",
		Addr:        "http://10.0.0.3:9876",
		PublishHost: "10.0.0.3",
		MaxDesks:    4,
		Token:       "tok",
	})
	if err != nil {
		t.Fatal(err)
	}
	host.nodes.mu.Lock()
	host.nodes.nodes["w-sticky"].LastHeartbeat = time.Now().Add(-2 * time.Minute)
	host.nodes.mu.Unlock()

	prov, st, err := host.resolveProvisioner(context.Background(), "u1", desktop.PlatformFlavorUbuntu, hostStateFile{
		NodeID: "w-sticky",
		Site:   "default",
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.NodeID != "w-sticky" || prov.NodeID() != "w-sticky" {
		t.Fatalf("sticky must hold: st=%q prov=%q", st.NodeID, prov.NodeID())
	}
	if st.NodeID == LocalNodeID {
		t.Fatal("must not fall back to local")
	}
}

func TestResolveProvisionerFleetPendingReady(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	_, err := host.nodes.Register(NodeRecord{
		NodeID:      "w-stale",
		Site:        "default",
		Addr:        "http://10.0.0.4:9876",
		PublishHost: "10.0.0.4",
		MaxDesks:    4,
		Token:       "tok",
	})
	if err != nil {
		t.Fatal(err)
	}
	host.nodes.mu.Lock()
	host.nodes.nodes["w-stale"].LastHeartbeat = time.Now().Add(-2 * time.Minute)
	host.nodes.mu.Unlock()

	_, _, err = host.resolveProvisioner(context.Background(), "u1", desktop.PlatformFlavorUbuntu, hostStateFile{})
	if err == nil {
		t.Fatal("fleet with no ready worker must wait, not pin local")
	}
}

func TestResolveProvisionerSingleBoxLocal(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")

	prov, st, err := host.resolveProvisioner(context.Background(), "u1", desktop.PlatformFlavorUbuntu, hostStateFile{})
	if err != nil {
		t.Fatal(err)
	}
	if st.NodeID != LocalNodeID || prov.NodeID() != LocalNodeID {
		t.Fatalf("single-box want local, st=%q prov=%q", st.NodeID, prov.NodeID())
	}
}

func TestResolveProvisionerRetiredStickyErrors(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	_, err := host.nodes.Register(NodeRecord{
		NodeID:      "w-gone",
		Site:        "default",
		Addr:        "http://10.0.0.5:9876",
		PublishHost: "10.0.0.5",
		Token:       "tok",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.nodes.SetStatus("w-gone", NodeRetired); err != nil {
		t.Fatal(err)
	}

	_, _, err = host.resolveProvisioner(context.Background(), "u1", desktop.PlatformFlavorUbuntu, hostStateFile{NodeID: "w-gone"})
	if err == nil {
		t.Fatal("retired sticky must error for migrate")
	}
}

func TestWriteStateKeepsEmptyNodeID(t *testing.T) {
	root := t.TempDir()
	desk := desktop.NewManager(root)
	host := New(desk, "http://127.0.0.1:8765")
	if err := host.writeState("u-empty", desktop.PlatformFlavorUbuntu, "rt-aaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	st := host.readStateFile("u-empty", desktop.PlatformFlavorUbuntu)
	if st.NodeID != "" {
		t.Fatalf("empty nodeId must stay empty for first assign, got %q", st.NodeID)
	}
}
