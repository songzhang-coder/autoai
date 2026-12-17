package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"
	"time"

	"autoai/agent/internal/testdb"
)

// 归档语义：列表过滤掉、DB 数据保留、可取消归档恢复。
// 左栏「归档」按钮依赖这条契约（不可见 ≠ 已删除）。
func TestArchiveSessionHidesFromListAndRestores(t *testing.T) {
	ctx := context.Background()
	s := NewFromDB(testdb.OpenDB(t))

	const owner = "archive-test-user"
	sessionID := "sess-archive-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := s.EnsureSessionOverrideEnv(ctx, owner, sessionID); err != nil {
		t.Fatalf("ensure session: %v", err)
	}

	listed := func(step string) bool {
		rows, err := s.QuerySessionSummaries(ctx, owner, SessionListQuery{})
		if err != nil {
			t.Fatalf("%s: list: %v", step, err)
		}
		for _, row := range rows {
			if row.SessionID == sessionID {
				return true
			}
		}
		return false
	}

	if !listed("before archive") {
		t.Fatalf("session %s should be listed before archive", sessionID)
	}

	archived, err := s.ArchiveSession(ctx, owner, sessionID)
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if !archived {
		t.Fatalf("archive should report ownership match")
	}
	if listed("after archive") {
		t.Fatalf("archived session %s must not be listed", sessionID)
	}

	// 数据保留：sessions 行还在（区别于物理删除），只是不在列表里。
	var archivedAt string
	if err := s.queryRow(ctx, `SELECT archived_at FROM sessions WHERE id = $1 AND owner_user_id = $2`, sessionID, owner).Scan(&archivedAt); err != nil {
		t.Fatalf("archive must keep the session row: %v", err)
	}
	if archivedAt == "" {
		t.Fatalf("archived_at should be set")
	}

	restored, err := s.RestoreSession(ctx, owner, sessionID)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !restored {
		t.Fatalf("restore should report ownership match")
	}
	if !listed("after restore") {
		t.Fatalf("restored session %s should be listed again", sessionID)
	}
}

// 归属校验：别人的会话不能归档。
func TestArchiveSessionRejectsForeignOwner(t *testing.T) {
	ctx := context.Background()
	s := NewFromDB(testdb.OpenDB(t))

	const owner = "archive-owner-a"
	sessionID := "sess-archive-owner-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := s.EnsureSessionOverrideEnv(ctx, owner, sessionID); err != nil {
		t.Fatalf("ensure session: %v", err)
	}

	archived, err := s.ArchiveSession(ctx, "archive-owner-b", sessionID)
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if archived {
		t.Fatalf("foreign owner must not archive someone else's session")
	}

	rows, err := s.QuerySessionSummaries(ctx, owner, SessionListQuery{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	found := false
	for _, row := range rows {
		if row.SessionID == sessionID {
			found = true
		}
	}
	if !found {
		t.Fatalf("session must stay listed after rejected archive")
	}
}

func TestDeleteSessionDataRemovesRow(t *testing.T) {
	ctx := context.Background()
	s := NewFromDB(testdb.OpenDB(t))
	owner := "purge-sess-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	sessionID := "sess-" + owner
	if err := s.EnsureSessionOverrideEnv(ctx, owner, sessionID); err != nil {
		t.Fatal(err)
	}
	ok, err := s.DeleteSessionData(ctx, owner, sessionID)
	if err != nil || !ok {
		t.Fatalf("delete session ok=%v err=%v", ok, err)
	}
	if _, err := s.LiveSessionID(ctx, owner, sessionID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("live after purge err=%v", err)
	}
}
