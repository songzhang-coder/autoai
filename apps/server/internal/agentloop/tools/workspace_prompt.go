package tools

import (
	"fmt"
	"strings"

	"autoai/agent/internal/desktop"
)

// FormatEnvironmentsPrompt 写入系统提示的工作环境段：当前绑定、全部终端、远控按次选机用法。
func FormatEnvironmentsPrompt(env map[string]string, list []TerminalInfo) string {
	boundID := strings.TrimSpace(envGet(env, desktop.EnvWorkspaceDevice))
	boundLabel := strings.TrimSpace(envGet(env, "WS_WORKSPACE_DEVICE_LABEL"))
	if boundLabel == "" {
		boundLabel = boundID
	}

	var b strings.Builder
	b.WriteString("# Working environments\n")
	if boundID != "" {
		fmt.Fprintf(&b, "Session-bound workspace: %s (id=%s). Bash and file tools always run here.\n", boundLabel, boundID)
	} else {
		b.WriteString("Session-bound workspace is not set yet.\n")
	}
	b.WriteString("Remote GUI/browser on another workspace: pass that row's id as deviceId to Computer* / OpenUrl / Browser*; omit deviceId to use the session-bound workspace. Call ListTerminals for live online/caps.\n")
	if len(list) == 0 {
		b.WriteString("No known workspaces yet.\n")
		return b.String()
	}
	b.WriteString("Workspaces (stable id · label):\n")
	const maxRows = 40
	for i, t := range list {
		if i >= maxRows {
			fmt.Fprintf(&b, "- … and %d more (call ListTerminals)\n", len(list)-maxRows)
			break
		}
		id := strings.TrimSpace(t.ID)
		label := strings.TrimSpace(t.Label)
		if label == "" {
			label = strings.TrimSpace(t.DisplayName)
		}
		if label == "" {
			label = id
		}
		mark := ""
		if id != "" && id == boundID {
			mark = " ← session-bound"
		} else if !t.WorkspaceOk && hasCap(t.Capabilities, "rc2") {
			mark = " · remote debug"
		}
		fmt.Fprintf(&b, "- %s · %s%s\n", id, label, mark)
	}
	return b.String()
}

func hasCap(caps []string, name string) bool {
	for _, c := range caps {
		if strings.EqualFold(strings.TrimSpace(c), name) {
			return true
		}
	}
	return false
}

func envGet(env map[string]string, key string) string {
	if env == nil {
		return ""
	}
	return env[key]
}
