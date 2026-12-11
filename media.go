package howen

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// MediaHeaderLen is the length of the header inside a [MediaData] payload:
//
//	offset  size  value
//	0..1    2     uint16 LE   media type
//	2..3    2     uint16 LE   channel, from 1
//	4..11   8     uint64 LE   milliseconds since 1970-01-01 UTC
//	12..    N     media data
//
// The timestamp is the one the recorder burns into the picture, so it is the recorder's
// own clock and can be wrong by hours if its time was never set.
const MediaHeaderLen = 12

// ErrShortMedia means a [MediaData] payload is shorter than its own header. Unlike
// [ErrShortFrame] this is not a sign to read more: the frame arrived whole and does not
// hold what it claims to.
var ErrShortMedia = errors.New("howen: media payload shorter than its header")

// ErrMediaTime means a media packet's timestamp is outside the years 2000 to 2100. A
// recorder with no clock set reports a date near 1970, and a corrupt field reports
// anything at all.
var ErrMediaTime = errors.New("howen: media timestamp outside 2000 to 2100")

var (
	earliestMedia = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	latestMedia   = time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
)

// A MediaKind is the media type inside a media packet.
type MediaKind uint16

// The media types of V2.6. The last two arrive during playback only.
const (
	MediaIFrame MediaKind = 1
	MediaPFrame MediaKind = 2

	// MediaAudio is G.726 audio.
	MediaAudio MediaKind = 3

	// MediaSerial is bytes from a serial port on the recorder.
	MediaSerial MediaKind = 4

	// MediaFileData is part of a file transfer. A packet of this kind with no data
	// marks the end of the file.
	MediaFileData MediaKind = 5

	// MediaStatusFrame and MediaAlarmFrame are the status and alarm records the
	// recorder stored alongside the video, replayed in step with it.
	MediaStatusFrame MediaKind = 6
	MediaAlarmFrame  MediaKind = 7
)

var mediaKindNames = map[MediaKind]string{
	MediaIFrame:      "H.264 I-frame",
	MediaPFrame:      "H.264 P-frame",
	MediaAudio:       "G.726 audio",
	MediaSerial:      "serial data",
	MediaFileData:    "file data",
	MediaStatusFrame: "status frame",
	MediaAlarmFrame:  "alarm frame",
}

// String names the media kind for a log line.
func (k MediaKind) String() string {
	if name, ok := mediaKindNames[k]; ok {
		return name
	}
	return fmt.Sprintf("media kind %d", uint16(k))
}

// Video reports whether the kind is a video frame, which is the question a server asks
// before handing bytes to a muxer.
func (k MediaKind) Video() bool { return k == MediaIFrame || k == MediaPFrame }

// A MediaPacket is one decoded [MediaData] payload.
type MediaPacket struct {
	Kind MediaKind

	// Channel is the video channel, from 1. It is meaningless for a file or serial
	// packet, where the recorder sends whatever it likes.
	Channel int

	// Time is the recorder's own timestamp for the packet.
	Time time.Time

	// Data aliases the payload it was parsed from and stays valid as long as that does.
	// A [FrameReader] reuses its buffer, so copy this before the next frame if the
	// bytes have to outlive it.
	Data []byte
}

// EndOfFile reports whether this is the empty packet that closes a file transfer. The
// document defines it only for a transfer; an empty packet on a live connection means
// nothing in particular.
func (p MediaPacket) EndOfFile() bool { return len(p.Data) == 0 }

// ParseMedia decodes a [MediaData] payload. The returned data aliases payload, and loc
// is only the zone the timestamp is reported in, since the timestamp itself is absolute;
// nil means UTC.
//
// A timestamp outside 2000 to 2100 returns [ErrMediaTime], except on a [MediaFileData]
// packet: recorders send whatever they like there, the end-of-file packet included, so
// the packet decodes and its Time is left zero.
func ParseMedia(payload []byte, loc *time.Location) (MediaPacket, error) {
	if loc == nil {
		loc = time.UTC
	}
	if len(payload) < MediaHeaderLen {
		return MediaPacket{}, fmt.Errorf("%w: %d bytes", ErrShortMedia, len(payload))
	}
	p := MediaPacket{
		Kind:    MediaKind(binary.LittleEndian.Uint16(payload[0:2])),
		Channel: int(binary.LittleEndian.Uint16(payload[2:4])),
		Data:    payload[MediaHeaderLen:],
	}
	ms := binary.LittleEndian.Uint64(payload[4:12])
	switch {
	case ms >= uint64(earliestMedia) && ms < uint64(latestMedia):
		p.Time = time.UnixMilli(int64(ms)).In(loc)
	case p.Kind != MediaFileData:
		return MediaPacket{}, fmt.Errorf("%w: %d ms", ErrMediaTime, ms)
	}
	return p, nil
}
