package stream

import (
	"strings"
	"time"
)

// FlushInterval 流式正文推 item.delta 的最小间隔（只节流直播，不隐含落库）。
const FlushInterval = 150 * time.Millisecond

// Coalescer 合并流式正文切片：首段立即推（item.started），
// 之后遇到换行或距上次推送满间隔才推 item.delta；收口由调用方发 item.completed。
type Coalescer struct {
	interval time.Duration
	now      func() time.Time
	last     time.Time
	dirty    bool
}

func NewCoalescer() *Coalescer {
	return &Coalescer{interval: FlushInterval, now: time.Now}
}

// Add 记入一段正文，返回本次是否应推送。
func (c *Coalescer) Add(chunk string, first bool) bool {
	now := c.now()
	if first || strings.Contains(chunk, "\n") || now.Sub(c.last) >= c.interval {
		c.last = now
		c.dirty = false
		return true
	}
	c.dirty = true
	return false
}

// TakePending 返回是否有未推送的正文，并清掉脏标记。
func (c *Coalescer) TakePending() bool {
	pending := c.dirty
	c.dirty = false
	return pending
}
