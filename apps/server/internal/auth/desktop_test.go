package auth

import "testing"

func TestDesktopLoginFlow(t *testing.T) {
	id := StartDesktopLogin()
	if id == "" {
		t.Fatal("empty device id")
	}
	if _, _, ready, expired, done := PollDesktopLogin(id); ready || expired || done {
		t.Fatalf("pending poll ready=%v expired=%v done=%v", ready, expired, done)
	}
	if !CompleteDesktopLogin(id, "tok-1", "alice") {
		t.Fatal("complete failed")
	}
	token, user, ready, expired, done := PollDesktopLogin(id)
	if !ready || expired || done || token != "tok-1" || user != "alice" {
		t.Fatalf("got token=%s user=%s ready=%v expired=%v done=%v", token, user, ready, expired, done)
	}
	if _, _, ready, expired, done := PollDesktopLogin(id); !done || ready || expired {
		t.Fatalf("consumed code should be done, not expired; ready=%v expired=%v done=%v", ready, expired, done)
	}
	if !DesktopLoginApproved(id) {
		t.Fatal("approve should still succeed after poll consumed the code")
	}
}

func TestPollDesktopLoginUnknownExpired(t *testing.T) {
	if _, _, ready, expired, done := PollDesktopLogin("missing"); ready || done || !expired {
		t.Fatalf("unknown device should expire; ready=%v expired=%v done=%v", ready, expired, done)
	}
}

func TestCompleteDesktopLoginRejectsUnknownDevice(t *testing.T) {
	if CompleteDesktopLogin("missing", "tok", "alice") {
		t.Fatal("unknown device should fail")
	}
	if DesktopLoginApproved("missing") {
		t.Fatal("unknown device should not be approved")
	}
}
