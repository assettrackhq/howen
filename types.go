package howen

import "fmt"

// A Type is the message type in a frame header. Howen groups the numbers by direction
// rather than by subject, and an answer mirrors its request with the direction nibble
// swapped: a status subscription goes out as [StatusSubscribe] (0x4040) and is answered
// by 0x1040, the same number in the device's range.
type Type uint16

// The message types V2.6 of the document describes, plus the two later ones noted below.
// Everything a server needs for telematics is here: register, subscribe, then read
// [StatusData] and [AlarmData].
const (
	// Heartbeat has an empty body and travels in both directions on both links. The
	// device sends it, and suppresses it while other traffic is flowing; a link with
	// nothing on it for 30 seconds counts as offline.
	Heartbeat Type = 0x0001

	// MediaData carries video, audio, a file or serial bytes on the media link.
	MediaData Type = 0x0011

	// Register and its answer open the signal link, the one that carries signalling,
	// status and alarms.
	Register    Type = 0x1001
	RegisterAck Type = 0x4001

	// MediaRegister and its answer open a media link. A device opens one connection
	// per purpose and says in the registration which purpose it is: live, playback,
	// audio, file, serial or search result.
	MediaRegister    Type = 0x1002
	MediaRegisterAck Type = 0x4002

	// LivePreview asks for a live stream and is answered by 0x1010. The stream itself
	// arrives as [MediaData] on a media link the device opens for it, and the request
	// expires if nothing opens that stream within 300 seconds.
	LivePreview    Type = 0x4010
	LivePreviewAck Type = 0x1010

	// ForceIFrame asks for an immediate key frame. V2.6 marks it not implemented.
	ForceIFrame Type = 0x4011

	// Snapshot asks for a still from a list of channels and is answered with the file
	// name of each one.
	Snapshot    Type = 0x4020
	SnapshotAck Type = 0x1020

	// Audio starts or stops listening, intercom or broadcast.
	Audio    Type = 0x4030
	AudioAck Type = 0x1030

	// StatusSubscribe turns on [StatusData] and says, as a bitmask, which blocks to
	// send. There is no interval field anywhere in the message: how often status
	// arrives is the recorder's own setting. Nothing arrives before the subscription
	// either — a freshly registered device is silent until the server asks.
	StatusSubscribe    Type = 0x4040
	StatusSubscribeAck Type = 0x1040

	// StatusData is the periodic binary status frame: location, inputs, disks and the
	// rest, in the order the subscription mask asked for. See [ParseStatus].
	StatusData Type = 0x1041

	// AlarmSubscribe turns on [AlarmData]. Like the status subscription, it has to be
	// sent before anything arrives.
	AlarmSubscribe    Type = 0x4050
	AlarmSubscribeAck Type = 0x1050

	// AlarmData reports one alarm, as JSON followed by an optional status block. A
	// start and an end arrive as two separate messages. See [ParseAlarm].
	AlarmData Type = 0x1051

	// UpgradeStatus reports the progress of a firmware upgrade. It is absent from
	// V2.6 and known only from a platform's parameter map, so its body is a guess
	// here; this library names the number and decodes nothing.
	UpgradeStatus Type = 0x1052

	// FileSearch asks the device what it has on disk for a time range and a set of
	// channels. The answer comes as several 0x1060 messages, each saying whether more
	// follow.
	FileSearch       Type = 0x4060
	FileSearchResult Type = 0x1060

	// Playback asks for recorded video, and PlaybackSeek moves the position inside a
	// playback already running. The video arrives as [MediaData].
	Playback     Type = 0x4070
	PlaybackAck  Type = 0x1070
	PlaybackSeek Type = 0x4071

	// Serial passes bytes through to a serial port on the recorder and back.
	Serial    Type = 0x4080
	SerialAck Type = 0x1080

	// FileTransfer moves a file in either direction, device to server or server to
	// device, in [MediaData] packets. A zero-length packet marks the end.
	FileTransfer    Type = 0x4090
	FileTransferAck Type = 0x1090

	// FTPTransfer transfers a file over FTP instead. V2.6 marks it not implemented,
	// while saying a firmware upgrade is an FTP transfer and has no command of its
	// own.
	FTPTransfer    Type = 0x4091
	FTPTransferAck Type = 0x1091

	// FileNotify is the device announcing, unasked, that a new file exists: an alarm
	// clip, a snapshot, a log. It names the type and the file, and the server decides
	// whether to pull it with [FileTransfer].
	FileNotify Type = 0x1092

	// FileNotify2 is a second file notification, with a name, a path and a type. Like
	// [UpgradeStatus] it is absent from V2.6 and known only from a parameter map.
	FileNotify2 Type = 0x1093

	// Config reads or writes the recorder's parameter blocks. An empty value means
	// read.
	Config    Type = 0x40A0
	ConfigAck Type = 0x10A0

	// ControlAck is the one answer the whole control group shares. The document says
	// the control commands have no answer of their own except where remarked, so a
	// confirmation arrives here or not at all.
	ControlAck Type = 0x1100

	// The control group. V2.6 marks TimeSync, RecordControl and AlarmReset not
	// implemented.
	PTZ            Type = 0x4100
	Output         Type = 0x4101
	Reboot         Type = 0x4102
	Reset          Type = 0x4103
	TimeSync       Type = 0x4104
	RecordControl  Type = 0x4105
	AlarmReset     Type = 0x4106
	VehicleControl Type = 0x4107
	DiskFormat     Type = 0x4108
)

// typeNames is only for logs and errors. A type missing from it is not invalid: the
// document is from 2017 and firmware has moved on, so an unknown number prints as a
// number.
var typeNames = map[Type]string{
	Heartbeat:          "Heartbeat",
	MediaData:          "MediaData",
	Register:           "Register",
	RegisterAck:        "RegisterAck",
	MediaRegister:      "MediaRegister",
	MediaRegisterAck:   "MediaRegisterAck",
	LivePreview:        "LivePreview",
	LivePreviewAck:     "LivePreviewAck",
	ForceIFrame:        "ForceIFrame",
	Snapshot:           "Snapshot",
	SnapshotAck:        "SnapshotAck",
	Audio:              "Audio",
	AudioAck:           "AudioAck",
	StatusSubscribe:    "StatusSubscribe",
	StatusSubscribeAck: "StatusSubscribeAck",
	StatusData:         "StatusData",
	AlarmSubscribe:     "AlarmSubscribe",
	AlarmSubscribeAck:  "AlarmSubscribeAck",
	AlarmData:          "AlarmData",
	UpgradeStatus:      "UpgradeStatus",
	FileSearch:         "FileSearch",
	FileSearchResult:   "FileSearchResult",
	Playback:           "Playback",
	PlaybackAck:        "PlaybackAck",
	PlaybackSeek:       "PlaybackSeek",
	Serial:             "Serial",
	SerialAck:          "SerialAck",
	FileTransfer:       "FileTransfer",
	FileTransferAck:    "FileTransferAck",
	FTPTransfer:        "FTPTransfer",
	FTPTransferAck:     "FTPTransferAck",
	FileNotify:         "FileNotify",
	FileNotify2:        "FileNotify2",
	Config:             "Config",
	ConfigAck:          "ConfigAck",
	ControlAck:         "ControlAck",
	PTZ:                "PTZ",
	Output:             "Output",
	Reboot:             "Reboot",
	Reset:              "Reset",
	TimeSync:           "TimeSync",
	RecordControl:      "RecordControl",
	AlarmReset:         "AlarmReset",
	VehicleControl:     "VehicleControl",
	DiskFormat:         "DiskFormat",
}

// String names the type for a log line, or prints the number if the type is one this
// library does not know.
func (t Type) String() string {
	if name, ok := typeNames[t]; ok {
		return fmt.Sprintf("%s (0x%04x)", name, uint16(t))
	}
	return fmt.Sprintf("Type(0x%04x)", uint16(t))
}

// A Direction is the range a message type falls in. The ranges are the protocol's own
// and hold for every type, named here or not, which is what makes them worth checking:
// a server that receives a type from the server range is talking to something that is
// not a recorder, and a byte that only looks like a header can often be ruled out this
// way.
type Direction uint8

// The four ranges. Reserved is the zero value, so an unknown Direction is the one that
// should never appear on the wire.
const (
	// Reserved is 0x7000 and above, which the document assigns to nothing.
	Reserved Direction = iota

	// Bidirectional is 0x0000-0x0FFF: [Heartbeat] and [MediaData].
	Bidirectional

	// FromDevice is 0x1000-0x3FFF, recorder to server.
	FromDevice

	// ToDevice is 0x4000-0x6FFF, server to recorder.
	ToDevice
)

// Direction returns the range t falls in.
func (t Type) Direction() Direction {
	switch {
	case t <= 0x0FFF:
		return Bidirectional
	case t <= 0x3FFF:
		return FromDevice
	case t <= 0x6FFF:
		return ToDevice
	default:
		return Reserved
	}
}

// String names the direction for a log line.
func (d Direction) String() string {
	switch d {
	case Bidirectional:
		return "bidirectional"
	case FromDevice:
		return "device to server"
	case ToDevice:
		return "server to device"
	default:
		return "reserved"
	}
}
