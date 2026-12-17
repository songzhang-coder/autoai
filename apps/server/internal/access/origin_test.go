package access

import (
	"net/http/httptest"
	"testing"
)

func TestSameOrigin(t *testing.T) {
	t.Setenv("AUTH_PUBLIC_URL", "https://autoai.example.com/")
	cases := map[string]bool{
		"":                                   true,
		"https://autoai.example.com":         true,
		"https://AUTOAI.example.com:443":     true,
		"https://plugins.autoai.example.com": false,
		"http://autoai.example.com":          false,
		"https://autoai.example.com:8443":    false,
		"null":                               false,
	}
	for origin, want := range cases {
		r := httptest.NewRequest("POST", "https://autoai.example.com/api/x", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if got := SameOrigin(r); got != want {
			t.Fatalf("%q: got %v want %v", origin, got, want)
		}
	}
}
