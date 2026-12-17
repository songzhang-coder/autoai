package desktop

import (
	"strings"
	"testing"
)

func TestDevicePayloadCatalog(t *testing.T) {
	found := false
	for _, pl := range devicePayloadCatalog() {
		if pl.Name == "" || pl.Version == "" || len(pl.Content) == 0 {
			t.Fatalf("payload incomplete: %+v", pl)
		}
		if pl.Name == DesktopInstallPayloadName {
			found = true
			if pl.Version != DesktopInstallPayloadVersion {
				t.Fatalf("desktop-install version %q != const %q", pl.Version, DesktopInstallPayloadVersion)
			}
			if !pl.RunOnSync {
				t.Fatal("desktop-install should RunOnSync")
			}
			if !strings.Contains(string(pl.Content), "ensure_prefix_bins") {
				t.Fatal("desktop-install content missing ensure_prefix_bins")
			}
		}
	}
	if !found {
		t.Fatal("desktop-install payload missing from catalog")
	}
}

func TestDeviceNeedsPayloadSync(t *testing.T) {
	id := "rt-payloadsynctest0001"
	devicePayloadSynced.Delete(id)
	if !DeviceNeedsPayloadSync(id) {
		t.Fatal("unset device should need sync")
	}
	markDevicePayloadSynced(id)
	if DeviceNeedsPayloadSync(id) {
		t.Fatal("marked device should not need sync")
	}
	devicePayloadSynced.Delete(id)
}

func TestPayloadApplies(t *testing.T) {
	pl := DevicePayload{
		Name:        "x",
		MatchOS:     []string{"linux"},
		RequireCaps: []string{CapDesktop},
	}
	if payloadApplies(DeviceInfo{OS: "windows", Capabilities: []string{CapDesktop}}, pl) {
		t.Fatal("windows should not match linux payload")
	}
	if payloadApplies(DeviceInfo{OS: "linux", Capabilities: []string{"exec"}}, pl) {
		t.Fatal("missing desktop cap should not match")
	}
	if !payloadApplies(DeviceInfo{OS: "linux", Capabilities: []string{CapDesktop, "exec"}}, pl) {
		t.Fatal("linux+desktop should match")
	}
	if !payloadApplies(DeviceInfo{OS: "", Capabilities: []string{CapDesktop}}, pl) {
		t.Fatal("empty os with desktop cap should still match")
	}
}
