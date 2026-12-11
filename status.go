package howen

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// A Content is the subscription bitmask: which blocks a [StatusSubscribe] asks for, and
// which blocks a [StatusData] frame then carries, in this bit order. A block whose bit
// is clear is absent from the frame entirely, so the frame has no fixed length and
// nothing in it has a fixed offset.
type Content uint16

// The content bits. Bits 0 to 11 are V2.6; bits 12 to 15 are reserved there and in use
// on current firmware, which this library cannot decode and will not guess at.
const (
	ContentLocation Content = 1 << iota
	ContentGSensor
	ContentBasic
	ContentModules

	// ContentFuel is marked not implemented in V2.6, which gives the block no size.
	// Later firmware does send it, so [ParseStatus] stops here rather than guess.
	ContentFuel

	ContentNetwork
	ContentWiFi
	ContentDisk
	ContentAlarm
	ContentClimate
	ContentStatistics

	// ContentIButton appears in the subscription table with no body described
	// anywhere, so [ParseStatus] stops here too.
	ContentIButton

	// The four bits V2.6 calls reserved. Current firmware fills them with CAN and FMS
	// data, supply and supercapacitor voltage, a driver identifier and Bluetooth
	// state, and adds a second mask word whose position in the frame no public source
	// shows. Subscribing to any of them yields a frame this library stops decoding at
	// the first of them.
	ContentCAN
	ContentPower
	ContentDriver
	ContentBluetooth
)

// ContentSupported is every block [ParseStatus] can decode: a subscription built from
// it is the widest one this library reads to the end. It is 0x07ef.
const ContentSupported = ContentLocation | ContentGSensor | ContentBasic | ContentModules |
	ContentNetwork | ContentWiFi | ContentDisk | ContentAlarm | ContentClimate | ContentStatistics

// Has reports whether every bit of c is set in the mask.
func (c Content) Has(bits Content) bool { return c&bits == bits }

var contentNames = [16]string{
	"location", "g-sensor", "basic", "modules", "fuel", "network", "wifi", "disk",
	"alarm", "climate", "statistics", "ibutton", "can", "power", "driver", "bluetooth",
}

// String lists the blocks the mask asks for, for a log line.
func (c Content) String() string {
	if c == 0 {
		return "none"
	}
	var set []string
	for bit := 0; bit < 16; bit++ {
		if c&(1<<bit) != 0 {
			set = append(set, contentNames[bit])
		}
	}
	return strings.Join(set, ",")
}

var (
	// ErrStatusTruncated means a block ran past the end of the frame. The frame is
	// either damaged or laid out differently from what this library expects.
	ErrStatusTruncated = errors.New("howen: status frame ends inside a block")

	// ErrTrailing means every block the mask asked for was decoded and bytes were
	// still left over. That is not a harmless tail: it means the layout and the frame
	// disagree somewhere earlier, and the values already decoded may be wrong, so the
	// error comes with the decoded [Status] rather than instead of it.
	ErrTrailing = errors.New("howen: bytes left after the last block")

	// ErrStatusInvalid means a field of a status frame is present but out of range: a
	// device time with month 13, a latitude past the pole, a heading over 359.
	ErrStatusInvalid = errors.New("howen: status field out of range")
)

// An Incomplete says that decoding stopped at a content bit this library does not know,
// which is a normal thing to meet: the document is V2.6 and firmware has moved past it.
// Everything before the bit is decoded and valid; everything from it on is unread,
// because a block of unknown size cannot be skipped.
type Incomplete struct {
	// Bit is the content bit decoding stopped at, 0 to 15.
	Bit int

	// Remaining is how many bytes were left unread.
	Remaining int
}

// Error lets an Incomplete be logged like an error, for callers that would rather treat
// a partial frame that way.
func (in *Incomplete) Error() string {
	return fmt.Sprintf("howen: stopped at content bit %d (%s), %d bytes unread",
		in.Bit, contentNames[in.Bit], in.Remaining)
}

// A Status is one decoded [StatusData] frame. Every block is a pointer, nil when the
// subscription did not ask for it or the device did not send it, so an absent block is
// never mistaken for a block full of zeroes.
type Status struct {
	// Session is the session string the device generated at registration, with its
	// terminator removed.
	Session string

	// Time is the device's own clock. It arrives without a zone, so it is read in the
	// location given to [ParseStatus].
	Time time.Time

	// Content is the mask as received, including bits this library cannot decode.
	Content Content

	Location   *Location
	GSensor    *GSensor
	Basic      *Basic
	Modules    *Modules
	Network    *MobileNetwork
	WiFi       *WiFi
	Disks      []Disk
	Alarm      *AlarmStatus
	Climate    *Climate
	Statistics *Statistics

	// Incomplete is set when decoding stopped at an unknown content bit. The blocks
	// above it are still valid.
	Incomplete *Incomplete
}

// A FixType says where a position came from, or that there is none.
type FixType uint8

// The fix types.
const (
	NoFix FixType = iota
	FixGPS
	FixBeiDou
	FixGLONASS
	FixAGPS
	FixCell
	FixWiFi
)

// String names the fix type.
func (f FixType) String() string {
	switch f {
	case NoFix:
		return "none"
	case FixGPS:
		return "GPS"
	case FixBeiDou:
		return "BeiDou"
	case FixGLONASS:
		return "GLONASS"
	case FixAGPS:
		return "AGPS"
	case FixCell:
		return "cell"
	case FixWiFi:
		return "wifi"
	default:
		return fmt.Sprintf("FixType(%d)", uint8(f))
	}
}

// A Location is the location block: a position, how it was obtained and when.
type Location struct {
	// Fix is where the position came from. NoFix means the rest is meaningless.
	Fix FixType

	// Time is when the position was taken, which is not the frame's own time.
	Time time.Time

	// Heading is degrees clockwise from north, 0 to 359. The wire carries 0 to 180 in
	// one byte and the other half turn in a flag.
	Heading int

	// Satellites is the satellite count.
	Satellites int

	// Speed is in km/h.
	Speed float64

	// Altitude is in metres. A flag says the device is below sea level, and this
	// field carries the sign.
	Altitude float64

	// Accuracy is the field the vendor labels positioning accuracy in metres. An
	// independent implementation reads the same bytes as HDOP, a unitless number, and
	// no capture settles which is right, so treat the value as a quality hint rather
	// than a distance.
	Accuracy uint16

	// Longitude and Latitude are decimal degrees, negative west and south. The wire
	// carries degrees and minutes in separate fields with the signs in a flag byte,
	// which is where a half-careful decoder loses a vehicle: the minutes are
	// hundred-thousandths of a minute, not a fraction of a degree.
	Longitude float64
	Latitude  float64

	// HasMileage is the info-bit the document sets aside for an odometer reading. No
	// field for the reading exists in V2.6 and none appears in the one real capture,
	// so the flag is reported and nothing is read for it. Mileage arrives in the
	// statistics block instead.
	HasMileage bool
}

// A GSensor is the g-sensor block. Each reading is in g and is present only if the
// device said it was.
type GSensor struct {
	HasAcceleration bool
	X, Y, Z         float64

	HasTilt bool
	Tilt    float64

	HasImpact bool
	Impact    float64
}

// A Door is one of the six doors the protocol can report. Six doors is bus wiring; a
// van reports the first two and leaves the rest closed.
type Door uint8

// The doors, in the bit order the frame uses.
const (
	DoorLeftFront Door = iota
	DoorRightFront
	DoorLeftMiddle
	DoorRightMiddle
	DoorLeftRear
	DoorRightRear
)

// String names the door.
func (d Door) String() string {
	switch d {
	case DoorLeftFront:
		return "left front"
	case DoorRightFront:
		return "right front"
	case DoorLeftMiddle:
		return "left middle"
	case DoorRightMiddle:
		return "right middle"
	case DoorLeftRear:
		return "left rear"
	case DoorRightRear:
		return "right rear"
	default:
		return fmt.Sprintf("Door(%d)", uint8(d))
	}
}

// A DoorSet is a set of doors, one bit each.
type DoorSet uint8

// Open reports whether d is open.
func (s DoorSet) Open(d Door) bool { return d < 6 && s&(1<<d) != 0 }

// String lists the open doors, or "none".
func (s DoorSet) String() string {
	var open []string
	for d := Door(0); d < 6; d++ {
		if s.Open(d) {
			open = append(open, d.String())
		}
	}
	if len(open) == 0 {
		return "none"
	}
	return strings.Join(open, ",")
}

// A Basic is the basic status block: the inputs a recorder is wired to.
type Basic struct {
	ACC       bool
	Brake     bool
	TurnLeft  bool
	TurnRight bool
	Forward   bool
	Reverse   bool

	// Doors is the set of doors currently open.
	Doors DoorSet

	// These four bits are reserved in V2.6 and decoded by an independent
	// implementation as the states below. Firmware that does not set them leaves them
	// false, which is indistinguishable from the states being off.
	PrivateMode  bool
	WiFiActive   bool
	MobileActive bool
	Sleeping     bool

	// Custom is the two-byte field V2.6 calls reserved. It is passed through rather
	// than dropped, because an installer-specific build can put anything there.
	Custom uint16
}

// A ModuleState is a subsystem's health as the recorder reports it.
type ModuleState uint8

// The module states.
const (
	ModuleUnknown ModuleState = iota
	ModuleNormal
	ModuleAbnormal
	ModuleAbsent
)

// String names the state.
func (m ModuleState) String() string {
	switch m {
	case ModuleUnknown:
		return "unknown"
	case ModuleNormal:
		return "normal"
	case ModuleAbnormal:
		return "abnormal"
	case ModuleAbsent:
		return "not present"
	default:
		return fmt.Sprintf("ModuleState(%d)", uint8(m))
	}
}

// A ChannelSet is a set of camera channels, one bit each, numbered from 1 as the labels
// on the recorder are.
type ChannelSet uint16

// Has reports whether channel ch, counted from 1, is in the set.
func (s ChannelSet) Has(ch int) bool { return ch >= 1 && ch <= 16 && s&(1<<(ch-1)) != 0 }

// Channels lists the channels in the set, in order.
func (s ChannelSet) Channels() []int {
	var out []int
	for ch := 1; ch <= 16; ch++ {
		if s.Has(ch) {
			out = append(out, ch)
		}
	}
	return out
}

// String lists the channels, or "none".
func (s ChannelSet) String() string {
	chans := s.Channels()
	if len(chans) == 0 {
		return "none"
	}
	parts := make([]string, len(chans))
	for i, ch := range chans {
		parts[i] = fmt.Sprint(ch)
	}
	return strings.Join(parts, ",")
}

// A Modules is the module working status block, which is where a recorder reports its
// own health unasked: a positioning module that has failed, or a camera channel that
// has stopped recording, arrives in the next status frame without anyone polling for
// it.
//
// A subsystem the device left out of the frame reads as ModuleUnknown, which is also
// the value it sends for unknown, so the two cannot be told apart.
type Modules struct {
	Mobile      ModuleState
	Positioning ModuleState
	WiFi        ModuleState
	GSensor     ModuleState

	// Recording is the set of channels currently recording. It is empty both when
	// nothing is recording and when the device did not report the field.
	Recording ChannelSet
}

// A MobileNetwork is the mobile network block. Its identifier byte has no bit
// description at all in the document, and the one real capture has it at zero with both
// fields that follow present and populated, which is what proves the block is a fixed
// five bytes rather than a mask and its contents. Read it the other way and every field
// after it in the frame shifts.
type MobileNetwork struct {
	// Signal is 0 for invalid, or 1 to 10 with 10 strongest.
	Signal uint8

	// Type is the network type code. The document defers to a table it does not
	// include, so the number is passed through unnamed.
	Type uint8
}

// A WiFi is the WiFi network block. Its fields are present only if the device said they
// were, so an invalid address stays invalid rather than becoming 0.0.0.0.
type WiFi struct {
	// Signal is 0 for invalid, or 1 to 10 with 10 strongest.
	Signal uint8

	// Address, Gateway and Netmask are invalid [netip.Addr] values when absent; check
	// with IsValid. Unlike everything else in the protocol, these four-byte fields
	// are in address order rather than little-endian.
	Address netip.Addr
	Gateway netip.Addr
	Netmask netip.Addr

	// SSID is the network name, with its terminator removed.
	SSID string
}

// A DiskState is what a disk is doing.
type DiskState uint8

// The disk states.
const (
	DiskUnknown DiskState = iota
	DiskRecording
	DiskIdle
	DiskAbnormal
	DiskFull
)

// String names the state.
func (d DiskState) String() string {
	switch d {
	case DiskUnknown:
		return "unknown"
	case DiskRecording:
		return "recording"
	case DiskIdle:
		return "idle"
	case DiskAbnormal:
		return "abnormal"
	case DiskFull:
		return "full"
	default:
		return fmt.Sprintf("DiskState(%d)", uint8(d))
	}
}

// A Disk is one storage device: the block carries a group of these, one per bit set in
// its identifier byte.
type Disk struct {
	// Slot is the bit position the group came from, counted from 1. It is the only
	// reliable identifier: the document says the ID field below holds 1 to 8, the one
	// real capture has it at 0, and an independent implementation reads the same
	// field as 11 to 14 for hard disks and 15 to 18 for SD cards.
	Slot int

	// ID is the ID field as sent, kept for logs and for matching against whatever a
	// particular firmware writes there.
	ID uint8

	State DiskState

	// Size and Free are in megabytes.
	Size uint32
	Free uint32
}

// An AlarmFlag is one bit of the alarm block's identifier word.
type AlarmFlag uint16

// The alarm bits. The first four do not mean an alarm: they mean the channel word that
// follows is valid, with the alarm itself in the channel bits. The rest are the alarm
// state directly. Treating the first four as alarms raises a video-loss alarm on every
// frame from a perfectly healthy vehicle, which is the single easiest way to get this
// block wrong.
const (
	AlarmVideoLoss AlarmFlag = 1 << iota
	AlarmMotion
	AlarmVideoBlind
	AlarmInputTrigger

	AlarmOverSpeed
	AlarmLowSpeed

	// AlarmEmergency is the panic button: the one alarm in the status frame that
	// needs no interpretation.
	AlarmEmergency

	AlarmOvertimeStop
	AlarmVibration
	AlarmGeofenceExit
	AlarmGeofenceEnter
	AlarmLineExit
	AlarmLineEnter
	AlarmFuelLevel
)

var alarmNames = [14]string{
	"video loss", "motion", "video blind", "input trigger", "over speed", "low speed",
	"emergency", "overtime stop", "vibration", "geofence exit", "geofence enter",
	"line exit", "line enter", "fuel level",
}

// String names the flags set, or "none".
func (f AlarmFlag) String() string {
	var set []string
	for bit := 0; bit < 14; bit++ {
		if f&(1<<bit) != 0 {
			set = append(set, alarmNames[bit])
		}
	}
	if len(set) == 0 {
		return "none"
	}
	return strings.Join(set, ",")
}

// An AlarmStatus is the alarm block of a status frame. It is a snapshot of what is
// currently on, not an event: an alarm with a beginning and an end arrives as
// [AlarmData] on the alarm subscription instead.
type AlarmStatus struct {
	// Flags is the identifier word as received. Use [AlarmStatus.Triggered] for the
	// state bits; for the first four, a set bit means the matching channel set below
	// is valid.
	Flags AlarmFlag

	// The channel sets, valid only where the matching flag is set. A valid set with
	// no channels in it is the normal, quiet case.
	VideoLoss    ChannelSet
	Motion       ChannelSet
	VideoBlind   ChannelSet
	InputTrigger ChannelSet
}

// Triggered reports whether a state alarm is on. It is meaningful for the bits from
// [AlarmOverSpeed] onwards; for the first four it reports only that the channel set is
// valid, so it returns false for them to keep a caller from reading a validity bit as
// an alarm.
func (a *AlarmStatus) Triggered(f AlarmFlag) bool {
	const states = ^AlarmFlag(AlarmVideoLoss | AlarmMotion | AlarmVideoBlind | AlarmInputTrigger)
	return a.Flags&f&states != 0
}

// A Temperature is a reading in degrees Celsius that the device may have marked
// invalid, which is not the same as zero.
type Temperature struct {
	Celsius float64
	Valid   bool
}

// String prints the reading, or "invalid".
func (t Temperature) String() string {
	if !t.Valid {
		return "invalid"
	}
	return fmt.Sprintf("%.2f°C", t.Celsius)
}

// A Humidity is a relative humidity in percent that the device may have marked invalid.
type Humidity struct {
	Percent uint8
	Valid   bool
}

// String prints the reading, or "invalid".
func (h Humidity) String() string {
	if !h.Valid {
		return "invalid"
	}
	return fmt.Sprintf("%d%%", h.Percent)
}

// A Climate is the temperature and humidity block. V2.6 marks it not implemented, and
// the one real capture carries it anyway, twelve bytes of zeroes with every validity
// bit set — so not implemented here means the numbers are zero, not that the block is
// missing, and a decoder that skips it on the strength of the label loses the frame.
type Climate struct {
	Inside  Temperature
	Outside Temperature
	Motor   Temperature
	Device  Temperature

	InsideHumidity  Humidity
	OutsideHumidity Humidity
}

// A Statistics is the statistics block: the odometer.
type Statistics struct {
	// HasMileage says the device sent the two readings below.
	HasMileage bool

	// Total and Today are in metres.
	Total uint32
	Today uint32
}

// ParseStatus decodes a [StatusData] payload. The device's clock carries no zone, so
// loc says how to read it; nil means UTC.
//
// The returned Status is never nil, even with an error, because a frame that goes wrong
// late still holds good data early. Three outcomes are worth telling apart:
//
//   - nil error: the whole frame was decoded and nothing was left over.
//   - nil error with Status.Incomplete set: a content bit this library does not know
//     stopped the decode. Everything before it is valid. This is the normal result on
//     firmware newer than the document, not a failure.
//   - an error: the frame ended inside a block ([ErrStatusTruncated]), every block was
//     decoded and bytes remained ([ErrTrailing]), or a field was out of range
//     ([ErrStatusInvalid]). Each means the layout and the frame disagree, so even the
//     decoded values deserve suspicion.
func ParseStatus(b []byte, loc *time.Location) (*Status, error) {
	if loc == nil {
		loc = time.UTC
	}
	c := &cursor{b: b, loc: loc}
	st := &Status{}

	n := int(c.u8())
	st.Session = trimTerminator(c.bytes(n))
	st.Time = c.time6()
	st.Content = Content(c.u16())
	if c.err != nil {
		return st, c.err
	}

	for bit := 0; bit < 16; bit++ {
		if st.Content&(1<<bit) == 0 {
			continue
		}
		switch Content(1 << bit) {
		case ContentLocation:
			st.Location = c.location()
		case ContentGSensor:
			st.GSensor = c.gsensor()
		case ContentBasic:
			st.Basic = c.basic()
		case ContentModules:
			st.Modules = c.modules()
		case ContentNetwork:
			st.Network = c.network()
		case ContentWiFi:
			st.WiFi = c.wifi()
		case ContentDisk:
			st.Disks = c.disks()
		case ContentAlarm:
			st.Alarm = c.alarm()
		case ContentClimate:
			st.Climate = c.climate()
		case ContentStatistics:
			st.Statistics = c.statistics()
		default:
			// ContentFuel, ContentIButton and the four reserved bits. Their size is
			// unknown, so there is nothing to skip: stop and say where.
			st.Incomplete = &Incomplete{Bit: bit, Remaining: c.remaining()}
			return st, nil
		}
		if c.err != nil {
			return st, fmt.Errorf("%w: %s", c.err, contentNames[bit])
		}
	}
	if rest := c.remaining(); rest != 0 {
		return st, fmt.Errorf("%w: %d bytes after %s", ErrTrailing, rest, st.Content)
	}
	return st, nil
}

// trimTerminator drops the trailing NUL the protocol counts in a string's length, and
// any padding behind it.
func trimTerminator(b []byte) string {
	return string(b[:len(b)-lenTrailingZeroes(b)])
}

func lenTrailingZeroes(b []byte) int {
	n := 0
	for n < len(b) && b[len(b)-1-n] == 0 {
		n++
	}
	return n
}
