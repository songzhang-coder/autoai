package live

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// 手工：AUTOAI_LIVE_PROBE=1 go test ./internal/live -run ProbeInputImage -v -count=1
// 用一帧 JPEG 确认现网 Qwen3-Omni 接受 conversation.item.create 的 input_image。
func TestProbeInputImage(t *testing.T) {
	if os.Getenv("AUTOAI_LIVE_PROBE") != "1" {
		t.Skip("set AUTOAI_LIVE_PROBE=1")
	}
	raw := os.Getenv("RT_URL")
	if raw == "" {
		raw = "wss://203.0.113.46:8091/v1/realtime?model=qwen3-omni"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d := websocket.Dialer{HandshakeTimeout: 8 * time.Second, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec
	conn, _, err := d.DialContext(ctx, raw, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if _, err := readUntil(conn, 8*time.Second, "session.created", "error"); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(map[string]any{
		"type": "session.update",
		"session": map[string]any{
			"modalities": []string{"text"},
			"turn_detection": map[string]any{
				"type":            "server_vad",
				"create_response": false,
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if msg, err := readUntil(conn, 8*time.Second, "session.updated", "error"); err != nil {
		t.Fatal(err)
	} else if msg["type"] == "error" {
		t.Fatalf("session.update refused: %v", msg["error"])
	}
	jpeg := []byte{0xff, 0xd8, 0xff, 0xd9}
	if err := conn.WriteJSON(map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type": "message",
			"role": "user",
			"content": []map[string]any{{
				"type":      "input_image",
				"image_url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg),
			}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := readUntil(conn, 12*time.Second, "error", "conversation.item.created", "conversation.item.added")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("upstream event %s", got["type"])
	if got["type"] == "error" {
		t.Fatalf("input_image refused: %v", got["error"])
	}
}

func readUntil(conn *websocket.Conn, timeout time.Duration, wants ...string) (map[string]any, error) {
	deadline := time.Now().Add(timeout)
	want := map[string]struct{}{}
	for _, w := range wants {
		want[w] = struct{}{}
	}
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return nil, err
		}
		var msg map[string]any
		if json.Unmarshal(payload, &msg) != nil {
			continue
		}
		typ, _ := msg["type"].(string)
		if _, ok := want[typ]; ok {
			return msg, nil
		}
	}
	return nil, context.DeadlineExceeded
}
