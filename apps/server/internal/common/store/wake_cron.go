package store

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	// WakeCronDefaultID 未指定 id 时的默认条目。
	WakeCronDefaultID = "default"
	// WakeCronDefaultTZ 未指定时区时的默认。
	WakeCronDefaultTZ = "Asia/Shanghai"
)

var (
	errBadCronExpr = errors.New("cron expr must be 5 fields")
	errBadCronTZ   = errors.New("cron tz is invalid")
	cronParser     = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
)

// WakeCronEntry 一条站立周期唤醒。
type WakeCronEntry struct {
	ID   string `json:"id"`
	Expr string `json:"expr"`
	TZ   string `json:"tz,omitempty"`
	Text string `json:"text,omitempty"`
}

// ParseWakeCron 读 bots.wake_cron JSON 数组。
func ParseWakeCron(raw string) []WakeCronEntry {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var decoded []WakeCronEntry
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil
	}
	out := make([]WakeCronEntry, 0, len(decoded))
	seen := map[string]struct{}{}
	for _, e := range decoded {
		e = normalizeWakeCronEntry(e)
		if e.ID == "" || e.Expr == "" {
			continue
		}
		if _, ok := seen[e.ID]; ok {
			continue
		}
		seen[e.ID] = struct{}{}
		out = append(out, e)
	}
	return out
}

// EncodeWakeCron 编码周期表；空为 ""。
func EncodeWakeCron(entries []WakeCronEntry) string {
	clean := make([]WakeCronEntry, 0, len(entries))
	seen := map[string]struct{}{}
	for _, e := range entries {
		e = normalizeWakeCronEntry(e)
		if e.ID == "" || e.Expr == "" {
			continue
		}
		if _, ok := seen[e.ID]; ok {
			continue
		}
		seen[e.ID] = struct{}{}
		clean = append(clean, e)
	}
	if len(clean) == 0 {
		return ""
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return ""
	}
	return string(raw)
}

func normalizeWakeCronEntry(e WakeCronEntry) WakeCronEntry {
	e.ID = strings.TrimSpace(e.ID)
	if e.ID == "" {
		e.ID = WakeCronDefaultID
	}
	e.Expr = strings.TrimSpace(e.Expr)
	e.TZ = strings.TrimSpace(e.TZ)
	if e.TZ == "" {
		e.TZ = WakeCronDefaultTZ
	}
	e.Text = strings.TrimSpace(e.Text)
	return e
}

// ValidateWakeCronEntry 校验表达式与时区。
func ValidateWakeCronEntry(e WakeCronEntry) error {
	e = normalizeWakeCronEntry(e)
	if e.Expr == "" {
		return errBadCronExpr
	}
	if _, err := cronParser.Parse(e.Expr); err != nil {
		return errBadCronExpr
	}
	if _, err := time.LoadLocation(e.TZ); err != nil {
		return errBadCronTZ
	}
	return nil
}

// UpsertWakeCron 按 id 覆盖写入；expr 空则删除该 id。
func UpsertWakeCron(raw string, entry WakeCronEntry) string {
	entry = normalizeWakeCronEntry(entry)
	entries := ParseWakeCron(raw)
	out := make([]WakeCronEntry, 0, len(entries)+1)
	for _, e := range entries {
		if e.ID == entry.ID {
			continue
		}
		out = append(out, e)
	}
	if entry.Expr != "" {
		out = append(out, entry)
	}
	return EncodeWakeCron(out)
}

// ClearWakeCron 清空全部周期。
func ClearWakeCron() string {
	return ""
}

// NextCronWakeAt 各条目下次触发的最早时刻（UTC RFC3339Nano）；无有效条目返回 ""。
func NextCronWakeAt(raw string, now time.Time) string {
	entries := ParseWakeCron(raw)
	if len(entries) == 0 {
		return ""
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var earliest time.Time
	for _, e := range entries {
		next, err := cronEntryNext(e, now)
		if err != nil {
			continue
		}
		if earliest.IsZero() || next.Before(earliest) {
			earliest = next
		}
	}
	if earliest.IsZero() {
		return ""
	}
	return earliest.UTC().Format(time.RFC3339Nano)
}

// DueCronFocus 在 now 附近到期的 cron 文案，按行合并去重。
// 判定：以 now 前一分钟为锚，Next(锚) <= now 则视为本期该响。
func DueCronFocus(raw string, now time.Time) string {
	entries := ParseWakeCron(raw)
	if len(entries) == 0 {
		return ""
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	anchor := now.Add(-time.Minute)
	var focus string
	for _, e := range entries {
		next, err := cronEntryNext(e, anchor)
		if err != nil {
			continue
		}
		if next.After(now) {
			continue
		}
		focus = MergeWakeFocus(focus, e.Text)
	}
	return focus
}

func cronEntryNext(e WakeCronEntry, after time.Time) (time.Time, error) {
	e = normalizeWakeCronEntry(e)
	sched, err := cronParser.Parse(e.Expr)
	if err != nil {
		return time.Time{}, errBadCronExpr
	}
	loc, err := time.LoadLocation(e.TZ)
	if err != nil {
		return time.Time{}, errBadCronTZ
	}
	return sched.Next(after.In(loc)), nil
}

// FoldCronWakeAt 把候选闹钟与 cron 下次触发取更早；候选空则用 cron。
func FoldCronWakeAt(candidate, wakeCron string, now time.Time) string {
	return earlierRFC3339(strings.TrimSpace(candidate), NextCronWakeAt(wakeCron, now))
}
