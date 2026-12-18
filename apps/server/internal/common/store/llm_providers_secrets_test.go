package store

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"autoai/agent/internal/secretbox"
	"autoai/agent/internal/testdb"
)

func TestLLMProviderSecretsSealedAtRest(t *testing.T) {
	t.Setenv("AUTOBOT_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "v1")
	secretbox.ResetForTest()
	if err := secretbox.InitFromEnv(); err != nil {
		t.Fatalf("secretbox init: %v", err)
	}
	t.Cleanup(secretbox.ResetForTest)

	st := NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	id := "secret-test-" + time.Now().Format("150405.000000")
	p := LLMProvider{
		ID: id, Name: "temp", Protocol: "openai", BaseURL: "http://127.0.0.1:9/v1",
		Model: "m", APIKey: "sk-test-redacted-0001", AuthToken: "token-test-redacted",
	}
	if err := st.CreateLLMProvider(ctx, p); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = st.DeleteLLMProvider(ctx, id) })

	var rawAPI, rawToken string
	if err := st.DB().QueryRowContext(ctx, `SELECT api_key, auth_token FROM agent.llm_providers WHERE id = $1`, id).Scan(&rawAPI, &rawToken); err != nil {
		t.Fatalf("query raw: %v", err)
	}
	if !strings.HasPrefix(rawAPI, "enc:v1:") || !strings.HasPrefix(rawToken, "enc:v1:") {
		t.Fatalf("secrets must be stored encrypted: apiPrefix=%q tokenPrefix=%q", rawAPI[:min(7, len(rawAPI))], rawToken[:min(7, len(rawToken))])
	}
	if rawAPI == p.APIKey || strings.Contains(rawAPI, p.APIKey) || rawToken == p.AuthToken {
		t.Fatal("raw column must not contain plaintext")
	}

	got, ok, err := st.GetLLMProvider(ctx, id)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if got.APIKey != p.APIKey || got.AuthToken != p.AuthToken {
		t.Fatalf("decrypted values mismatch")
	}
	if got.APIKey == rawAPI {
		t.Fatal("Get must return decrypted key, not ciphertext")
	}

	// Update rotates ciphertext; empty key stays empty but non-empty updates encrypt.
	got.Model = "m2"
	got.APIKey = "sk-test-redacted-0002"
	if err := st.UpdateLLMProvider(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT api_key FROM agent.llm_providers WHERE id = $1`, id).Scan(&rawAPI); err != nil {
		t.Fatalf("query raw after update: %v", err)
	}
	if !strings.HasPrefix(rawAPI, "enc:v1:") || strings.Contains(rawAPI, "sk-test-redacted-0002") {
		t.Fatal("updated key must be encrypted")
	}
	got2, _, _ := st.GetLLMProvider(ctx, id)
	if got2.APIKey != "sk-test-redacted-0002" {
		t.Fatalf("updated decrypted key mismatch")
	}

	// Empty auth token stays empty on update.
	got2.AuthToken = ""
	if err := st.UpdateLLMProvider(ctx, got2); err != nil {
		t.Fatalf("clear token update: %v", err)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT auth_token FROM agent.llm_providers WHERE id = $1`, id).Scan(&rawToken); err != nil {
		t.Fatalf("query raw token: %v", err)
	}
	if rawToken != "" {
		t.Fatalf("empty token should stay empty, got prefix=%q", rawToken[:min(7, len(rawToken))])
	}
}

func TestLLMProviderLegacyPlaintextStillReadable(t *testing.T) {
	t.Setenv("AUTOBOT_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("l", 32))))
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "v1")
	secretbox.ResetForTest()
	if err := secretbox.InitFromEnv(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(secretbox.ResetForTest)
	st := NewFromDB(testdb.OpenDB(t))
	ctx := context.Background()
	id := "legacy-test-" + time.Now().Format("150405.000000")
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO agent.llm_providers (id, name, protocol, base_url, model, api_key, auth_token, is_default)
VALUES ($1, 'legacy', 'openai', 'http://127.0.0.1:9/v1', 'm', 'legacy-plain-key', '', FALSE)`, id); err != nil {
		t.Fatalf("insert legacy: %v", err)
	}
	t.Cleanup(func() { _, _ = st.DB().ExecContext(ctx, `DELETE FROM agent.llm_providers WHERE id = $1`, id) })
	got, ok, err := st.GetLLMProvider(ctx, id)
	if err != nil || !ok || got.APIKey != "legacy-plain-key" {
		t.Fatalf("legacy plaintext should be readable: ok=%v err=%v keyLen=%d", ok, err, len(got.APIKey))
	}
}
