package howen

import (
	"encoding/json"
	"testing"
	"time"
)

// The protocol writes the same value several ways, sometimes within one document page,
// so every scalar has to take all of them. These are the forms the vendor's own samples
// and the field tables disagree over.
func TestInt64Forms(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Int64
	}{
		{`15`, 15},
		{`"15"`, 15},
		{`"0x0F"`, 15},
		{`"0X0f"`, 15},
		{`-3`, -3},
		{`"-3"`, -3},
		{`"+7"`, 7},
		{`""`, 0},
		{`null`, 0},
		{`"102400"`, 102400},
	} {
		var got Int64
		if err := json.Unmarshal([]byte(tc.in), &got); err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s decoded to %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestInt64Rejects(t *testing.T) {
	// A bare "0F" is not guessed at: read as decimal it would be an error, read as hex
	// it would turn a decimal 10 into 16, and nothing in the document says which the
	// device meant.
	for _, in := range []string{`"0F"`, `"abc"`, `"1.5"`, `"0x"`, `{}`} {
		var got Int64
		if err := json.Unmarshal([]byte(in), &got); err == nil {
			t.Errorf("%s decoded to %d, want an error", in, got)
		}
	}
}

func TestInt64Marshal(t *testing.T) {
	// Quoted decimal is the one form every device is known to accept.
	for _, tc := range []struct {
		in   Int64
		want string
	}{{15, `"15"`}, {0, `"0"`}, {-3, `"-3"`}} {
		got, err := json.Marshal(tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("%d marshalled to %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestFloat64Forms(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Float64
	}{
		{`81.5`, 81.5},
		{`"81.5"`, 81.5},
		{`"-12.25"`, -12.25},
		{`"0"`, 0},
		{`""`, 0},
		{`null`, 0},
	} {
		var got Float64
		if err := json.Unmarshal([]byte(tc.in), &got); err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s decoded to %v, want %v", tc.in, got, tc.want)
		}
	}
	if got, err := json.Marshal(Float64(81.5)); err != nil || string(got) != `"81.5"` {
		t.Errorf("81.5 marshalled to %s (%v), want \"81.5\"", got, err)
	}
	if got := Float64(0.25).String(); got != "0.25" {
		t.Errorf("String is %q, want \"0.25\"", got)
	}
}

func TestStringForms(t *testing.T) {
	// num is a disk name in a storage alarm and a door number in a door alarm. One Go
	// field holds both.
	for _, tc := range []struct {
		in   string
		want String
	}{
		{`"sd1"`, "sd1"},
		{`1`, "1"},
		{`"1"`, "1"},
		{`null`, ""},
		{`""`, ""},
		{`"/mnt/sd1/20170111.jpg"`, "/mnt/sd1/20170111.jpg"},
		{`"C:\\log\\a.txt"`, `C:\log\a.txt`},
	} {
		var got String
		if err := json.Unmarshal([]byte(tc.in), &got); err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s decoded to %q, want %q", tc.in, got, tc.want)
		}
	}
	if got, err := json.Marshal(String(`a"b`)); err != nil || string(got) != `"a\"b"` {
		t.Errorf("marshalled to %s (%v), want an escaped string", got, err)
	}
}

func TestContentJSON(t *testing.T) {
	for _, in := range []string{`"0x0F"`, `15`, `"15"`} {
		var got Content
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if got != 0x000f {
			t.Errorf("%s decoded to %#04x, want 0x000f", in, uint16(got))
		}
	}
	// The document writes the mask hexadecimal and quoted, so that is what goes out.
	if got, err := json.Marshal(ContentSupported); err != nil || string(got) != `"0x07ef"` {
		t.Errorf("mask marshalled to %s (%v), want \"0x07ef\"", got, err)
	}
}

func TestEnumWidth(t *testing.T) {
	// An eight-bit field cannot hold 256, and a value that does not fit is a protocol
	// error rather than something to truncate.
	var e Errno
	if err := json.Unmarshal([]byte(`"256"`), &e); err == nil {
		t.Errorf("256 decoded to %d in an 8-bit field, want an error", e)
	}
	if err := json.Unmarshal([]byte(`"-1"`), &e); err == nil {
		t.Errorf("-1 decoded to %d in an unsigned field, want an error", e)
	}
	if err := json.Unmarshal([]byte(`"255"`), &e); err != nil {
		t.Fatal(err)
	}
	if e != CodeUnknown {
		t.Errorf("255 decoded to %d, want CodeUnknown", e)
	}
}

func TestClock(t *testing.T) {
	shanghai := time.FixedZone("CST", 8*60*60)
	want := time.Date(2018, 9, 14, 11, 3, 32, 0, shanghai)

	// V2.6 prints the same field both ways on one page, so both have to work.
	formatted := Clock("2018-09-14 11:03:32")
	got, err := formatted.In(shanghai)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(want) {
		t.Errorf("formatted clock gave %s, want %s", got, want)
	}

	epoch := Clock("1536923012")
	got, err = epoch.In(shanghai)
	if err != nil {
		t.Fatal(err)
	}
	// Epoch seconds are absolute: the zone only decides how they print.
	if !got.Equal(time.Unix(1536923012, 0)) {
		t.Errorf("epoch clock gave %s, want %s", got, time.Unix(1536923012, 0))
	}

	if !Clock("").Empty() || !Clock("  ").Empty() || formatted.Empty() {
		t.Error("Empty is wrong about a blank clock")
	}
	zero, err := Clock("").In(nil)
	if err != nil || !zero.IsZero() {
		t.Errorf("an empty clock gave %s (%v), want the zero time and no error", zero, err)
	}
	if _, err := Clock("not a time").In(nil); err == nil {
		t.Error("junk decoded as a clock")
	}
	if got := NewClock(want); got != formatted {
		t.Errorf("NewClock wrote %q, want %q", got, formatted)
	}
	// nil means UTC, definitely, rather than whatever the server's zone happens to be.
	utc, err := formatted.In(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !utc.Equal(time.Date(2018, 9, 14, 11, 3, 32, 0, time.UTC)) {
		t.Errorf("nil location gave %s, want the same clock read as UTC", utc)
	}
}

func TestStringEscapes(t *testing.T) {
	var s String
	if err := json.Unmarshal([]byte(`"\/aé😀"`), &s); err != nil || s != "/aé😀" {
		t.Errorf("JSON escapes gave %q, %v", s, err)
	}
	out, err := json.Marshal(String("a\x01b"))
	if err != nil || !json.Valid(out) {
		t.Errorf("a control character marshalled to %s, %v", out, err)
	}
}

func TestInt64Bounds(t *testing.T) {
	var v Int64
	if err := json.Unmarshal([]byte(`"-9223372036854775808"`), &v); err != nil || v != -1<<63 {
		t.Errorf("the most negative int64 gave %d, %v", v, err)
	}
}
