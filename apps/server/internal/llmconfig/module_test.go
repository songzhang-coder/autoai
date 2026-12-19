package llmconfig

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/secretbox"
	"autoai/agent/internal/testdb"
)

func newTestMux(t *testing.T) (*http.ServeMux, *store.Store, string) {
	t.Helper()
	return newTestMuxWithConfig(t, config.Config{})
}

func newTestMuxWithConfig(t *testing.T, cfg config.Config) (*http.ServeMux, *store.Store, string) {
	t.Helper()
	st := store.NewFromDB(testdb.OpenDB(t))
	auth.ConfigureWebSessionStore(st)
	token := auth.CreateWebSessionWithProvider("llmconfig-test-user", "local")
	t.Cleanup(func() { _ = st.DeleteWebSession(context.Background(), token) })
	appCtx := &app.AppContext{Store: st, Config: cfg}
	m := NewModule()
	if err := m.Init(appCtx); err != nil {
		t.Fatalf("init module: %v", err)
	}
	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatalf("register routes: %v", err)
	}
	return mux, st, token
}

func doRequest(t *testing.T, mux *http.ServeMux, method, path, token string, body any) (int, []byte) {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "ws_auth", Value: token})
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

type envelope struct {
	OK      bool            `json:"ok"`
	Error   bool            `json:"error"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func decodeEnvelope(t *testing.T, body []byte) envelope {
	t.Helper()
	var out envelope
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode response %q: %v", string(body), err)
	}
	return out
}

func TestProviderCRUDAndSecretRedaction(t *testing.T) {
	mux, st, token := newTestMux(t)
	ctx := context.Background()

	code, body := doRequest(t, mux, http.MethodPost, "/api/llm/providers", token, map[string]any{
		"name": "临时测试", "protocol": "openai", "baseUrl": "https://api.example.com/v1",
		"model": "test-model", "apiKey": "sk-test-secret",
	})
	if code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", code, body)
	}
	env := decodeEnvelope(t, body)
	var created providerView
	if err := json.Unmarshal(env.Data, &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ID == "" || !created.HasAPIKey {
		t.Fatalf("created provider=%+v", created)
	}
	if strings.Contains(string(body), "sk-test-secret") {
		t.Fatal("create response leaked API key")
	}
	t.Cleanup(func() { _ = st.DeleteLLMProvider(ctx, created.ID) })

	code, body = doRequest(t, mux, http.MethodGet, "/api/llm/providers", token, nil)
	if code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", code, body)
	}
	if strings.Contains(string(body), "sk-test-secret") {
		t.Fatal("list response leaked API key")
	}

	// Empty apiKey keeps the existing secret; clearApiKey explicitly clears it.
	code, body = doRequest(t, mux, http.MethodPut, "/api/llm/providers/"+created.ID, token, map[string]any{
		"model": "test-model-2", "apiKey": "",
	})
	if code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", code, body)
	}
	updated := decodeEnvelope(t, body)
	if !strings.Contains(string(updated.Data), `"hasApiKey":true`) {
		t.Fatalf("empty apiKey should keep old secret: %s", updated.Data)
	}
	code, body = doRequest(t, mux, http.MethodPut, "/api/llm/providers/"+created.ID, token, map[string]any{"clearApiKey": true})
	if code != http.StatusOK || !strings.Contains(string(body), `"hasApiKey":false`) {
		t.Fatalf("clear api key status=%d body=%s", code, body)
	}

	// Default requires credentials for non-cursor protocols.
	code, _ = doRequest(t, mux, http.MethodPost, "/api/llm/providers/"+created.ID+"/default", token, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("default without credentials should be rejected, got %d", code)
	}
	code, body = doRequest(t, mux, http.MethodPut, "/api/llm/providers/"+created.ID, token, map[string]any{"apiKey": "sk-test-secret-2"})
	if code != http.StatusOK || !strings.Contains(string(body), `"hasApiKey":true`) {
		t.Fatalf("restore api key status=%d body=%s", code, body)
	}
	code, body = doRequest(t, mux, http.MethodPost, "/api/llm/providers/"+created.ID+"/default", token, nil)
	if code != http.StatusOK {
		t.Fatalf("set default status=%d body=%s", code, body)
	}
	if strings.Contains(string(body), "sk-test-secret-2") {
		t.Fatal("default response leaked API key")
	}

	// A second provider can become default; the old default is cleared.
	code, body = doRequest(t, mux, http.MethodPost, "/api/llm/providers", token, map[string]any{
		"name": "second", "protocol": "anthropic", "baseUrl": "https://api.example.com",
		"model": "test-model-3", "apiKey": "sk-test-secret-3",
	})
	if code != http.StatusCreated {
		t.Fatalf("create second status=%d body=%s", code, body)
	}
	var second providerView
	if err := json.Unmarshal(decodeEnvelope(t, body).Data, &second); err != nil {
		t.Fatalf("decode second: %v", err)
	}
	t.Cleanup(func() { _ = st.DeleteLLMProvider(ctx, second.ID) })
	code, _ = doRequest(t, mux, http.MethodPost, "/api/llm/providers/"+second.ID+"/default", token, nil)
	if code != http.StatusOK {
		t.Fatalf("set second default status=%d", code)
	}
	first, ok, err := st.GetLLMProvider(ctx, created.ID)
	if err != nil || !ok || first.IsDefault {
		t.Fatalf("old default should be cleared: %+v ok=%v err=%v", first, ok, err)
	}

	// 还有其它服务商时，默认不能直接删（文案要可操作）；非默认可删。
	code, body = doRequest(t, mux, http.MethodDelete, "/api/llm/providers/"+second.ID, token, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("deleting default should be rejected, got %d", code)
	}
	if !strings.Contains(string(body), "设为默认") {
		t.Fatalf("default delete error should be actionable, got %s", body)
	}
	code, _ = doRequest(t, mux, http.MethodDelete, "/api/llm/providers/"+created.ID, token, nil)
	if code != http.StatusOK {
		t.Fatalf("deleting non-default provider failed: %d", code)
	}
	// 只剩唯一默认时允许删除，删完不再有默认模型。
	code, body = doRequest(t, mux, http.MethodDelete, "/api/llm/providers/"+second.ID, token, nil)
	if code != http.StatusOK {
		t.Fatalf("deleting sole default should succeed, got %d body=%s", code, body)
	}
	if rows, err := st.ListLLMProviders(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("providers should be empty after sole default delete: rows=%d err=%v", len(rows), err)
	}
	code, body = doRequest(t, mux, http.MethodGet, "/api/llm/status", token, nil)
	if code != http.StatusOK {
		t.Fatalf("status after delete=%d body=%s", code, body)
	}
	var status statusView
	if err := json.Unmarshal(decodeEnvelope(t, body).Data, &status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if status.Configured || status.Count != 0 || status.Source != "none" {
		t.Fatalf("status should be unconfigured after deleting sole provider: %+v", status)
	}
}

func TestProbeProviderWithFakeUpstream(t *testing.T) {
	mux, st, token := newTestMux(t)
	ctx := context.Background()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-probe-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
	}))
	defer upstream.Close()

	code, body := doRequest(t, mux, http.MethodPost, "/api/llm/providers", token, map[string]any{
		"name": "probe", "protocol": "openai", "baseUrl": upstream.URL + "/v1",
		"model": "probe-model", "apiKey": "sk-probe-secret",
	})
	if code != http.StatusCreated {
		t.Fatalf("create probe provider status=%d body=%s", code, body)
	}
	var p providerView
	if err := json.Unmarshal(decodeEnvelope(t, body).Data, &p); err != nil {
		t.Fatalf("decode probe provider: %v", err)
	}
	t.Cleanup(func() { _ = st.DeleteLLMProvider(ctx, p.ID) })
	code, body = doRequest(t, mux, http.MethodPost, "/api/llm/providers/"+p.ID+"/test", token, nil)
	if code != http.StatusOK {
		t.Fatalf("test probe status=%d body=%s", code, body)
	}
	var result probeResult
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode probe result: %v", err)
	}
	if !result.OK || result.Status != http.StatusOK {
		t.Fatalf("probe result=%+v", result)
	}
	if strings.Contains(string(body), "sk-probe-secret") {
		t.Fatal("probe response leaked API key")
	}
}

func TestStatusRequiresAuthAndDoesNotLeakEnvKey(t *testing.T) {
	mux, _, token := newTestMux(t)
	code, _ := doRequest(t, mux, http.MethodGet, "/api/llm/status", "", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("status without cookie=%d", code)
	}
	code, body := doRequest(t, mux, http.MethodGet, "/api/llm/status", token, nil)
	if code != http.StatusOK {
		t.Fatalf("status with cookie=%d body=%s", code, body)
	}
	if strings.Contains(string(body), "sk-test") {
		t.Fatal("status leaked a secret")
	}
}

func TestStatusEnvSourceHidesKey(t *testing.T) {
	cfg := config.Config{DefaultModel: config.Model{
		Protocol: "openai", BaseURL: "https://env.example/v1", Model: "env-model", APIKey: "sk-env-secret",
	}}
	mux, _, token := newTestMuxWithConfig(t, cfg)
	code, body := doRequest(t, mux, http.MethodGet, "/api/llm/status", token, nil)
	if code != http.StatusOK {
		t.Fatalf("env status=%d body=%s", code, body)
	}
	if strings.Contains(string(body), "sk-env-secret") {
		t.Fatal("env status leaked API key")
	}
	if !strings.Contains(string(body), `"source":"env"`) || !strings.Contains(string(body), `"configured":true`) {
		t.Fatalf("unexpected env status: %s", body)
	}
}

func TestStatusIncludesEncryptionState(t *testing.T) {
	// Unconfigured (default test process env): plaintext compatibility mode.
	mux, _, token := newTestMux(t)
	secretbox.ResetForTest()
	t.Cleanup(secretbox.ResetForTest)
	code, body := doRequest(t, mux, http.MethodGet, "/api/llm/status", token, nil)
	if code != http.StatusOK {
		t.Fatalf("status=%d body=%s", code, body)
	}
	var envUnconfigured struct {
		Data struct {
			Encryption secretbox.EncryptionStatus `json:"encryption"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envUnconfigured); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	enc := envUnconfigured.Data.Encryption
	if enc.Enabled || enc.KeyVersion != nil || !enc.PlaintextCompatible {
		t.Fatalf("unconfigured encryption=%+v body=%s", enc, body)
	}

	// Configured master key: enabled + numeric key version, no plaintext compatibility.
	t.Setenv("AUTOBOT_SECRET_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))))
	t.Setenv("AUTOBOT_SECRET_KEY_VERSION", "v1")
	secretbox.ResetForTest()
	if err := secretbox.InitFromEnv(); err != nil {
		t.Fatalf("secretbox init: %v", err)
	}
	t.Cleanup(secretbox.ResetForTest)
	code, body = doRequest(t, mux, http.MethodGet, "/api/llm/status", token, nil)
	if code != http.StatusOK {
		t.Fatalf("configured status=%d body=%s", code, body)
	}
	var envConfigured struct {
		Data struct {
			Encryption secretbox.EncryptionStatus `json:"encryption"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envConfigured); err != nil {
		t.Fatalf("decode configured status: %v", err)
	}
	enc = envConfigured.Data.Encryption
	if !enc.Enabled || enc.KeyVersion == nil || *enc.KeyVersion != 1 || enc.PlaintextCompatible {
		t.Fatalf("configured encryption=%+v body=%s", enc, body)
	}
	if strings.Contains(string(body), strings.Repeat("s", 32)) || strings.Contains(string(body), "enc:v1:") {
		t.Fatalf("status leaked key material: %s", body)
	}
}
