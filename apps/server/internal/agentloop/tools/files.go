package tools

import (
	"bufio"
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// fileStat 是文件工具需要的元信息快照。
type fileStat struct {
	size    int64
	modTime int64
	isDir   bool
}

func statPath(tc *Context, path string) (fileStat, error) {
	desk, fail := requireDesktop(tc)
	if fail.IsError {
		return fileStat{}, fmt.Errorf("%s", fail.Content)
	}
	info, err := desk.Stat(context.Background(), path)
	if err != nil {
		return fileStat{}, err
	}
	return fileStat{size: info.Size, modTime: info.ModTime, isDir: info.IsDir}, nil
}

func writeFile(tc *Context, path string, data []byte) error {
	desk, fail := requireDesktop(tc)
	if fail.IsError {
		return fmt.Errorf("%s", fail.Content)
	}
	return desk.Write(context.Background(), path, data)
}

func readFileBytes(tc *Context, path string) ([]byte, error) {
	desk, fail := requireDesktop(tc)
	if fail.IsError {
		return nil, fmt.Errorf("%s", fail.Content)
	}
	data, _, err := desk.Read(context.Background(), path)
	return data, err
}

type readTool struct{}

func (readTool) Name() string { return "Read" }
func (readTool) Description() string {
	return "Read a file from the filesystem. Text files return contents with line numbers " +
		"(default first 2000 lines; pass offset/limit for a range, including files above 256KB). " +
		"Image files (png/jpeg/gif, also extensionless by magic) return a vision attachment you can see — " +
		"do not treat image bytes as text. Reading a file is the prerequisite for editing it."
}
func (readTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"file_path": map[string]any{"type": "string", "description": "Path to the file, absolute or relative to the session working directory; .autoai/skills/... pins to this assistant's .autoai/bots/{botId}/skills/"},
		"offset":    map[string]any{"type": "number", "description": "1-based line number to start reading from (default 1); ignored for images"},
		"limit":     map[string]any{"type": "number", "description": "Maximum number of lines to return (default 2000); ignored for images"},
	}, []string{"file_path"})
}
func (readTool) ConcurrencySafe() bool { return true }
func (readTool) ReadOnly() bool        { return true }

func (readTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	path, fail := resolveReadPath(tc, stringInput(input, "file_path"))
	if fail.IsError {
		return fail
	}
	offset := intInput(input, "offset", 1)
	if offset < 1 {
		offset = 1
	}
	_, limitSpecified := input["limit"]
	limit := intInput(input, "limit", maxReadLines)
	if !limitSpecified || limit <= 0 {
		limit = maxReadLines
	}
	info, err := statPath(tc, path)
	if err != nil {
		msg := pathLookupHint(tc, err)
		if sug := suggestSimilarFile(tc, path); sug != "" {
			msg += "\nDid you mean " + sug + "?"
		}
		return Result{Content: msg, IsError: true}
	}
	if info.isDir {
		return Result{Content: path + " is a directory", IsError: true}
	}
	asImage := isImageFilePath(path)
	mtime := info.modTime
	if asImage {
		if info.size > maxReadImageBytes {
			return imageSizeLimitError(info.size)
		}
		if imageReadUnchanged(tc, path, mtime) {
			return Result{Content: FileUnchangedStub}
		}
		rawBytes, readErr := readFileBytes(tc, path)
		if readErr != nil {
			return Result{Content: readErr.Error(), IsError: true}
		}
		return finishImageRead(tc, path, mtime, rawBytes)
	}
	if !limitSpecified && info.size > maxReadFileBytes {
		// 无扩展名的截图常见：超文本上限时先读头判图，再走 vision。
		if info.size > maxReadImageBytes {
			return Result{Content: fmt.Sprintf("File content (%d bytes) exceeds maximum allowed size (%d). Use offset and limit parameters to read specific portions of the file, or search for specific content instead of reading the whole file.", info.size, maxReadFileBytes), IsError: true}
		}
		peek, peekErr := readFileBytes(tc, path)
		if peekErr != nil {
			return Result{Content: peekErr.Error(), IsError: true}
		}
		if looksLikeImageBytes(peek) {
			if imageReadUnchanged(tc, path, mtime) {
				return Result{Content: FileUnchangedStub}
			}
			return finishImageRead(tc, path, mtime, peek)
		}
		return Result{Content: fmt.Sprintf("File content (%d bytes) exceeds maximum allowed size (%d). Use offset and limit parameters to read specific portions of the file, or search for specific content instead of reading the whole file.", info.size, maxReadFileBytes), IsError: true}
	}
	if prev, ok := tc.ReadFiles.Get(path); ok && prev.FromRead && prev.Offset == offset && prev.Limit == limit && prev.Mtime == mtime {
		return Result{Content: FileUnchangedStub}
	}
	rawBytes, err := readFileBytes(tc, path)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if looksLikeImageBytes(rawBytes) {
		if imageReadUnchanged(tc, path, mtime) {
			return Result{Content: FileUnchangedStub}
		}
		return finishImageRead(tc, path, mtime, rawBytes)
	}
	sc := bufio.NewScanner(strings.NewReader(string(rawBytes)))
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	var numbered, raw strings.Builder
	line := 0
	written := 0
	for sc.Scan() {
		line++
		if line < offset {
			continue
		}
		if written >= limit {
			break
		}
		text := sc.Text()
		fmt.Fprintf(&numbered, "%6d|%s\n", line, text)
		raw.WriteString(text)
		raw.WriteByte('\n')
		written++
	}
	if err := sc.Err(); err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if written == 0 {
		return Result{Content: "File is empty or offset is past the end of the file"}
	}
	partial := written >= limit && line >= offset+limit-1
	out := numbered.String()
	if partial {
		out += fmt.Sprintf("\n[showing lines %d-%d; file continues. Use offset/limit to read more.]\n", offset, offset+written-1)
	}
	tc.ReadFiles.RememberRead(path, mtime, offset, limit, raw.String(), partial)
	// 记住 tool_use → path：结果内容被清空时可以据此让该路径重新可读。
	tc.ReadFiles.RememberToolUsePath(tc.ToolUseID, path)
	return Result{Content: out}
}

func imageReadUnchanged(tc *Context, path string, mtime int64) bool {
	prev, ok := tc.ReadFiles.Get(path)
	return ok && prev.FromRead && prev.Offset == 1 && prev.Limit == 1 && prev.Mtime == mtime
}

func finishImageRead(tc *Context, path string, mtime int64, raw []byte) Result {
	res := readImageResult(path, raw)
	if res.IsError {
		return res
	}
	// offset/limit 对图无意义；固定窗口，重复 Read 同一 mtime 走 FileUnchangedStub。
	tc.ReadFiles.RememberRead(path, mtime, 1, 1, res.Content, false)
	tc.ReadFiles.RememberToolUsePath(tc.ToolUseID, path)
	return res
}

type writeTool struct{}

func (writeTool) Name() string { return "Write" }
func (writeTool) Description() string {
	return "Write a complete file to disk, creating it or replacing its contents. " +
		"Use it for new files; for changes to an existing file prefer Edit, and Read the file first."
}
func (writeTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"file_path": map[string]any{"type": "string", "description": "Path to the file, absolute or relative to the session working directory; .autoai/skills/... pins to this assistant's .autoai/bots/{botId}/skills/"},
		"content":   map[string]any{"type": "string", "description": "Full file contents to write"},
	}, []string{"file_path", "content"})
}
func (writeTool) ConcurrencySafe() bool { return false }
func (writeTool) ReadOnly() bool        { return false }

func (writeTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	root, fail := requireCWD(tc)
	if fail.IsError {
		return fail
	}
	path, err := resolvePath(root, stringInput(input, "file_path"), botIDFromContext(tc))
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if info, statErr := statPath(tc, path); statErr == nil {
		raw, readErr := readFileBytes(tc, path)
		if readErr != nil {
			return Result{Content: readErr.Error(), IsError: true}
		}
		if ok, msg := tc.ReadFiles.RequireReadForEdit(path, info.modTime, string(raw)); !ok {
			return Result{Content: msg, IsError: true}
		}
	}
	content, _ := input["content"].(string)
	if err := writeFile(tc, path, []byte(content)); err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if info, err := statPath(tc, path); err == nil {
		tc.ReadFiles.RememberWrite(path, info.modTime, content)
	}
	return Result{Content: "Wrote " + path}
}

type editTool struct{}

func (editTool) Name() string { return "Edit" }
func (editTool) Description() string {
	return "Replace an exact string inside a file. old_string matches byte for byte and appears exactly once; set replace_all to true when every occurrence changes. " +
		"Read the file first, and re-read it when the file changed since the last Read."
}
func (editTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"file_path":  map[string]any{"type": "string", "description": "Path to the file, absolute or relative to the session working directory; .autoai/skills/... pins to this assistant's .autoai/bots/{botId}/skills/"},
		"old_string": map[string]any{"type": "string", "description": "Existing text to replace, copied exactly from the file including indentation"},
		"new_string": map[string]any{"type": "string", "description": "Replacement text; empty string deletes the matched text"},
		"replace_all": map[string]any{
			"type":        "boolean",
			"description": "Replace every occurrence instead of requiring a unique match (default false)",
		},
	}, []string{"file_path", "old_string", "new_string"})
}
func (editTool) ConcurrencySafe() bool { return false }
func (editTool) ReadOnly() bool        { return false }

func (editTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	root, fail := requireCWD(tc)
	if fail.IsError {
		return fail
	}
	path, err := resolvePath(root, stringInput(input, "file_path"), botIDFromContext(tc))
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	old := stringInput(input, "old_string")
	newS, _ := input["new_string"].(string)
	if old == "" {
		return Result{Content: "old_string is required", IsError: true}
	}
	raw, err := readFileBytes(tc, path)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	info, err := statPath(tc, path)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	src := string(raw)
	if ok, msg := tc.ReadFiles.RequireReadForEdit(path, info.modTime, src); !ok {
		return Result{Content: msg, IsError: true}
	}
	count := strings.Count(src, old)
	if count == 0 {
		return Result{Content: "old_string not found in file", IsError: true}
	}
	if !boolInput(input, "replace_all") && count != 1 {
		return Result{Content: fmt.Sprintf("old_string found %d times; pass replace_all or provide a unique string", count), IsError: true}
	}
	out := strings.ReplaceAll(src, old, newS)
	if err := writeFile(tc, path, []byte(out)); err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if info, err := statPath(tc, path); err == nil {
		tc.ReadFiles.RememberWrite(path, info.modTime, out)
	}
	return Result{Content: fmt.Sprintf("Updated %s (%d replacement(s))", path, count)}
}

func parentDir(path string) string {
	d := filepath.Dir(path)
	if d == "" {
		return "."
	}
	return d
}

func suggestSimilarFile(tc *Context, path string) string {
	dir := parentDir(path)
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	desk, fail := requireDesktop(tc)
	if fail.IsError {
		return ""
	}
	entries, err := desk.ReadDir(context.Background(), dir, false)
	if err != nil {
		return ""
	}
	lowerStem := strings.ToLower(stem)
	for _, e := range entries {
		if e.IsDir {
			continue
		}
		name := filepath.Base(e.Name)
		if strings.EqualFold(strings.TrimSuffix(name, filepath.Ext(name)), stem) && !strings.EqualFold(name, base) {
			return name
		}
		if lowerStem != "" && strings.Contains(strings.ToLower(name), lowerStem) && !strings.EqualFold(name, base) {
			return name
		}
	}
	return ""
}

