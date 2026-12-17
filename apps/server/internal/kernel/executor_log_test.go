package kernel

import (
	"strings"
	"testing"
)

func TestReadActionStderrLogsNonProgress(t *testing.T) {
	var logs []string
	var progress []string
	tail := readActionStderr(strings.NewReader("订阅宿主 ws://gw/ws\n{\"progress\":\"p1\"}\n宿主通道: timeout\n"), func(chunk string) {
		progress = append(progress, chunk)
	}, func(line string) {
		logs = append(logs, line)
	})
	if len(progress) != 1 || progress[0] != "p1" {
		t.Fatalf("progress=%v", progress)
	}
	if len(logs) != 2 || logs[0] != "订阅宿主 ws://gw/ws" || logs[1] != "宿主通道: timeout" {
		t.Fatalf("logs=%v", logs)
	}
	if !strings.Contains(tail, "订阅宿主") || !strings.Contains(tail, "宿主通道") {
		t.Fatalf("tail=%q", tail)
	}
}
