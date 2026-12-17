package plugingit

import (
	"context"
	"testing"
)

func TestAccountReadsFromDB(t *testing.T) {
	rows := newFakeRows()
	s := New(rows, "http://gl.local", "admin", "autoai-plugins", nil)
	ctx := context.Background()
	user := "carol"
	acc := Account{Username: "carol", UserID: 7, Token: "glpat-db"}
	if err := s.saveAccount(ctx, user, acc); err != nil {
		t.Fatal(err)
	}
	got, err := s.Account(ctx, user)
	if err != nil || got != acc {
		t.Fatalf("account=%+v err=%v", got, err)
	}
	s.ResetAccount(ctx, user)
	if _, ok, err := rows.GetUserGitLabAccount(ctx, user); err != nil || ok {
		t.Fatalf("reset ok=%v err=%v", ok, err)
	}
}
