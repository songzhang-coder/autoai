package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/voice"

	"github.com/google/uuid"
)

const (
	replyMaxBytes = 100 * 1024 * 1024

	ReplyKindText  = "text"
	ReplyKindImage = "image"
	ReplyKindVideo = "video"
	ReplyKindAudio = "audio"
	ReplyKindFile  = "file"
	ReplyKindForm  = "form"
)

type replyTool struct{}

func (replyTool) Name() string { return plugins.ReplyTool }
func (replyTool) Description() string {
	return "Send a message to the user on the current channel (text, image, video, audio, file, or an interactive form). " +
		"Assistant text is not delivered automatically—call Reply to speak to the user. " +
		"For media, write the file first then pass path. For type=audio with spoken words and no path, the platform synthesizes speech with the session voice model. " +
		"For form, pass questions: registers 待决策 items and returns at once; answers arrive later as a wake with the user's decisions. " +
		"When type is image/video/file/form (or audio with path), optional text is delivered as a separate caption before the media or form."
}
func (replyTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"type": map[string]any{
			"type":        "string",
			"enum":        []string{ReplyKindText, ReplyKindImage, ReplyKindVideo, ReplyKindAudio, ReplyKindFile, ReplyKindForm},
			"description": "Message kind to deliver to the user",
		},
		"text": map[string]any{
			"type": "string",
			"description": "Required when type=text; when type=audio without path, the spoken words to synthesize; " +
				"for image/video/file/form (or audio with path), delivered as a caption before the media or form",
		},
		"path": map[string]any{
			"type":        "string",
			"description": "Workspace path when type is image/video/audio/file; optional for audio when text is set (TTS)",
		},
		"title": map[string]any{"type": "string", "description": "Optional display title"},
		"questions": map[string]any{
			"type":        "array",
			"description": "Required when type=form; each question becomes a 待决策 item (question→title, options→options)",
			"items":       map[string]any{"type": "object"},
		},
	}, []string{"type"})
}
func (replyTool) ConcurrencySafe() bool { return false }
func (replyTool) ReadOnly() bool        { return false }

func (replyTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	kind := strings.ToLower(strings.TrimSpace(stringInput(input, "type")))
	if kind == "" {
		return Result{Content: "type is required", IsError: true}
	}
	title := strings.TrimSpace(stringInput(input, "title"))
	switch kind {
	case ReplyKindText:
		text := strings.TrimSpace(stringInput(input, "text"))
		if text == "" {
			return Result{Content: "text is required when type=text", IsError: true}
		}
		if tc != nil && tc.TakeTextReply != nil && !tc.TakeTextReply() {
			return Result{Content: "this turn already sent its Reply; Emit session.sleep"}
		}
		data := map[string]any{"kind": ReplyKindText, "text": text}
		if title != "" {
			data["title"] = title
		}
		return pushChannelReply(tc, data)
	case ReplyKindAudio:
		path := strings.TrimSpace(stringInput(input, "path"))
		spoken := strings.TrimSpace(stringInput(input, "text"))
		if path == "" {
			media, fail := synthesizeReplyAudio(ctx, tc, spoken, title)
			if fail.IsError {
				return fail
			}
			// text 已作合成口播，不再当 caption 另发一条。
			return pushChannelReply(tc, media)
		}
		media, fail := resolveReplyMedia(tc, path, title, kind)
		if fail.IsError {
			return fail
		}
		return pushCaptionThen(tc, spoken, media)
	case ReplyKindImage, ReplyKindVideo, ReplyKindFile:
		media, fail := resolveReplyMedia(tc, stringInput(input, "path"), title, kind)
		if fail.IsError {
			return fail
		}
		return pushCaptionThen(tc, stringInput(input, "text"), media)
	case ReplyKindForm:
		return replyForm(ctx, input, tc, title)
	default:
		return Result{Content: "type must be text, image, video, audio, file, or form", IsError: true}
	}
}

func pushChannelReply(tc *Context, data map[string]any) Result {
	if tc == nil || tc.EmitChannelReply == nil {
		return Result{Content: "channel reply is not configured for this session", IsError: true}
	}
	tc.EmitChannelReply(data)
	raw, err := json.Marshal(data)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	return Result{Content: string(raw)}
}

// pushCaptionThen：image/video/audio/file/form 同条里的 text 先单独送达，再发主体。
func pushCaptionThen(tc *Context, caption string, body map[string]any) Result {
	caption = strings.TrimSpace(caption)
	if caption != "" {
		if res := pushChannelReply(tc, map[string]any{"kind": ReplyKindText, "text": caption}); res.IsError {
			return res
		}
	}
	return pushChannelReply(tc, body)
}

// synthesizeReplyAudio：type=audio 且无 path 时，用会话 LLM_*（Realtime）合成到工作区再出站。
func synthesizeReplyAudio(ctx context.Context, tc *Context, text, title string) (map[string]any, Result) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, Result{Content: "text is required when type=audio without path", IsError: true}
	}
	cfg, err := voice.ConfigFromEnv(tc.Env)
	if err != nil {
		return nil, Result{Content: err.Error(), IsError: true}
	}
	speech, err := voice.Synthesize(ctx, cfg, text)
	if err != nil {
		return nil, Result{Content: "voice synthesize: " + err.Error(), IsError: true}
	}
	cwd := sessionCWD(tc)
	if cwd == "" {
		return nil, Result{Content: "session cwd is required to write synthesized audio", IsError: true}
	}
	ext := speech.Ext
	if ext == "" {
		ext = ".wav"
	}
	rel := filepath.ToSlash(filepath.Join(".autoai", "voice", fmt.Sprintf("reply-%s%s", uuid.NewString(), ext)))
	abs := filepath.Join(cwd, filepath.FromSlash(rel))
	if err := writeFile(tc, abs, speech.Audio); err != nil {
		return nil, Result{Content: err.Error(), IsError: true}
	}
	info, err := statPath(tc, abs)
	if err != nil {
		return nil, Result{Content: err.Error(), IsError: true}
	}
	name := filepath.Base(abs)
	mime := speech.MIME
	if mime == "" {
		mime = replyMime(name, ReplyKindAudio)
	}
	out := map[string]any{
		"kind":    ReplyKindAudio,
		"path":    rel,
		"absPath": filepath.ToSlash(abs),
		"name":    name,
		"size":    info.size,
		"mime":    mime,
		"text":    text,
		"ttsAt":   time.Now().UTC().Format(time.RFC3339),
	}
	if title != "" {
		out["title"] = title
	} else {
		out["title"] = name
	}
	return out, Result{}
}

// ResolveReplyMedia 把工作区文件解析成出站附件字段。唤醒出站与通道 Reply 共用这一份。
func ResolveReplyMedia(tc *Context, rawPath, title, kind string) (map[string]any, Result) {
	return resolveReplyMedia(tc, rawPath, title, kind)
}

func resolveReplyMedia(tc *Context, rawPath, title, kind string) (map[string]any, Result) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return nil, Result{Content: "path is required when type=" + kind, IsError: true}
	}
	abs, fail := resolveReadPath(tc, rawPath)
	if fail.IsError {
		return nil, fail
	}
	info, err := statPath(tc, abs)
	if err != nil {
		return nil, Result{Content: err.Error(), IsError: true}
	}
	if info.isDir {
		return nil, Result{Content: abs + " is a directory", IsError: true}
	}
	if info.size <= 0 {
		return nil, Result{Content: "file is empty: " + abs, IsError: true}
	}
	if info.size > replyMaxBytes {
		return nil, Result{Content: "file exceeds 100MB limit: " + abs, IsError: true}
	}
	name := filepath.Base(abs)
	rel := abs
	if cwd := sessionCWD(tc); cwd != "" {
		if r, err := filepath.Rel(cwd, abs); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			rel = filepath.ToSlash(r)
		}
	}
	mime := replyMime(name, kind)
	out := map[string]any{
		"kind":    kind,
		"path":    filepath.ToSlash(rel),
		"absPath": filepath.ToSlash(abs),
		"name":    name,
		"size":    info.size,
		"mime":    mime,
	}
	if title != "" {
		out["title"] = title
	} else {
		out["title"] = name
	}
	return out, Result{}
}

func replyMime(name, kind string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".mkv":
		return "video/x-matroska"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	}
	switch kind {
	case ReplyKindImage:
		return "image/png"
	case ReplyKindVideo:
		return "video/mp4"
	case ReplyKindAudio:
		return "audio/mpeg"
	default:
		return "application/octet-stream"
	}
}

func replyForm(ctx context.Context, input map[string]any, tc *Context, title string) Result {
	questions, _ := input["questions"].([]any)
	if len(questions) == 0 {
		return Result{Content: "questions is required when type=form", IsError: true}
	}
	// 先推可选正文，再登记表单（RegisterForm 内推 channel.reply）。
	if caption := stringInput(input, "text"); caption != "" {
		if tc == nil || tc.EmitChannelReply == nil {
			return Result{Content: "channel reply is not configured for this session", IsError: true}
		}
		tc.EmitChannelReply(map[string]any{"kind": ReplyKindText, "text": caption})
	}
	result, err := RegisterForm(ctx, tc, title, questions)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	return Result{Content: string(raw)}
}

// questionsToDecideItems：Reply form 的 questions → decide.add items（question→title）。
func questionsToDecideItems(questions []any) []map[string]any {
	out := make([]map[string]any, 0, len(questions))
	for _, raw := range questions {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		title := strings.TrimSpace(stringInput(row, "question"))
		if title == "" {
			title = strings.TrimSpace(stringInput(row, "title"))
		}
		if title == "" {
			continue
		}
		item := map[string]any{"title": title}
		detail := strings.TrimSpace(stringInput(row, "detail"))
		if detail == "" {
			detail = strings.TrimSpace(stringInput(row, "header"))
		}
		if detail == "" {
			detail = strings.TrimSpace(stringInput(row, "description"))
		}
		if detail != "" {
			item["detail"] = detail
		}
		if opts, ok := row["options"]; ok {
			item["options"] = opts
		}
		if rec := strings.TrimSpace(stringInput(row, "recommend")); rec != "" {
			item["recommend"] = rec
		}
		out = append(out, item)
	}
	return out
}

func replyFormItems(result map[string]any) []any {
	form, _ := result["form"].(map[string]any)
	if form == nil {
		return nil
	}
	items, _ := form["items"].([]any)
	return items
}

// replyQuestionsFromItems：给会话内表单 UI 用；优先用已登记事项（带 id），否则回落原 questions。
func replyQuestionsFromItems(formItems []any, fallback []any) []any {
	if len(formItems) == 0 {
		return fallback
	}
	out := make([]any, 0, len(formItems))
	for _, raw := range formItems {
		it, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		q := map[string]any{
			"question": strings.TrimSpace(stringInput(it, "title")),
			"itemId":   strings.TrimSpace(stringInput(it, "id")),
		}
		if d := strings.TrimSpace(stringInput(it, "detail")); d != "" {
			q["header"] = d
		}
		if opts, ok := it["options"]; ok {
			q["options"] = opts
		}
		out = append(out, q)
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
