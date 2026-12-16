package howen

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestAppendFrameHeader(t *testing.T) {
	body := []byte(`{"ss":"s","ct":"0x07af"}`)
	out, err := AppendFrame(nil, StatusSubscribe, body)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{ID, Version, 0x40, 0x40, byte(len(body)), 0, 0, 0}
	if !bytes.Equal(out[:HeaderLen], want) {
		t.Errorf("header is % x, want % x", out[:HeaderLen], want)
	}
	if !bytes.Equal(out[HeaderLen:], body) {
		t.Errorf("payload is %q, want %q", out[HeaderLen:], body)
	}
}

func TestParseFrameRoundTrip(t *testing.T) {
	body := []byte("payload")
	out, err := AppendFrame(nil, MediaData, body)
	if err != nil {
		t.Fatal(err)
	}
	// A second frame behind the first: n says where it starts.
	out, err = AppendFrame(out, Heartbeat, nil)
	if err != nil {
		t.Fatal(err)
	}

	f, n, err := ParseFrame(out)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != MediaData {
		t.Errorf("type is %s, want %s", f.Type, MediaData)
	}
	if !bytes.Equal(f.Payload, body) {
		t.Errorf("payload is %q, want %q", f.Payload, body)
	}
	if n != HeaderLen+len(body) {
		t.Fatalf("frame took %d bytes, want %d", n, HeaderLen+len(body))
	}

	f, n, err = ParseFrame(out[n:])
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != Heartbeat || len(f.Payload) != 0 || n != HeaderLen {
		t.Errorf("second frame is %s with %d bytes in %d, want %s with 0 in %d",
			f.Type, len(f.Payload), n, Heartbeat, HeaderLen)
	}
}

func TestParseFrameShort(t *testing.T) {
	whole, err := AppendFrame(nil, StatusData, []byte("abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	// Every prefix of a frame is incomplete rather than wrong: the caller should read
	// more, not close the connection.
	for i := 0; i < len(whole); i++ {
		if _, _, err := ParseFrame(whole[:i]); !errors.Is(err, ErrShortFrame) {
			t.Errorf("%d bytes gave %v, want ErrShortFrame", i, err)
		}
	}
}

func TestParseFrameBadHeader(t *testing.T) {
	for _, tc := range []struct {
		name string
		buf  []byte
	}{
		{"wrong id", []byte{'G', Version, 0x01, 0x10, 0, 0, 0, 0}},
		{"wrong version", []byte{ID, 2, 0x01, 0x10, 0, 0, 0, 0}},
	} {
		if _, n, err := ParseFrame(tc.buf); !errors.Is(err, ErrHeader) || n != 0 {
			t.Errorf("%s gave (%d, %v), want (0, ErrHeader)", tc.name, n, err)
		}
	}
}

func TestParseFramePayloadTooLarge(t *testing.T) {
	buf := []byte{ID, Version, 0x11, 0x00, 0, 0, 0, 0}
	binary.LittleEndian.PutUint32(buf[4:8], MaxPayload+1)
	if _, _, err := ParseFrame(buf); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("parse gave %v, want ErrPayloadTooLarge", err)
	}
	if _, err := AppendFrame(nil, MediaData, make([]byte, MaxPayload+1)); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("append gave %v, want ErrPayloadTooLarge", err)
	}
}

func TestResync(t *testing.T) {
	frame, err := AppendFrame(nil, StatusData, []byte("body"))
	if err != nil {
		t.Fatal(err)
	}
	junk := []byte{ID, 0x09, 0xff, 0xff} // an H whose version byte rules it out
	buf := append(junk, frame...)
	if got := Resync(buf); got != len(junk) {
		t.Errorf("resync found %d, want %d", got, len(junk))
	}
	if _, _, err := ParseFrame(buf[Resync(buf):]); err != nil {
		t.Errorf("the frame at the resync point did not parse: %v", err)
	}

	// A reserved type is not a frame this protocol can carry, so an H in front of one
	// is not a candidate.
	if got := Resync([]byte{0x00, ID, Version, 0x00, 0x70}); got != -1 {
		t.Errorf("resync found %d in a reserved type, want -1", got)
	}
	// An H in the last three bytes cannot be ruled out yet.
	if got := Resync([]byte{0x00, 0x00, ID, Version}); got != 2 {
		t.Errorf("resync found %d at the end of the buffer, want 2", got)
	}
	if got := Resync([]byte{ID, Version, 0x01, 0x10}); got != -1 {
		t.Errorf("resync found %d, want -1: it must always move forward", got)
	}
}

func TestResyncRulesOut(t *testing.T) {
	good, err := AppendFrame(nil, StatusData, nil)
	if err != nil {
		t.Fatal(err)
	}
	oversized := []byte{0xff, ID, Version, 0x41, 0x10, 0xff, 0xff, 0xff, 0xff}
	if got := Resync(append(oversized, good...)); got != len(oversized) {
		t.Errorf("resync found %d past an oversized length, want %d", got, len(oversized))
	}
	if got := Resync([]byte{0xff, ID, 0x02}); got != -1 {
		t.Errorf("resync found %d at a wrong version byte, want -1", got)
	}
	if got := Resync([]byte{0xff, ID}); got != 1 {
		t.Errorf("resync found %d at a lone H, want 1", got)
	}
}

func TestFrameReader(t *testing.T) {
	var stream []byte
	for _, body := range []string{"first", "second", ""} {
		var err error
		stream, err = AppendFrame(stream, StatusData, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
	}
	// One byte at a time, to prove the reader does not depend on read boundaries.
	fr := NewFrameReader(&byteAtATime{b: stream})
	for _, want := range []string{"first", "second", ""} {
		f, err := fr.Next()
		if err != nil {
			t.Fatalf("reading %q: %v", want, err)
		}
		if string(f.Payload) != want {
			t.Errorf("payload is %q, want %q", f.Payload, want)
		}
	}
	if _, err := fr.Next(); !errors.Is(err, io.EOF) {
		t.Errorf("end of stream gave %v, want io.EOF", err)
	}
}

func TestFrameReaderBadHeader(t *testing.T) {
	fr := NewFrameReader(bytes.NewReader([]byte{'G', Version, 0, 0, 0, 0, 0, 0}))
	if _, err := fr.Next(); !errors.Is(err, ErrHeader) {
		t.Errorf("reader gave %v, want ErrHeader", err)
	}
}

// byteAtATime hands out one byte per Read.
type byteAtATime struct {
	b []byte
	i int
}

func (r *byteAtATime) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = r.b[r.i]
	r.i++
	return 1, nil
}

func TestTypeDirection(t *testing.T) {
	for _, tc := range []struct {
		t    Type
		want Direction
	}{
		{Heartbeat, Bidirectional},
		{MediaData, Bidirectional},
		{Register, FromDevice},
		{StatusData, FromDevice},
		{StatusSubscribe, ToDevice},
		{DiskFormat, ToDevice},
		{0x7000, Reserved},
		{0xffff, Reserved},
	} {
		if got := tc.t.Direction(); got != tc.want {
			t.Errorf("%s is %s, want %s", tc.t, got, tc.want)
		}
	}
}

func TestTypeString(t *testing.T) {
	if got, want := StatusData.String(), "StatusData (0x1041)"; got != want {
		t.Errorf("String is %q, want %q", got, want)
	}
	if got, want := Type(0x1234).String(), "Type(0x1234)"; got != want {
		t.Errorf("an unknown type prints %q, want %q", got, want)
	}
}
