package live

import (
	"context"
	"strings"

	"autoai/agent/internal/desktop"
)

// Model 是 Qwen3-Omni realtime 连接上活会话用到的写口。
type Model interface {
	WriteAudio(pcm []byte)
	CommitAudio() error
	BargeIn()
	WriteText(text string) error
	WriteImage(jpeg []byte) error
	CreateResponse() error
	SubmitToolResult(callID, output string) error
	DeleteItem(id string) error
	Close()
}

// ActFunc 把事件注入设备。dropped 表示这一帧早于人的操作。
type ActFunc func(ctx context.Context, frameTs uint64, w, h uint32, events []map[string]any) (dropped bool, err error)

// Event 驱动回合状态机。
type Event struct {
	Kind   string
	Frame  desktop.LiveFrame
	CallID string
	Name   string
	Args   string
	Status string
	Mono   uint64
	Text   string
	PCM    []byte
	ItemID string
}

type settle struct {
	id       string
	output   string
	injected bool
}

// Runner 按回合把最新一帧送进模型，工具参数齐就注入，response 结束后再带新帧。
type Runner struct {
	model Model
	act   ActFunc

	responding bool
	shown      desktop.LiveFrame
	hasShown   bool
	latest     desktop.LiveFrame
	hasLatest  bool
	settles    []settle
	preempt    uint64
	imageItem  string
	pending    string
	closed     bool
	images     int
	creates    int
}

func NewRunner(model Model, act ActFunc) *Runner {
	return &Runner{model: model, act: act}
}

// Step 处理一个事件。测试与服务循环都走这里。
func (r *Runner) Step(ev Event) {
	if r == nil || r.closed || r.model == nil {
		return
	}
	switch ev.Kind {
	case "frame":
		if len(ev.Frame.JPEG) == 0 {
			return
		}
		r.latest = ev.Frame
		r.hasLatest = true
		if !r.responding {
			r.startTurn()
		}
	case "text":
		text := strings.TrimSpace(ev.Text)
		if text == "" {
			return
		}
		if r.responding {
			r.pending = text
			return
		}
		_ = r.model.WriteText(text)
		r.startTurn()
	case "audio":
		if len(ev.PCM) > 0 {
			r.model.WriteAudio(ev.PCM)
		}
	case "commit":
		_ = r.model.CommitAudio()
		if !r.responding {
			r.startTurn()
		}
	case "turn":
		if !r.responding {
			r.startTurn()
		}
	case "tool":
		r.onTool(ev)
	case "started":
		r.responding = true
	case "hold":
		// 上游已有一轮 response。这一帧还没被它收下，等结束后再送。
		r.responding = true
		r.hasShown = false
	case "done":
		r.responding = false
		r.flush(ev.Status)
	case "preempt":
		if ev.Mono > r.preempt {
			r.preempt = ev.Mono
		}
		r.model.BargeIn()
	case "image":
		if ev.ItemID == "" {
			return
		}
		prev := r.imageItem
		r.imageItem = ev.ItemID
		if prev != "" && prev != ev.ItemID {
			_ = r.model.DeleteItem(prev)
		}
	case "stop":
		r.closed = true
		r.model.Close()
	}
}

func (r *Runner) startTurn() {
	if r.responding || !r.hasLatest {
		return
	}
	if r.preempt > 0 && uint64(r.latest.TS) < r.preempt {
		return
	}
	if r.hasShown && r.latest.Seq == r.shown.Seq && r.latest.TS == r.shown.TS {
		return
	}
	if text := strings.TrimSpace(r.pending); text != "" {
		_ = r.model.WriteText(text)
		r.pending = ""
	}
	if err := r.model.WriteImage(r.latest.JPEG); err != nil {
		return
	}
	r.images++
	if err := r.model.CreateResponse(); err != nil {
		return
	}
	r.creates++
	r.shown = r.latest
	r.hasShown = true
	r.responding = true
}

func (r *Runner) onTool(ev Event) {
	out := "ok"
	injected := false
	if !r.hasShown || (r.preempt > 0 && uint64(r.shown.TS) < r.preempt) {
		out = "dropped"
	} else {
		events, err := ToolEvents(ev.Name, ev.Args)
		if err != nil {
			out = err.Error()
		} else if r.act != nil {
			dropped, actErr := r.act(context.Background(), uint64(r.shown.TS), r.shown.W, r.shown.H, events)
			if actErr != nil {
				out = actErr.Error()
			} else if dropped {
				out = "dropped"
			} else {
				injected = true
			}
		}
	}
	if strings.TrimSpace(ev.CallID) == "" {
		return
	}
	r.settles = append(r.settles, settle{id: ev.CallID, output: out, injected: injected})
}

func (r *Runner) flush(status string) {
	_ = status
	for _, s := range r.settles {
		_ = r.model.SubmitToolResult(s.id, s.output)
	}
	r.settles = nil
	r.startTurn()
}

// ImagesSent 测试用：已经 WriteImage 的次数。
func (r *Runner) ImagesSent() int { return r.images }

// Responses 测试用：已经 response.create 的次数。
func (r *Runner) Responses() int { return r.creates }
