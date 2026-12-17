package runtimepkg

import "testing"

func TestPluginRelPath(t *testing.T) {
	for in, want := range map[string]string{
		"ui/index.html":   "ui/index.html",
		"./ui/index.html": "ui/index.html",
		`ui\app.js`:       "ui/app.js",
	} {
		if got, err := pluginRelPath(in); err != nil || got != want {
			t.Fatalf("%q: got %q err=%v want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "/etc/passwd", "../x", "ui/../../x", "ui//a", "C:/x", ".git/config", "ui/node_modules/a.js", "a/__pycache__/b", "ui/\x00"} {
		if _, err := pluginRelPath(bad); err == nil {
			t.Fatalf("%q should be rejected", bad)
		}
	}
}
