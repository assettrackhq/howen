package howen

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

func mediaPayload(kind MediaKind, channel int, ms uint64, data []byte) []byte {
	b := make([]byte, MediaHeaderLen)
	binary.LittleEndian.PutUint16(b[0:2], uint16(kind))
	binary.LittleEndian.PutUint16(b[2:4], uint16(channel))
	binary.LittleEndian.PutUint64(b[4:12], ms)
	return append(b, data...)
}

func TestParseMedia(t *testing.T) {
	const ms = 1484856611000 // 2017-01-19 20:10:11 UTC
	frame := []byte{0x00, 0x00, 0x00, 0x01, 0x67}
	p, err := ParseMedia(mediaPayload(MediaIFrame, 3, ms, frame), nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != MediaIFrame || !p.Kind.Video() {
		t.Errorf("kind is %s", p.Kind)
	}
	if p.Channel != 3 {
		t.Errorf("channel is %d, want 3", p.Channel)
	}
	if !p.Time.Equal(time.UnixMilli(ms)) {
		t.Errorf("time is %s, want %s", p.Time, time.UnixMilli(ms))
	}
	if !bytes.Equal(p.Data, frame) {
		t.Errorf("data is %x, want %x", p.Data, frame)
	}
	if p.EndOfFile() {
		t.Error("a frame with data is being read as the end of a file")
	}
}

// A zero-length packet is how a file transfer ends, and it is the shortest payload that
// is still valid.
func TestParseMediaEndOfFile(t *testing.T) {
	p, err := ParseMedia(mediaPayload(MediaFileData, 0, 0, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.EndOfFile() || p.Kind.Video() {
		t.Errorf("packet reads as %s, end of file %v", p.Kind, p.EndOfFile())
	}
}

func TestParseMediaShort(t *testing.T) {
	whole := mediaPayload(MediaAudio, 1, 1, []byte{1, 2})
	for n := 0; n < MediaHeaderLen; n++ {
		if _, err := ParseMedia(whole[:n], nil); !errors.Is(err, ErrShortMedia) {
			t.Errorf("%d bytes gave %v, want ErrShortMedia", n, err)
		}
	}
}

// The timestamp is absolute: the location only decides how it prints.
func TestParseMediaZone(t *testing.T) {
	const ms = 1484856611000
	payload := mediaPayload(MediaPFrame, 1, ms, nil)
	utc, err := ParseMedia(payload, nil)
	if err != nil {
		t.Fatal(err)
	}
	local, err := ParseMedia(payload, time.FixedZone("CST", 8*60*60))
	if err != nil {
		t.Fatal(err)
	}
	if !utc.Time.Equal(local.Time) {
		t.Errorf("%s and %s are different instants", utc.Time, local.Time)
	}
	if utc.Time.Hour() == local.Time.Hour() {
		t.Error("the location made no difference to how the time reads")
	}
}

func TestMediaKindString(t *testing.T) {
	if got := MediaStatusFrame.String(); got != "status frame" {
		t.Errorf("kind 6 is %q", got)
	}
	if got := MediaKind(99).String(); got != "media kind 99" {
		t.Errorf("an unlisted kind prints as %q", got)
	}
}
