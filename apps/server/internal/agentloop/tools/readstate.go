package tools

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// FileUnchangedStub 对齐 TS FileReadTool FILE_UNCHANGED_STUB。
const FileUnchangedStub = "File unchanged since last read. The content from the earlier Read tool_result in this conversation is still current — refer to that instead of re-reading."

// ReadFileEntry 是一次 Read 留下的路径缓存（跨 turn 复用）。
type ReadFileEntry struct {
	Path     string
	Mtime    int64
	Offset   int
	Limit    int
	FromRead bool // 由 Read 工具写入：决定「重复 Read 是否返回 FileUnchangedStub」
	Known    bool // 内容已知（读或写之后）：决定「能否直接 Edit/Write」
	Partial  bool
	Content  string
}

// ReadFileCache 对齐 TS readFileState。
type ReadFileCache struct {
	mu     sync.Mutex
	byPath map[string]ReadFileEntry
	// toolUsePaths 记录 Read tool_use → 路径，供结果内容被清空后失效去重。
	toolUsePaths map[string]string
}

// NewReadFileCache 新建空缓存。
func NewReadFileCache() *ReadFileCache {
	return &ReadFileCache{byPath: map[string]ReadFileEntry{}}
}

// Get 返回路径上一次记录。
func (c *ReadFileCache) Get(path string) (ReadFileEntry, bool) {
	if c == nil {
		return ReadFileEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.byPath[path]
	return ent, ok
}

// RememberRead 记录一次成功的 Read。
func (c *ReadFileCache) RememberRead(path string, mtime int64, offset, limit int, content string, partial bool) {
	if c == nil || path == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// 完整读取比随后的局部读取更完整：同一 mtime 下不要被降级，
	// 否则 RequireReadForEdit 会把「已整读」当成「未读」，模型会陷入 读一次→编辑被拒 的循环。
	if prev, ok := c.byPath[path]; ok && prev.FromRead && !prev.Partial && prev.Mtime == mtime && partial {
		return
	}
	if c.byPath == nil {
		c.byPath = map[string]ReadFileEntry{}
	}
	c.byPath[path] = ReadFileEntry{
		Path: path, Mtime: mtime, Offset: offset, Limit: limit,
		FromRead: true, Known: true, Partial: partial, Content: content,
	}
}

// RememberWrite 记录 Edit/Write 之后的文件状态：内容已知、mtime 已对齐。
// 对齐 TS FileEditTool/FileWriteTool 的 readFileState.set(updatedFile)：
// 连续编辑同一个文件不需要再读一次，只有外部改动（mtime 前进且内容不同）才要求重读。
func (c *ReadFileCache) RememberWrite(path string, mtime int64, content string) {
	if c == nil || path == "" {
		return
	}
	c.mu.Lock()
	if c.byPath == nil {
		c.byPath = map[string]ReadFileEntry{}
	}
	c.byPath[path] = ReadFileEntry{
		Path: path, Mtime: mtime, Offset: 1, Limit: maxReadLines,
		Known: true, Content: content,
	}
	c.mu.Unlock()
}

// Clear 对齐 TS compact 后 readFileState.clear()。
func (c *ReadFileCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.byPath = map[string]ReadFileEntry{}
	c.toolUsePaths = map[string]string{}
	c.mu.Unlock()
}

// RememberToolUsePath 记录一次 Read 调用命中的路径。
func (c *ReadFileCache) RememberToolUsePath(toolUseID, path string) {
	if c == nil || toolUseID == "" || path == "" {
		return
	}
	c.mu.Lock()
	if c.toolUsePaths == nil {
		c.toolUsePaths = map[string]string{}
	}
	c.toolUsePaths[toolUseID] = path
	c.mu.Unlock()
}

// ForgetToolUse 丢弃某次 Read 的去重记录：当它的 tool_result 内容被清空后，
// 再次 Read 该路径会重新返回完整内容，而不是指向已不在上下文里的 FileUnchangedStub。
func (c *ReadFileCache) ForgetToolUse(toolUseID string) {
	if c == nil || toolUseID == "" {
		return
	}
	c.mu.Lock()
	path := c.toolUsePaths[toolUseID]
	delete(c.toolUsePaths, toolUseID)
	if path != "" {
		if ent, ok := c.byPath[path]; ok && ent.FromRead {
			delete(c.byPath, path)
		}
	}
	c.mu.Unlock()
}

// Snapshot 按最近 mtime 返回副本，供 compact 后回灌。
func (c *ReadFileCache) Snapshot() []ReadFileEntry {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]ReadFileEntry, 0, len(c.byPath))
	for _, ent := range c.byPath {
		if !ent.FromRead {
			continue
		}
		out = append(out, ent)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mtime > out[j].Mtime })
	return out
}

// RequireReadForEdit 对齐 TS FileEdit/FileWrite：已存在文件必须先 Read，且 mtime 未变。
func (c *ReadFileCache) RequireReadForEdit(path string, mtime int64, current string) (ok bool, msg string) {
	prev, found := c.Get(path)
	if !found || !prev.Known {
		return false, fileNotReadYetMsg
	}
	if prev.Partial {
		return false, partialReadMsg(prev, current)
	}
	if mtime > prev.Mtime && prev.Content != current {
		return false, fileModifiedMsg
	}
	return true, ""
}

// partialReadMsg 说明上一次只读了片段，并给出总量，避免模型反复用 offset/limit 重读。
func partialReadMsg(prev ReadFileEntry, current string) string {
	total := strings.Count(current, "\n") + 1
	if total <= 0 {
		total = 1
	}
	if prev.Limit > 0 {
		return fmt.Sprintf(
			"%s Last read covered lines %d-%d of %d. Read the whole file (omit offset and limit) before writing to it.",
			filePartiallyReadMsg, prev.Offset, prev.Offset+prev.Limit-1, total,
		)
	}
	return fmt.Sprintf("%s The file has %d lines. Read the whole file (omit offset and limit) before writing to it.",
		filePartiallyReadMsg, total)
}
