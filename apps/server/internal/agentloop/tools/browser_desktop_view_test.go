package tools

import "testing"

func TestAXValue(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"plain string", "hello", "hello"},
		{"empty string", "", ""},
		{"ax node value map", map[string]any{"value": "name"}, "name"},
		{"ax node numeric value", map[string]any{"value": float64(3)}, "3"},
		{"ax node missing value", map[string]any{"type": "role"}, ""},
		{"number", float64(42.5), "42.5"},
		{"nil", nil, ""},
	}
	for _, tc := range cases {
		if got := axValue(tc.in); got != tc.want {
			t.Fatalf("%s: axValue(%#v)=%q want %q", tc.name, tc.in, got, tc.want)
		}
	}
}
