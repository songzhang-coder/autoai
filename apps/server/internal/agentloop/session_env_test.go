package agentloop

import (
	"context"
	"encoding/json"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"autoai/agent/internal/agentloop/llm"
	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/plugintest"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/desktop/desktoptest"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/runner"
)

// writePluginPackage 在工作空间 ws 的 autoai-plugins/<name>/ 写一个插件克隆，返回插件目录。
func writePluginPackage(t *testing.T, ws, name, version string, skills ...string) string {
	t.Helper()
	root := filepath.Join(ws, plugins.WorkspaceDir, name)
	manifest, err := json.Marshal(map[string]any{"name": name, "version": version, "skills": "./skills/", "autoai": map[string]any{"apiVersion": "3"}})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{".codex-plugin/plugin.json": string(manifest)}
	for _, skill := range skills {
		files["skills/"+skill+"/SKILL.md"] = "# " + skill + "\n"
	}
	plugintest.Write(t, root, files)
	return root
}

// localDesk 以 ws 为工作空间根的本机终端。
func localDesk(ws string) desktop.Desktop { return desktoptest.NewLocalDesktop("test-user", ws) }

var testModel = kernel.RuntimeModel{Protocol: "openai", BaseURL: "https://m.test/v1", Name: "m-1", APIKey: "k-1", AuthToken: "t-1"}

// envSnapshot 只带会话环境与测试模型的运行时输入。
func envSnapshot(env map[string]string) runner.RuntimeConfigSnapshot {
	return runner.RuntimeConfigSnapshot{Spec: kernel.RuntimeSpec{Env: env, Model: testModel}}
}

// bundleSnapshot 与内核同口径组成运行时输入：插件在工作空间 ws 的 autoai-plugins/<插件>/，技能与插件目录键都是终端上的路径。
func bundleSnapshot(t *testing.T, ws string, names ...string) runner.RuntimeConfigSnapshot {
	t.Helper()
	term := kernel.Terminal{ID: "term-linux", OS: "linux", Workspace: ws}
	bundle := kernel.Bundle{User: "test-user", Terminal: term}
	spec := kernel.RuntimeSpec{Model: testModel, Env: map[string]string{}}
	for _, name := range names {
		p := kernel.Plugin{Commit: "test", Package: plugintest.Load(t, filepath.Join(ws, plugins.WorkspaceDir, name))}
		bundle.Plugins = append(bundle.Plugins, p)
		spec.Env[kernel.PluginRootEnvPrefix+kernel.EnvName(name)] = term.Path(p.Dir())
		for _, sk := range p.Package.Skills {
			dir := path.Join(p.Dir(), sk.Dir)
			spec.Skills = append(spec.Skills, kernel.RuntimeSkill{Name: sk.Name, Description: sk.Description, Dir: dir, Path: term.Path(dir)})
			spec.Env[kernel.SkillDirEnvPrefix+kernel.EnvName(sk.Name)] = term.Path(dir)
		}
	}
	spec.Bundle = bundle
	return runner.RuntimeConfigSnapshot{Spec: spec}
}

// TestOpenProjectsPluginDirEnv 运行时输入里的插件目录键换成终端路径后进入工具环境，提示词说明其用法。
func TestOpenProjectsPluginDirEnv(t *testing.T) {
	ws := t.TempDir()
	root := writePluginPackage(t, ws, "deploy", "1.3.8", "deploy")
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-plugin-env",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  bundleSnapshot(t, ws, "deploy"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check := func(stage string) {
		t.Helper()
		if got, want := s.config().env["AUTOAI_PLUGIN_ROOT_DEPLOY"], root; got != want {
			t.Fatalf("%s: AUTOAI_PLUGIN_ROOT_DEPLOY=%q want %q", stage, got, want)
		}
		if got, want := s.config().env["AUTOAI_SKILL_DIR_DEPLOY"], filepath.Join(root, "skills", "deploy"); got != want {
			t.Fatalf("%s: AUTOAI_SKILL_DIR_DEPLOY=%q want %q", stage, got, want)
		}
		if prompt := s.config().systemPrompt; !strings.Contains(prompt, "AUTOAI_SKILL_DIR_") || !strings.Contains(prompt, "- deploy") {
			t.Fatalf("%s: system prompt must list skills and explain the injected dirs:\n%s", stage, prompt)
		}
	}
	check("open")
	if err := s.ApplyRuntimeSnapshot(context.Background(), bundleSnapshot(t, ws, "deploy")); err != nil {
		t.Fatal(err)
	}
	check("reload")
}

func TestMergeRuntimeEnvUpdatesPromptEnv(t *testing.T) {
	s := &Session{}
	if err := s.MergeRuntimeEnv(map[string]string{"DECIDE_PENDING": "一项", "GONE": "x"}); err != nil {
		t.Fatal(err)
	}
	if err := s.MergeRuntimeEnv(map[string]string{"GONE": " "}); err != nil {
		t.Fatal(err)
	}
	env := s.config().env
	if env["DECIDE_PENDING"] != "一项" {
		t.Fatalf("pending=%q", env["DECIDE_PENDING"])
	}
	if _, ok := env["GONE"]; ok {
		t.Fatal("deleted key remains")
	}
	if err := s.MergeRuntimeEnv(map[string]string{kernel.KeyModelProviderID: "z-ai/glm-5.3-flash"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.config().env[kernel.KeyModelProviderID]; ok {
		t.Fatal("model record id entered the model env")
	}
}

// TestToolEnvOmitsModelCredentials 模型凭据只进 LLM 配置，bash 等工具拿到的环境不含凭据。
func TestToolEnvOmitsModelCredentials(t *testing.T) {
	ws := t.TempDir()
	writePluginPackage(t, ws, "deploy", "1.3.8", "deploy")
	s, err := Open(context.Background(), OpenOptions{
		SessionID: "s-tool-env",
		CWD:       ws,
		Desktop:   localDesk(ws),
		Snapshot:  bundleSnapshot(t, ws, "deploy"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, value := range s.toolContext().Env {
		if value == testModel.APIKey || value == testModel.AuthToken {
			t.Fatalf("tool env carries a model credential: %v", s.toolContext().Env)
		}
	}
	if st, ok := s.config().streamer.(llm.OpenAIStreamer); !ok || st.Config.APIKey != "k-1" || st.Config.AuthToken != "t-1" {
		t.Fatalf("streamer=%#v", s.config().streamer)
	}
}
