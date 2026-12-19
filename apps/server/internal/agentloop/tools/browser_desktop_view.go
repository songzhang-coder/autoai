package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
)

// 浏览器观测/截图的载荷整理（从 browser_desktop.go 拆出，行为不变）。

type browserObs struct {
	text    string
	url     string
	refsOut []map[string]any
}

// observe 收集顶层页面与可见 iframe 的可交互节点；iframe 节点仅保留当前确实显示在其中心点的。
func (s *browserSess) observe(ctx context.Context) (browserObs, error) {
	view, err := s.layout(ctx)
	if err != nil {
		return browserObs{}, err
	}
	s.view = view
	scopes, err := s.frameScopes(ctx)
	if err != nil {
		return browserObs{}, err
	}
	refs := map[string]browserRef{}
	lines := make([]string, 0, 40)
	outRefs := make([]map[string]any, 0, 40)
	for i, sc := range scopes {
		if len(refs) >= browserMaxRefs {
			break
		}
		tree, err := s.call(ctx, sc.session, "Accessibility.getFullAXTree", map[string]any{"frameId": sc.frameID})
		if err != nil {
			if i == 0 {
				return browserObs{}, err
			}
			continue
		}
		nodes, _ := tree["nodes"].([]any)
		for _, raw := range nodes {
			if len(refs) >= browserMaxRefs {
				break
			}
			node, _ := raw.(map[string]any)
			if node == nil {
				continue
			}
			role := strings.ToLower(axValue(node["role"]))
			if _, ok := browserInteractive[role]; !ok {
				continue
			}
			var row browserRef
			if id, ok := node["backendDOMNodeId"].(float64); ok {
				row, _ = s.nodeBox(ctx, sc.session, int(id))
				row.BackendNodeID = int(id)
			}
			if row.HasBox {
				row.X += sc.offX
				row.Y += sc.offY
			}
			if i > 0 && !(row.HasBox && s.visible(ctx, sc, view, row.X+row.W/2, row.Y+row.H/2)) {
				continue
			}
			row.Session, row.FrameID, row.Subframe = sc.session, sc.frameID, sc.subframe
			ref := fmt.Sprintf("e%d", len(refs)+1)
			refs[ref] = row
			name := strings.TrimSpace(axValue(node["name"]))
			value := strings.TrimSpace(axValue(node["value"]))
			bits := []string{fmt.Sprintf("[%s]", ref), role}
			if name != "" {
				bits = append(bits, fmt.Sprintf("%q", truncateRunes(strings.ReplaceAll(name, "\n", " "), 80)))
			}
			if value != "" {
				bits = append(bits, "value="+truncateRunes(value, 60))
			}
			entry := map[string]any{"ref": ref, "role": role, "name": name}
			if value != "" {
				entry["value"] = value
			}
			if sc.label != "" {
				bits = append(bits, fmt.Sprintf("frame=%q", truncateRunes(sc.label, 60)))
				entry["frame"] = sc.label
			}
			lines = append(lines, strings.Join(bits, " "))
			outRefs = append(outRefs, entry)
		}
	}
	s.refs = refs
	urlRes, _ := s.send(ctx, "Runtime.evaluate", map[string]any{"expression": "location.href", "returnByValue": true})
	url := s.lastURL
	if result, _ := urlRes["result"].(map[string]any); result != nil {
		if v := stringFromAny(result["value"]); v != "" {
			url = v
		}
	}
	s.lastURL = url
	text := strings.Join(lines, "\n")
	if text == "" {
		text = "(no interactive nodes)"
	}
	return browserObs{text: text, url: url, refsOut: outRefs}, nil
}

func axValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		return stringFromAny(t["value"])
	default:
		return stringFromAny(v)
	}
}

type browserShot struct {
	mime          string
	base64        string
	width, height int
}

// screenshot 截取当前可视视口，长边缩到 browserShotMaxEdge；记录缩放比供坐标点击换算。
// 截图本身保持 scale 1：Chromium 按非 1 的 clip.scale 截图后，紧随的一次点击投不进跨进程 iframe。
func (s *browserSess) screenshot(ctx context.Context) (browserShot, error) {
	v := s.view
	raw, err := s.send(ctx, "Page.captureScreenshot", map[string]any{
		"format": "png",
		"clip":   map[string]any{"x": v.x, "y": v.y, "width": v.w, "height": v.h, "scale": 1},
	})
	if err != nil {
		return browserShot{}, err
	}
	data, err := base64.StdEncoding.DecodeString(stringFromAny(raw["data"]))
	if err != nil {
		return browserShot{}, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return browserShot{}, err
	}
	scale := math.Min(1, browserShotMaxEdge/math.Max(v.w, v.h))
	w, h := int(math.Round(v.w*scale)), int(math.Round(v.h*scale))
	var out bytes.Buffer
	if err := jpeg.Encode(&out, browserShrink(img, w, h), &jpeg.Options{Quality: 60}); err != nil {
		return browserShot{}, err
	}
	s.shotScale = float64(w) / v.w
	return browserShot{
		mime:   "image/jpeg",
		base64: base64.StdEncoding.EncodeToString(out.Bytes()),
		width:  w,
		height: h,
	}, nil
}

// browserShrink 按面积平均把图缩放到 w×h（尺寸相同则原样返回）。
func browserShrink(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw == w && sh == h {
		return src
	}
	rgba := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, max((y+1)*sh/h, y*sh/h+1)
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, max((x+1)*sw/w, x*sw/w+1)
			var r, g, bl, a, n uint32
			for yy := y0; yy < y1 && yy < sh; yy++ {
				row := rgba.Pix[yy*rgba.Stride:]
				for xx := x0; xx < x1 && xx < sw; xx++ {
					p := row[xx*4 : xx*4+4]
					r, g, bl, a = r+uint32(p[0]), g+uint32(p[1]), bl+uint32(p[2]), a+uint32(p[3])
					n++
				}
			}
			d := dst.Pix[y*dst.Stride+x*4:]
			d[0], d[1], d[2], d[3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return dst
}

// eval 执行一段 JS 表达式，返回 JSON 化的结果；带 ref 时在该节点所在 frame 执行。
