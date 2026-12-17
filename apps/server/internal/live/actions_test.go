package live

import "testing"

func TestClickEvents(t *testing.T) {
	ev, err := ToolEvents("click", `{"x":3,"y":9}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev) != 2 || ev[0]["buttons"] != 1 || ev[1]["buttons"] != 0 {
		t.Fatalf("events=%v", ev)
	}
	if _, err := ToolEvents("click", `{"x":1}`); err == nil {
		t.Fatal("missing y")
	}
}

func TestScrollAndKey(t *testing.T) {
	ev, err := ToolEvents("scroll", `{"x":1,"y":2,"dy":-1}`)
	if err != nil || ev[0]["wheelY"].(float64) != -1 {
		t.Fatalf("scroll %v %v", ev, err)
	}
	ev, err = ToolEvents("key", `{"code":"Enter"}`)
	if err != nil || len(ev) != 2 || ev[0]["code"] != "Enter" || ev[0]["down"] != true {
		t.Fatalf("key %v %v", ev, err)
	}
}
