package howen

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"
)

// allocated reports how many bytes f allocates in total, collected garbage included.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestFileListCap(t *testing.T) {
	array := func(n int) []byte {
		return []byte("[" + strings.TrimSuffix(strings.Repeat("{},", n), ",") + "]")
	}

	var l FileList
	if err := json.Unmarshal(array(MaxFiles), &l); err != nil || len(l) != MaxFiles {
		t.Fatalf("a list of exactly MaxFiles gave %d files, %v", len(l), err)
	}

	// 16 MiB of empty objects is the largest frame the reader accepts. Decoding it into
	// a slice first took gigabytes.
	huge := array(MaxPayload / 3)
	var err error
	got := allocated(func() { err = json.Unmarshal(huge, &l) })
	if !errors.Is(err, ErrTooMany) {
		t.Fatalf("%d files gave %v, want ErrTooMany", MaxPayload/3, err)
	}
	if got > 64<<20 {
		t.Errorf("refusing the list allocated %d MiB", got>>20)
	}
}

func TestFileListEdges(t *testing.T) {
	for in, want := range map[string]int{`[]`: 0, `null`: 0, `{"fn":"a"}`: 1, `[{"fn":"a"},{"fn":"b"}]`: 2} {
		var l FileList
		if err := json.Unmarshal([]byte(in), &l); err != nil || len(l) != want {
			t.Errorf("%s gave %d files, %v, want %d", in, len(l), err, want)
		}
	}
	for _, in := range []string{`[{"fn":"a"},`, `[1]`, `[{"fn":"a"} {"fn":"b"}]`} {
		var l FileList
		if err := json.Unmarshal([]byte(in), &l); err == nil {
			t.Errorf("%s decoded to %v, want an error", in, l)
		}
	}
}

func TestChannelListBounds(t *testing.T) {
	var l ChannelList
	if err := json.Unmarshal([]byte(`"1;2;;64;"`), &l); err != nil || len(l) != 3 || l[2] != 64 {
		t.Fatalf(`"1;2;;64;" gave %v, %v`, l, err)
	}

	var all []string
	for i := 1; i <= MaxChannels; i++ {
		all = append(all, "1")
	}
	if err := json.Unmarshal([]byte(`"`+strings.Join(all, ";")+`"`), &l); err != nil || len(l) != MaxChannels {
		t.Fatalf("MaxChannels channels gave %d, %v", len(l), err)
	}
	if err := json.Unmarshal([]byte(`"`+strings.Join(all, ";")+`;1"`), &l); !errors.Is(err, ErrTooMany) {
		t.Errorf("one channel too many gave %v, want ErrTooMany", err)
	}

	for _, in := range []string{`"-5;99999999999"`, `"0"`, `"65"`, `"-1"`, `"1;x"`} {
		if err := json.Unmarshal([]byte(in), &l); err == nil {
			t.Errorf("%s decoded to %v, want an error", in, l)
		}
	}

	// Empty entries are skipped, so a long run of separators is not a long list.
	var err error
	huge := `"` + strings.Repeat(";", MaxPayload) + `"`
	got := allocated(func() { err = json.Unmarshal([]byte(huge), &l) })
	if err != nil || len(l) != 0 {
		t.Errorf("a run of separators gave %v, %v", l, err)
	}
	if got > 64<<20 {
		t.Errorf("a run of separators allocated %d MiB", got>>20)
	}
}

// A header alone must not make the reader allocate what it declares.
func TestFrameReaderDeclaredLength(t *testing.T) {
	header := []byte{ID, Version, byte(MediaData), byte(MediaData >> 8), 0, 0, 0, 1} // 16 MiB
	if binary.LittleEndian.Uint32(header[4:8]) != MaxPayload {
		t.Fatal("the header is not declaring MaxPayload")
	}
	fr := NewFrameReader(bytes.NewReader(append(header, 1, 2, 3)))
	var err error
	got := allocated(func() { _, err = fr.Next() })
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("a truncated frame gave %v, want io.ErrUnexpectedEOF", err)
	}
	if got > 1<<20 {
		t.Errorf("a header and three bytes allocated %d KiB", got>>10)
	}
}

func TestFrameReaderDropsLargeBuffer(t *testing.T) {
	big, err := AppendFrame(nil, MediaData, make([]byte, 4*retain))
	if err != nil {
		t.Fatal(err)
	}
	small, err := AppendFrame(nil, Heartbeat, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	fr := NewFrameReader(bytes.NewReader(append(big, small...)))
	f, err := fr.Next()
	if err != nil || len(f.Payload) != 4*retain {
		t.Fatalf("big frame: %d bytes, %v", len(f.Payload), err)
	}
	f, err = fr.Next()
	if err != nil || string(f.Payload) != "x" {
		t.Fatalf("small frame: %q, %v", f.Payload, err)
	}
	if fr.buf.Cap() > retain {
		t.Errorf("the reader still holds %d bytes after a one-byte frame", fr.buf.Cap())
	}
}

func TestFrameReaderEndOfStream(t *testing.T) {
	frame, _ := AppendFrame(nil, Heartbeat, []byte("payload"))
	// A clean end falls between frames; a header that promised bytes and got none is cut.
	if _, err := NewFrameReader(bytes.NewReader(nil)).Next(); err != io.EOF {
		t.Errorf("empty stream gave %v, want io.EOF", err)
	}
	if _, err := NewFrameReader(bytes.NewReader(frame[:HeaderLen])).Next(); err != io.ErrUnexpectedEOF {
		t.Errorf("header only gave %v, want io.ErrUnexpectedEOF", err)
	}
	if _, err := NewFrameReader(bytes.NewReader(frame[:HeaderLen+3])).Next(); err != io.ErrUnexpectedEOF {
		t.Errorf("partial payload gave %v, want io.ErrUnexpectedEOF", err)
	}
}

// statusWith builds a status payload with a one-byte session and the given blocks.
func statusWith(content Content, clock [6]byte, blocks ...byte) []byte {
	b := []byte{1, 's'}
	b = append(b, clock[:]...)
	b = binary.LittleEndian.AppendUint16(b, uint16(content))
	return append(b, blocks...)
}

func TestStatusTimeRange(t *testing.T) {
	ok := [6]byte{18, 2, 28, 23, 59, 59}
	if st, err := ParseStatus(statusWith(0, ok), time.UTC); err != nil || st.Time.Day() != 28 {
		t.Fatalf("a valid time gave %v, %v", st.Time, err)
	}
	if _, err := ParseStatus(statusWith(0, [6]byte{20, 2, 29, 0, 0, 0}), time.UTC); err != nil {
		t.Errorf("29 February 2020 gave %v", err)
	}
	for name, clock := range map[string][6]byte{
		"month 0":            {18, 0, 1, 0, 0, 0},
		"month 13":           {18, 13, 1, 0, 0, 0},
		"day 0":              {18, 1, 0, 0, 0, 0},
		"day 32":             {18, 1, 32, 0, 0, 0},
		"31 April":           {18, 4, 31, 0, 0, 0},
		"29 February, 2018":  {18, 2, 29, 0, 0, 0},
		"hour 24":            {18, 1, 1, 24, 0, 0},
		"minute 60":          {18, 1, 1, 0, 60, 0},
		"second 60":          {18, 1, 1, 0, 0, 60},
		"all bytes set":      {255, 255, 255, 255, 255, 255},
		"cleared (all zero)": {0, 0, 0, 0, 0, 0},
	} {
		st, err := ParseStatus(statusWith(0, clock), time.UTC)
		if !errors.Is(err, ErrStatusInvalid) {
			t.Errorf("%s gave %v (time %s), want ErrStatusInvalid", name, err, st.Time)
		}
	}
}

// The device does not know the reader's zone, so a time that falls in the zone's skipped
// hour is a valid reading and not a corrupt field.
func TestStatusTimeInSkippedHour(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	if _, err := ParseStatus(statusWith(0, [6]byte{18, 3, 11, 2, 30, 0}), ny); err != nil {
		t.Errorf("02:30 on the night the clocks went forward gave %v", err)
	}
}

// locationBlock is the 26-byte location block; the caller sets the fields under test.
func locationBlock(info, heading byte, lonDeg byte, lonMin uint32, latDeg byte, latMin uint32) []byte {
	b := []byte{info, 1, 18, 1, 1, 0, 0, 0, heading, 8, 0, 0, 0, 0, 0, 0, lonDeg}
	b = binary.LittleEndian.AppendUint32(b, lonMin)
	b = append(b, latDeg)
	return binary.LittleEndian.AppendUint32(b, latMin)
}

func TestStatusLocationRange(t *testing.T) {
	clock := [6]byte{18, 1, 1, 0, 0, 0}
	parse := func(block []byte) (*Status, error) {
		return ParseStatus(statusWith(ContentLocation, clock, block...), time.UTC)
	}
	const (
		half  = 1 << 0
		west  = 1 << 1
		south = 1 << 4
	)

	st, err := parse(locationBlock(west|south, 0, 180, 0, 90, 0))
	if err != nil {
		t.Fatalf("the extremes gave %v", err)
	}
	if st.Location.Longitude != -180 || st.Location.Latitude != -90 {
		t.Errorf("extremes read as %v, %v", st.Location.Longitude, st.Location.Latitude)
	}
	if _, err := parse(locationBlock(half, 179, 0, 599999, 0, 599999)); err != nil {
		t.Errorf("heading 359 with the largest minute counts gave %v", err)
	}

	for name, block := range map[string][]byte{
		"latitude 91":      locationBlock(0, 0, 0, 0, 91, 0),
		"latitude 90 1'":   locationBlock(0, 0, 0, 0, 90, 1),
		"latitude 255":     locationBlock(south, 0, 0, 0, 255, 0),
		"longitude 181":    locationBlock(0, 0, 181, 0, 0, 0),
		"longitude 180 1'": locationBlock(west, 0, 180, 1, 0, 0),
		"minutes 600000":   locationBlock(0, 0, 10, 600000, 10, 0),
		"latitude minutes": locationBlock(0, 0, 10, 0, 10, 600000),
		"minutes max":      locationBlock(0, 0, 10, 0xffffffff, 10, 0),
		"heading 360":      locationBlock(half, 180, 0, 0, 0, 0),
		"heading 435":      locationBlock(half, 255, 0, 0, 0, 0),
	} {
		if _, err := parse(block); !errors.Is(err, ErrStatusInvalid) {
			t.Errorf("%s gave %v, want ErrStatusInvalid", name, err)
		}
	}
}

func TestParseMediaTimeWindow(t *testing.T) {
	ms := func(y int) uint64 { return uint64(time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()) }
	for _, ok := range []uint64{ms(2000), ms(2017), ms(2101) - 1} {
		if _, err := ParseMedia(mediaPayload(MediaIFrame, 1, ok, nil), nil); err != nil {
			t.Errorf("%d ms gave %v", ok, err)
		}
	}
	for _, bad := range []uint64{0, ms(2000) - 1, ms(2101), 1 << 63, 1<<64 - 1, 1<<63 - 1} {
		if _, err := ParseMedia(mediaPayload(MediaIFrame, 1, bad, nil), nil); !errors.Is(err, ErrMediaTime) {
			t.Errorf("%d ms gave %v, want ErrMediaTime", bad, err)
		}
	}

	// File data carries no picture time: it decodes, and Time stays zero.
	p, err := ParseMedia(mediaPayload(MediaFileData, 0, 1<<63, []byte{1}), nil)
	if err != nil || !p.Time.IsZero() || len(p.Data) != 1 {
		t.Errorf("file data with a wild time gave %+v, %v", p, err)
	}
}

func TestNumberSigns(t *testing.T) {
	for _, in := range []string{`"--5"`, `"+-5"`, `"-+5"`, `"++5"`, `"0x-5"`, `"0x+5"`, `"-0x-5"`, `"-"`, `"+"`} {
		var got Int64
		if err := json.Unmarshal([]byte(in), &got); err == nil {
			t.Errorf("%s decoded to %d, want an error", in, got)
		}
	}
	for in, want := range map[string]Int64{`"-5"`: -5, `"+5"`: 5, `"-0x10"`: -16, `"+0x10"`: 16} {
		var got Int64
		if err := json.Unmarshal([]byte(in), &got); err != nil || got != want {
			t.Errorf("%s gave %d, %v, want %d", in, got, err, want)
		}
	}
}

func TestFloat64NotFinite(t *testing.T) {
	for _, in := range []string{`"NaN"`, `"nan"`, `"Inf"`, `"+Inf"`, `"-Inf"`, `"infinity"`, `"1e999"`, `"-1e999"`} {
		var got Float64
		if err := json.Unmarshal([]byte(in), &got); err == nil {
			t.Errorf("%s decoded to %v, want an error", in, got)
		}
	}
}
