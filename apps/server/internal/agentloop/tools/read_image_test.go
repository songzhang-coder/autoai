package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestPNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 80, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadImageReturnsVisionAttachment(t *testing.T) {
	dir := t.TempDir()
	tc := worktreeContext(dir)
	path := filepath.Join(dir, "shot.png")
	writeTestPNG(t, path, 80, 40)

	res := readTool{}.Call(context.Background(), map[string]any{"file_path": "shot.png"}, tc)
	if res.IsError {
		t.Fatal(res.Content)
	}
	if len(res.Images) != 1 || res.Images[0].MIME != "image/jpeg" || res.Images[0].Base64 == "" {
		t.Fatalf("want one jpeg vision blob, got %+v content=%q", res.Images, res.Content)
	}
	if !strings.Contains(res.Content, "vision") || strings.Contains(res.Content, "PNG\r") {
		t.Fatalf("caption should describe vision attach, not dump bytes: %q", res.Content)
	}
	raw, err := base64.StdEncoding.DecodeString(res.Images[0].Base64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("vision blob must be jpeg: %v", err)
	}

	again := readTool{}.Call(context.Background(), map[string]any{"file_path": "shot.png"}, tc)
	if again.Content != FileUnchangedStub {
		t.Fatalf("second image read should stub, got %q", again.Content)
	}
}

func TestReadExtensionlessPNGByMagic(t *testing.T) {
	dir := t.TempDir()
	tc := worktreeContext(dir)
	// 与现场一致：截图落盘常无扩展名，且大于文本 256KB 上限。
	path := filepath.Join(dir, "3327c062ab417e37a03e3395")
	img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	for y := 0; y < 900; y++ {
		for x := 0; x < 1200; x++ {
			// 高频噪声，JPEG 高质量下稳过文本体积上限。
			v := uint8((x*37 + y*91) ^ (x * y))
			img.Set(x, y, color.RGBA{R: v, G: uint8(x), B: uint8(y), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= maxReadFileBytes {
		t.Fatalf("fixture must exceed text limit, size=%d", info.Size())
	}
	if info.Size() > maxReadImageBytes {
		t.Fatalf("fixture must fit image limit, size=%d", info.Size())
	}

	res := readTool{}.Call(context.Background(), map[string]any{"file_path": "3327c062ab417e37a03e3395"}, tc)
	if res.IsError {
		t.Fatal(res.Content)
	}
	if len(res.Images) != 1 || res.Images[0].Base64 == "" {
		t.Fatalf("extensionless image must attach vision image, got content=%q images=%v", res.Content, res.Images)
	}
}

func TestReadImageTooLarge(t *testing.T) {
	dir := t.TempDir()
	tc := worktreeContext(dir)
	path := filepath.Join(dir, "huge.jpg")
	// 不必是合法 JPEG：按扩展名走图路径后，体积先于解码检查。
	if err := os.WriteFile(path, bytes.Repeat([]byte{0xff, 0xd8, 0xff}, (maxReadImageBytes/3)+8), 0o644); err != nil {
		t.Fatal(err)
	}
	res := readTool{}.Call(context.Background(), map[string]any{"file_path": "huge.jpg"}, tc)
	if !res.IsError || !strings.Contains(res.Content, "exceeds maximum allowed size") {
		t.Fatalf("large image=%q", res.Content)
	}
}

func TestLooksLikeImageBytes(t *testing.T) {
	if !looksLikeImageBytes([]byte("\x89PNG\r\n\x1a\nxxxx")) {
		t.Fatal("png magic")
	}
	if !looksLikeImageBytes([]byte{0xff, 0xd8, 0xff, 0xe0}) {
		t.Fatal("jpeg magic")
	}
	if looksLikeImageBytes([]byte("hello")) {
		t.Fatal("text must not look like image")
	}
}
