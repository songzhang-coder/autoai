package desktop

import "testing"

func TestSemverCmp(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.1.0", -1},
		{"1.1.0", "1.1.0", 0},
		{"1.2.0", "1.1.9", 1},
		{"v1.0.0", "1.0.1", -1},
		{"1.0.0-beta", "1.0.0", 0}, // 预发布后缀在比较前剥掉，同 1.0.0
	}
	for _, c := range cases {
		if got := SemverCmp(c.a, c.b); got != c.want {
			t.Fatalf("SemverCmp(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestUpdateAvailable(t *testing.T) {
	if UpdateAvailable("1.0.0", "1.1.0") != true {
		t.Fatal("expected update")
	}
	if UpdateAvailable("1.1.0", "1.1.0") {
		t.Fatal("same version")
	}
	if UpdateAvailable("", "1.1.0") {
		t.Fatal("empty current")
	}
	if UpdateAvailable("1.0.0", "") {
		t.Fatal("empty latest")
	}
}
