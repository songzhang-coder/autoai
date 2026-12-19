package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// isPipeClosedError 识别子进程管道已关闭的底层错误（macOS/Linux/Windows 文案各不相同）。
func isPipeClosedError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.ErrClosedPipe) || errors.Is(err, os.ErrClosed) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"file already closed",
		"broken pipe",
		"closed pipe",
		"pipe has been ended",
		"process already finished",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// normalizeRunnerReadError 将 stdout 管道关闭时的底层 I/O 错误转为可读说明。
func normalizeRunnerReadError(err error, exited bool, exitErr error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, io.EOF) {
		return runnerDisconnectedError(exited, exitErr)
	}
	if isPipeClosedError(err) {
		return runnerDisconnectedError(exited, exitErr)
	}
	return err
}

func runnerDisconnectedError(exited bool, exitErr error) error {
	if exited {
		return formatRunnerExitError(exitErr)
	}
	if exitErr != nil {
		return formatRunnerExitError(exitErr)
	}
	return errors.New("session runner 连接意外断开（进程退出原因尚未落盘）")
}

func formatRunnerExitError(exitErr error) error {
	if exitErr == nil {
		return errors.New("session runner 已异常退出")
	}
	msg := strings.TrimSpace(exitErr.Error())
	if msg == "" {
		return errors.New("session runner 已异常退出")
	}
	if strings.Contains(msg, "exit status") {
		return fmt.Errorf("session runner 已异常退出（%s）", msg)
	}
	return fmt.Errorf("session runner 已异常退出: %s", msg)
}

func sameJSONID(a any, b any) bool {
	return jsonIDString(a) == jsonIDString(b)
}

func jsonIDString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return uuidOrNumber(t)
	case int:
		return uuidOrNumber(float64(t))
	default:
		return ""
	}
}

func uuidOrNumber(n float64) string {
	if n == 0 {
		return "0"
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(time.Unix(0, int64(n)).String())).String()
}

func permissionBusinessRequestID(params map[string]any) string {
	if meta, ok := params["_meta"].(map[string]any); ok {
		if autoai, ok := meta["autoai"].(map[string]any); ok {
			if id, ok := autoai["requestId"].(string); ok && strings.TrimSpace(id) != "" {
				return strings.TrimSpace(id)
			}
		}
	}
	if id, ok := params["requestId"].(string); ok {
		return strings.TrimSpace(id)
	}
	return ""
}

// pickPermissionAllowOptionID 优先 allow_always，其次 allow_once；无 options 时回退 allow-once。
func pickPermissionAllowOptionID(params map[string]any) string {
	bestOnce := ""
	if options, ok := params["options"].([]any); ok {
		for _, raw := range options {
			opt, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			optionID, _ := opt["optionId"].(string)
			optionID = strings.TrimSpace(optionID)
			if optionID == "" {
				continue
			}
			kind, _ := opt["kind"].(string)
			switch strings.TrimSpace(kind) {
			case "allow_always", "allow-always":
				return optionID
			case "allow_once", "allow-once", "allow":
				if bestOnce == "" {
					bestOnce = optionID
				}
			}
		}
	}
	if bestOnce != "" {
		return bestOnce
	}
	return "allow-once"
}

func extractPromptText(raw json.RawMessage) string {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return string(raw)
	}
	for _, key := range []string{"text", "prompt", "message", "content"} {
		if value, ok := obj[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

// extractPromptBlocks 保留 ACP prompt blocks；普通浏览器文本消息会被规范成单个 text block。
func extractPromptBlocks(raw json.RawMessage) []map[string]any {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return []map[string]any{{"type": "text", "text": string(raw)}}
	}
	for _, key := range []string{"prompt", "content"} {
		if blocks, ok := normalizePromptBlocks(obj[key]); ok {
			return blocks
		}
	}
	if text := extractPromptText(raw); strings.TrimSpace(text) != "" {
		return []map[string]any{{"type": "text", "text": text}}
	}
	return []map[string]any{{"type": "text", "text": string(raw)}}
}

func promptBlocksFromPayload(raw json.RawMessage) []PromptBlock {
	rawBlocks := extractPromptBlocks(raw)
	blocks := make([]PromptBlock, 0, len(rawBlocks))
	for _, block := range rawBlocks {
		blocks = append(blocks, PromptBlock(block))
	}
	return blocks
}

// normalizePromptBlocks 将外部传入的 ACP block 数组复制为 JSON 对象数组，避免后续修改污染原 payload。
func normalizePromptBlocks(value any) ([]map[string]any, bool) {
	rawBlocks, ok := value.([]any)
	if !ok || len(rawBlocks) == 0 {
		return nil, false
	}
	blocks := make([]map[string]any, 0, len(rawBlocks))
	for _, raw := range rawBlocks {
		block, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		copied := map[string]any{}
		for key, value := range block {
			copied[key] = value
		}
		blocks = append(blocks, copied)
	}
	if len(blocks) == 0 {
		return nil, false
	}
	return blocks, true
}

// extractPromptMeta 将 Go 侧调度上下文显式放入 ACP _meta，供 Cursor ACP 标记本次 turn。
func extractPromptMeta(raw json.RawMessage) map[string]any {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil
	}
	meta := map[string]any{}
	if scheduled, ok := obj["scheduledTrigger"].(bool); ok && scheduled {
		meta["scheduledTrigger"] = true
	}
	if pendingPromptID, ok := obj["pendingPromptId"].(string); ok && strings.TrimSpace(pendingPromptID) != "" {
		meta["pendingPromptId"] = strings.TrimSpace(pendingPromptID)
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

func turnMetaFromPayload(raw json.RawMessage) TurnMeta {
	meta := extractPromptMeta(raw)
	return TurnMeta{
		ScheduledTrigger: boolValue(meta["scheduledTrigger"]),
		PendingPromptID:  stringValue(meta["pendingPromptId"]),
		Source:           stringValue(meta["source"]),
	}
}

func boolValue(value any) bool {
	typed, _ := value.(bool)
	return typed
}

func stringValue(value any) string {
	typed, _ := value.(string)
	return strings.TrimSpace(typed)
}
