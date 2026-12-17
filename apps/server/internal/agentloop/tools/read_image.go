package tools

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"path/filepath"
	"strings"
)

// readImageResult 把本地图片缩成 vision 可看的 JPEG，挂在 Result.Images 上。
func readImageResult(path string, raw []byte) Result {
	if len(raw) == 0 {
		return Result{Content: "File is empty", IsError: true}
	}
	if int64(len(raw)) > maxReadImageBytes {
		return Result{
			Content: fmt.Sprintf(
				"Image file (%d bytes) exceeds maximum allowed size (%d). Shrink it first (e.g. thumbnail to ≤1400px, JPEG quality ~60), then Read again.",
				len(raw), maxReadImageBytes,
			),
			IsError: true,
		}
	}
	img, format, err := decodeImageBytes(raw)
	if err != nil {
		return Result{Content: fmt.Sprintf("Could not decode image %s: %v", path, err), IsError: true}
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw < 1 || sh < 1 {
		return Result{Content: "Image has empty dimensions", IsError: true}
	}
	scale := math.Min(1, readImageMaxEdge/math.Max(float64(sw), float64(sh)))
	w, h := int(math.Round(float64(sw)*scale)), int(math.Round(float64(sh)*scale))
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, browserShrink(img, w, h), &jpeg.Options{Quality: readImageJPEGQuality}); err != nil {
		return Result{Content: fmt.Sprintf("Could not encode image for vision: %v", err), IsError: true}
	}
	mime := "image/jpeg"
	caption := fmt.Sprintf(
		"Image %s (%s %dx%d → vision %dx%d jpeg %d bytes). The picture is attached for you to see.",
		path, format, sw, sh, w, h, out.Len(),
	)
	return Result{
		Content: caption,
		Images:  []ImageBlob{{MIME: mime, Base64: base64.StdEncoding.EncodeToString(out.Bytes())}},
	}
}

func decodeImageBytes(raw []byte) (image.Image, string, error) {
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err == nil {
		return img, format, nil
	}
	// 标准库 Decode 依赖 init 注册；显式回落保证 png/jpeg/gif 可用。
	if i, e := png.Decode(bytes.NewReader(raw)); e == nil {
		return i, "png", nil
	}
	if i, e := jpeg.Decode(bytes.NewReader(raw)); e == nil {
		return i, "jpeg", nil
	}
	if i, e := gif.Decode(bytes.NewReader(raw)); e == nil {
		return i, "gif", nil
	}
	return nil, "", err
}

func isImageFilePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

func looksLikeImageBytes(raw []byte) bool {
	if len(raw) >= 8 && string(raw[:8]) == "\x89PNG\r\n\x1a\n" {
		return true
	}
	if len(raw) >= 3 && raw[0] == 0xff && raw[1] == 0xd8 && raw[2] == 0xff {
		return true
	}
	if len(raw) >= 6 {
		sig := string(raw[:6])
		if sig == "GIF87a" || sig == "GIF89a" {
			return true
		}
	}
	if len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP" {
		return true
	}
	if len(raw) >= 2 && raw[0] == 'B' && raw[1] == 'M' {
		return true
	}
	return false
}

func imageSizeLimitError(size int64) Result {
	return Result{
		Content: fmt.Sprintf(
			"Image file (%d bytes) exceeds maximum allowed size (%d). Shrink it first (e.g. thumbnail to ≤1400px, JPEG quality ~60), then Read again.",
			size, maxReadImageBytes,
		),
		IsError: true,
	}
}
