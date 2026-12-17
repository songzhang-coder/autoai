package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/common/store"
)

// cursorACPSessionFile 将 AutoAI sessionId 映射到 Cursor ACP sessionId，供进程重启后 resume/load。
type cursorACPSessionFile struct {
	ACPSessionID     string `json:"acpSessionId"`
	Cwd              string `json:"cwd,omitempty"`
	MCPFingerprint   string `json:"mcpFingerprint,omitempty"`
	RulesFingerprint string `json:"rulesFingerprint,omitempty"`
}

func cursorACPSessionPath(agentsRoot, autoaiSessionID string) string {
	root := strings.TrimSpace(agentsRoot)
	sid := strings.TrimSpace(autoaiSessionID)
	if root == "" || sid == "" {
		return ""
	}
	if strings.Contains(sid, "..") || strings.ContainsAny(sid, `/\`) {
		return ""
	}
	return filepath.Join(root, "cursor-sessions", sid+".json")
}

// LoadCursorACPSessionID 读取已保存的 Cursor ACP sessionId；无记录时返回空串。
func LoadCursorACPSessionID(agentsRoot, autoaiSessionID string) string {
	doc, ok := loadCursorACPSession(agentsRoot, autoaiSessionID)
	if !ok {
		return ""
	}
	return strings.TrimSpace(doc.ACPSessionID)
}

// LoadCursorACPSessionCwd 读取已保存会话的 cwd；无记录时返回空串。
func LoadCursorACPSessionCwd(agentsRoot, autoaiSessionID string) string {
	doc, ok := loadCursorACPSession(agentsRoot, autoaiSessionID)
	if !ok {
		return ""
	}
	return strings.TrimSpace(doc.Cwd)
}

// LoadCursorACPMCPFingerprint 读取已保存的 MCP 目录指纹；无记录时返回空串。
func LoadCursorACPMCPFingerprint(agentsRoot, autoaiSessionID string) string {
	doc, ok := loadCursorACPSession(agentsRoot, autoaiSessionID)
	if !ok {
		return ""
	}
	return strings.TrimSpace(doc.MCPFingerprint)
}

// LoadCursorACPRulesFingerprint 读取已保存的常驻记忆规则指纹；无记录时返回空串。
func LoadCursorACPRulesFingerprint(agentsRoot, autoaiSessionID string) string {
	doc, ok := loadCursorACPSession(agentsRoot, autoaiSessionID)
	if !ok {
		return ""
	}
	return strings.TrimSpace(doc.RulesFingerprint)
}

func loadCursorACPSession(agentsRoot, autoaiSessionID string) (cursorACPSessionFile, bool) {
	path := cursorACPSessionPath(agentsRoot, autoaiSessionID)
	if path == "" {
		return cursorACPSessionFile{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return cursorACPSessionFile{}, false
	}
	var doc cursorACPSessionFile
	if json.Unmarshal(raw, &doc) != nil {
		return cursorACPSessionFile{}, false
	}
	if strings.TrimSpace(doc.ACPSessionID) == "" {
		return cursorACPSessionFile{}, false
	}
	return doc, true
}

// SaveCursorACPSessionID 持久化 Cursor ACP sessionId 与当时 MCP/规则指纹，供后续 resume/load。
func SaveCursorACPSessionID(agentsRoot, autoaiSessionID, acpSessionID, cwd, mcpFingerprint, rulesFingerprint string) error {
	path := cursorACPSessionPath(agentsRoot, autoaiSessionID)
	acpSessionID = strings.TrimSpace(acpSessionID)
	if path == "" || acpSessionID == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cursorACPSessionFile{
		ACPSessionID:     acpSessionID,
		Cwd:              strings.TrimSpace(cwd),
		MCPFingerprint:   strings.TrimSpace(mcpFingerprint),
		RulesFingerprint: strings.TrimSpace(rulesFingerprint),
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ClearCursorACPSessionID 删除会话对应的 Cursor ACP session 映射（删会话时调用）。
func ClearCursorACPSessionID(agentsRoot, autoaiSessionID string) {
	path := cursorACPSessionPath(agentsRoot, autoaiSessionID)
	if path == "" {
		return
	}
	_ = os.Remove(path)
}

// MCPServersFingerprint 会话 MCP 目录指纹：name+url 排序后哈希。变更时须 session/new，resume 会沿用旧工具表。
func MCPServersFingerprint(servers []mcp.ServerConfig) string {
	rows := make([]map[string]string, 0, len(servers))
	for _, s := range servers {
		name := strings.TrimSpace(s.Name)
		url := strings.TrimSpace(s.URL)
		if name == "" && url == "" {
			continue
		}
		rows = append(rows, map[string]string{"name": name, "url": url})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i]["name"] != rows[j]["name"] {
			return rows[i]["name"] < rows[j]["name"]
		}
		return rows[i]["url"] < rows[j]["url"]
	})
	fp, err := store.FingerprintJSON(rows)
	if err != nil {
		return ""
	}
	return fp
}
