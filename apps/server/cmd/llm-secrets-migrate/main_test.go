package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/secretbox"
	"autoai/agent/internal/testdb"
)

func testKey(seed byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
}

// initKeyring (re)initialises the global secretbox keyring from the test env.
func initKeyring(t *testing.T) {
	t.Helper()
	secretbox.ResetForTest()
	if err := secretbox.InitFromEnv(); err != nil {
		t.Fatalf("secretbox init: %v", err)
	}
	t.Cleanup(secretbox.ResetForTest)
}

func secretboxReset(t *testing.T) {
	t.Helper()
	secretbox.ResetForTest()
	t.Cleanup(secretbox.ResetForTest)
}

func TestMigrateDryRunEncryptIdempotentDecrypt(t *testing.T) {
	k1 := testKey('m')
	t.Setenv("AUTOBOT_SECRET_KEY", k1)
	t.Setenv("AUTOBOT_SECRET_KEYS", "")
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "v1")
	initKeyring(t)

	db := testdb.OpenDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DELETE FROM agent.llm_providers`); err != nil {
		t.Fatalf("clean: %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM agent.llm_providers`) })

	idA := "migrate-a-" + time.Now().Format("150405.000000")
	idB := "migrate-b-" + time.Now().Format("150405.000000")
	if _, err := db.ExecContext(ctx, `INSERT INTO agent.llm_providers (id, name, protocol, base_url, model, api_key, auth_token, is_default)
VALUES ($1, 'legacy-a', 'openai', 'http://127.0.0.1:9/v1', 'm', 'sk-legacy-plain-0001', 'tok-legacy-plain-0001', FALSE),
       ($2, 'legacy-b', 'openai', 'http://127.0.0.1:9/v1', 'm', 'sk-legacy-plain-0002', '', FALSE)`, idA, idB); err != nil {
		t.Fatalf("insert legacy rows: %v", err)
	}

	raw := func(id string) (string, string) {
		var a, b string
		if err := db.QueryRowContext(ctx, `SELECT api_key, auth_token FROM agent.llm_providers WHERE id = $1`, id).Scan(&a, &b); err != nil {
			t.Fatalf("raw query %s: %v", id, err)
		}
		return a, b
	}

	// 1) dry-run: reports counts only, leaves plaintext untouched.
	var buf bytes.Buffer
	if err := migrate(ctx, db, &buf, true, false); err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if got, want := buf.String(), "mode=encrypt total=2 pending_fields=3 already_encrypted_fields=0 pending_rows=2\ndry-run: no database changes\n"; got != want {
		t.Fatalf("dry-run output=%q want=%q", got, want)
	}
	if a, b := raw(idA); a != "sk-legacy-plain-0001" || b != "tok-legacy-plain-0001" {
		t.Fatalf("dry-run must not write: aPrefix=%q bPrefix=%q", safePrefix(a), safePrefix(b))
	}

	// 2) encrypt: all plaintext fields become enc:v1: and no plaintext remains.
	buf.Reset()
	if err := migrate(ctx, db, &buf, false, false); err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !strings.Contains(buf.String(), "updated_rows=2") || !strings.Contains(buf.String(), "pending_fields=3") {
		t.Fatalf("encrypt output=%q", buf.String())
	}
	for _, id := range []string{idA, idB} {
		a, b := raw(id)
		if !strings.HasPrefix(a, "enc:v1:") || strings.Contains(a, "sk-legacy-plain") {
			t.Fatalf("api_key of %s not encrypted, prefix=%q", id, safePrefix(a))
		}
		if b != "" && (!strings.HasPrefix(b, "enc:v1:") || strings.Contains(b, "tok-legacy-plain")) {
			t.Fatalf("auth_token of %s not encrypted, prefix=%q", id, safePrefix(b))
		}
	}
	if bA, _ := raw(idA); strings.Contains(bA, "tok-legacy-plain-0001") {
		t.Fatal("ciphertext must not contain plaintext")
	}
	// 3) idempotent: second run has nothing pending and writes nothing.
	buf.Reset()
	if err := migrate(ctx, db, &buf, false, false); err != nil {
		t.Fatalf("second encrypt: %v", err)
	}
	if got, want := buf.String(), "mode=encrypt total=2 pending_fields=0 already_encrypted_fields=3 pending_rows=0\n"; got != want {
		t.Fatalf("idempotent output=%q want=%q", got, want)
	}
	if strings.Contains(buf.String(), "updated_rows") {
		t.Fatalf("idempotent run must not report updates: %q", buf.String())
	}

	// 4) decrypt rollback restores plaintext and is also idempotent.
	buf.Reset()
	if err := migrate(ctx, db, &buf, false, true); err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !strings.Contains(buf.String(), "mode=decrypt total=2 pending_fields=3 already_encrypted_fields=0 pending_rows=2") || !strings.Contains(buf.String(), "updated_rows=2") {
		t.Fatalf("decrypt output=%q", buf.String())
	}
	if a, b := raw(idA); a != "sk-legacy-plain-0001" || b != "tok-legacy-plain-0001" {
		t.Fatalf("decrypt rollback mismatch: aLen=%d bLen=%d", len(a), len(b))
	}
	buf.Reset()
	if err := migrate(ctx, db, &buf, false, true); err != nil {
		t.Fatalf("second decrypt: %v", err)
	}
	if got, want := buf.String(), "mode=decrypt total=2 pending_fields=0 already_encrypted_fields=0 pending_rows=0\n"; got != want {
		t.Fatalf("idempotent decrypt output=%q want=%q", got, want)
	}

	// 5) Output never includes any plaintext or ciphertext value.
	if strings.Contains(buf.String(), "sk-legacy-plain") || strings.Contains(buf.String(), "enc:v1:") {
		t.Fatalf("migrate output leaked values: %q", buf.String())
	}
}

func TestMigrateRotationReencryptsOldVersion(t *testing.T) {
	k1, k2 := testKey('1'), testKey('2')
	ctx := context.Background()
	db := testdb.OpenDB(t)
	if _, err := db.ExecContext(ctx, `DELETE FROM agent.llm_providers`); err != nil {
		t.Fatalf("clean: %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM agent.llm_providers`) })

	// Seed with v1 keyring: plaintext row encrypted to enc:v1:.
	t.Setenv("AUTOBOT_SECRET_KEY", k1)
	t.Setenv("AUTOBOT_SECRET_KEYS", "")
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "v1")
	initKeyring(t)
	id := "rotate-mig-" + time.Now().Format("150405.000000")
	if _, err := db.ExecContext(ctx, `INSERT INTO agent.llm_providers (id, name, protocol, base_url, model, api_key, auth_token, is_default)
VALUES ($1, 'rotate', 'openai', 'http://127.0.0.1:9/v1', 'm', 'sk-rotate-plain-0002', '', FALSE)`, id); err != nil {
		t.Fatalf("insert: %v", err)
	}
	var buf bytes.Buffer
	if err := migrate(ctx, db, &buf, false, false); err != nil {
		t.Fatalf("seed encrypt: %v", err)
	}
	rawAPI := func() string {
		var v string
		if err := db.QueryRowContext(ctx, `SELECT api_key FROM agent.llm_providers WHERE id = $1`, id).Scan(&v); err != nil {
			t.Fatalf("raw: %v", err)
		}
		return v
	}
	if v := rawAPI(); !strings.HasPrefix(v, "enc:v1:") {
		t.Fatalf("seed must be enc:v1:, prefix=%q", safePrefix(v))
	}

	// Rotate: v1 kept for reads, v2 becomes current.
	t.Setenv("AUTOBOT_SECRET_KEY", "")
	t.Setenv("AUTOBOT_SECRET_KEYS", "v1:"+k1+",v2:"+k2)
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "v2")
	initKeyring(t)

	// dry-run reports the v1 row as pending rotation but writes nothing.
	buf.Reset()
	if err := migrate(ctx, db, &buf, true, false); err != nil {
		t.Fatalf("rotation dry-run: %v", err)
	}
	if got, want := buf.String(), "mode=encrypt total=1 pending_fields=1 already_encrypted_fields=0 pending_rows=1\ndry-run: no database changes\n"; got != want {
		t.Fatalf("rotation dry-run output=%q want=%q", got, want)
	}
	if v := rawAPI(); !strings.HasPrefix(v, "enc:v1:") {
		t.Fatalf("dry-run must not re-encrypt, prefix=%q", safePrefix(v))
	}

	// Real rotation run re-seals the row with the current version (v2).
	buf.Reset()
	if err := migrate(ctx, db, &buf, false, false); err != nil {
		t.Fatalf("rotation run: %v", err)
	}
	if !strings.Contains(buf.String(), "pending_fields=1") || !strings.Contains(buf.String(), "updated_rows=1") {
		t.Fatalf("rotation output=%q", buf.String())
	}
	if v := rawAPI(); !strings.HasPrefix(v, "enc:v2:") || strings.Contains(v, "sk-rotate-plain-0002") {
		t.Fatalf("rotated row must be enc:v2:, prefix=%q", safePrefix(v))
	}

	// A second run is a no-op (idempotent after rotation).
	buf.Reset()
	if err := migrate(ctx, db, &buf, false, false); err != nil {
		t.Fatalf("rotation rerun: %v", err)
	}
	if got, want := buf.String(), "mode=encrypt total=1 pending_fields=0 already_encrypted_fields=1 pending_rows=0\n"; got != want {
		t.Fatalf("post-rotation output=%q want=%q", got, want)
	}

	// Drop v1 → v2 row still decrypts back to plaintext.
	t.Setenv("AUTOBOT_SECRET_KEYS", "v2:"+k2)
	initKeyring(t)
	buf.Reset()
	if err := migrate(ctx, db, &buf, false, true); err != nil {
		t.Fatalf("decrypt after rotation: %v", err)
	}
	if v := rawAPI(); v != "sk-rotate-plain-0002" {
		t.Fatalf("decrypt after rotation mismatch, len=%d", len(v))
	}
}

func TestRunWithWriterFailsClosedOnBadKeyConfig(t *testing.T) {
	secretboxReset(t)
	var buf bytes.Buffer

	// 1) Invalid key material → fail closed before touching DB.
	t.Setenv("AUTOBOT_SECRET_KEY", "not-a-valid-32-byte-key")
	t.Setenv("AUTOBOT_SECRET_KEYS", "")
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "")
	if err := runWithWriter(&buf, true, false); err == nil || !strings.Contains(err.Error(), "加载密钥配置失败") {
		t.Fatalf("invalid key err=%v", err)
	}

	// 2) Current version not present in configured keys → fail closed.
	t.Setenv("AUTOBOT_SECRET_KEY", "")
	t.Setenv("AUTOBOT_SECRET_KEYS", "v1:"+testKey('k'))
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "v9")
	if err := runWithWriter(&buf, true, false); err == nil || !strings.Contains(err.Error(), "加载密钥配置失败") {
		t.Fatalf("missing current version err=%v", err)
	}

	// 3) Unconfigured keys → explicit error, never silently runs in plaintext.
	t.Setenv("AUTOBOT_SECRET_KEY", "")
	t.Setenv("AUTOBOT_SECRET_KEYS", "")
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "")
	if err := runWithWriter(&buf, true, false); err == nil || !strings.Contains(err.Error(), "未配置 AUTOBOT_SECRET_KEY") {
		t.Fatalf("unconfigured err=%v", err)
	}

	// 4) Valid keys but DATABASE_URL missing → error.
	t.Setenv("AUTOBOT_SECRET_KEY", testKey('k'))
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "v1")
	t.Setenv("DATABASE_URL", "")
	if err := runWithWriter(&buf, true, false); err == nil || !strings.Contains(err.Error(), "DATABASE_URL 未设置") {
		t.Fatalf("missing dsn err=%v", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("fail-closed paths must not print anything, got %q", buf.String())
	}
}

func safePrefix(value string) string {
	if len(value) > 7 {
		return value[:7]
	}
	return value
}
