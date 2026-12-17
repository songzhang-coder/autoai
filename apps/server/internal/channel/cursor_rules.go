package channel

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"

	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
)

// CursorMemoryRulesFile 无 botId 时的 alwaysApply 记忆规则相对名。
const CursorMemoryRulesFile = "autoai-memory.mdc"

// CursorMemoryRulesFileName 按助手隔离的规则文件名；botId 空时用默认名。
func CursorMemoryRulesFileName(botID string) string {
	id := strings.TrimSpace(botID)
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return CursorMemoryRulesFile
	}
	return "autoai-memory-" + id + ".mdc"
}

// CursorMemoryRulesSync 把 MEMORY.md 常驻段写进 Cursor `.cursor/rules/`。
type CursorMemoryRulesSync struct {
	Desk        desktop.Executor
	Cwd         string
	BotID       string
	MemoryPath  string
	AlwaysBody  string
	Fingerprint string
}

// SyncCursorMemoryRules 把 L1 常驻段落到 `.cursor/rules/autoai-memory-{botId}.mdc`，返回指纹。
// 常驻为空时删除既有规则文件，避免旧快照残留。
func SyncCursorMemoryRules(ctx context.Context, req CursorMemoryRulesSync) (fingerprint string, err error) {
	if strings.TrimSpace(req.Cwd) == "" || req.Desk == nil {
		return "", errors.New("cursor memory rules sync requires desk and cwd")
	}
	name := CursorMemoryRulesFileName(req.BotID)
	rulesPath := path.Join(req.Cwd, ".cursor", "rules", name)
	fp := strings.TrimSpace(req.Fingerprint)
	body := strings.TrimSpace(req.AlwaysBody)
	if body == "" {
		_ = req.Desk.Remove(ctx, rulesPath)
		// 清掉旧的共用文件名，避免串扰残留。
		if name != CursorMemoryRulesFile {
			_ = req.Desk.Remove(ctx, path.Join(req.Cwd, ".cursor", "rules", CursorMemoryRulesFile))
		}
		return fp, nil
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("description: AutoAI assistant always-on memory (preferences, environment, standing facts)\n")
	b.WriteString("alwaysApply: true\n")
	b.WriteString("---\n\n")
	b.WriteString("# AutoAI Memory (L1)\n")
	if memPath := strings.TrimSpace(req.MemoryPath); memPath != "" {
		b.WriteString("Path: ")
		b.WriteString(memPath)
		b.WriteByte('\n')
	}
	b.WriteString("Standing preferences and environment live in this rule. Working ledgers and archives stay in the per-turn Memory prefix.\n\n")
	b.WriteString(body)
	b.WriteByte('\n')
	if err := req.Desk.Write(ctx, rulesPath, []byte(b.String())); err != nil {
		return "", err
	}
	return fp, nil
}

// syncCursorMemoryRulesForSession 按会话绑定的助手记忆写 Cursor L1 规则，返回指纹。
func (m *Manager) syncCursorMemoryRulesForSession(ctx context.Context, user, sessionID, cwd string, desk desktop.Executor) (string, error) {
	if m == nil || desk == nil || strings.TrimSpace(cwd) == "" {
		return "", nil
	}
	botID := m.sessionBotID(user, sessionID)
	if botID == "" {
		return "", nil
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	rel := kernel.MemoryRel(botID)
	if rel == "" {
		return "", nil
	}
	if _, err := desk.Stat(ctx, rel); err != nil {
		_ = desk.Write(ctx, rel, []byte(kernel.MemoryTemplate))
	}
	raw, info, err := desk.Read(ctx, rel)
	if err != nil {
		return "", err
	}
	if info.IsDir {
		return "", nil
	}
	docs := kernel.SplitMemory(string(raw))
	fp := kernel.MemoryAlwaysFingerprint(docs)
	root := ""
	if d, ok := desk.(interface{ WorkspaceRoot() string }); ok {
		root = d.WorkspaceRoot()
	}
	return SyncCursorMemoryRules(ctx, CursorMemoryRulesSync{
		Desk:        desk,
		Cwd:         cwd,
		BotID:       botID,
		MemoryPath:  kernel.MemoryPath(root, botID),
		AlwaysBody:  kernel.RenderMemoryAlways(docs),
		Fingerprint: fp,
	})
}
