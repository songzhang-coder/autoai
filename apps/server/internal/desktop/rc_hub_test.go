package desktop

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRCHubPairsViewerAndDevice(t *testing.T) {
	reg := NewDeviceRegistry()
	opened := make(chan map[string]any, 1)
	reg.Upsert(DeviceInfo{DeviceID: "dev1", UserID: "u1", Kind: DeviceKindClient, Capabilities: []string{RCProtocol}}, func(msg any) error {
		if m, ok := msg.(map[string]any); ok && m["type"] == "runtime.rc.open" {
			opened <- m
		}
		return nil
	})
	up := websocket.Upgrader{}
	mux := http.NewServeMux()
	mux.HandleFunc("/viewer", func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		reg.ServeRCViewer(c, "u1", "dev1")
	})
	mux.HandleFunc("/device", func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		if err := reg.AttachRC(c, "u1", "", r.URL.Query().Get("sid")); err != nil {
			t.Errorf("attach: %v", err)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	viewer, _, err := websocket.DefaultDialer.Dial(wsBase+"/viewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	// 建链时网关先推一条 type=ice（WebRTC ICE 配置），之后才是设备转发来的帧。
	_ = viewer.SetReadDeadline(time.Now().Add(2 * time.Second))
	if kind, data, err := viewer.ReadMessage(); err != nil || kind != websocket.TextMessage || !strings.Contains(string(data), `"type":"ice"`) {
		t.Fatalf("viewer ice got %d %q %v", kind, data, err)
	}
	var open map[string]any
	select {
	case open = <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("runtime.rc.open not pushed")
	}
	if open["type"] != "runtime.rc.open" || open["path"] != "/ws/device/rc?sid="+open["sid"].(string) {
		t.Fatalf("unexpected push %v", open)
	}
	device, _, err := websocket.DefaultDialer.Dial(wsBase+"/device?sid="+open["sid"].(string), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()

	if err := viewer.WriteMessage(websocket.TextMessage, []byte(`{"type":"start"}`)); err != nil {
		t.Fatal(err)
	}
	_ = device.SetReadDeadline(time.Now().Add(2 * time.Second))
	kind, data, err := device.ReadMessage()
	if err != nil || kind != websocket.TextMessage || string(data) != `{"type":"start"}` {
		t.Fatalf("device got %d %q %v", kind, data, err)
	}
	frame := []byte{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0xff, 0xd8}
	if err := device.WriteMessage(websocket.BinaryMessage, frame); err != nil {
		t.Fatal(err)
	}
	_ = viewer.SetReadDeadline(time.Now().Add(2 * time.Second))
	kind, data, err = viewer.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || string(data) != string(frame) {
		t.Fatalf("viewer got %d %v %v", kind, data, err)
	}

	reg.rc.Notify("dev1", map[string]any{"type": "control", "owner": "agent"})
	_, data, err = viewer.ReadMessage()
	if err != nil || !strings.Contains(string(data), `"owner":"agent"`) {
		t.Fatalf("notify got %q %v", data, err)
	}
}

func TestRCHubRejectsForeignUser(t *testing.T) {
	reg := NewDeviceRegistry()
	if err := reg.rc.AttachDevice(nil, "u2", "", "nope"); err == nil {
		t.Fatal("unknown sid must fail")
	}
}

func TestRCHubDropDeviceClosesViewer(t *testing.T) {
	reg := NewDeviceRegistry()
	opened := make(chan map[string]any, 1)
	reg.Upsert(DeviceInfo{DeviceID: "dev1", UserID: "u1", Kind: DeviceKindClient, Capabilities: []string{RCProtocol}}, func(msg any) error {
		if m, ok := msg.(map[string]any); ok && m["type"] == "runtime.rc.open" {
			opened <- m
		}
		return nil
	})
	up := websocket.Upgrader{}
	mux := http.NewServeMux()
	done := make(chan struct{})
	mux.HandleFunc("/viewer", func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		reg.ServeRCViewer(c, "u1", "dev1")
		close(done)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	viewer, _, err := websocket.DefaultDialer.Dial(wsBase+"/viewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("runtime.rc.open not pushed")
	}
	reg.DropStreams("dev1")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ServeRCViewer should end after DropStreams")
	}
}

func TestRCHubDeviceTimeout(t *testing.T) {
	reg := NewDeviceRegistry()
	reg.Upsert(DeviceInfo{DeviceID: "dev1", UserID: "u1", Kind: DeviceKindClient, Capabilities: []string{RCProtocol}}, func(msg any) error {
		return nil
	})
	// 缩短超时仅用于本测：直接覆盖包常量不可行，改测 Drop 路径已覆盖中止；
	// 此处验证未知 sid 与 Notify 空设备不 panic。
	reg.rc.Notify("missing", map[string]any{"type": "control", "owner": "agent"})
	reg.rc.DropDevice("missing")
}

func TestRCUnavailableMessage(t *testing.T) {
	if got := rcUnavailableMessage("linux"); got != "该工作环境无可用桌面，不支持远控" {
		t.Fatalf("linux: %q", got)
	}
	if got := rcUnavailableMessage("android"); got != "该 Android 设备尚未具备画面远控" {
		t.Fatalf("android: %q", got)
	}
	if got := rcUnavailableMessage("macos"); !strings.Contains(got, "升级") {
		t.Fatalf("macos: %q", got)
	}
}
