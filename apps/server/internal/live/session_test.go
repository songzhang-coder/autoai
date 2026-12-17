package live

import (
	"context"
	"strings"
	"testing"

	"autoai/agent/internal/desktop"
)

type fakeModel struct {
	images  int
	creates int
	results []string
	texts   []string
	deleted []string
	barges  int
	closed  bool
	commits int
	audio   int
}

func (m *fakeModel) WriteAudio(p []byte)         { m.audio += len(p) }
func (m *fakeModel) CommitAudio() error          { m.commits++; return nil }
func (m *fakeModel) BargeIn()                    { m.barges++ }
func (m *fakeModel) WriteText(text string) error { m.texts = append(m.texts, text); return nil }
func (m *fakeModel) WriteImage([]byte) error     { m.images++; return nil }
func (m *fakeModel) CreateResponse() error       { m.creates++; return nil }
func (m *fakeModel) SubmitToolResult(id, output string) error {
	m.results = append(m.results, id+":"+output)
	return nil
}
func (m *fakeModel) DeleteItem(id string) error { m.deleted = append(m.deleted, id); return nil }
func (m *fakeModel) Close()                     { m.closed = true }

func frame(ts uint32) desktop.LiveFrame {
	return desktop.LiveFrame{Seq: ts, TS: ts, W: 200, H: 100, JPEG: []byte{0xff, 0xd8, 0xff, 0xd9}}
}

func TestTurnSendsLatestFrameNotGetState(t *testing.T) {
	m := &fakeModel{}
	var acts []string
	r := NewRunner(m, func(_ context.Context, frameTs uint64, w, h uint32, events []map[string]any) (bool, error) {
		acts = append(acts, strings.Join([]string{
			itoa(frameTs), itoa(uint64(w)), itoa(uint64(h)), events[0]["type"].(string),
		}, ","))
		return false, nil
	})
	r.Step(Event{Kind: "frame", Frame: frame(10)})
	if m.images != 1 || m.creates != 1 {
		t.Fatalf("open turn images=%d creates=%d", m.images, m.creates)
	}
	r.Step(Event{Kind: "tool", CallID: "c1", Name: "click", Args: `{"x":4,"y":6}`})
	if len(acts) != 1 || acts[0] != "10,200,100,pointer" {
		t.Fatalf("act=%v", acts)
	}
	r.Step(Event{Kind: "frame", Frame: frame(12)})
	r.Step(Event{Kind: "done", Status: "completed"})
	if len(m.results) != 1 || m.results[0] != "c1:ok" {
		t.Fatalf("results=%v", m.results)
	}
	if m.images != 2 || m.creates != 2 {
		t.Fatalf("next turn images=%d creates=%d", m.images, m.creates)
	}
	for _, got := range m.results {
		if strings.Contains(got, "getState") {
			t.Fatalf("tool output included getState: %s", got)
		}
	}
}

func TestPreemptDropsActUntilNewerFrame(t *testing.T) {
	m := &fakeModel{}
	acts := 0
	r := NewRunner(m, func(context.Context, uint64, uint32, uint32, []map[string]any) (bool, error) {
		acts++
		return false, nil
	})
	r.Step(Event{Kind: "frame", Frame: frame(10)})
	r.Step(Event{Kind: "preempt", Mono: 20})
	r.Step(Event{Kind: "tool", CallID: "c1", Name: "click", Args: `{"x":1,"y":1}`})
	if acts != 0 {
		t.Fatalf("injected after preempt: %d", acts)
	}
	r.Step(Event{Kind: "done", Status: "cancelled"})
	if m.creates != 1 {
		t.Fatalf("creates=%d", m.creates)
	}
	r.Step(Event{Kind: "frame", Frame: frame(30)})
	if m.creates != 2 || m.images != 2 {
		t.Fatalf("newer frame images=%d creates=%d", m.images, m.creates)
	}
}

func TestCommittedTurnWaitsForNewerFrame(t *testing.T) {
	m := &fakeModel{}
	r := NewRunner(m, nil)
	r.Step(Event{Kind: "frame", Frame: frame(5)})
	r.Step(Event{Kind: "done", Status: "completed"})
	r.Step(Event{Kind: "turn"})
	if m.commits != 0 || m.images != 1 || m.creates != 1 {
		t.Fatalf("same frame commits=%d images=%d creates=%d", m.commits, m.images, m.creates)
	}
	r.Step(Event{Kind: "frame", Frame: frame(6)})
	if m.commits != 0 || m.images != 2 || m.creates != 2 {
		t.Fatalf("newer frame commits=%d images=%d creates=%d", m.commits, m.images, m.creates)
	}
}

func TestHoldResendsFrameAfterActiveResponse(t *testing.T) {
	m := &fakeModel{}
	r := NewRunner(m, nil)
	r.Step(Event{Kind: "frame", Frame: frame(5)})
	r.Step(Event{Kind: "hold"})
	r.Step(Event{Kind: "done", Status: "completed"})
	if m.images != 2 || m.creates != 2 {
		t.Fatalf("images=%d creates=%d", m.images, m.creates)
	}
}

func TestStopClosesModel(t *testing.T) {
	m := &fakeModel{}
	r := NewRunner(m, nil)
	r.Step(Event{Kind: "stop"})
	if !m.closed {
		t.Fatal("model still open")
	}
	r.Step(Event{Kind: "frame", Frame: frame(1)})
	if m.images != 0 {
		t.Fatal("frame after stop")
	}
}

func TestImageItemDeletesPrevious(t *testing.T) {
	m := &fakeModel{}
	r := NewRunner(m, nil)
	r.Step(Event{Kind: "image", ItemID: "a"})
	r.Step(Event{Kind: "image", ItemID: "b"})
	if len(m.deleted) != 1 || m.deleted[0] != "a" {
		t.Fatalf("deleted=%v", m.deleted)
	}
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
