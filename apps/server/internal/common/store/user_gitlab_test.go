package store

import (
	"context"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/testdb"
)

func TestUserGitLabAccount(t *testing.T) {
	s := NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	user := "gitlab-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	if _, ok, err := s.GetUserGitLabAccount(ctx, user); err != nil || ok {
		t.Fatalf("empty ok=%v err=%v", ok, err)
	}
	acc := UserGitLabAccount{Username: "alice", UserID: 42, Token: "glpat-test"}
	if err := s.PutUserGitLabAccount(ctx, user, acc); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.GetUserGitLabAccount(ctx, user)
	if err != nil || !ok || got != acc {
		t.Fatalf("got=%+v ok=%v err=%v", got, ok, err)
	}
	acc.Token = "glpat-rotated"
	if err := s.PutUserGitLabAccount(ctx, user, acc); err != nil {
		t.Fatal(err)
	}
	got, ok, err = s.GetUserGitLabAccount(ctx, user)
	if err != nil || !ok || got.Token != "glpat-rotated" {
		t.Fatalf("update got=%+v ok=%v err=%v", got, ok, err)
	}
	if err := s.DeleteUserGitLabAccount(ctx, user); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetUserGitLabAccount(ctx, user); err != nil || ok {
		t.Fatalf("deleted ok=%v err=%v", ok, err)
	}
}
