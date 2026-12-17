package live

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/voice"
)

var (
	errUnavailable = errors.New("live service unavailable")
	errRequired    = errors.New("user, session and device required")
	errNoImage     = errors.New("realtime upstream has no image session")
)

// Service 把工作环境画面和现有语音收成一条 Qwen3-Omni 活会话。
type Service struct {
	devices *desktop.DeviceRegistry
	voice   *voice.Hub
	hooks   voice.SessionHooks
	mu      sync.Mutex
	runs    map[string]*run
}

type run struct {
	userID      string
	sessionID   string
	link        *desktop.LiveLink
	runner      *Runner
	stop        chan struct{}
	stopped     chan struct{}
	cmds        chan Event
	once        sync.Once
	lastPreempt uint64
	svc         *Service
}

// New 装配活会话服务。
func New(devices *desktop.DeviceRegistry, hub *voice.Hub, hooks voice.SessionHooks) *Service {
	return &Service{devices: devices, voice: hub, hooks: hooks, runs: map[string]*run{}}
}

// Start 打开设备截图和模型连接。text 是第一条文字。
func (s *Service) Start(ctx context.Context, userID, sessionID, deviceID, text string) error {
	if s == nil || s.devices == nil || s.hooks == nil {
		return errUnavailable
	}
	userID = strings.TrimSpace(userID)
	sessionID = strings.TrimSpace(sessionID)
	deviceID = strings.TrimSpace(deviceID)
	if userID == "" || sessionID == "" || deviceID == "" {
		return errRequired
	}
	env, err := s.hooks.VoiceEnv(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	cfg, err := voice.ConfigFromEnv(env)
	if err != nil {
		return err
	}
	cfg.Tools = ToolSchemas()
	cfg.Instructions = instructions
	cfg.HoldResponse = true

	s.Stop(sessionID)
	if s.voice != nil {
		s.voice.SetLiveAudio(sessionID, &voice.LiveAudio{})
	}
	releaseVoice := func() {
		if s.voice != nil {
			s.voice.ClearLiveAudio(context.Background(), sessionID)
		}
	}

	link, err := s.devices.OpenLive(ctx, userID, deviceID, sessionID, 2, 1280)
	if err != nil {
		releaseVoice()
		return err
	}
	r := &run{
		userID:    userID,
		sessionID: sessionID,
		link:      link,
		stop:      make(chan struct{}),
		stopped:   make(chan struct{}),
		cmds:      make(chan Event, 32),
		svc:       s,
	}
	up, err := voice.OpenUpstream(ctx, cfg, voice.UpstreamCallbacks{
		OnAudio: func(chunk []byte) {
			if s.voice != nil {
				s.voice.BroadcastBinary(sessionID, chunk)
			}
		},
		OnToolCall: func(callID, name, arguments string) {
			r.enqueue(Event{Kind: "tool", CallID: callID, Name: name, Args: arguments})
		},
		OnResponseDone: func(status string) {
			r.enqueue(Event{Kind: "done", Status: status})
		},
		OnResponseStarted: func() {
			r.enqueue(Event{Kind: "started"})
		},
		OnImageItem: func(id string) {
			r.enqueue(Event{Kind: "image", ItemID: id})
		},
		OnAudioCommitted: func() {
			r.enqueue(Event{Kind: "turn"})
		},
		OnError: func(err error) {
			if strings.Contains(strings.ToLower(err.Error()), "response_already_active") {
				slog.Info("live response already active", "sessionId", sessionID)
				r.enqueue(Event{Kind: "hold"})
				return
			}
			slog.Warn("live upstream", "sessionId", sessionID, "error", err)
			if s.hooks != nil {
				s.hooks.PushVoiceEvent(sessionID, userID, "voice.error", map[string]any{"message": err.Error()})
			}
			r.signalStop()
		},
	})
	if err != nil {
		link.Close()
		releaseVoice()
		return err
	}
	model, ok := up.(voice.ImageSession)
	if !ok {
		up.Close()
		link.Close()
		releaseVoice()
		return errNoImage
	}
	r.runner = NewRunner(model, link.Act)
	if s.voice != nil {
		s.voice.SetLiveAudio(sessionID, &voice.LiveAudio{
			Write:  func(pcm []byte) { r.enqueue(Event{Kind: "audio", PCM: pcm}) },
			Commit: func() { r.enqueue(Event{Kind: "commit"}) },
			Barge:  func() { r.enqueue(Event{Kind: "barge"}) },
		})
	}
	s.mu.Lock()
	s.runs[sessionID] = r
	s.mu.Unlock()
	go r.loop()
	if strings.TrimSpace(text) != "" {
		r.enqueue(Event{Kind: "text", Text: text})
	}
	return nil
}

// Running 这条会话的活会话还在。
func (s *Service) Running(sessionID string) bool {
	if s == nil {
		return false
	}
	sessionID = strings.TrimSpace(sessionID)
	s.mu.Lock()
	_, ok := s.runs[sessionID]
	s.mu.Unlock()
	return ok
}

// Stop 关掉设备流和模型连接，并把麦克风还给语音桥。
func (s *Service) Stop(sessionID string) {
	if s == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	s.mu.Lock()
	r := s.runs[sessionID]
	delete(s.runs, sessionID)
	s.mu.Unlock()
	if r == nil {
		return
	}
	r.signalStop()
	select {
	case <-r.stopped:
	case <-time.After(3 * time.Second):
	}
	if s.voice != nil {
		s.voice.ClearLiveAudio(context.Background(), sessionID)
	}
}

func (r *run) enqueue(ev Event) {
	select {
	case <-r.stop:
	case r.cmds <- ev:
	}
}

func (r *run) signalStop() {
	r.once.Do(func() { close(r.stop) })
}

func (r *run) loop() {
	defer close(r.stopped)
	defer func() {
		if r.runner != nil {
			r.runner.Step(Event{Kind: "stop"})
		}
		if r.link != nil {
			r.link.Close()
		}
	}()
	for {
		select {
		case <-r.stop:
			return
		case <-r.link.Poke():
			if f, ok := r.link.Latest(); ok {
				r.runner.Step(Event{Kind: "frame", Frame: f})
			}
			if ms := r.link.Preempt(); ms > r.lastPreempt {
				r.lastPreempt = ms
				r.runner.Step(Event{Kind: "preempt", Mono: ms})
			}
		case ev := <-r.cmds:
			if ev.Kind == "barge" {
				r.runner.model.BargeIn()
				continue
			}
			r.runner.Step(ev)
		}
	}
}
