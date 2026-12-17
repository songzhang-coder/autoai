package auth

import (
	"strings"
	"testing"
)

func TestDomainAccountFromSSOEmail(t *testing.T) {
	t.Setenv("SSO_MAIL_DOMAIN", "example.com")
	if got := DomainAccountFromSSOEmail("Alice@example.com"); got != "alice" {
		t.Fatalf("got %q", got)
	}
	if got := DomainAccountFromSSOEmail("  alice@example.com "); got != "alice" {
		t.Fatalf("alice: %q", got)
	}
	if got := DomainAccountFromSSOEmail("user@gmail.com"); got != "" {
		t.Fatalf("gmail should be empty, got %q", got)
	}
	t.Setenv("SSO_MAIL_DOMAIN", "")
	if got := DomainAccountFromSSOEmail("alice@example.com"); got != "" {
		t.Fatalf("unconfigured domain should be empty, got %q", got)
	}
}

func TestWorkspaceUserIDForSSO(t *testing.T) {
	t.Setenv("SSO_MAIL_DOMAIN", "example.com")
	id, err := WorkspaceUserIDForSSO("opaque-sub", "alice@example.com")
	if err != nil || id != "alice" {
		t.Fatalf("email map: id=%q err=%v", id, err)
	}
	id2, err := WorkspaceUserIDForSSO("alice", "alice@other.com")
	if err != nil || id2 != "alice" {
		t.Fatalf("valid sub: id=%q err=%v", id2, err)
	}
	id3, err := WorkspaceUserIDForSSO("a@b", "")
	if err != nil || !strings.HasPrefix(id3, "s_") {
		t.Fatalf("hash fallback: id=%q err=%v", id3, err)
	}
	if _, err := WorkspaceUserIDForSSO("", ""); err == nil {
		t.Fatal("expected missing sub")
	}
}

func TestWorkspaceUserIDForGoogle(t *testing.T) {
	t.Setenv("SSO_MAIL_DOMAIN", "example.com")
	id, err := WorkspaceUserIDForGoogle("sub-1", "alice@example.com")
	if err != nil || id != "alice" {
		t.Fatalf("sso email: id=%q err=%v", id, err)
	}
	id1, err := WorkspaceUserIDForGoogle("google-sub-xyz", "someone@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id1, "g_") {
		t.Fatalf("expected g_ prefix, got %q", id1)
	}
	id2, err := WorkspaceUserIDForGoogle("google-sub-xyz", "other@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("same sub should be stable: %q vs %q", id1, id2)
	}
	id3, err := WorkspaceUserIDForGoogle("another-sub", "someone@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	if id1 == id3 {
		t.Fatal("different sub should differ")
	}
	if _, err := WorkspaceUserIDForGoogle("", "a@b.com"); err == nil {
		t.Fatal("expected missing sub error")
	}
}
