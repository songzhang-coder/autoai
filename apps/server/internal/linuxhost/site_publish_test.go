package linuxhost

import (
	"os"
	"testing"
)

func TestSitePublishPortRangeDefaults(t *testing.T) {
	t.Setenv("AUTOAI_DESK_PUBLISH_PORT_BASE", "")
	t.Setenv("AUTOAI_DESK_PUBLISH_PORT_SPAN", "")
	base, span := sitePublishPortRange()
	if base != defaultSitePublishPortBase || span != defaultSitePublishPortSpan {
		t.Fatalf("got %d/%d", base, span)
	}
}

func TestSitePublishPortRangeEnv(t *testing.T) {
	t.Setenv("AUTOAI_DESK_PUBLISH_PORT_BASE", "20000")
	t.Setenv("AUTOAI_DESK_PUBLISH_PORT_SPAN", "100")
	base, span := sitePublishPortRange()
	if base != 20000 || span != 100 {
		t.Fatalf("got %d/%d", base, span)
	}
}

func TestSitePublishHostOrder(t *testing.T) {
	t.Setenv("AUTOAI_DESK_PUBLISH_HOST", "desk.example")
	t.Setenv("AUTOAI_HTTP_ORIGIN", "http://10.1.2.3:8765")
	t.Setenv("AUTH_PUBLIC_URL", "https://autoai.example.com")
	if got := sitePublishHost(); got != "desk.example" {
		t.Fatalf("explicit host: %q", got)
	}
	_ = os.Unsetenv("AUTOAI_DESK_PUBLISH_HOST")
	t.Setenv("AUTOAI_DESK_PUBLISH_HOST", "")
	if got := sitePublishHost(); got != "10.1.2.3" {
		t.Fatalf("http origin: %q", got)
	}
}

func TestAllocateSitePublishPortPrefer(t *testing.T) {
	// 无 docker 占用时 prefer 应直接返回（若口可听）。
	base, _ := sitePublishPortRange()
	prefer := base + 3
	got, err := allocateSitePublishPort(prefer, nil)
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if got != prefer {
		t.Fatalf("prefer %d got %d", prefer, got)
	}
}

func TestIsDockerPortConflict(t *testing.T) {
	if !isDockerPortConflict("Bind for 0.0.0.0:19080 failed: port is already allocated") {
		t.Fatal("expected conflict")
	}
	if !isDockerPortConflict("failed to set up container networking: Bind for 127.0.0.1:17080 failed") {
		t.Fatal("expected networking conflict")
	}
	if isDockerPortConflict("Unable to find image") {
		t.Fatal("image miss is not port conflict")
	}
}

func TestContainerStartableStatuses(t *testing.T) {
	// 无 docker 时 skip；有则用假名应 false。
	if !containerStartable("autoai-desk-does-not-exist-xyz") {
		return
	}
	t.Fatal("missing container must not be startable")
}

func TestDesktopReuseOKPublishPorts(t *testing.T) {
	if !desktopReuseOK(true, true, true, []int{19085, 19095}, []int{19085}) {
		t.Fatal("have-superset must reuse")
	}
	if desktopReuseOK(true, true, true, []int{19085}, []int{19085, 19095}) {
		t.Fatal("missing wanted port must not reuse")
	}
	if !desktopReuseOK(true, true, true, []int{19085}, nil) {
		t.Fatal("no wanted ports must reuse")
	}
	if desktopReuseOK(true, false, true, []int{19085}, []int{19085}) {
		t.Fatal("token mismatch must not reuse")
	}
}

func TestPublishPortsCovered(t *testing.T) {
	if !publishPortsCovered([]int{19085, 19095}, []int{19095}) {
		t.Fatal("expected covered")
	}
	if publishPortsCovered([]int{19085}, []int{19095}) {
		t.Fatal("expected missing")
	}
}
