package kernel

import (
	"encoding/json"
	"errors"
	"sort"
	"testing"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/plugincontract"
)

// TestCapabilitiesMatchContract 内核能力表与契约 PluginCapabilities 的枚举逐项一致。
func TestCapabilitiesMatchContract(t *testing.T) {
	var doc struct {
		Defs map[string]struct {
			Properties map[string]struct {
				Items struct {
					Enum []string `json:"enum"`
				} `json:"items"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(plugincontract.SchemaJSON, &doc); err != nil {
		t.Fatal(err)
	}
	var want []string
	for group, prop := range doc.Defs["PluginCapabilities"].Properties {
		for _, item := range prop.Items.Enum {
			want = append(want, group+"."+item)
		}
	}
	var got []string
	for _, c := range Capabilities {
		got = append(got, string(c))
	}
	sort.Strings(want)
	sort.Strings(got)
	if len(want) == 0 || len(want) != len(got) {
		t.Fatalf("contract=%v kernel=%v", want, got)
	}
	for i := range want {
		if want[i] != got[i] {
			t.Fatalf("contract=%v kernel=%v", want, got)
		}
	}
}

func grantBundle() Bundle {
	center := plugins.Package{Name: "center"}
	center.Manifest.AutoAI.Capabilities.Host = []string{"plugins"}
	files := plugins.Package{Name: "files"}
	files.Manifest.AutoAI.Capabilities.Workspace = []string{"read", "write"}
	b := Bundle{}
	for _, pkg := range []plugins.Package{center, files, {Name: "plain"}} {
		b.Plugins = append(b.Plugins, Plugin{Package: pkg, Grants: grantsOf(pkg.Manifest)})
	}
	return b
}

func TestAllowCapabilities(t *testing.T) {
	b := grantBundle()
	cases := []struct {
		caller string
		cap    Capability
		ok     bool
	}{
		{"files", CapWorkspaceRead, true},
		{"files", CapWorkspaceWrite, true},
		{"files", CapWorkspaceDelete, false},
		{"plain", CapWorkspaceRead, false},
		{"center", CapHostPlugins, true},
		{"plain", CapProcessPTY, false},
		{"", CapProcessPTY, true},
		{"ghost", CapWorkspaceRead, false},
	}
	for _, c := range cases {
		err := b.Allow(c.caller, c.cap, "")
		if (err == nil) != c.ok {
			t.Fatalf("Allow(%q,%s) err=%v want ok=%v", c.caller, c.cap, err, c.ok)
		}
	}
}

func TestAllowInvoke(t *testing.T) {
	b := grantBundle()
	cases := []struct {
		caller, target string
		ok             bool
	}{
		{"plain", "plain", true},
		{"center", "files", true},
		{"", "files", true},
		{"plain", "files", false},
		{"files", "center", false},
		{"center", "ghost", false},
		{"", "ghost", false},
	}
	for _, c := range cases {
		err := b.Allow(c.caller, CapInvoke, c.target)
		if (err == nil) != c.ok {
			t.Fatalf("Allow(%q, invoke, %q) err=%v want ok=%v", c.caller, c.target, err, c.ok)
		}
	}
	var denied ErrNotGranted
	if err := b.Allow("plain", CapInvoke, "files"); !errors.As(err, &denied) || denied.Target != "files" {
		t.Fatalf("expected ErrNotGranted, got %v", err)
	}
}

func TestGrantsNeverNil(t *testing.T) {
	if g := grantsOf(plugins.Manifest{}); g == nil {
		t.Fatal("grants must serialize as []")
	}
}
