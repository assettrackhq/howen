package howen

import (
	"errors"
	"os"
	"testing"
	"time"
)

// The decoders read bytes that arrive over the public internet from devices nobody
// controls, and the protocol has no checksum: a length field is the only thing that says
// where anything ends. These targets assert the contract the package documentation makes
// — no input panics, and every error is one of the named ones — rather than any
// particular decoding.

func FuzzParseFrame(f *testing.F) {
	frame, err := AppendJSON(nil, StatusSubscribe, StatusSubscription{Session: "1", Content: ContentSupported})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(frame)
	f.Add(append(frame, frame...))
	f.Add([]byte{ID, Version, 0x41, 0x10, 0xff, 0xff, 0xff, 0xff})
	f.Add([]byte("HHHHHHHHHH"))
	f.Fuzz(func(t *testing.T, buf []byte) {
		fr, n, err := ParseFrame(buf)
		if err == nil {
			if n > len(buf) || len(fr.Payload) != n-HeaderLen {
				t.Fatalf("%d bytes gave a %d-byte frame with a %d-byte payload",
					len(buf), n, len(fr.Payload))
			}
			_ = fr.Type.String()
			_ = fr.Type.Direction()
		}
		// Resync must always move forward, or there is a loop waiting to happen in
		// every caller that uses it.
		if at := Resync(buf); at != -1 && (at < 1 || at >= len(buf)) {
			t.Fatalf("Resync over %d bytes returned %d", len(buf), at)
		}
	})
}

func FuzzParseStatus(f *testing.F) {
	f.Add(statusSeed(f))
	f.Add([]byte{0x01, 0x00, 18, 9, 14, 11, 3, 32, 0xff, 0xff})
	f.Add([]byte{0x00})
	f.Fuzz(func(t *testing.T, payload []byte) {
		st, err := ParseStatus(payload, time.UTC)
		if st == nil {
			t.Fatal("a nil Status, which the documentation rules out")
		}
		if err != nil && !errors.Is(err, ErrStatusTruncated) && !errors.Is(err, ErrTrailing) &&
			!errors.Is(err, ErrStatusInvalid) {
			t.Fatalf("error %v, which is none of the three the documentation names", err)
		}
		// Whatever came back has to be safe to read, errors and all.
		_ = st.Content.String()
		if st.Incomplete != nil {
			_ = st.Incomplete.Error()
		}
		if st.Basic != nil {
			_ = st.Basic.Doors.String()
		}
		if st.Alarm != nil {
			_ = st.Alarm.Flags.String()
			_ = st.Alarm.Triggered(AlarmVideoLoss)
		}
		for _, d := range st.Disks {
			_ = d.State.String()
		}
	})
}

// statusSeed is the real capture, so the corpus starts from a frame a device sent rather
// than from one this library built.
func statusSeed(f *testing.F) []byte {
	f.Helper()
	b, err := os.ReadFile(capturePath)
	if err != nil {
		f.Fatal(err)
	}
	fr, _, err := ParseFrame(b)
	if err != nil {
		f.Fatal(err)
	}
	return fr.Payload
}

func FuzzParseAlarm(f *testing.F) {
	f.Add(alarmPayload("28081102", `{"ec":"30_33","det":{"ch":"1","vt":"80.5"}}`, nil))
	f.Add(alarmPayload("28081102", `{"ec":"16","det":{"num":"sd1","st":"3"}}`, []byte{1, 2, 3}))
	f.Add([]byte{0xff})
	f.Fuzz(func(t *testing.T, payload []byte) {
		a, err := ParseAlarm(payload, time.UTC)
		if err == nil && a == nil {
			t.Fatal("a nil Alarm with no error")
		}
		if a == nil {
			return
		}
		_ = a.Triggered()
		_ = a.Event.Describe()
		_, _ = a.Time.In(time.UTC)
		_, _ = a.Start.In(time.UTC)
		_, _ = a.End.In(time.UTC)
	})
}

func FuzzParseMedia(f *testing.F) {
	f.Add(mediaPayload(MediaIFrame, 1, 1484856611000, []byte{0, 0, 0, 1, 0x67}))
	f.Add(mediaPayload(MediaFileData, 0, 0, nil))
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, payload []byte) {
		p, err := ParseMedia(payload, nil)
		if err != nil {
			if !errors.Is(err, ErrShortMedia) && !errors.Is(err, ErrMediaTime) {
				t.Fatalf("error %v, want ErrShortMedia or ErrMediaTime", err)
			}
			return
		}
		if len(p.Data) != len(payload)-MediaHeaderLen {
			t.Fatalf("%d bytes gave %d bytes of data", len(payload), len(p.Data))
		}
		_ = p.Kind.String()
		_ = p.EndOfFile()
	})
}
