package perm

import (
	"strings"
	"sync"

	"github.com/google/uuid"
)

// Response 是前端权限应答。
type Response struct {
	RequestID    string
	Behavior     string
	UpdatedInput map[string]any
}

// Broker 挂起 ask 直到用户应答或会话停止。
type Broker struct {
	mu      sync.Mutex
	pending map[string]chan Response
}

func NewBroker() *Broker {
	return &Broker{pending: map[string]chan Response{}}
}

func (b *Broker) Ask() (string, <-chan Response) {
	id := uuid.NewString()
	ch := make(chan Response, 1)
	b.mu.Lock()
	b.pending[id] = ch
	b.mu.Unlock()
	return id, ch
}

func (b *Broker) Respond(resp Response) bool {
	id := strings.TrimSpace(resp.RequestID)
	if id == "" {
		return false
	}
	b.mu.Lock()
	ch := b.pending[id]
	delete(b.pending, id)
	b.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- resp:
	default:
	}
	return true
}

// DenyAll 停止时立刻拒绝所有挂起权限，解除 askPermission 死等。
func (b *Broker) DenyAll() {
	if b == nil {
		return
	}
	b.mu.Lock()
	pending := b.pending
	b.pending = map[string]chan Response{}
	b.mu.Unlock()
	for id, ch := range pending {
		select {
		case ch <- Response{RequestID: id, Behavior: "deny"}:
		default:
		}
	}
}
