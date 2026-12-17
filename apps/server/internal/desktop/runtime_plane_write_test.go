package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"testing"
)

func TestRuntimePlaneWriteChunksLargeFile(t *testing.T) {
	reg := NewDeviceRegistry()
	var types []string
	var sizes []int
	reg.Upsert(DeviceInfo{
		DeviceID: "d1", UserID: "u1", Kind: DeviceKindClient,
		WorkspaceRoot: "/home/autoai",
	}, func(msg any) error {
		m, _ := msg.(map[string]any)
		typ := asMapString(m, "type")
		if typ == "runtime.fs.write" || typ == "runtime.fs.append" {
			types = append(types, typ)
			raw, err := base64.StdEncoding.DecodeString(asMapString(m, "data"))
			if err != nil {
				t.Errorf("base64: %v", err)
			}
			sizes = append(sizes, len(raw))
			go reg.HandleRPCResult(asMapString(m, "requestId"), map[string]any{"ok": true})
		}
		return nil
	})
	p := runtimePlane{reg: reg, deviceID: "d1", root: "/home/autoai"}
	data := bytes.Repeat([]byte("a"), fsWriteChunkBytes+100)
	if err := p.Write(context.Background(), "big.bin", data); err != nil {
		t.Fatal(err)
	}
	if len(types) != 2 || types[0] != "runtime.fs.write" || types[1] != "runtime.fs.append" {
		t.Fatalf("types=%v", types)
	}
	if sizes[0] != fsWriteChunkBytes || sizes[1] != 100 {
		t.Fatalf("sizes=%v", sizes)
	}
}

func TestRuntimePlaneWriteSmallFileSingleRPC(t *testing.T) {
	reg := NewDeviceRegistry()
	var types []string
	reg.Upsert(DeviceInfo{
		DeviceID: "d1", UserID: "u1", Kind: DeviceKindClient,
		WorkspaceRoot: "/home/autoai",
	}, func(msg any) error {
		m, _ := msg.(map[string]any)
		typ := asMapString(m, "type")
		if typ == "runtime.fs.write" || typ == "runtime.fs.append" {
			types = append(types, typ)
			go reg.HandleRPCResult(asMapString(m, "requestId"), map[string]any{"ok": true})
		}
		return nil
	})
	p := runtimePlane{reg: reg, deviceID: "d1", root: "/home/autoai"}
	if err := p.Write(context.Background(), "tiny.txt", []byte("hi")); err != nil {
		t.Fatal(err)
	}
	if len(types) != 1 || types[0] != "runtime.fs.write" {
		t.Fatalf("types=%v", types)
	}
}
