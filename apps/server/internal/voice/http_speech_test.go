package voice

import "testing"

func TestHTTPAPIBase(t *testing.T) {
	t.Parallel()
	got, err := HTTPAPIBase("wss://203.0.113.46:8091/v1/realtime")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://203.0.113.46:8091/v1" {
		t.Fatalf("got %q", got)
	}
	got, err = HTTPAPIBase("wss://host/v1/realtime?model=qwen3-omni")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://host/v1" {
		t.Fatalf("got %q", got)
	}
	got, err = HTTPAPIBase("https://host:8091/v1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://host:8091/v1" {
		t.Fatalf("got %q", got)
	}
}

func TestAudioFormat(t *testing.T) {
	t.Parallel()
	if audioFormat("audio/mpeg", "") != "mp3" {
		t.Fatal("mp3")
	}
	if audioFormat("", "a.amr") != "amr" {
		t.Fatal("amr")
	}
}
