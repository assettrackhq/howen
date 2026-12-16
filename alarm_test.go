package howen

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// alarmPayload builds the envelope ParseAlarm reads: a counted session, a 32-bit JSON
// length, the JSON, and whatever the subscription's ei field made the device append.
func alarmPayload(session, body string, tail []byte) []byte {
	out := append([]byte{byte(len(session))}, session...)
	var length [4]byte
	binary.LittleEndian.PutUint32(length[:], uint32(len(body)))
	out = append(out, length[:]...)
	out = append(out, body...)
	return append(out, tail...)
}

// A driver alarm from a recorder newer than the document: the whole DMS and ADAS set
// arrives as event 30 with a sub-code, and the detail object carries fields no public
// source names.
func TestParseAlarmDriving(t *testing.T) {
	const body = `{"dtu":"2018-09-14 11:03:32","st":"2018-09-14 11:03:30",` +
		`"ec":"30_33","pa":"/mnt/sd1/20180914-110330.jpg",` +
		`"ra":"/mnt/sd1/20180914-110330.mp4",` +
		`"det":{"ch":"1","vt":"80.5","tt":"80","num":"1","lv":"2"}}`

	tail := []byte{0x21, 0x00, 0xff, 0x01}
	payload := alarmPayload("28081102", body, tail)

	a, err := ParseAlarm(payload)
	if err != nil {
		t.Fatal(err)
	}
	if a.Session != "28081102" {
		t.Errorf("session is %q", a.Session)
	}
	if !a.Triggered() {
		t.Error("an alarm with no end time is not being read as a trigger")
	}
	want := Event{Code: EventDriving, Sub: 33, HasSub: true}
	if a.Event != want {
		t.Errorf("event is %+v, want %+v", a.Event, want)
	}
	// The code alone does not identify the alarm, so the description has to carry both.
	if got := a.Event.Describe(); !strings.Contains(got, "sub-code 33") {
		t.Errorf("description is %q", got)
	}
	if a.Snapshot == "" || a.Recording == "" {
		t.Errorf("file names are %q and %q", a.Snapshot, a.Recording)
	}
	if a.Detail.Channel == nil || *a.Detail.Channel != 1 {
		t.Errorf("channel is %v, want 1", a.Detail.Channel)
	}
	if a.Detail.Value == nil || *a.Detail.Value != 80.5 {
		t.Errorf("value is %v, want 80.5", a.Detail.Value)
	}
	if a.Detail.Number == nil || *a.Detail.Number != "1" {
		t.Errorf("number is %v, want \"1\"", a.Detail.Number)
	}
	// A field no struct names is still in Raw, which is the point of keeping it.
	if !bytes.Contains(a.Detail.Raw, []byte(`"lv":"2"`)) {
		t.Errorf("the detail object was not kept whole: %s", a.Detail.Raw)
	}
	// Absent is not zero: nothing in this alarm says the fuel level.
	if a.Detail.From != nil || a.Detail.To != nil || a.Detail.State != nil {
		t.Error("fields the alarm never sent came back non-nil")
	}
	if !bytes.Equal(a.Status, tail) {
		t.Errorf("status block is %x, want %x", a.Status, tail)
	}

	start, err := a.Start.In(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2018, 9, 14, 11, 3, 30, 0, time.UTC); !start.Equal(want) {
		t.Errorf("start is %s, want %s", start, want)
	}

	// Nothing may alias the frame: a FrameReader hands out its own buffer and reuses it.
	for i := range payload {
		payload[i] = 0xaa
	}
	if a.Session != "28081102" || !bytes.Equal(a.Status, tail) {
		t.Error("the alarm is holding a reference to the frame it was parsed from")
	}
	if !bytes.Contains(a.JSON, []byte(`"ec":"30_33"`)) {
		t.Errorf("the JSON was not copied: %s", a.JSON)
	}
}

// A start and an end are two messages about one condition, and the end is the one with
// et set.
func TestParseAlarmEnd(t *testing.T) {
	const body = `{"st":"2018-09-14 11:03:30","et":"2018-09-14 11:04:02","ec":"7",` +
		`"det":{"vt":"96","tt":"90"}}`
	a, err := ParseAlarm(alarmPayload("28081102", body, nil))
	if err != nil {
		t.Fatal(err)
	}
	if a.Triggered() {
		t.Error("an alarm with an end time is being read as a trigger")
	}
	if a.Event != (Event{Code: EventOverSpeed}) {
		t.Errorf("event is %+v, want over speed with no sub-code", a.Event)
	}
	// No ei block was asked for, so there is nothing after the JSON.
	if a.Status != nil {
		t.Errorf("status block is %x, want nothing", a.Status)
	}
}

func TestParseAlarmShort(t *testing.T) {
	body := `{"ec":"1"}`
	whole := alarmPayload("28081102", body, nil)
	// Every prefix that cannot hold the envelope the frame itself describes.
	for n := 0; n < 1+len("28081102")+4; n++ {
		if _, err := ParseAlarm(whole[:n]); !errors.Is(err, ErrShortAlarm) {
			t.Errorf("%d bytes gave %v, want ErrShortAlarm", n, err)
		}
	}
	// A JSON length longer than the bytes that follow it: the session still decodes,
	// which is why an Alarm comes back with the error.
	truncated := whole[:len(whole)-3]
	a, err := ParseAlarm(truncated)
	if !errors.Is(err, ErrShortAlarm) {
		t.Errorf("a short JSON body gave %v, want ErrShortAlarm", err)
	}
	if a == nil || a.Session != "28081102" {
		t.Errorf("session was lost with the error: %+v", a)
	}
}

func TestParseAlarmBadJSON(t *testing.T) {
	a, err := ParseAlarm(alarmPayload("28081102", `{"ec":`, nil))
	if err == nil {
		t.Fatal("a truncated object decoded without an error")
	}
	if !strings.Contains(err.Error(), "decoding alarm") {
		t.Errorf("error is %v", err)
	}
	// The envelope was good even though its contents were not, and the raw JSON is
	// what makes a frame like this worth logging.
	if a == nil || a.Session != "28081102" || string(a.JSON) != `{"ec":` {
		t.Errorf("envelope was lost with the error: %+v", a)
	}
}

func TestEventForms(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Event
	}{
		{`"7"`, Event{Code: EventOverSpeed}},
		{`7`, Event{Code: EventOverSpeed}},
		{`"0x1E"`, Event{Code: EventDriving}},
		{`"30_33"`, Event{Code: EventDriving, Sub: 33, HasSub: true}},
		{`"30_0"`, Event{Code: EventDriving, HasSub: true}},
		{`"768"`, Event{Code: EventTripNotification}},
		{`""`, Event{}},
		{`null`, Event{}},
	} {
		var got Event
		if err := json.Unmarshal([]byte(tc.in), &got); err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s decoded to %+v, want %+v", tc.in, got, tc.want)
		}
	}
	// A zero sub-code and no sub-code at all are different things.
	if (Event{Code: EventDriving, HasSub: true}).String() == (Event{Code: EventDriving}).String() {
		t.Error("an absent sub-code prints like a zero one")
	}
	if err := json.Unmarshal([]byte(`"30_x"`), new(Event)); err == nil {
		t.Error("a non-numeric sub-code decoded without an error")
	}
	// The field goes back out in the form it arrived in.
	out, err := json.Marshal(Event{Code: EventDriving, Sub: 33, HasSub: true})
	if err != nil || string(out) != `"30_33"` {
		t.Errorf("marshalled to %s (%v), want \"30_33\"", out, err)
	}
	if got := EventCode(500).String(); got != "event 500" {
		t.Errorf("an unnamed code prints as %q", got)
	}
}

func TestParseAlarmEscapedPath(t *testing.T) {
	a, err := ParseAlarm(alarmPayload("s", `{"ec":"30_33","pa":"\/mnt\/sd1\/a.jpg"}`, nil))
	if err != nil {
		t.Fatal(err)
	}
	if a.Snapshot != "/mnt/sd1/a.jpg" {
		t.Errorf("snapshot %q, want /mnt/sd1/a.jpg", a.Snapshot)
	}
}

func TestParseAlarmNeedsEvent(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `[]`, `{"ec":""}`, `{"ec":null}`} {
		if _, err := ParseAlarm(alarmPayload("s", body, nil)); !errors.Is(err, ErrNoEvent) {
			t.Errorf("%s gave %v, want ErrNoEvent", body, err)
		}
	}
	for _, body := range []string{`{"ec":"30_"}`, `{"ec":"_33"}`, `{"ec":"30_null"}`} {
		if _, err := ParseAlarm(alarmPayload("s", body, nil)); err == nil {
			t.Errorf("%s decoded, want an error", body)
		}
	}
	a, err := ParseAlarm(alarmPayload("s", `{"ec":"30_0"}`, nil))
	if err != nil || !a.Event.HasSub || a.Event.Sub != 0 {
		t.Errorf(`"30_0" gave %+v, %v`, a, err)
	}
}

func TestParseAlarmTooLarge(t *testing.T) {
	b := alarmPayload("s", `{"ec":"7"}`, make([]byte, MaxPayload))
	if _, err := ParseAlarm(b); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("an oversized alarm gave %v, want ErrPayloadTooLarge", err)
	}
}
