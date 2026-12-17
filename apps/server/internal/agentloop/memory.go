package agentloop

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"autoai/agent/internal/agentloop/tools"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
)

// MemoryDoc 助手级 MEMORY.md 注入体：路径常驻，正文是分层渲染结果。
// Partial 表示有章节只给了索引，写回前需自行 Read 对应章节。
type MemoryDoc struct {
	Path    string
	Content string
	Partial bool
	Mtime   int64
}

func memoryFromEnv(env map[string]string) MemoryDoc {
	if env == nil {
		return MemoryDoc{}
	}
	return MemoryDoc{Path: strings.TrimSpace(env[kernel.KeyMemory])}
}

func memoryBlock(doc MemoryDoc) string {
	return kernel.MemorySection(doc.Path, doc.Content)
}

func collectBotMemory(desk desktop.Executor, path string) MemoryDoc {
	path = strings.TrimSpace(path)
	if desk == nil || path == "" {
		return MemoryDoc{Path: path}
	}
	rel := path
	if botID := kernel.BotIDFromMemoryPath(path); botID != "" {
		if r := kernel.MemoryRel(botID); r != "" {
			rel = r
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ensureBotMemory(ctx, desk, rel)
	raw, info, err := desk.Read(ctx, rel)
	if err != nil || info.IsDir {
		return MemoryDoc{Path: path}
	}
	body, partial := kernel.RenderMemory(kernel.SplitMemory(string(raw)), kernel.MemoryTierOf)
	return MemoryDoc{Path: path, Content: body, Partial: partial, Mtime: info.ModTime}
}

func ensureBotMemory(ctx context.Context, desk desktop.Executor, path string) {
	if desk == nil || strings.TrimSpace(path) == "" {
		return
	}
	if _, err := desk.Stat(ctx, path); err == nil {
		return
	}
	_ = desk.Write(ctx, path, []byte(kernel.MemoryTemplate))
}

func rememberBotMemory(files *tools.ReadFileCache, doc MemoryDoc) {
	if files == nil || strings.TrimSpace(doc.Path) == "" || doc.Content == "" {
		return
	}
	limit := utf8.RuneCountInString(doc.Content)
	if limit < 1 {
		limit = 1
	}
	// Read/Edit/Write 把助手树路径收成相对工作区根的 .autoai/bots/... 再查已读缓存，
	// 这里必须用同一口径，否则注入过的 MEMORY.md 仍会被 Edit 当成「未读」。
	path := doc.Path
	if botID := kernel.BotIDFromMemoryPath(path); botID != "" {
		if rel := kernel.MemoryRel(botID); rel != "" {
			path = rel
		}
	}
	files.RememberRead(path, doc.Mtime, 1, limit, doc.Content, doc.Partial)
}

func (s *Session) memoryRelPath() string {
	if s == nil {
		return ""
	}
	cfg := s.config()
	if cfg == nil || cfg.env == nil {
		return ""
	}
	path := strings.TrimSpace(cfg.env[kernel.KeyMemory])
	if path == "" {
		return ""
	}
	if botID := kernel.BotIDFromMemoryPath(path); botID != "" {
		if rel := kernel.MemoryRel(botID); rel != "" {
			return rel
		}
	}
	return path
}

// readDutyLedger 读 MEMORY.md「岗位台账」正文，供压缩附加说明保留今日已完成。
func (s *Session) readDutyLedger(ctx context.Context) string {
	if s == nil || s.desktop == nil {
		return ""
	}
	rel := s.memoryRelPath()
	if rel == "" {
		return ""
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	raw, info, err := s.desktop.Read(ctx, rel)
	if err != nil || info.IsDir {
		return ""
	}
	return kernel.MemorySectionBody(string(raw), kernel.DutyLedgerTitle)
}

// persistDutyLedger 把压缩摘要里的「岗位台账」写回 MEMORY.md，续跑后仍逐轮注入。
func (s *Session) persistDutyLedger(ctx context.Context, summary string) {
	if s == nil || s.desktop == nil {
		return
	}
	ledger := kernel.ExtractDutyLedger(summary)
	if ledger == "" {
		return
	}
	rel := s.memoryRelPath()
	if rel == "" {
		return
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	ensureBotMemory(ctx, s.desktop, rel)
	raw, info, err := s.desktop.Read(ctx, rel)
	body := ""
	if err == nil && !info.IsDir {
		body = string(raw)
	}
	next := kernel.UpsertMemorySection(body, kernel.DutyLedgerTitle, ledger)
	if next == "" || next == body {
		return
	}
	_ = s.desktop.Write(ctx, rel, []byte(next))
}
