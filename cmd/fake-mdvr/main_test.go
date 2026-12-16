package main

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/assettrackhq/howen"
)

// The simulator writes its frames by hand from the field tables, and the library reads
// them with its own decoder. These tests hold the two against each other: anything the
// one writes and the other cannot read back is a bug in one of them, and this file is
// where it shows up rather than on a customer's platform.

// base is the moment the fake vehicle starts, and offset is how far into the drive the
// frames in these tests are taken. Fifteen seconds in, the speed is a quarter of the way
// round its cycle and well over the limit, so the alarm block carries a channel word
// and the frame exercises the variable-length path.
var (
	base   = time.Date(2026, 3, 14, 9, 30, 0, 0, time.UTC)
	offset = 15 * time.Second
)

func testDevice() *device {
	return &device{
		cfg: config{
			dn:       "H0100000001",
			session:  "28081102",
			firmware: "2.6.0",
			channels: 4,
		},
		started: base,
	}
}

func TestStatusRoundTrip(t *testing.T) {
	d := testDevice()
	now := base.Add(offset)

	status, err := howen.ParseStatus(d.statusPayload(now, howen.ContentSupported), time.UTC)
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}
	if status.Incomplete != nil {
		t.Fatalf("every block in the mask is one the library decodes, got %v", status.Incomplete)
	}
	if status.Session != d.cfg.session {
		t.Errorf("session = %q, want %q", status.Session, d.cfg.session)
	}
	if !status.Time.Equal(now) {
		t.Errorf("time = %s, want %s", status.Time, now)
	}
	if status.Content != howen.ContentSupported {
		t.Errorf("content = %s, want %s", status.Content, howen.ContentSupported)
	}

	loc := status.Location
	if loc == nil {
		t.Fatal("no location block")
	}
	if loc.Fix != howen.FixGPS {
		t.Errorf("fix = %s, want %s", loc.Fix, howen.FixGPS)
	}
	if loc.Heading != 90 || loc.Satellites != 11 {
		t.Errorf("heading, satellites = %d, %d, want 90, 11", loc.Heading, loc.Satellites)
	}
	// The coordinate is the one field the protocol mangles: whole degrees in a byte and
	// minutes in hundred-thousandths in four, so a round trip is exact only to about
	// two ten-thousandths of a minute.
	near(t, "latitude", loc.Latitude, homeLatitude, 1e-5)
	near(t, "longitude", loc.Longitude, homeLongitude+offset.Seconds()/3600*0.08, 1e-5)
	near(t, "altitude", loc.Altitude, 12.50, 1e-9)
	near(t, "speed", loc.Speed, math.Round(d.speed(now)*100)/100, 1e-9)
	if loc.HasMileage {
		t.Error("the info byte sets no mileage flag, so HasMileage should be false")
	}

	g := status.GSensor
	if g == nil || !g.HasAcceleration || !g.HasTilt || !g.HasImpact {
		t.Fatalf("g-sensor = %+v, want all three readings present", g)
	}
	near(t, "g-sensor X", g.X, 0.02, 1e-9)
	near(t, "g-sensor Y", g.Y, -0.05, 1e-9)
	near(t, "g-sensor Z", g.Z, 1.00, 1e-9)
	near(t, "tilt", g.Tilt, 1.50, 1e-9)

	basic := status.Basic
	if basic == nil || !basic.ACC || !basic.Forward {
		t.Fatalf("basic = %+v, want ignition on and forward gear", basic)
	}
	if basic.Reverse || basic.Brake || basic.TurnLeft || basic.TurnRight {
		t.Errorf("basic = %+v, want no brake, gear or indicator", basic)
	}
	// The door bits are split across both input bytes, two in one and four in the
	// other, which is the easiest field in the frame to shift by accident.
	for door := howen.DoorLeftFront; door <= howen.DoorRightRear; door++ {
		if basic.Doors.Open(door) {
			t.Errorf("door %s reads open, want every door shut", door)
		}
	}

	if status.Modules == nil || status.Modules.Positioning != howen.ModuleNormal {
		t.Errorf("modules = %+v, want every subsystem normal", status.Modules)
	}
	if got, want := status.Modules.Recording.Channels(), []int{1, 2, 3, 4}; !reflect.DeepEqual(got, want) {
		t.Errorf("recording channels = %v, want %v", got, want)
	}

	if status.Network == nil || status.Network.Signal != 7 || status.Network.Type != 5 {
		t.Errorf("network = %+v, want signal 7 on type 5", status.Network)
	}
	if status.WiFi == nil || status.WiFi.SSID != "fake-mdvr" {
		t.Errorf("wifi = %+v, want SSID fake-mdvr", status.WiFi)
	}
	if got := status.WiFi.Address.String(); got != "192.168.1.50" {
		t.Errorf("wifi address = %s, want 192.168.1.50", got)
	}

	if len(status.Disks) != 1 {
		t.Fatalf("%d disks, want 1: the identifier byte has one bit set", len(status.Disks))
	}
	disk := status.Disks[0]
	if disk.Slot != 1 || disk.State != howen.DiskRecording || disk.Size != 61000 || disk.Free != 12000 {
		t.Errorf("disk = %+v, want slot 1 recording, 61000 of which 12000 free", disk)
	}

	alarm := status.Alarm
	if alarm == nil {
		t.Fatal("no alarm block")
	}
	if !alarm.Triggered(howen.AlarmOverSpeed) {
		t.Errorf("alarm flags = %s, want over speed at %.2f km/h", alarm.Flags, d.speed(now))
	}
	if !alarm.Motion.Has(1) {
		t.Errorf("motion channels = %s, want channel 1", alarm.Motion)
	}
	if alarm.VideoLoss != 0 {
		t.Errorf("video loss = %s, want nothing: its flag is clear, so it carries no channel word",
			alarm.VideoLoss)
	}

	climate := status.Climate
	if climate == nil || !climate.Inside.Valid || !climate.InsideHumidity.Valid {
		t.Fatalf("climate = %+v, want inside readings valid", climate)
	}
	near(t, "inside temperature", climate.Inside.Celsius, 23.50, 1e-9)
	near(t, "motor temperature", climate.Motor.Celsius, 70.00, 1e-9)
	if climate.InsideHumidity.Percent != 45 {
		t.Errorf("inside humidity = %d%%, want 45%%", climate.InsideHumidity.Percent)
	}

	stats := status.Statistics
	if stats == nil || !stats.HasMileage {
		t.Fatalf("statistics = %+v, want mileage present", stats)
	}
	if stats.Today != 42 || stats.Total != 128456+42 {
		t.Errorf("mileage = %d total, %d today, want 128498 and 42", stats.Total, stats.Today)
	}
}

// TestStatusUnknownBlock is the case every server written against this protocol meets in
// the field: firmware newer than the document sends a block the library cannot size.
// Everything before it has to survive, and the server has to be told where the frame
// stopped rather than handed a silent half-decode.
func TestStatusUnknownBlock(t *testing.T) {
	d := testDevice()
	d.cfg.unknownBlock = true
	now := base.Add(offset)

	mask := howen.ContentSupported | howen.ContentCAN
	status, err := howen.ParseStatus(d.statusPayload(now, mask), time.UTC)
	if err != nil {
		t.Fatalf("ParseStatus: %v", err)
	}
	if status.Incomplete == nil {
		t.Fatal("no Incomplete: the CAN block has no public layout and cannot have been decoded")
	}
	if status.Incomplete.Bit != 12 || status.Incomplete.Remaining != 8 {
		t.Errorf("Incomplete = %+v, want bit 12 with 8 bytes left", status.Incomplete)
	}
	// The blocks the library does know come first in bit order, so they are all there.
	if status.Statistics == nil || status.Statistics.Today != 42 {
		t.Errorf("statistics = %+v, want the block before the unknown one decoded", status.Statistics)
	}
	if status.Location == nil || status.Location.Satellites != 11 {
		t.Errorf("location = %+v, want the first block decoded", status.Location)
	}
}

func TestAlarmTrigger(t *testing.T) {
	d := testDevice()
	d.alarmBlock = howen.ContentLocation
	start := base.Add(offset)

	alarm, err := howen.ParseAlarm(d.alarmPayload(start, time.Time{}))
	if err != nil {
		t.Fatalf("ParseAlarm: %v", err)
	}
	if !alarm.Triggered() {
		t.Error("an alarm with no end time is a trigger")
	}
	if alarm.Session != d.cfg.session {
		t.Errorf("session = %q, want %q", alarm.Session, d.cfg.session)
	}
	if alarm.Event.Code != howen.EventOverSpeed || alarm.Event.HasSub {
		t.Errorf("event = %s, want over speed with no sub-code", alarm.Event)
	}
	if got, err := alarm.Start.In(time.UTC); err != nil || !got.Equal(start) {
		t.Errorf("start = %s, %v, want %s", got, err, start)
	}
	if alarm.Detail.Value == nil || alarm.Detail.Threshold == nil || alarm.Detail.Channel == nil {
		t.Fatalf("detail = %+v, want a reading, a limit and a channel", alarm.Detail)
	}
	near(t, "reading", float64(*alarm.Detail.Value), math.Round(d.speed(start)*100)/100, 1e-9)
	near(t, "limit", float64(*alarm.Detail.Threshold), speedLimit, 1e-9)
	if *alarm.Detail.Channel != 1 {
		t.Errorf("channel = %d, want 1", int64(*alarm.Detail.Channel))
	}
	if alarm.Snapshot == "" || alarm.Recording == "" {
		t.Errorf("snapshot %q and recording %q, want both named", alarm.Snapshot, alarm.Recording)
	}

	// The trailing block is handed back as bytes because its layout depends on the
	// subscription. This one is a status frame, so the library can read it back.
	if len(alarm.Status) == 0 {
		t.Fatal("no status block: the alarm subscription asked for location")
	}
	status, err := howen.ParseStatus(alarm.Status, time.UTC)
	if err != nil {
		t.Fatalf("ParseStatus on the alarm's own block: %v", err)
	}
	if status.Location == nil {
		t.Errorf("status = %+v, want the location block the alarm carries", status)
	}
}

func TestAlarmEnd(t *testing.T) {
	d := testDevice()
	d.cfg.noAlarmBlock = true
	start := base.Add(offset)
	end := start.Add(90 * time.Second)

	alarm, err := howen.ParseAlarm(d.alarmPayload(start, end))
	if err != nil {
		t.Fatalf("ParseAlarm: %v", err)
	}
	if alarm.Triggered() {
		t.Error("an alarm with an end time reports the end of the condition, not a trigger")
	}
	// A start and an end are two messages, tied together by nothing but the event and
	// the start time, so the end has to repeat the start.
	if got, err := alarm.Start.In(time.UTC); err != nil || !got.Equal(start) {
		t.Errorf("start = %s, %v, want %s", got, err, start)
	}
	if got, err := alarm.End.In(time.UTC); err != nil || !got.Equal(end) {
		t.Errorf("end = %s, %v, want %s", got, err, end)
	}
	if alarm.Status != nil {
		t.Errorf("status = %x, want nothing with -no-alarm-block", alarm.Status)
	}
}

// TestBareNumbers is why the simulator writes its JSON by hand. The document quotes
// every number in every sample, firmware has been seen to send them bare, and a server
// has to read both; a body marshalled through the library could only ever produce the
// one form.
func TestBareNumbers(t *testing.T) {
	quoted, bare := testDevice(), testDevice()
	bare.cfg.bareNumbers = true
	now := base.Add(offset)

	var want, got howen.Registration
	if err := json.Unmarshal(quoted.registration(now), &want); err != nil {
		t.Fatalf("quoted registration: %v", err)
	}
	if err := json.Unmarshal(bare.registration(now), &got); err != nil {
		t.Fatalf("bare registration: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("bare registration decoded to %+v, quoted to %+v", got, want)
	}
	if want.Device.Channels() != quoted.cfg.channels {
		t.Errorf("channels = %d, want %d", want.Device.Channels(), quoted.cfg.channels)
	}
}

func near(t *testing.T, what string, got, want, tolerance float64) {
	t.Helper()
	if math.Abs(got-want) > tolerance {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func TestAlarmBlockFollowsSubscription(t *testing.T) {
	d := testDevice()
	alarm, err := howen.ParseAlarm(d.alarmPayload(base.Add(offset), time.Time{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(alarm.Status) != 0 {
		t.Errorf("%d bytes of status after an alarm subscription that asked for none", len(alarm.Status))
	}
}

func TestRefusesOtherSessions(t *testing.T) {
	d := testDevice()
	frame := func(tp howen.Type, body string) howen.Frame {
		return howen.Frame{Type: tp, Payload: []byte(body)}
	}
	sub := `{"ss":"` + d.cfg.session + `","ct":"0x0001"}`
	if err := d.handle(frame(howen.StatusSubscribe, sub)); err == nil {
		t.Error("a subscription before registration was accepted")
	}
	if err := d.handle(frame(howen.RegisterAck, `{"ss":"other","err":"0"}`)); err == nil {
		t.Error("a registration answer for another session was accepted")
	}
	d.registered = true
	if err := d.handle(frame(howen.AlarmSubscribe, `{"ss":"other","ct":"0x0001"}`)); err == nil {
		t.Error("an alarm subscription for another session was accepted")
	}
}
