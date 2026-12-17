package runtimepkg

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/common/config"
	"autoai/agent/internal/common/store"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/testdb"
)

// TestUserEnvFormAndActionPatch 动作信封 envPatch.user 写入用户级环境且不回给调用方；
// 设置表单接口只收 settings.keys：密钥回显掩码；保存时掩码换回原值交给 settings.action，由动作的 envPatch.user 落库。
func TestUserEnvFormAndActionPatch(t *testing.T) {
	st := store.NewFromDB(testdb.OpenDB(t))
	user := "inituser"
	root := t.TempDir()
	ui := `{"apiVersion":"3","env":{"schema":"./env.schema.json"},"settings":{"keys":["DEMO_PUBLIC_KEY","DEMO_TOKEN"],"action":"save"}}`
	writeFile(t, filepath.Join(root, ".codex-plugin", "plugin.json"), `{"name":"initdemo","version":"2.0.0","autoai":{"apiVersion":"3","runtime":{"actions":{"keys":{"command":{"default":["python3","scripts/keys.py"]}},"save":{"command":{"default":["python3","scripts/save.py"]}}}}}}`, 0o644)
	writeFile(t, filepath.Join(root, "ui.json"), ui, 0o644)
	writeFile(t, filepath.Join(root, "env.schema.json"), `{
  "type": "object",
  "title": "Init Demo",
  "properties": {
    "DEMO_PUBLIC_KEY": {"type": "string", "title": "公钥", "x-readonly": true},
    "DEMO_PRIVATE_KEY": {"type": "string", "title": "私钥", "x-secret": true},
    "DEMO_TOKEN": {"type": "string", "title": "Token", "x-secret": true}
  }
}`, 0o644)
	writeFile(t, filepath.Join(root, "scripts", "keys.py"), `import json, sys
json.loads(sys.stdin.readline())
print(json.dumps({"v": 1, "result": {"DEMO_PUBLIC_KEY": "PUBLIC-1"}, "envPatch": {"user": {"DEMO_PRIVATE_KEY": "PRIVATE-1", "DEMO_PUBLIC_KEY": "PUBLIC-1", "DEMO_TOKEN": "TOKEN-1"}}}))
`, 0o644)
	writeFile(t, filepath.Join(root, "scripts", "save.py"), `import json, sys
values = json.loads(sys.stdin.readline())["input"]["values"]
if values.get("DEMO_PUBLIC_KEY") == "bad":
    print(json.dumps({"v": 1, "error": {"message": "公钥格式不对"}}))
    sys.exit(0)
if "DEMO_PUBLIC_KEY" in values:
    values["DEMO_PUBLIC_KEY"] += "-saved"
print(json.dumps({"v": 1, "result": {}, "envPatch": {"user": values}}))
`, 0o644)

	seedRelease(t, st, user, "initdemo", root)
	m := newTestModule(newTestScriptDesktop(user))
	if err := m.Init(&app.AppContext{Store: st, Runtime: &runtimeStub{}, Config: config.Config{AgentsRoot: testAgentsRoot}}); err != nil {
		t.Fatal(err)
	}
	m.kernel = kernel.New(m.ctx.Store, m.ctx.Store, testTerminals{}, config.Model{})

	ensureTestSession(t, st, user, "sess-init-1")
	res := m.ExecutePluginAction(context.Background(), user, PluginActionRequest{SessionID: "sess-init-1", Plugin: "initdemo", Action: "keys"})
	if res.Err != "" {
		t.Fatalf("action err=%q", res.Err)
	}
	if len(res.Data) != 1 || res.Data["DEMO_PUBLIC_KEY"] != "PUBLIC-1" {
		t.Fatalf("结果应只含信封 result: %#v", res.Data)
	}
	saved, err := st.GetBotEnv(context.Background(), user, user)
	if err != nil {
		t.Fatal(err)
	}
	if saved["DEMO_PRIVATE_KEY"] != "PRIVATE-1" || saved["DEMO_PUBLIC_KEY"] != "PUBLIC-1" || saved["DEMO_TOKEN"] != "TOKEN-1" {
		t.Fatalf("用户级环境未写入: %#v", saved)
	}

	mux := http.NewServeMux()
	if err := m.RegisterRoutes(mux); err != nil {
		t.Fatal(err)
	}
	token := auth.CreateWebSessionWithProvider(user, "")
	call := func(method, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, "/api/user/env/initdemo?bot="+user+"&terminal=docker", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "ws_auth", Value: token})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out struct {
			Data struct {
				Env map[string]any `json:"env"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.Data.Env
	}

	code, env := call(http.MethodGet, "")
	if code != http.StatusOK || len(env) != 2 || env["DEMO_PUBLIC_KEY"] != "PUBLIC-1" || env["DEMO_TOKEN"] != kernel.SecretMask {
		t.Fatalf("GET status=%d env=%v", code, env)
	}
	code, env = call(http.MethodPut, `{"env":{"DEMO_PUBLIC_KEY":"PUBLIC-2","DEMO_TOKEN":"`+kernel.SecretMask+`"}}`)
	if code != http.StatusOK || env["DEMO_PUBLIC_KEY"] != "PUBLIC-2-saved" || env["DEMO_TOKEN"] != kernel.SecretMask {
		t.Fatalf("PUT status=%d env=%v", code, env)
	}
	if code, _ := call(http.MethodPut, `{"env":{"DEMO_PRIVATE_KEY":"PRIVATE-2"}}`); code != http.StatusBadRequest {
		t.Fatalf("表单外的键须拒绝写入, status=%d", code)
	}
	if code, _ := call(http.MethodPut, `{"env":{"DEMO_PUBLIC_KEY":"bad"}}`); code != http.StatusBadRequest {
		t.Fatalf("保存动作报错须返回 400, status=%d", code)
	}
	saved, err = st.GetBotEnv(context.Background(), user, user)
	if err != nil {
		t.Fatal(err)
	}
	if saved["DEMO_PRIVATE_KEY"] != "PRIVATE-1" || saved["DEMO_PUBLIC_KEY"] != "PUBLIC-2-saved" || saved["DEMO_TOKEN"] != "TOKEN-1" {
		t.Fatalf("PUT 经保存动作写入、掩码保留原值、表单外的键不变: %#v", saved)
	}
}
