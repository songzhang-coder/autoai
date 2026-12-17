package desktop

import (
	"encoding/binary"
	"testing"
)

func TestParseLiveJPEG(t *testing.T) {
	jpeg := []byte{
		0xff, 0xd8,
		0xff, 0xc0, 0x00, 0x0b, 0x08,
		0x00, 0x02,
		0x00, 0x03,
		0x01, 0x01, 0x11, 0x00,
		0xff, 0xd9,
	}
	buf := make([]byte, 11+len(jpeg))
	buf[0] = 1
	buf[1] = 0
	binary.BigEndian.PutUint32(buf[2:6], 4)
	binary.BigEndian.PutUint32(buf[6:10], 90)
	buf[10] = 1
	copy(buf[11:], jpeg)
	frame, ok := parseLiveJPEG(buf)
	if !ok {
		t.Fatal("parse")
	}
	if frame.Seq != 4 || frame.TS != 90 || frame.W != 3 || frame.H != 2 {
		t.Fatalf("frame=%+v", frame)
	}
}

func TestLatestFrameReplaces(t *testing.T) {
	p := &livePair{poke: make(chan struct{}, 1)}
	p.store(LiveFrame{Seq: 1, TS: 1, W: 8, H: 8, JPEG: []byte{1}})
	p.store(LiveFrame{Seq: 2, TS: 2, W: 8, H: 8, JPEG: []byte{2}})
	got, ok := p.latest()
	if !ok || got.Seq != 2 || len(got.JPEG) != 1 || got.JPEG[0] != 2 {
		t.Fatalf("latest=%+v ok=%v", got, ok)
	}
	if len(p.poke) != 1 {
		t.Fatalf("poke queued %d", len(p.poke))
	}
}
