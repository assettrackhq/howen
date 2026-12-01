package howen

import (
	"errors"
	"math"
	"os"
	"testing"
	"time"
)

// capturePath is the one real frame, kept in testdata and used by the tests and by the
// fuzz corpus.
const capturePath = "testdata/status-0x1041.bin"

// capture returns the one real status frame this library was checked against: 139 bytes
// printed in the vendor's own document, with eight of the twelve blocks present. Every
// expectation below was read off those bytes by hand. We own no hardware, so this frame
// is the whole of the evidence, and a change that breaks it is wrong until a second
// capture says otherwise.
func capture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(capturePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 139 {
		t.Fatalf("fixture is %d bytes, want the 139 of the capture", len(b))
	}
	return b
}

// payload returns the capture's payload, which is what [ParseStatus] takes.
func payload(t *testing.T) []byte {
	t.Helper()
	f, n, err := ParseFrame(capture(t))
	if err != nil {
		t.Fatal(err)
	}
	if n != 139 {
		t.Fatalf("frame took %d bytes, want 139", n)
	}
	if f.Type != StatusData {
		t.Fatalf("type is %s, want %s", f.Type, StatusData)
	}
	if len(f.Payload) != 131 {
		t.Fatalf("payload is %d bytes, want 131", len(f.Payload))
	}
	return f.Payload
}

// near compares a decoded float against the value the bytes work out to. The coordinate
// fields are degrees plus a scaled minute count, so the arithmetic rounds twice and an
// exact comparison would be asserting the rounding rather than the decode.
func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-7 {
		t.Errorf("%s is %v, want %v", name, got, want)
	}
}

func TestParseStatusCapture(t *testing.T) {
	st, err := ParseStatus(payload(t), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if st.Incomplete != nil {
		t.Fatalf("decoding stopped early: %v", st.Incomplete)
	}

	if want := "status-28081102-000001E96BDFB010"; st.Session != want {
		t.Errorf("session is %q, want %q", st.Session, want)
	}
	if want := time.Date(2018, 9, 14, 11, 3, 32, 0, time.UTC); !st.Time.Equal(want) {
		t.Errorf("frame time is %s, want %s", st.Time, want)
	}
	if want := Content(0x03af); st.Content != want {
		t.Errorf("content mask is %#04x, want %#04x", uint16(st.Content), uint16(want))
	}
	if want := "location,g-sensor,basic,modules,network,disk,alarm,climate"; st.Content.String() != want {
		t.Errorf("mask prints %q, want %q", st.Content, want)
	}
	// The mask asks for neither of these, so the frame carries neither.
	if st.WiFi != nil || st.Statistics != nil {
		t.Errorf("blocks the mask did not ask for were decoded: wifi %v, statistics %v",
			st.WiFi, st.Statistics)
	}

	loc := st.Location
	if loc == nil {
		t.Fatal("no location block")
	}
	if loc.Fix != FixGPS {
		t.Errorf("fix is %s, want %s", loc.Fix, FixGPS)
	}
	// The position is six seconds older than the frame that carries it.
	if want := time.Date(2018, 9, 14, 11, 3, 26, 0, time.UTC); !loc.Time.Equal(want) {
		t.Errorf("position time is %s, want %s", loc.Time, want)
	}
	if loc.Heading != 0 {
		t.Errorf("heading is %d, want 0", loc.Heading)
	}
	if loc.Satellites != 8 {
		t.Errorf("satellites is %d, want 8", loc.Satellites)
	}
	near(t, "speed", loc.Speed, 38.4)
	near(t, "altitude", loc.Altitude, 54)
	if loc.Accuracy != 9 {
		t.Errorf("accuracy is %d, want 9", loc.Accuracy)
	}
	// 113 degrees and 561112 hundred-thousandths of a minute, in Shenzhen. The
	// vendor's own decimal conversion beside this capture is wrong; the bytes are not.
	near(t, "longitude", loc.Longitude, 113+561112.0/600000)
	near(t, "latitude", loc.Latitude, 22+338247.0/600000)
	if loc.HasMileage {
		t.Error("the mileage flag is set, want clear")
	}

	g := st.GSensor
	if g == nil {
		t.Fatal("no g-sensor block")
	}
	if !g.HasAcceleration || !g.HasTilt || !g.HasImpact {
		t.Fatalf("g-sensor claims %v/%v/%v, want all three present",
			g.HasAcceleration, g.HasTilt, g.HasImpact)
	}
	near(t, "g-sensor X", g.X, 0)
	near(t, "g-sensor Y", g.Y, 0.04)
	near(t, "g-sensor Z", g.Z, 0)
	near(t, "tilt", g.Tilt, 0.02)
	near(t, "impact", g.Impact, 0)

	basic := st.Basic
	if basic == nil {
		t.Fatal("no basic block")
	}
	if !basic.ACC {
		t.Error("ACC is off, want on")
	}
	if basic.Brake || basic.TurnLeft || basic.TurnRight || basic.Forward || basic.Reverse {
		t.Errorf("an input is on that should not be: %+v", basic)
	}
	// The two door bits live in the top of the first byte, which is where a decoder
	// that reads the second byte alone loses them.
	if !basic.Doors.Open(DoorRightFront) {
		t.Errorf("doors are %s, want the right front one open", basic.Doors)
	}
	if basic.Doors.Open(DoorLeftFront) || basic.Doors.Open(DoorRightRear) {
		t.Errorf("doors are %s, want only the right front one open", basic.Doors)
	}
	if basic.Custom != 0 {
		t.Errorf("custom field is %#04x, want 0", basic.Custom)
	}

	mods := st.Modules
	if mods == nil {
		t.Fatal("no modules block")
	}
	if mods.Mobile != ModuleUnknown {
		t.Errorf("mobile module is %s, want %s", mods.Mobile, ModuleUnknown)
	}
	if mods.Positioning != ModuleNormal {
		t.Errorf("positioning module is %s, want %s", mods.Positioning, ModuleNormal)
	}
	if mods.WiFi != ModuleAbsent {
		t.Errorf("wifi module is %s, want %s", mods.WiFi, ModuleAbsent)
	}
	if mods.GSensor != ModuleNormal {
		t.Errorf("g-sensor module is %s, want %s", mods.GSensor, ModuleNormal)
	}
	if want := "1,2,3,4"; mods.Recording.String() != want {
		t.Errorf("recording channels are %s, want %s", mods.Recording, want)
	}
	if !mods.Recording.Has(1) || mods.Recording.Has(5) {
		t.Errorf("recording channels are %s, want 1 set and 5 clear", mods.Recording)
	}

	net := st.Network
	if net == nil {
		t.Fatal("no mobile network block")
	}
	if net.Signal != 0 || net.Type != 0 {
		t.Errorf("network is signal %d type %d, want 0/0", net.Signal, net.Type)
	}

	if len(st.Disks) != 1 {
		t.Fatalf("%d disks, want 1: the identifier byte has one bit set", len(st.Disks))
	}
	disk := st.Disks[0]
	if disk.Slot != 1 {
		t.Errorf("disk slot is %d, want 1", disk.Slot)
	}
	if disk.State != DiskRecording {
		t.Errorf("disk state is %s, want %s", disk.State, DiskRecording)
	}
	if disk.Size != 60906 || disk.Free != 0 {
		t.Errorf("disk is %d MB with %d free, want 60906 and 0", disk.Size, disk.Free)
	}

	alarm := st.Alarm
	if alarm == nil {
		t.Fatal("no alarm block")
	}
	// All four low bits are set, which marks the four channel words valid. Reading
	// them as alarms would raise video loss on a healthy vehicle.
	if want := AlarmVideoLoss | AlarmMotion | AlarmVideoBlind | AlarmInputTrigger; alarm.Flags != want {
		t.Errorf("alarm flags are %#08x, want %#08x", uint16(alarm.Flags), uint16(want))
	}
	for _, f := range []AlarmFlag{AlarmVideoLoss, AlarmMotion, AlarmVideoBlind, AlarmInputTrigger, AlarmEmergency} {
		if alarm.Triggered(f) {
			t.Errorf("%s reads as triggered, want quiet", f)
		}
	}
	if alarm.VideoLoss != 0 || alarm.Motion != 0 || alarm.VideoBlind != 0 || alarm.InputTrigger != 0 {
		t.Errorf("a channel word is non-zero: %+v", alarm)
	}

	cl := st.Climate
	if cl == nil {
		t.Fatal("no climate block: V2.6 calls it not implemented and the capture carries it anyway")
	}
	for name, temp := range map[string]Temperature{
		"inside": cl.Inside, "outside": cl.Outside, "motor": cl.Motor, "device": cl.Device,
	} {
		if !temp.Valid || temp.Celsius != 0 {
			t.Errorf("%s temperature is %s, want a valid 0.00°C", name, temp)
		}
	}
	if !cl.InsideHumidity.Valid || cl.InsideHumidity.Percent != 0 {
		t.Errorf("inside humidity is %s, want a valid 0%%", cl.InsideHumidity)
	}
	if !cl.OutsideHumidity.Valid || cl.OutsideHumidity.Percent != 0 {
		t.Errorf("outside humidity is %s, want a valid 0%%", cl.OutsideHumidity)
	}
}

func TestParseStatusZone(t *testing.T) {
	// The device clock carries no zone, so the same bytes are a different instant in a
	// different location, and nil has to mean something definite.
	shanghai := time.FixedZone("CST", 8*60*60)
	local, err := ParseStatus(payload(t), shanghai)
	if err != nil {
		t.Fatal(err)
	}
	utc, err := ParseStatus(payload(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2018, 9, 14, 11, 3, 32, 0, shanghai); !local.Time.Equal(want) {
		t.Errorf("frame time is %s, want %s", local.Time, want)
	}
	if !utc.Time.Equal(time.Date(2018, 9, 14, 11, 3, 32, 0, time.UTC)) {
		t.Errorf("nil location gave %s, want the same clock read as UTC", utc.Time)
	}
	if local.Time.Equal(utc.Time) {
		t.Error("the two zones gave the same instant")
	}
}

func TestParseStatusTruncated(t *testing.T) {
	whole := payload(t)
	// Cutting the frame anywhere inside a block has to be an error, never a
	// half-decoded block reported as good.
	for _, n := range []int{0, 1, 20, 41, 42, 60, 90, 130} {
		st, err := ParseStatus(whole[:n], time.UTC)
		if !errors.Is(err, ErrStatusTruncated) {
			t.Errorf("%d bytes gave %v, want ErrStatusTruncated", n, err)
		}
		if st == nil {
			t.Errorf("%d bytes gave a nil Status: the blocks before the cut are still good", n)
		}
	}
}

func TestParseStatusTrailing(t *testing.T) {
	// A byte too many means the layout and the frame disagree somewhere earlier, so it
	// is an error and not a tail to ignore — even though the decoded blocks come back.
	st, err := ParseStatus(append(payload(t), 0x00), time.UTC)
	if !errors.Is(err, ErrTrailing) {
		t.Fatalf("an extra byte gave %v, want ErrTrailing", err)
	}
	if st.Location == nil {
		t.Error("the decoded blocks were dropped with the error")
	}
}

func TestParseStatusUnknownBit(t *testing.T) {
	// Patch the mask to ask for the fuel block as well, which V2.6 leaves without a
	// size. Decoding has to stop there and say so rather than guess: this is the normal
	// result on firmware newer than the document.
	p := payload(t)
	patched := append([]byte(nil), p...)
	patched[40] |= byte(ContentFuel)

	st, err := ParseStatus(patched, time.UTC)
	if err != nil {
		t.Fatalf("an unknown bit is not a failure, got %v", err)
	}
	if st.Incomplete == nil {
		t.Fatal("decoding ran past an unknown content bit")
	}
	if st.Incomplete.Bit != 4 {
		t.Errorf("stopped at bit %d, want 4", st.Incomplete.Bit)
	}
	if st.Incomplete.Remaining != 40 {
		t.Errorf("reported %d bytes unread, want 40", st.Incomplete.Remaining)
	}
	// Everything before the bit is still valid.
	if st.Modules == nil || st.Basic == nil || st.GSensor == nil || st.Location == nil {
		t.Error("the blocks before the unknown bit were dropped")
	}
	// Everything from it on is not.
	if st.Network != nil || st.Disks != nil || st.Alarm != nil || st.Climate != nil {
		t.Error("blocks after the unknown bit were decoded at the wrong offsets")
	}
	if got, want := st.Incomplete.Error(), "howen: stopped at content bit 4 (fuel), 40 bytes unread"; got != want {
		t.Errorf("Incomplete prints %q, want %q", got, want)
	}
}

func TestParseStatusOwnsNothing(t *testing.T) {
	// The decoders copy what they keep, so a FrameReader can reuse its buffer the
	// moment a Status comes back.
	buf := append([]byte(nil), payload(t)...)
	st, err := ParseStatus(buf, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	session := st.Session
	for i := range buf {
		buf[i] = 0xff
	}
	if st.Session != session {
		t.Errorf("session became %q when the frame was overwritten", st.Session)
	}
}

func TestContentSupported(t *testing.T) {
	if ContentSupported != 0x07ef {
		t.Errorf("ContentSupported is %#04x, want 0x07ef", uint16(ContentSupported))
	}
	if !ContentSupported.Has(ContentLocation | ContentAlarm) {
		t.Error("Has is false for bits that are set")
	}
	if ContentSupported.Has(ContentFuel) || ContentSupported.Has(ContentCAN) {
		t.Error("ContentSupported claims a block ParseStatus cannot decode")
	}
	if got, want := Content(0).String(), "none"; got != want {
		t.Errorf("an empty mask prints %q, want %q", got, want)
	}
}
