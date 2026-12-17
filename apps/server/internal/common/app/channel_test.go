package app

import "testing"

func TestIsUserUIChannel(t *testing.T) {
	for _, ch := range []string{"", "web", "mobile", " web ", "mobile"} {
		if !IsUserUIChannel(ch) {
			t.Fatalf("%q should be user UI channel", ch)
		}
	}
	if IsUserUIChannel("some-plugin") {
		t.Fatal("plugin channel must not be treated as user UI")
	}
}
