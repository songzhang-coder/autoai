package gateway

import (
	"reflect"
	"testing"
)

func TestPlaintextHTTPBindAddrs(t *testing.T) {
	if got := plaintextHTTPBindAddrs("8765", "127.0.0.1"); !reflect.DeepEqual(got, []string{"127.0.0.1:8765"}) {
		t.Fatalf("loopback: %v", got)
	}
	if got := plaintextHTTPBindAddrs("8765", "10.0.0.5"); !reflect.DeepEqual(got, []string{"0.0.0.0:8765"}) {
		t.Fatalf("guest: %v", got)
	}
}
