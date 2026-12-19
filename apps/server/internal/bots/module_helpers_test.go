package bots

import (
	"errors"
	"testing"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
)

func TestWorkSessionIDsFlattensWorkSessions(t *testing.T) {
	works := map[string][]store.SessionSummaryRecord{
		"bot-1": {{SessionID: "s-1"}, {SessionID: "s-2"}},
		"bot-2": {{SessionID: "s-3"}},
	}
	got := workSessionIDs(works)
	seen := map[string]int{}
	for _, id := range got {
		seen[id]++
	}
	if len(got) != 3 || seen["s-1"] != 1 || seen["s-2"] != 1 || seen["s-3"] != 1 {
		t.Fatalf("workSessionIDs = %v, want s-1/s-2/s-3 once each", got)
	}
	if empty := workSessionIDs(nil); len(empty) != 0 {
		t.Fatalf("workSessionIDs(nil) = %v, want empty", empty)
	}
}

func TestRowsOwnerUsesFirstNonEmptyOwner(t *testing.T) {
	rows := []store.Bot{
		{ID: "a", OwnerUserID: "  "},
		{ID: "b", OwnerUserID: " user-1 "},
		{ID: "c", OwnerUserID: "user-2"},
	}
	if got := rowsOwner(rows); got != "user-1" {
		t.Fatalf("rowsOwner = %q, want user-1", got)
	}
	if got := rowsOwner(nil); got != "" {
		t.Fatalf("rowsOwner(nil) = %q, want empty", got)
	}
}

func TestAssistantEnvSeedsKeepaliveAndCWD(t *testing.T) {
	env := assistantEnv("bot-9", map[string]string{
		" ":                        "ignored",
		kernel.KeyCWD:              "/custom",
		kernel.KeySessionKeepalive: "0",
		"EXTRA":                    "value",
	})
	if env[kernel.KeySessionKeepalive] != "0" {
		t.Fatalf("seed keepalive not applied: %v", env)
	}
	if env[kernel.KeyCWD] != "/custom" {
		t.Fatalf("seed CWD not applied: %v", env)
	}
	if env["EXTRA"] != "value" {
		t.Fatalf("extra seed missing: %v", env)
	}
	if _, ok := env[""]; ok {
		t.Fatalf("blank seed key leaked: %v", env)
	}
	plain := assistantEnv("bot-9", nil)
	if plain[kernel.KeySessionKeepalive] != "1" || plain[kernel.KeyCWD] != "bot-bot-9" {
		t.Fatalf("assistantEnv default = %v", plain)
	}
}

func TestParseWakeAtNormalizesUTCAndRejectsInvalid(t *testing.T) {
	got, err := parseWakeAt("2026-12-20T09:00:00+08:00")
	if err != nil {
		t.Fatalf("parseWakeAt valid: %v", err)
	}
	if got != "2026-12-20T01:00:00Z" {
		t.Fatalf("parseWakeAt = %q, want 2026-12-20T01:00:00Z", got)
	}
	if empty, err := parseWakeAt("   "); err != nil || empty != "" {
		t.Fatalf("parseWakeAt blank = %q, %v", empty, err)
	}
	if _, err := parseWakeAt("not-a-time"); !errors.Is(err, errBadUntil) {
		t.Fatalf("parseWakeAt invalid err = %v, want errBadUntil", err)
	}
}
