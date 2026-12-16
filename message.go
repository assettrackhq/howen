package howen

import (
	"encoding/json"
	"fmt"
)

// An Errno is the err field every answer carries, from the document's Code List. Zero is
// success, so it is not an error type: use [Errno.Err] where an error is wanted.
type Errno uint8

// The whole Code List of V2.6. Two of these are not failures at all: a file search
// answers with CodeMoreData until it answers with CodeSearchFinished.
const (
	// CodeSuccess is the only value that means the request was carried out.
	CodeSuccess Errno = 0

	// CodeDuplicateID means the session number is already in use.
	CodeDuplicateID Errno = 1

	CodeInvalidParameter Errno = 2
	CodeInvalidCommand   Errno = 3
	CodeDeviceBusy       Errno = 4
	CodeConnectionLost   Errno = 5
	CodeNoSuchFile       Errno = 6
	CodeNoSuchDisk       Errno = 7

	// CodeMoreData means this answer is one of several and another follows. A file
	// search uses it for every page but the last.
	CodeMoreData Errno = 8

	// CodeSearchFinished closes a file search. It carries no file information.
	CodeSearchFinished Errno = 9

	// CodeNotAuthorized is the device refusing the server, not the other way round.
	// The protocol has no credentials, so this is about the recorder's own licensing.
	CodeNotAuthorized Errno = 10

	// CodeUnknown was added in revision 3.1 of the document, together with a change to
	// code 10. A device older than that revision cannot send it.
	CodeUnknown Errno = 255
)

var errnoNames = map[Errno]string{
	CodeSuccess:          "success",
	CodeDuplicateID:      "duplicated session number",
	CodeInvalidParameter: "invalid parameter",
	CodeInvalidCommand:   "invalid command",
	CodeDeviceBusy:       "device busy",
	CodeConnectionLost:   "connection lost",
	CodeNoSuchFile:       "related file does not exist",
	CodeNoSuchDisk:       "disk does not exist",
	CodeMoreData:         "more data follows",
	CodeSearchFinished:   "file search finished",
	CodeNotAuthorized:    "device is not authorized",
	CodeUnknown:          "unknown error",
}

// String names the code, or prints the number if it is one the document does not list.
func (e Errno) String() string {
	if name, ok := errnoNames[e]; ok {
		return name
	}
	return fmt.Sprintf("error code %d", uint8(e))
}

// OK reports whether the code means the request succeeded.
func (e Errno) OK() bool { return e == CodeSuccess }

// Err turns the code into an error, or nil for [CodeSuccess]. The two paging codes are
// errors here too: a caller that wants them has to look at the code itself, which is the
// safer way round.
func (e Errno) Err() error {
	if e.OK() {
		return nil
	}
	return fmt.Errorf("howen: device answered %s", e)
}

// UnmarshalJSON accepts the code quoted or bare, as "0" or 0.
func (e *Errno) UnmarshalJSON(b []byte) error { return jsonUint(b, 8, e) }

// MarshalJSON writes the quoted decimal form the devices send.
func (e Errno) MarshalJSON() ([]byte, error) { return quoteDecimal(int64(e)), nil }

// A NetworkType is the at field: how the recorder is reaching the platform. It is worth
// keeping per device, because a recorder on 2G cannot carry live video however often it
// is asked.
type NetworkType uint8

// The network types of V2.6. The last two are a recorder behind another device.
const (
	NetworkUnknown NetworkType = 0
	NetworkWired   NetworkType = 1
	NetworkWiFi    NetworkType = 2
	Network2G      NetworkType = 3
	Network3G      NetworkType = 4
	Network4G      NetworkType = 5
	Network5G      NetworkType = 6

	// NetworkWiFiProxy is WiFi plus mobile through a proxy.
	NetworkWiFiProxy NetworkType = 7

	// NetworkCableProxy is a cable plus mobile through a proxy.
	NetworkCableProxy NetworkType = 8
)

var networkNames = map[NetworkType]string{
	NetworkUnknown:    "unknown",
	NetworkWired:      "wired",
	NetworkWiFi:       "WiFi",
	Network2G:         "2G",
	Network3G:         "3G",
	Network4G:         "4G",
	Network5G:         "5G",
	NetworkWiFiProxy:  "WiFi and mobile proxy",
	NetworkCableProxy: "cable and mobile proxy",
}

// String names the network type for a log line.
func (n NetworkType) String() string {
	if name, ok := networkNames[n]; ok {
		return name
	}
	return fmt.Sprintf("network type %d", uint8(n))
}

// UnmarshalJSON accepts the type quoted or bare.
func (n *NetworkType) UnmarshalJSON(b []byte) error { return jsonUint(b, 8, n) }

// MarshalJSON writes the quoted decimal form.
func (n NetworkType) MarshalJSON() ([]byte, error) { return quoteDecimal(int64(n)), nil }

// A DeviceType is the dt field of a registration: two bytes describing the recorder's
// hardware. Only the top nibble is documented, and it holds the channel count.
type DeviceType uint16

// Channels is how many video channels the recorder has, from the top four bits. It is
// the one piece of the device type the document explains, and it is worth having: a
// server that asks channel 5 of a four-channel recorder gets an error per request.
func (d DeviceType) Channels() int { return int(d>>12) & 0x0f }

// String prints the type as the recorders write it.
func (d DeviceType) String() string { return fmt.Sprintf("0x%04x", uint16(d)) }

// UnmarshalJSON accepts the type as the recorders send it, "0x4000" or 16384 or "16384".
func (d *DeviceType) UnmarshalJSON(b []byte) error { return jsonUint(b, 16, d) }

// MarshalJSON writes the hexadecimal quoted form.
func (d DeviceType) MarshalJSON() ([]byte, error) { return quoteHex(uint64(d), 4), nil }

// A MediaPurpose is the mt field of a media link registration: what the connection the
// recorder has just opened is for. A recorder opens one connection per purpose, and the
// server has to keep them apart, because a live stream and a file upload arrive as the
// same [MediaData] frames.
type MediaPurpose uint8

// The six purposes of V2.6.
const (
	PurposeLive         MediaPurpose = 1
	PurposePlayback     MediaPurpose = 2
	PurposeAudio        MediaPurpose = 3
	PurposeFile         MediaPurpose = 4
	PurposeSerial       MediaPurpose = 5
	PurposeSearchResult MediaPurpose = 6
)

var purposeNames = map[MediaPurpose]string{
	PurposeLive:         "live",
	PurposePlayback:     "playback",
	PurposeAudio:        "audio",
	PurposeFile:         "file",
	PurposeSerial:       "serial",
	PurposeSearchResult: "search result",
}

// String names the purpose for a log line.
func (m MediaPurpose) String() string {
	if name, ok := purposeNames[m]; ok {
		return name
	}
	return fmt.Sprintf("media purpose %d", uint8(m))
}

// UnmarshalJSON accepts the purpose quoted or bare.
func (m *MediaPurpose) UnmarshalJSON(b []byte) error { return jsonUint(b, 8, m) }

// MarshalJSON writes the quoted decimal form.
func (m MediaPurpose) MarshalJSON() ([]byte, error) { return quoteDecimal(int64(m)), nil }

// A Registration is the body of a [Register] frame: the first thing a recorder says on a
// signal link, and the only message in the protocol where the device chooses the session
// number that every later message carries.
//
// The device number is a label, not a credential. There is no secret anywhere in the
// protocol, so anything that can open a socket can send any device number; see the
// package documentation.
type Registration struct {
	// DeviceNumber is the recorder's own identifier, dn.
	DeviceNumber String `json:"dn"`

	// GUID is a unique hardware identifier the document marks "temporarily reserved",
	// and recorders have been seen to leave it out.
	GUID String `json:"guid,omitempty"`

	// Session is the session number the device generated, ss. Every later message on
	// this link repeats it, and the server echoes it in its answers.
	Session string `json:"ss"`

	// Network is how the recorder is connected, at.
	Network NetworkType `json:"at"`

	// SIM is the SIM card number, mb.
	SIM String `json:"mb,omitempty"`

	// Device is the hardware type, dt, whose top nibble is the channel count.
	Device DeviceType `json:"dt,omitempty"`

	// Time is the recorder's own clock, dtu. V2.6 prints it both as a formatted
	// timestamp and as epoch seconds, for the same field; [Clock] takes either.
	Time Clock `json:"dtu,omitempty"`

	// AccessPoint is the mobile access point name, ap. Optional.
	AccessPoint String `json:"ap,omitempty"`

	// Firmware is the firmware version, ver. Optional, and the one field that says
	// which dialect of this protocol the recorder actually speaks.
	Firmware String `json:"ver,omitempty"`
}

// A MediaRegistration is the body of a [MediaRegister] frame, the registration of a
// second connection beside the signal link. It repeats the signal link's session number
// and says what the connection is for.
type MediaRegistration struct {
	Session      string       `json:"ss"`
	DeviceNumber String       `json:"dn"`
	Network      NetworkType  `json:"at"`
	Purpose      MediaPurpose `json:"mt"`

	// Channel is the video channel this connection carries, from 1. It has no meaning
	// for a file or serial connection.
	Channel Int64 `json:"ch,omitempty"`

	// Offset is where a file transfer is resuming from, in bytes, sent only when
	// Purpose is [PurposeFile]. A recorder that reconnects mid-upload says here how
	// much the server already has.
	Offset *Int64 `json:"of,omitempty"`

	// FileType is what kind of file is being transferred, sent only when Purpose is
	// [PurposeFile].
	FileType *FileType `json:"ft,omitempty"`
}

// An Ack is the body every answer in the protocol shares: the session it belongs to and
// a code. It is the whole body of a registration answer, a subscription answer and the
// one answer the control group shares, and the start of several longer ones.
type Ack struct {
	Session string `json:"ss"`
	Code    Errno  `json:"err"`
}

// UnmarshalJSON refuses an answer without a code. Zero means success, so an absent or
// empty err read as zero would turn a malformed answer into an accepted one.
func (a *Ack) UnmarshalJSON(b []byte) error {
	type ack Ack // shed this method, keep the tags
	var v struct {
		ack
		Code json.RawMessage `json:"err"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if code, err := unquote(v.Code); err != nil || code == "" || code == "null" {
		return fmt.Errorf("howen: answer carries no err code: %s", b)
	}
	*a = Ack(v.ack)
	return json.Unmarshal(v.Code, &a.Code)
}

// A StatusSubscription is the body of a [StatusSubscribe] frame. Nothing arrives before
// it: a recorder that has registered and been accepted sends nothing but heartbeats
// until the server asks for content, and the mask says which blocks it will then send.
//
// There is no interval in this message. How often status arrives is the recorder's own
// setting, not the server's choice.
type StatusSubscription struct {
	Session string  `json:"ss"`
	Content Content `json:"ct"`
}

// An AlarmSubscription is the body of an [AlarmSubscribe] frame.
type AlarmSubscription struct {
	Session string  `json:"ss"`
	Content Content `json:"ct"`

	// IncludeSession is the ei field, which the document explains only as determining
	// "if the status info contains session number", for compatibility with an older
	// version. It changes the layout of the binary block an alarm carries, which is why
	// [ParseAlarm] hands that block back as bytes rather than guessing at it.
	IncludeSession *Int64 `json:"ei,omitempty"`
}

// AppendJSON marshals v and appends it to dst as a frame of type t. It is the pair to
// [AppendFrame] for the JSON half of the protocol:
//
//	out, err := howen.AppendJSON(out, howen.StatusSubscribe, howen.StatusSubscription{
//		Session: session,
//		Content: howen.ContentSupported,
//	})
func AppendJSON(dst []byte, t Type, v any) ([]byte, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return dst, fmt.Errorf("howen: encoding %s: %w", t, err)
	}
	return AppendFrame(dst, t, body)
}
