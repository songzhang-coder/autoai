package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// 对接真实 Chromium：AUTOAI_CDP_TEST_PORT=9222 go test -run TestBrowserFramesLive ./internal/agentloop/tools/
const browserFramesInner = `<!doctype html><body style="margin:0;padding:20px">
<button id="b" onclick="this.textContent='clicked'">InnerBtn</button>
<button id="c" onclick="this.textContent='clicked2'">Second</button></body>`

func browserFramesOuter(crossOrigin string) string {
	pair := func(title, src string) string {
		frame := `<iframe title="%s" src="%s" style="position:absolute;inset:0;width:400px;height:180px;border:0;%s"></iframe>`
		return `<div style="position:relative;width:400px;height:180px;margin:10px 0 0 100px">` +
			fmt.Sprintf(frame, title, src, "") +
			fmt.Sprintf(frame, title+"Hidden", src, "opacity:0;z-index:-1") + `</div>`
	}
	return `<!doctype html><body style="margin:0"><button>TopBtn</button>` +
		pair("Cross", crossOrigin+"/inner") + pair("Same", "/inner") + `</body>`
}

func browserFramesServer(t *testing.T, handler http.HandlerFunc) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(handler)
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestBrowserShrinkAveragesArea(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			v := uint8(0)
			if x >= 2 {
				v = 200
			}
			src.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	out := browserShrink(src, 2, 1)
	if b := out.Bounds(); b.Dx() != 2 || b.Dy() != 1 {
		t.Fatalf("size %v", b)
	}
	if got := color.RGBAModel.Convert(out.At(0, 0)).(color.RGBA); got.R != 0 {
		t.Fatalf("left %v", got)
	}
	if got := color.RGBAModel.Convert(out.At(1, 0)).(color.RGBA); got.R != 200 || got.A != 255 {
		t.Fatalf("right %v", got)
	}
	if browserShrink(src, 4, 2) != image.Image(src) {
		t.Fatal("same size should return the source image")
	}
}

func TestBrowserFramesLive(t *testing.T) {
	port := os.Getenv("AUTOAI_CDP_TEST_PORT")
	if port == "" {
		t.Skip("AUTOAI_CDP_TEST_PORT selects a local Chromium debugging port")
	}
	html := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(body))
		}
	}
	cross := strings.Replace(browserFramesServer(t, html(browserFramesInner)), "127.0.0.1", "localhost", 1)
	outer := browserFramesServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/inner" {
			html(browserFramesInner)(w, r)
			return
		}
		html(browserFramesOuter(cross))(w, r)
	})

	base := "http://127.0.0.1:" + port
	req, _ := http.NewRequest(http.MethodPut, base+"/json/new?"+outer+"/", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var page cdpPage
	if err := json.NewDecoder(res.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	t.Cleanup(func() {
		if r, err := http.Get(base + "/json/close/" + page.ID); err == nil {
			r.Body.Close()
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, _, err := (&websocket.Dialer{}).DialContext(ctx, page.WebSocketDebuggerURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := browserAttach(ctx, conn, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()

	find := func(obs browserObs, name, frame string) []string {
		var out []string
		for _, r := range obs.refsOut {
			if r["name"] == name && stringFromAny(r["frame"]) == frame {
				out = append(out, stringFromAny(r["ref"]))
			}
		}
		return out
	}
	var obs browserObs
	for deadline := time.Now().Add(15 * time.Second); ; {
		obs, err = s.observe(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(find(obs, "InnerBtn", "Cross")) > 0 && len(find(obs, "InnerBtn", "Same")) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("iframe refs missing:\n%s", obs.text)
		}
		time.Sleep(300 * time.Millisecond)
	}
	for _, hidden := range []string{"CrossHidden", "SameHidden"} {
		if refs := find(obs, "InnerBtn", hidden); len(refs) != 0 {
			t.Fatalf("covered frame %s listed:\n%s", hidden, obs.text)
		}
	}
	if len(find(obs, "TopBtn", "")) != 1 {
		t.Fatalf("top page ref missing:\n%s", obs.text)
	}

	evalText := func(ref, id string) string {
		r := s.eval(ctx, fmt.Sprintf("document.getElementById(%q).textContent", id), ref)
		if r.IsError {
			t.Fatalf("eval in %s: %s", ref, r.Content)
		}
		var v struct{ Value string }
		_ = json.Unmarshal([]byte(r.Content), &v)
		return v.Value
	}
	for _, frame := range []string{"Cross", "Same"} {
		ref := find(obs, "InnerBtn", frame)[0]
		if err := s.doAct(ctx, map[string]any{"action": "click", "ref": ref}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		if got := evalText(ref, "b"); got != "clicked" {
			t.Fatalf("%s ref click: button text %q", frame, got)
		}

		if obs, err = s.observe(ctx); err != nil {
			t.Fatal(err)
		}
		second := s.refs[find(obs, "Second", frame)[0]]
		shot, err := s.screenshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if shot.width <= 0 || shot.width > int(browserShotMaxEdge) {
			t.Fatalf("screenshot width %d", shot.width)
		}
		x, y := (second.X+second.W/2)*s.shotScale, (second.Y+second.H/2)*s.shotScale
		if err := s.doAct(ctx, map[string]any{"action": "click", "x": x, "y": y}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		if got := evalText(ref, "c"); got != "clicked2" {
			t.Fatalf("%s screenshot click: button text %q", frame, got)
		}
	}
}
