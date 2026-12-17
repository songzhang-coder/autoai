package agentloop

import (
	"context"
	"encoding/base64"
	"log/slog"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	workspaceAtQuoted = regexp.MustCompile(`@"workspace/([^"]+)"`)
	workspaceAtPlain  = regexp.MustCompile(`@workspace/([^\s]+)`)
)

const maxUserImageBytes = 2 << 20 // 2MB

// mergeUserImages 合并 WS 直传图与 @workspace 提及的工作区图片（去重）。
func (s *Session) mergeUserImages(ctx context.Context, text string, direct []ImageBlob) []ImageBlob {
	out := make([]ImageBlob, 0, len(direct)+4)
	seen := map[string]struct{}{}
	add := func(img ImageBlob) {
		if strings.TrimSpace(img.Base64) == "" {
			return
		}
		key := img.MIME + ":" + img.Base64[:min(32, len(img.Base64))]
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, img)
	}
	for _, img := range direct {
		add(img)
	}
	for _, rel := range workspaceImageMentions(text) {
		if img, ok := s.loadWorkspaceImage(ctx, rel); ok {
			add(img)
		}
	}
	return out
}

func workspaceImageMentions(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(rel string) {
		rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" || !isImageRelPath(rel) {
			return
		}
		if _, ok := seen[rel]; ok {
			return
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}
	for _, m := range workspaceAtQuoted.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	for _, m := range workspaceAtPlain.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	return out
}

func isImageRelPath(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

func (s *Session) loadWorkspaceImage(ctx context.Context, rel string) (ImageBlob, bool) {
	if s == nil || s.desktop == nil {
		slog.Warn("load workspace image skipped", "rel", rel, "reason", "no desktop")
		return ImageBlob{}, false
	}
	cfg := s.config()
	rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	rel = strings.TrimPrefix(rel, "/")
	candidates := workspaceImageReadPaths(cfg.cwd, rel)
	var (
		data []byte
		size int64
		err  error
		used string
	)
	for _, candidate := range candidates {
		raw, st, readErr := s.desktop.Read(ctx, candidate)
		err = readErr
		if readErr == nil && len(raw) > 0 {
			data = raw
			size = st.Size
			used = candidate
			break
		}
	}
	if len(data) == 0 {
		slog.Warn("load workspace image failed",
			"sessionId", s.sessionID,
			"rel", rel,
			"cwd", cfg.cwd,
			"tried", candidates,
			"err", err,
			"bytes", 0,
		)
		return ImageBlob{}, false
	}
	if size > maxUserImageBytes || int64(len(data)) > maxUserImageBytes {
		slog.Warn("load workspace image too large",
			"sessionId", s.sessionID,
			"rel", rel,
			"full", used,
			"size", size,
			"bytes", len(data),
		)
		return ImageBlob{}, false
	}
	mime := mimeFromImagePath(rel, data)
	return ImageBlob{MIME: mime, Base64: base64.StdEncoding.EncodeToString(data)}, true
}

// workspaceImageReadPaths：@workspace 路径优先按工作区根相对读；再回退 CWD 拼接（旧粘贴只回了文件名）。
func workspaceImageReadPaths(cwd, rel string) []string {
	rel = strings.TrimSpace(rel)
	if rel == "" || rel == "." {
		return nil
	}
	out := []string{rel}
	cwd = strings.TrimSpace(strings.TrimPrefix(filepath.ToSlash(cwd), "./"))
	if cwd == "" || cwd == "." {
		return out
	}
	joined := filepath.ToSlash(path.Join(cwd, rel))
	if joined != rel {
		out = append(out, joined)
	}
	return out
}

func mimeFromImagePath(rel string, data []byte) string {
	switch strings.ToLower(path.Ext(rel)) {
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
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg"
	}
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		return "image/png"
	}
	return "image/png"
}
