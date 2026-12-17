package gateway

import (
	"net/http/httptest"
	"testing"
)

func TestGzipEnabledForAPI_regularAPIStillGzip(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	if !gzipEnabledForAPI(req) {
		t.Fatal("regular API should still allow gzip")
	}
}

func TestSkipStaticForPathKeepsWebSocket(t *testing.T) {
	if !skipStaticForPath("/ws") || !skipStaticForPath("/ws/runtime/pty") {
		t.Fatal("websocket paths must skip static")
	}
	if !skipStaticForPath("/api/runtime/pty") {
		t.Fatal("api paths must skip static")
	}
	if skipStaticForPath("/tasks") || skipStaticForPath("/assets/app.js") {
		t.Fatal("pages and assets should still hit static")
	}
}
