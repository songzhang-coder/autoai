package channel

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"autoai/agent/internal/common/store"
)

const (
	listenReconcileEvery = 5 * time.Second

	// EnvChannelBindings listen 进程环境键：JSON [{slotId, botId, sessionId}]。
	EnvChannelBindings = "AUTOAI_CHANNEL_BINDINGS"
	// EnvWakeBindings listen 进程环境键：唤醒插槽绑定，形同 channel。
	EnvWakeBindings = "AUTOAI_WAKE_BINDINGS"
)

var listenRestartWait = 2 * time.Second

// ChannelBinding 助手绑定的一条插槽（slotId 为插件内 id，不含 plugin/ 前缀）；通道与唤醒共用此形。
type ChannelBinding struct {
	SlotID    string `json:"slotId"`
	BotID     string `json:"botId"`
	SessionID string `json:"sessionId"`
}

// ListenStartRequest 拉起一条 listen 进程。
type ListenStartRequest struct {
	User            string
	SessionID       string
	Plugin          string
	Action          string
	BotID           string
	ChannelBindings []ChannelBinding
	WakeBindings    []ChannelBinding
}

// ListenHandle 一条已拉起的 listen 进程。
type ListenHandle interface {
	Wait() error
	Kill() error
}

// ListenStarter 在用户工作区拉起插件 listen 动作。
type ListenStarter func(ctx context.Context, req ListenStartRequest) (ListenHandle, error)

type listenKey struct {
	user   string
	plugin string
	botID  string
}

type listenWanted struct {
	action          string
	rev             string
	session         string
	botID           string
	channelBindings []ChannelBinding
	wakeBindings    []ChannelBinding
}

type listenSlot struct {
	cancel context.CancelFunc
	done   <-chan struct{}
	rev    string
}

func (m *IngressModule) runListen(ctx context.Context) {
	if m == nil || m.listenStarter == nil {
		return
	}
	slots := map[listenKey]*listenSlot{}
	var mu sync.Mutex
	m.reconcileListen(ctx, &mu, slots)
	t := time.NewTicker(listenReconcileEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			mu.Lock()
			dones := make([]<-chan struct{}, 0, len(slots))
			for _, slot := range slots {
				slot.cancel()
				if slot.done != nil {
					dones = append(dones, slot.done)
				}
			}
			mu.Unlock()
			for _, done := range dones {
				<-done
			}
			return
		case <-t.C:
			m.reconcileListen(ctx, &mu, slots)
		}
	}
}

func (m *IngressModule) reconcileListen(ctx context.Context, mu *sync.Mutex, slots map[listenKey]*listenSlot) {
	wanted := m.listenTargets(ctx)
	mu.Lock()
	defer mu.Unlock()
	for key, slot := range slots {
		if want, ok := wanted[key]; ok && want.rev == slot.rev {
			continue
		}
		slot.cancel()
		if slot.done != nil {
			<-slot.done
		}
		delete(slots, key)
	}
	for key, want := range wanted {
		if _, ok := slots[key]; ok {
			continue
		}
		if want.session == "" {
			continue
		}
		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		slots[key] = &listenSlot{cancel: cancel, done: done, rev: want.rev}
		go func(k listenKey, w listenWanted, doneCh chan struct{}) {
			defer close(doneCh)
			m.keepListen(runCtx, k, w)
		}(key, want, done)
	}
}

func (m *IngressModule) listenTargets(ctx context.Context) map[listenKey]listenWanted {
	out := map[listenKey]listenWanted{}
	if m.ctx == nil || m.ctx.Store == nil || m.kernel == nil {
		return out
	}
	owners, err := m.ctx.Store.ListBotPluginOwners(ctx)
	if err != nil {
		slog.Warn("channel listen owners", "err", err)
		return out
	}
	for _, user := range owners {
		bots, err := m.ctx.Store.ListBots(ctx, user)
		if err != nil {
			slog.Warn("channel listen bots", "user", user, "err", err)
			continue
		}
		for _, b := range bots {
			rows, err := m.ctx.Store.ListBotPlugins(ctx, user, b.ID)
			if err != nil {
				slog.Warn("channel listen plugins", "user", user, "bot", b.ID, "err", err)
				continue
			}
			one := []store.Bot{b}
			for _, row := range rows {
				p, err := m.kernel.Installed(ctx, user, b.ID, row.Name)
				if err != nil {
					continue
				}
				action := strings.TrimSpace(p.Package.Manifest.AutoAI.Runtime.Listen)
				if action == "" {
					continue
				}
				rev := strings.TrimSpace(row.Commit)
				if rev == "" {
					rev = strings.TrimSpace(row.Version)
				}
				channelBindings := pluginSlotBindings(ctx, m, user, row.Name, one, false)
				wakeBindings := pluginSlotBindings(ctx, m, user, row.Name, one, true)
				if len(channelBindings) > 0 || len(wakeBindings) > 0 {
					sid := firstBindingSession(channelBindings)
					if sid == "" {
						sid = firstBindingSession(wakeBindings)
					}
					if sid == "" {
						continue
					}
					botRev := rev
					if raw, err := json.Marshal(struct {
						Channel []ChannelBinding `json:"channel"`
						Wake    []ChannelBinding `json:"wake"`
					}{Channel: channelBindings, Wake: wakeBindings}); err == nil {
						botRev = rev + "|slots|" + string(raw)
					}
					out[listenKey{user: user, plugin: row.Name, botID: b.ID}] = listenWanted{
						action:          action,
						rev:             botRev,
						session:         sid,
						botID:           b.ID,
						channelBindings: channelBindings,
						wakeBindings:    wakeBindings,
					}
					continue
				}
				if len(listenUnboundBots(row.Name, one)) == 0 {
					continue
				}
				sid, err := m.botSession(ctx, user, b.ID)
				if err != nil || sid == "" {
					continue
				}
				out[listenKey{user: user, plugin: row.Name, botID: b.ID}] = listenWanted{
					action:  action,
					rev:     rev + "|listen:" + b.ID,
					session: sid,
					botID:   b.ID,
				}
			}
		}
	}
	return out
}

// listenUnboundBots 无插槽绑定时的 listen 落点：bot 与 dream 覆盖全部助手。
func listenUnboundBots(plugin string, bots []store.Bot) []store.Bot {
	if len(bots) == 0 {
		return nil
	}
	switch strings.TrimSpace(plugin) {
	case "bot", "dream":
		return bots
	default:
		return nil
	}
}

// firstBindingSession 取绑定列表里第一个非空 session，作为 listen 落点工作区。
func firstBindingSession(bindings []ChannelBinding) string {
	for _, b := range bindings {
		if sid := strings.TrimSpace(b.SessionID); sid != "" {
			return sid
		}
	}
	return ""
}

// pluginSlotBindings 收集该插件在助手上的通道或唤醒插槽绑定。
func pluginSlotBindings(ctx context.Context, m *IngressModule, user, plugin string, bots []store.Bot, wake bool) []ChannelBinding {
	plugin = strings.TrimSpace(plugin)
	if plugin == "" {
		return nil
	}
	prefix := plugin + "/"
	var out []ChannelBinding
	for _, b := range bots {
		refs := store.ParseChannelSlots(b.ChannelSlots)
		if wake {
			refs = store.ParseWakeSlots(b.WakeSlots)
		}
		for _, ref := range refs {
			if !strings.HasPrefix(ref, prefix) {
				continue
			}
			slotID := strings.TrimSpace(strings.TrimPrefix(ref, prefix))
			if slotID == "" {
				continue
			}
			sid, err := m.botSession(ctx, user, b.ID)
			if err != nil || sid == "" {
				kind := "channel"
				if wake {
					kind = "wake"
				}
				slog.Warn("listen bind session", "kind", kind, "user", user, "bot", b.ID, "slot", ref, "err", err)
				continue
			}
			out = append(out, ChannelBinding{SlotID: slotID, BotID: b.ID, SessionID: sid})
		}
	}
	return out
}

func (m *IngressModule) keepListen(ctx context.Context, key listenKey, want listenWanted) {
	for ctx.Err() == nil {
		handle, err := m.listenStarter(ctx, ListenStartRequest{
			User:            key.user,
			SessionID:       want.session,
			Plugin:          key.plugin,
			Action:          want.action,
			BotID:           want.botID,
			ChannelBindings: want.channelBindings,
			WakeBindings:    want.wakeBindings,
		})
		if err != nil {
			slog.Warn("channel listen start", "user", key.user, "plugin", key.plugin, "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(listenRestartWait):
			}
			continue
		}
		waitCh := make(chan error, 1)
		go func() { waitCh <- handle.Wait() }()
		select {
		case <-ctx.Done():
			_ = handle.Kill()
			<-waitCh
			return
		case err := <-waitCh:
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				slog.Warn("channel listen exit", "user", key.user, "plugin", key.plugin, "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(listenRestartWait):
		}
	}
}
