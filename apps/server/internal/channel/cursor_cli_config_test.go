package channel

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMergeCursorCLIConfigHTTP1_Empty(t *testing.T) {
	raw, err := mergeCursorCLIConfigHTTP1(nil)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	net, _ := doc["network"].(map[string]any)
	if net["useHttp1ForAgent"] != true {
		t.Fatalf("network=%v", net)
	}
	if doc["version"] != float64(1) {
		t.Fatalf("version=%v", doc["version"])
	}
}

func TestMergeCursorCLIConfigHTTP1_PreservesOtherFields(t *testing.T) {
	in := []byte(`{
  "version": 1,
  "approvalMode": "allowlist",
  "network": {
    "useHttp1ForAgent": false,
    "other": true
  },
  "model": {"modelId": "default"}
}`)
	raw, err := mergeCursorCLIConfigHTTP1(in)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["approvalMode"] != "allowlist" {
		t.Fatalf("approvalMode lost: %v", doc["approvalMode"])
	}
	net, _ := doc["network"].(map[string]any)
	if net["useHttp1ForAgent"] != true {
		t.Fatalf("useHttp1ForAgent=%v", net["useHttp1ForAgent"])
	}
	if net["other"] != true {
		t.Fatalf("other network key lost: %v", net)
	}
	model, _ := doc["model"].(map[string]any)
	if model["modelId"] != "default" {
		t.Fatalf("model lost: %v", model)
	}
	if !strings.HasSuffix(string(raw), "\n") {
		t.Fatal("expected trailing newline")
	}
}
