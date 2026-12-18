package auth

import (
	"encoding/json"
	"net/http"
	"strings"
)

// DesktopAppReturnURL 是桌面端注册的自定义协议，浏览器授权完成后用来把 App 唤到前台。
const DesktopAppReturnURL = "autoai://auth/complete"

func jsJSON(raw string) string {
	b, err := json.Marshal(raw)
	if err != nil {
		return `""`
	}
	return string(b)
}

func writeHTMLPage(w http.ResponseWriter, html string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(html))
}

func writeDesktopAuthReturn(w http.ResponseWriter, deviceID string) {
	html := `<!DOCTYPE html>
<html lang="zh-CN">
<head><meta charset="utf-8"><title>已授权</title>
<style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;font-family:sans-serif;background:#f4f4f5;color:#111}
.panel{text-align:center;max-width:360px;padding:24px}
h1{font-size:22px;margin:0 0 8px}
p{margin:0;color:#666;line-height:1.5}
a{display:inline-block;margin-top:20px;padding:10px 18px;background:#111;color:#fff;text-decoration:none;border-radius:8px}
</style>
</head>
<body>
<div class="panel" data-device=` + jsJSON(strings.TrimSpace(deviceID)) + `>
<h1>已授权 autobot</h1>
<p>可以关闭此页，桌面端会自动进入。若窗口未到前台，请点下面按钮。</p>
<a href="` + DesktopAppReturnURL + `">打开 autobot</a>
</div>
<script>
(function () {
  var app = ` + jsJSON(DesktopAppReturnURL) + `;
  try {
    var frame = document.createElement("iframe");
    frame.style.display = "none";
    frame.setAttribute("aria-hidden", "true");
    frame.src = app;
    document.body.appendChild(frame);
  } catch (e) {}
})();
</script>
</body>
</html>`
	writeHTMLPage(w, html)
}

func writeBrowserLoginContinue(w http.ResponseWriter, next string) {
	html := `<!DOCTYPE html>
<html lang="zh-CN">
<head><meta charset="utf-8"><title>登录中</title></head>
<body>
<p>正在进入工作台…</p>
<script>
(function () {
  location.replace(` + jsJSON(next) + `);
})();
</script>
</body>
</html>`
	writeHTMLPage(w, html)
}
