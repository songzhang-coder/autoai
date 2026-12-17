package voice

import "testing"

func TestRealtimeDialURLAppendsModel(t *testing.T) {
	got, err := realtimeDialURL("wss://203.0.113.46:8091/v1/realtime", "qwen3-omni")
	if err != nil {
		t.Fatal(err)
	}
	want := "wss://203.0.113.46:8091/v1/realtime?model=qwen3-omni"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRealtimeDialURLKeepsExistingModel(t *testing.T) {
	got, err := realtimeDialURL(
		"wss://203.0.113.46:8091/v1/realtime?model=qwen3-omni",
		"other",
	)
	if err != nil {
		t.Fatal(err)
	}
	if got != "wss://203.0.113.46:8091/v1/realtime?model=qwen3-omni" {
		t.Fatalf("got %q", got)
	}
}

func TestRealtimeDialURLHTTPSToWSS(t *testing.T) {
	got, err := realtimeDialURL("https://gpu.example/v1/realtime", "m1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "wss://gpu.example/v1/realtime?model=m1" {
		t.Fatalf("got %q", got)
	}
}

func TestCancelWithoutResponseIsSoft(t *testing.T) {
	err := formatUpstreamError(map[string]any{"code": "response_not_active", "message": "Response is not active"})
	if !isSoftUpstreamError(err) {
		t.Fatal(err)
	}
}

func TestTurnDetectionHoldResponse(t *testing.T) {
	plain := turnDetection(Config{})
	if plain["type"] != "server_vad" {
		t.Fatalf("type=%v", plain["type"])
	}
	if _, ok := plain["create_response"]; ok {
		t.Fatal("voice path should leave create_response to the upstream default")
	}
	held := turnDetection(Config{HoldResponse: true})
	if held["create_response"] != false {
		t.Fatalf("create_response=%v", held["create_response"])
	}
}

func TestCodecSampleRate(t *testing.T) {
	if got := codecSampleRate("pcm16@16k", 0); got != 16000 {
		t.Fatalf("%d", got)
	}
	if got := codecSampleRate("pcm16@24k", 0); got != 24000 {
		t.Fatalf("%d", got)
	}
	if got := codecSampleRate("pcmu@8k", 0); got != 8000 {
		t.Fatalf("%d", got)
	}
	if got := codecSampleRate("pcm16", 16000); got != 16000 {
		t.Fatalf("%d", got)
	}
}
