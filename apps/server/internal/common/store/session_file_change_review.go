package store

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// 单文件 diff 超过此字节则只回摘要，避免变更页一次拉爆。
const sessionFileDiffLimit = 200_000

// SessionFileChangeFile 变更页一行：路径 + 统一 diff 文本。
type SessionFileChangeFile struct {
	Path       string `json:"path"`
	OpenPath   string `json:"open"`
	Code       string `json:"code"` // A / M / D
	Additions  int    `json:"additions"`
	Deletions  int    `json:"deletions"`
	Diff       string `json:"diff"`
	Truncated  bool   `json:"truncated,omitempty"`
	Binary     bool   `json:"binary,omitempty"`
}

// SessionFileChangeReview 会话文件变更详情（供变更页内联展示）。
type SessionFileChangeReview struct {
	Files     []SessionFileChangeFile `json:"files"`
	Additions int                     `json:"additions"`
	Deletions int                     `json:"deletions"`
}

// ListSessionFileChangeReview 从 session_events 还原每个文件的增删内容。
func (s *Store) ListSessionFileChangeReview(ctx context.Context, ownerUserID, sessionID string) (SessionFileChangeReview, error) {
	out := SessionFileChangeReview{Files: []SessionFileChangeFile{}}
	ownerUserID = strings.TrimSpace(ownerUserID)
	sessionID = strings.TrimSpace(sessionID)
	if s == nil || ownerUserID == "" || sessionID == "" {
		return out, nil
	}

	eventRows, err := s.query(ctx, `SELECT payload_json FROM session_events
		WHERE session_id = $1 AND event_type = 'item.completed'
		ORDER BY created_at ASC, id ASC`, sessionID)
	if err != nil {
		return out, err
	}
	defer eventRows.Close()

	order := []string{}
	byPath := map[string]*sessionFileDiffAccum{}
	for eventRows.Next() {
		var raw []byte
		if err := eventRows.Scan(&raw); err != nil {
			return out, err
		}
		for _, hit := range extractEditContentsFromPayload(raw) {
			path := strings.TrimSpace(hit.Path)
			if path == "" {
				continue
			}
			acc, ok := byPath[path]
			if !ok {
				acc = &sessionFileDiffAccum{Path: path, Code: hit.Code}
				byPath[path] = acc
				order = append(order, path)
			}
			if hit.Code != "" {
				acc.Code = hit.Code
			}
			hunk := buildTextReplaceDiff(path, hit.OldText, hit.NewText)
			if hunk == "" {
				continue
			}
			acc.DiffParts = append(acc.DiffParts, hunk)
			acc.Additions += hit.Additions
			acc.Deletions += hit.Deletions
		}
	}
	if err := eventRows.Err(); err != nil {
		return out, err
	}

	// 无事件正文时，至少把落盘路径列出来，便于空 diff 占位。
	if len(order) == 0 {
		stats, err := s.GetSessionWorkStats(ctx, ownerUserID, sessionID)
		if err != nil {
			return out, err
		}
		for _, path := range stats.Paths {
			path = strings.TrimSpace(path)
			if path == "" {
				continue
			}
			order = append(order, path)
			byPath[path] = &sessionFileDiffAccum{Path: path, Code: "M"}
		}
		out.Additions = stats.Additions
		out.Deletions = stats.Deletions
	}

	budget := sessionFileDiffLimit * 4
	files := make([]SessionFileChangeFile, 0, len(order))
	totalAdd, totalDel := 0, 0
	for _, path := range order {
		acc := byPath[path]
		if acc == nil {
			continue
		}
		diff := strings.Join(acc.DiffParts, "")
		truncated := false
		if len(diff) > sessionFileDiffLimit || len(diff) > budget {
			truncated = true
			diff = ""
		} else {
			budget -= len(diff)
		}
		code := strings.TrimSpace(acc.Code)
		if code == "" {
			if acc.Deletions > 0 && acc.Additions == 0 {
				code = "D"
			} else if acc.Additions > 0 && acc.Deletions == 0 {
				code = "A"
			} else {
				code = "M"
			}
		}
		files = append(files, SessionFileChangeFile{
			Path:      path,
			OpenPath:  path,
			Code:      code,
			Additions: acc.Additions,
			Deletions: acc.Deletions,
			Diff:      diff,
			Truncated: truncated,
		})
		totalAdd += acc.Additions
		totalDel += acc.Deletions
	}
	if out.Additions == 0 && out.Deletions == 0 {
		out.Additions = totalAdd
		out.Deletions = totalDel
	}
	out.Files = files
	return out, nil
}

type sessionFileDiffAccum struct {
	Path      string
	Code      string
	Additions int
	Deletions int
	DiffParts []string
}

type extractedEditContent struct {
	Path      string
	Code      string
	OldText   string
	NewText   string
	Additions int
	Deletions int
}

func extractEditContentsFromPayload(raw []byte) []extractedEditContent {
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Data == nil {
		return nil
	}
	msg, _ := envelope.Data["message"].(map[string]any)
	if msg == nil {
		return nil
	}
	inner, _ := msg["message"].(map[string]any)
	contentRaw := any(nil)
	if inner != nil {
		contentRaw = inner["content"]
	}
	if contentRaw == nil {
		contentRaw = msg["content"]
	}
	blocks, ok := contentRaw.([]any)
	if !ok {
		return nil
	}
	out := make([]extractedEditContent, 0, 1)
	for _, item := range blocks {
		block, ok := item.(map[string]any)
		if !ok || block == nil {
			continue
		}
		switch strings.TrimSpace(stringFromAny(block["type"])) {
		case "tool_use":
			name := strings.TrimSpace(stringFromAny(block["name"]))
			input, _ := block["input"].(map[string]any)
			if hit, ok := editContentFromTool(name, input); ok {
				out = append(out, hit)
			} else if hit, ok := editContentFromDiffFields(input); ok {
				// ACP 等：工具名不标准，但 input 已带 path + oldText/newText。
				out = append(out, hit)
			}
		case "diff":
			path := strings.TrimSpace(stringFromAny(block["path"]))
			oldText, _ := block["oldText"].(string)
			newText, _ := block["newText"].(string)
			if path == "" && oldText == "" && newText == "" {
				continue
			}
			add, del := countTextLines(newText), countTextLines(oldText)
			code := "M"
			if oldText == "" && newText != "" {
				code = "A"
			} else if newText == "" && oldText != "" {
				code = "D"
			}
			out = append(out, extractedEditContent{
				Path:      path,
				Code:      code,
				OldText:   oldText,
				NewText:   newText,
				Additions: add,
				Deletions: del,
			})
		}
	}
	return out
}

func editContentFromTool(name string, input map[string]any) (extractedEditContent, bool) {
	if input == nil {
		return extractedEditContent{}, false
	}
	path := mutatePathFromInput(name, input)
	switch strings.TrimSpace(name) {
	case "Edit", "StrReplace":
		return editContentFromDiffFields(withPath(input, path))
	case "Write":
		contents := stringFromAny(input["contents"])
		if contents == "" {
			contents = stringFromAny(input["content"])
		}
		if path == "" || contents == "" {
			return extractedEditContent{}, false
		}
		return extractedEditContent{
			Path:      path,
			Code:      "A",
			OldText:   "",
			NewText:   contents,
			Additions: countTextLines(contents),
			Deletions: 0,
		}, true
	case "Delete":
		if path == "" {
			return extractedEditContent{}, false
		}
		return extractedEditContent{
			Path:      path,
			Code:      "D",
			OldText:   "",
			NewText:   "",
			Additions: 0,
			Deletions: 0,
		}, true
	default:
		return extractedEditContent{}, false
	}
}

// editContentFromDiffFields 从 input 的 path + old/new 文本还原一条变更。
func editContentFromDiffFields(input map[string]any) (extractedEditContent, bool) {
	if input == nil {
		return extractedEditContent{}, false
	}
	path := strings.TrimSpace(stringFromAny(input["file_path"]))
	if path == "" {
		path = strings.TrimSpace(stringFromAny(input["path"]))
	}
	oldText := stringFromAny(input["old_string"])
	if oldText == "" {
		oldText = stringFromAny(input["oldText"])
	}
	newText := stringFromAny(input["new_string"])
	if newText == "" {
		newText = stringFromAny(input["newText"])
	}
	if path == "" || (oldText == "" && newText == "") {
		return extractedEditContent{}, false
	}
	code := "M"
	if oldText == "" && newText != "" {
		code = "A"
	} else if newText == "" && oldText != "" {
		code = "D"
	}
	return extractedEditContent{
		Path:      path,
		Code:      code,
		OldText:   oldText,
		NewText:   newText,
		Additions: countTextLines(newText),
		Deletions: countTextLines(oldText),
	}, true
}

func withPath(input map[string]any, path string) map[string]any {
	if path == "" || input == nil {
		return input
	}
	out := map[string]any{}
	for k, v := range input {
		out[k] = v
	}
	if strings.TrimSpace(stringFromAny(out["path"])) == "" && strings.TrimSpace(stringFromAny(out["file_path"])) == "" {
		out["path"] = path
	}
	return out
}

// buildTextReplaceDiff 把 old/new 文本合成 unified diff（无行号上下文）。
func buildTextReplaceDiff(path, oldText, newText string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		path = "file"
	}
	if oldText == "" && newText == "" {
		return ""
	}
	oldLines := splitDiffLines(oldText)
	newLines := splitDiffLines(newText)
	var b strings.Builder
	b.WriteString("diff --git a/")
	b.WriteString(path)
	b.WriteString(" b/")
	b.WriteString(path)
	b.WriteByte('\n')
	if oldText == "" {
		b.WriteString("new file mode 100644\n")
		b.WriteString("--- /dev/null\n")
		b.WriteString("+++ b/")
		b.WriteString(path)
		b.WriteByte('\n')
	} else if newText == "" {
		b.WriteString("deleted file mode 100644\n")
		b.WriteString("--- a/")
		b.WriteString(path)
		b.WriteByte('\n')
		b.WriteString("+++ /dev/null\n")
	} else {
		b.WriteString("--- a/")
		b.WriteString(path)
		b.WriteByte('\n')
		b.WriteString("+++ b/")
		b.WriteString(path)
		b.WriteByte('\n')
	}
	b.WriteString("@@ -1,")
	b.WriteString(strconv.Itoa(maxInt(len(oldLines), 0)))
	b.WriteString(" +1,")
	b.WriteString(strconv.Itoa(maxInt(len(newLines), 0)))
	b.WriteString(" @@\n")
	for _, line := range oldLines {
		b.WriteByte('-')
		b.WriteString(line)
		b.WriteByte('\n')
	}
	for _, line := range newLines {
		b.WriteByte('+')
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") && len(parts) > 0 {
		parts = parts[:len(parts)-1]
	}
	return parts
}
