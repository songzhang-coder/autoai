package bots

import (
	"strconv"
	"strings"
	"time"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
)

// wakeFocusFromPrompt 从 scheduled 入队正文取出焦点段；岗位续跑句不算焦点。
func wakeFocusFromPrompt(promptText string) string {
	text := strings.TrimSpace(promptText)
	if text == "" || text == standingWakeText {
		return ""
	}
	prefix := standingWakeText + "\n本轮焦点："
	if strings.HasPrefix(text, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(text, prefix))
	}
	return text
}

// pickScheduled 选入队 beat：急件、工作钟到期或有焦点的有事踢醒 → wake。
func pickScheduled(b store.Bot, now time.Time) (text, beat string) {
	workDue := store.WakeAtDue(b.NextWakeAt, now)
	urgent := hasUrgentWakeBlocks(b.WakeText)
	focus := store.MergeWakeFocus(store.BotWakeFocus(b.WakeText), store.DueCronFocus(b.WakeCron, now))
	if urgent || workDue {
		return wakePrompt(focus), wakeBeat
	}
	if strings.TrimSpace(focus) != "" {
		return wakePrompt(focus), wakeBeat
	}
	return "", ""
}

// nextPark 收工挂起时刻与到点 beat。只看工作钟。
func nextPark(b store.Bot, now time.Time) (until time.Time, beat string) {
	wakeT, wakeOK := parseAlarmTime(b.NextWakeAt)
	workDue := store.WakeAtDue(b.NextWakeAt, now)
	urgent := hasUrgentWakeBlocks(b.WakeText)

	if urgent || workDue {
		_, beat = pickScheduled(b, now)
		if workDue && wakeOK {
			until = wakeT
		}
		if until.IsZero() {
			until = now
		}
		return until.UTC(), beat
	}
	if wakeOK {
		return wakeT.UTC(), wakeBeat
	}
	return time.Time{}, ""
}

func parseAlarmTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func hasUrgentWakeBlocks(raw string) bool {
	for k, v := range store.ParseWakeBlocks(raw) {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if strings.TrimSpace(k) == store.WakeBlockAssistant {
			continue
		}
		return true
	}
	return false
}

// wakePrompt 组装定时醒来的主指令：岗位续跑永远是第一行；sleep/text 只作本轮焦点附注。
// 焦点可空（EnsureWake、空 text 的 sleep）；非空时不替换岗位句，避免临时安排盖住 Session rules。
func wakePrompt(text string) string {
	text = strings.TrimSpace(text)
	base := standingWakeText
	if text != "" && text != standingWakeText {
		base = standingWakeText + "\n本轮焦点：" + text
	}
	return base
}

func taskReportWakeText(kind, sessionID, title string) string {
	sessionID = strings.TrimSpace(sessionID)
	title = strings.TrimSpace(title)
	head := "ViewSession " + sessionID
	switch strings.TrimSpace(kind) {
	case kernel.TaskReportStopped:
		head += " stopped"
	case kernel.TaskReportMaxTurns:
		head += " max_turns"
	case kernel.TaskReportFailed:
		head += " failed"
	}
	head += "。"
	if title != "" {
		return head + title
	}
	return head
}

func parseSleep(payload map[string]any) (until string, text string, cancel bool, err error) {
	if payload == nil {
		payload = map[string]any{}
	}
	text = strings.TrimSpace(anyString(payload["text"]))
	if text == "" {
		text = strings.TrimSpace(anyString(payload["prompt"]))
	}
	if sec, ok := payloadNumber(payload["seconds"]); ok {
		if sec == 0 {
			return "", text, true, nil
		}
		return time.Now().UTC().Add(time.Duration(sec * float64(time.Second))).Format(time.RFC3339Nano), text, false, nil
	}
	raw := strings.TrimSpace(anyString(payload["until"]))
	if raw == "" {
		return time.Now().UTC().Add(defaultWakeAfter).Format(time.RFC3339Nano), text, false, nil
	}
	t, perr := time.Parse(time.RFC3339Nano, raw)
	if perr != nil {
		t, perr = time.Parse(time.RFC3339, raw)
	}
	if perr != nil {
		return "", "", false, errBadUntil
	}
	return t.UTC().Format(time.RFC3339Nano), text, false, nil
}

// parseCron 解析 session.cron：clear 清空全部；expr 空删该 id；否则 upsert。
func parseCron(payload map[string]any) (clear bool, entry store.WakeCronEntry, err error) {
	if payload == nil {
		payload = map[string]any{}
	}
	if v, ok := payload["clear"]; ok {
		switch t := v.(type) {
		case bool:
			if t {
				return true, store.WakeCronEntry{}, nil
			}
		case string:
			if strings.EqualFold(strings.TrimSpace(t), "true") || strings.TrimSpace(t) == "1" {
				return true, store.WakeCronEntry{}, nil
			}
		}
	}
	entry = store.WakeCronEntry{
		ID:   strings.TrimSpace(anyString(payload["id"])),
		Expr: strings.TrimSpace(anyString(payload["expr"])),
		TZ:   strings.TrimSpace(anyString(payload["tz"])),
		Text: strings.TrimSpace(anyString(payload["text"])),
	}
	if entry.ID == "" {
		entry.ID = store.WakeCronDefaultID
	}
	if entry.Expr == "" {
		// 空 expr = 删除该 id
		return false, entry, nil
	}
	if err := store.ValidateWakeCronEntry(entry); err != nil {
		return false, store.WakeCronEntry{}, err
	}
	return false, entry, nil
}

func anyString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	default:
		return ""
	}
}

func payloadNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case jsonNumber:
		n, err := t.Float64()
		return n, err == nil
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0, false
		}
		n, err := strconv.ParseFloat(s, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

type jsonNumber interface {
	Float64() (float64, error)
}
