package kernel

import (
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/plugincontract"
)

func TestOmitChannelToolsDropsChannelSkills(t *testing.T) {
	term := Terminal{ID: "lin", OS: "linux", Workspace: "/ws"}
	b := Bundle{Terminal: term, Plugins: []Plugin{
		{Package: plugins.Package{Name: "im-bot", UI: plugins.HostUI{ChannelSlots: plugincontract.ChannelSlotsContribution{Action: "listChannelSlots"}}}},
		{Package: plugins.Package{Name: "im-proxy", UI: plugins.HostUI{WakeSlots: plugincontract.WakeSlotsContribution{Action: "listWakeSlots"}}}},
		{Package: plugins.Package{Name: "files"}},
	}}
	spec := RuntimeSpec{
		Bundle: b,
		Skills: []RuntimeSkill{
			{Name: "plugin", Dir: ".autoai/plugin", Path: "/ws/.autoai/plugin"},
			{Name: "im-bot", Dir: "autoai-plugins/im-bot/skills/im-bot", Path: "/ws/autoai-plugins/im-bot/skills/im-bot"},
			{Name: "im-proxy", Dir: "autoai-plugins/im-proxy/skills/im-proxy", Path: "/ws/autoai-plugins/im-proxy/skills/im-proxy"},
			{Name: "files", Dir: "autoai-plugins/files/skills/files", Path: "/ws/autoai-plugins/files/skills/files"},
		},
		Env: map[string]string{
			"AUTOAI_PLUGIN_ROOT_IM_BOT":   "/ws/autoai-plugins/im-bot",
			"AUTOAI_PLUGIN_ROOT_IM_PROXY": "/ws/autoai-plugins/im-proxy",
			"AUTOAI_PLUGIN_ROOT_FILES":    "/ws/autoai-plugins/files",
			"AUTOAI_PLUGIN_ROOTS":         "/ws/autoai-plugins/files:/ws/autoai-plugins/im-bot:/ws/autoai-plugins/im-proxy",
			"AUTOAI_SKILL_DIR_IM_BOT":     "/ws/autoai-plugins/im-bot/skills/im-bot",
			"AUTOAI_SKILL_DIR_IM_PROXY":   "/ws/autoai-plugins/im-proxy/skills/im-proxy",
			"AUTOAI_SKILL_DIR_FILES":      "/ws/autoai-plugins/files/skills/files",
			"CWD":                         "work",
		},
	}
	got := OmitChannelTools(spec)
	if len(got.Skills) != 2 || got.Skills[0].Name != "plugin" || got.Skills[1].Name != "files" {
		t.Fatalf("skills=%+v", got.Skills)
	}
	if got.Env["AUTOAI_PLUGIN_ROOT_FILES"] != "/ws/autoai-plugins/files" || got.Env["AUTOAI_SKILL_DIR_FILES"] == "" || got.Env["CWD"] != "work" {
		t.Fatalf("kept env=%v", got.Env)
	}
	if got.Env["AUTOAI_PLUGIN_ROOTS"] != "/ws/autoai-plugins/files" {
		t.Fatalf("roots=%q", got.Env["AUTOAI_PLUGIN_ROOTS"])
	}
	for _, key := range []string{
		"AUTOAI_PLUGIN_ROOT_IM_BOT", "AUTOAI_PLUGIN_ROOT_IM_PROXY",
		"AUTOAI_SKILL_DIR_IM_BOT", "AUTOAI_SKILL_DIR_IM_PROXY",
	} {
		if _, ok := got.Env[key]; ok {
			t.Fatalf("still has %s", key)
		}
	}
	if _, ok := spec.Env["AUTOAI_PLUGIN_ROOT_IM_BOT"]; !ok {
		t.Fatal("OmitChannelTools mutated the input env")
	}
}

func TestOmitChannelToolsKeepsSpecWithoutChannelPlugins(t *testing.T) {
	spec := RuntimeSpec{
		Bundle: Bundle{Plugins: []Plugin{{Package: plugins.Package{Name: "files"}}}},
		Skills: []RuntimeSkill{{Name: "files"}},
		Env:    map[string]string{"CWD": "work"},
	}
	got := OmitChannelTools(spec)
	if len(got.Skills) != 1 || got.Env["CWD"] != "work" {
		t.Fatalf("spec=%+v", got)
	}
}

func TestWithoutChannelSubscribers(t *testing.T) {
	pkgs := []plugins.Package{
		{Name: "im-bot", UI: plugins.HostUI{ChannelSlots: plugincontract.ChannelSlotsContribution{Action: "list"}}},
		{Name: "files"},
	}
	subs := []Subscriber{
		{Plugin: "im-bot", Action: "reply"},
		{Plugin: "files", Action: "open"},
	}
	got := WithoutChannelSubscribers(subs, pkgs)
	if len(got) != 1 || got[0].Plugin != "files" {
		t.Fatalf("subs=%+v", got)
	}
	if len(subs) != 2 {
		t.Fatal("input mutated")
	}
}
