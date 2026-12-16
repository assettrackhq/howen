package howen

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrShortAlarm means an alarm frame ends before the lengths written inside it say it
// should. The frame is damaged or is laid out differently from what this library expects.
var ErrShortAlarm = errors.New("howen: alarm frame ends inside its own envelope")

// ErrNoEvent is returned by [ParseAlarm] for an alarm whose JSON is not an object or has
// no ec field to say what the alarm is. Reading it as code zero would report an alarm
// the recorder never raised.
var ErrNoEvent = errors.New("howen: alarm carries no event code")

// An EventCode is the ec field of an alarm: what happened. It is the part of this
// protocol that has moved furthest since the document was published, so treat an unknown
// code as data rather than as a fault.
type EventCode uint16

// The event codes of V2.6, which stops at 22, followed by the ones later firmware is
// known to send. Codes outside both sets exist: the published range reaches 44, and
// nothing names every one of them, so a server has to carry an unknown code through
// rather than drop the alarm.
const (
	EventUnknown      EventCode = 0
	EventVideoLost    EventCode = 1
	EventMotion       EventCode = 2
	EventVideoBlind   EventCode = 3
	EventInput        EventCode = 4
	EventEmergency    EventCode = 5
	EventLowSpeed     EventCode = 6
	EventOverSpeed    EventCode = 7
	EventLowTemp      EventCode = 8
	EventHighTemp     EventCode = 9
	EventHumidity     EventCode = 10
	EventOvertimeStop EventCode = 11
	EventAcceleration EventCode = 12
	EventGeofence     EventCode = 13
	EventRoute        EventCode = 14
	EventDoor         EventCode = 15
	EventStorage      EventCode = 16
	EventFatigue      EventCode = 17
	EventFuel         EventCode = 18
	EventAbnormalACC  EventCode = 19
	EventGPSFault     EventCode = 20
	EventPanelOpen    EventCode = 21
	EventCard         EventCode = 22

	// EventPeopleCounting is the passenger counter, absent from V2.6.
	EventPeopleCounting EventCode = 29

	// EventDriving carries the whole driver- and road-facing set: every DMS and ADAS
	// alarm a recorder raises arrives under this one code with a sub-code beside it,
	// which is why [Event] keeps the two apart. Forward collision, lane departure,
	// fatigue, phone use, smoking and the rest are sub-codes, not codes.
	EventDriving EventCode = 30

	// EventACCOn is the ignition going on, where [EventAbnormalACC] is it going on
	// when it should not.
	EventACCOn EventCode = 31

	EventTripEnd     EventCode = 43
	EventGPSRestored EventCode = 44

	// EventTripNotification and EventUpgradeNotification are notifications rather than
	// alarms, and sit far above the alarm range.
	EventTripNotification    EventCode = 768
	EventUpgradeNotification EventCode = 769
)

var eventNames = map[EventCode]string{
	EventUnknown:             "unknown",
	EventVideoLost:           "video lost",
	EventMotion:              "motion",
	EventVideoBlind:          "video blind",
	EventInput:               "input triggered",
	EventEmergency:           "emergency",
	EventLowSpeed:            "low speed",
	EventOverSpeed:           "over speed",
	EventLowTemp:             "low temperature",
	EventHighTemp:            "high temperature",
	EventHumidity:            "humidity",
	EventOvertimeStop:        "overtime stop",
	EventAcceleration:        "acceleration",
	EventGeofence:            "geofence",
	EventRoute:               "route",
	EventDoor:                "abnormal door",
	EventStorage:             "storage",
	EventFatigue:             "fatigue driving",
	EventFuel:                "fuel",
	EventAbnormalACC:         "abnormal ACC",
	EventGPSFault:            "GPS module fault",
	EventPanelOpen:           "front panel opened",
	EventCard:                "card swiped",
	EventPeopleCounting:      "people counting",
	EventDriving:             "driver or road alarm",
	EventACCOn:               "ACC on",
	EventTripEnd:             "trip end",
	EventGPSRestored:         "GPS restored",
	EventTripNotification:    "trip notification",
	EventUpgradeNotification: "upgrade notification",
}

// String names the event, or prints the number for a code no public source names.
func (e EventCode) String() string {
	if name, ok := eventNames[e]; ok {
		return name
	}
	return fmt.Sprintf("event %d", uint16(e))
}

// An Event is the ec field as it arrives: a code, and the sub-code that comes with it
// where the firmware sends one. Everything a driver monitoring or road camera reports
// comes in as [EventDriving] with a sub-code — 33 for fatigue, 1 for a forward collision
// warning, and so on — so the code alone does not identify the alarm.
//
// Sub-code tables disagree between vendors and firmware versions: the same number is
// published as phone use in one and as a missing seatbelt in another. Keep the mapping
// from an Event to your own event types outside the codec, as data you can correct
// without a release.
type Event struct {
	Code EventCode

	// Sub is the sub-code, valid only when HasSub is set. A zero sub-code and no
	// sub-code at all are different things, which is what the flag is for.
	Sub    uint16
	HasSub bool
}

// UnmarshalJSON reads the code in every form it has been seen in: bare, quoted,
// hexadecimal, and the composite "30_33" that carries the sub-code in the same field.
func (e *Event) UnmarshalJSON(b []byte) error {
	s, err := unquote(b)
	if err != nil {
		return err
	}
	*e = Event{}
	if s == "" || s == "null" {
		return nil
	}
	code, sub, composite := strings.Cut(s, "_")
	// The tolerant parser reads an empty part as zero, which would turn "30_" into a
	// sub-code of zero; a composite code needs both of its numbers.
	if composite && (missing(code) || missing(sub)) {
		return fmt.Errorf("howen: event code %q lacks a part", s)
	}
	var c EventCode
	if err := jsonUint([]byte(code), 16, &c); err != nil {
		return err
	}
	e.Code = c
	if composite {
		if err := jsonUint([]byte(sub), 16, &e.Sub); err != nil {
			return err
		}
		e.HasSub = true
	}
	return nil
}

func missing(part string) bool {
	part = strings.TrimSpace(part)
	return part == "" || part == "null"
}

// MarshalJSON writes the composite form when there is a sub-code and the plain quoted
// code when there is not, which is how the field arrived.
func (e Event) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Quote(e.String())), nil
}

// String is the code and its sub-code, both as numbers and as a name where one is known.
func (e Event) String() string {
	if e.HasSub {
		return fmt.Sprintf("%d_%d", uint16(e.Code), e.Sub)
	}
	return strconv.FormatUint(uint64(e.Code), 10)
}

// Describe names the event for a log line: "over speed (7)", or the code and sub-code
// where the sub-code carries the meaning.
func (e Event) Describe() string {
	if e.HasSub {
		return fmt.Sprintf("%s, sub-code %d (%s)", e.Code, e.Sub, e)
	}
	return fmt.Sprintf("%s (%s)", e.Code, e)
}

// A Detail is the det object of an alarm: the measurements that go with the event. Which
// fields are present depends on the event and on the firmware, and the document says in
// as many words that some of this is not implemented yet, so every field here is a
// pointer and nil means the field was absent.
//
// Raw keeps the object as it arrived. Nothing in the protocol stops a firmware from
// adding a field, and the sub-code of an [EventDriving] alarm is not named in any public
// document, so a server that needs more than the fields below reads them from Raw.
type Detail struct {
	// Raw is the whole object as received, including fields this struct does not name.
	Raw json.RawMessage `json:"-"`

	// Channel is the video channel, from 1, on the alarms that have one: video lost,
	// motion, video blind, an input trigger.
	Channel *Int64 `json:"ch,omitempty"`

	// Value, Threshold, Max, Min, Avg and Current are the measurement family, sent
	// with the alarms that compare a reading against a limit: speed, temperature,
	// humidity, fuel. The document gives no unit or precision for any of them, so
	// nothing here scales them.
	Value     *Float64 `json:"vt,omitempty"`
	Threshold *Float64 `json:"tt,omitempty"`
	Max       *Float64 `json:"max,omitempty"`
	Min       *Float64 `json:"min,omitempty"`
	Avg       *Float64 `json:"avg,omitempty"`
	Current   *Float64 `json:"cur,omitempty"`

	// Direction is the axis of a vibration alarm: 1 X, 2 Y, 3 Z, 4 impact, 5 tilt.
	Direction *Int64 `json:"dt,omitempty"`

	// Number identifies which of something the alarm is about, and is the clearest
	// example of why these fields are loosely typed: it is a door number from 1 to 6
	// for a door alarm and a storage name such as "sd1" or "hdd2" for a storage alarm.
	Number *String `json:"num,omitempty"`

	// State is the state the alarm reports, and its meaning comes from the event: 0
	// entering and 1 leaving for a geofence or a route, a door's open or closed state
	// for a door alarm, and for storage 0 lost, 1 broken, 2 not overwriting, 3 write
	// error. On an overtime stop it is not a state at all but the number of seconds
	// the vehicle has been standing.
	State *Int64 `json:"st,omitempty"`

	// Duration is how long a fatigue alarm's driver has been driving.
	Duration *Int64 `json:"de,omitempty"`

	// From and To are a fuel level before and after, on the alarm that reports a
	// sudden change.
	From *Float64 `json:"fr,omitempty"`
	To   *Float64 `json:"to,omitempty"`

	// Card is the card number of a card alarm, Boarding is 1 for boarding and 2 for
	// leaving, and Historical is 1 for a record uploaded later and 2 for one happening
	// now.
	Card       *String `json:"cn,omitempty"`
	Boarding   *Int64  `json:"up,omitempty"`
	Historical *Int64  `json:"ht,omitempty"`
}

// UnmarshalJSON decodes the named fields and keeps the whole object in Raw.
func (d *Detail) UnmarshalJSON(b []byte) error {
	type detail Detail // shed this method, keep the tags
	var v detail
	if err := json.Unmarshal(b, &v); err != nil {
		return fmt.Errorf("howen: decoding alarm detail: %w", err)
	}
	*d = Detail(v)
	d.Raw = append(json.RawMessage(nil), b...)
	return nil
}

// An Alarm is one decoded [AlarmData] frame.
//
// A start and an end are two separate messages for the same alarm: End is empty on the
// one that reports the trigger and set on the one that reports the end, and nothing but
// the event, the channel and the start time ties them together. Treat them as two
// messages about one condition rather than as one message you can wait for.
type Alarm struct {
	// Session is the session number of the link the alarm arrived on.
	Session string `json:"-"`

	// Time is the recorder's clock when it sent the alarm, dtu.
	Time Clock `json:"dtu,omitempty"`

	// Start and End bound the condition. An empty End is a trigger.
	Start Clock `json:"st,omitempty"`
	End   Clock `json:"et,omitempty"`

	// Event is the code and its sub-code.
	Event Event `json:"ec"`

	// Snapshot and Recording are paths on the recorder, pa and ra, naming files the
	// alarm produced. They are not the files: pull them with a [FileTransferRequest],
	// or wait for the [FileNotify] the recorder sends for them.
	Snapshot  String `json:"pa,omitempty"`
	Recording String `json:"ra,omitempty"`

	// Detail is the measurement object. Its fields depend on the event.
	Detail Detail `json:"det,omitempty"`

	// JSON is the alarm's own JSON object, kept because an alarm is the one message
	// whose content varies most between firmware versions and is worth logging whole.
	JSON json.RawMessage `json:"-"`

	// Status is the binary status block that follows the JSON, or nil when there is
	// none. It is not decoded: its layout depends on the ei field of the subscription
	// that asked for it, and no public source shows the variant without a session
	// number, so guessing at it would produce confident nonsense. The subscription
	// mask is yours, so a server that needs the vehicle's state at the moment of an
	// alarm can read the status frames around it instead.
	Status []byte `json:"-"`
}

// Triggered reports whether this message is the start of an alarm rather than its end.
func (a *Alarm) Triggered() bool { return a.End.Empty() }

// ParseAlarm decodes an [AlarmData] payload:
//
//	offset  size  value
//	0       1     session length
//	1       N     session number
//	1+N     4     uint32 LE   JSON length
//	5+N     M     the JSON object
//	5+N+M   R     a binary status block, or nothing
//
// The timestamps inside the JSON stay as the recorder wrote them: resolve them with
// [Clock.In] and the recorder's zone. The returned Alarm holds no reference to b.
func ParseAlarm(b []byte) (*Alarm, error) {
	if len(b) > MaxPayload {
		return nil, fmt.Errorf("%w: alarm of %d bytes", ErrPayloadTooLarge, len(b))
	}
	if len(b) < 1 {
		return nil, fmt.Errorf("%w: empty payload", ErrShortAlarm)
	}
	n := int(b[0])
	if len(b) < 1+n+4 {
		return nil, fmt.Errorf("%w: %d bytes hold a %d-byte session and no length",
			ErrShortAlarm, len(b), n)
	}
	a := &Alarm{Session: trimTerminator(b[1 : 1+n])}
	rest := b[1+n:]
	length := int64(binary.LittleEndian.Uint32(rest[:4]))
	rest = rest[4:]
	if length > int64(len(rest)) {
		return a, fmt.Errorf("%w: JSON declares %d bytes, %d left",
			ErrShortAlarm, length, len(rest))
	}
	a.JSON = append(json.RawMessage(nil), rest[:length]...)
	if tail := rest[length:]; len(tail) > 0 {
		a.Status = append([]byte(nil), tail...)
	}
	if t := bytes.TrimSpace(a.JSON); len(t) == 0 || t[0] != '{' {
		return a, fmt.Errorf("%w: JSON is not an object", ErrNoEvent)
	}
	var probe struct {
		Event json.RawMessage `json:"ec"`
	}
	if err := json.Unmarshal(a.JSON, &probe); err != nil {
		return a, fmt.Errorf("howen: decoding alarm: %w", err)
	}
	if ec, err := unquote(probe.Event); err != nil || missing(ec) {
		return a, fmt.Errorf("%w: ec is %s", ErrNoEvent, orAbsent(probe.Event))
	}
	if err := json.Unmarshal(a.JSON, a); err != nil {
		return a, fmt.Errorf("howen: decoding alarm: %w", err)
	}
	return a, nil
}

func orAbsent(raw json.RawMessage) string {
	if raw == nil {
		return "absent"
	}
	return string(raw)
}
