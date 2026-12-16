package howen

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// HeaderLen is the length of the header in front of every payload:
//
//	offset  size  value
//	0       1     0x48 ('H')  constant
//	1       1     0x01        protocol version
//	2..3    2     uint16 LE   message type
//	4..7    4     uint32 LE   payload length, the payload alone
//	8..     N     payload     exactly N bytes
//
// A whole frame is therefore HeaderLen + the length field. There is no start flag, no
// escaping and no checksum: the letter H is the entire sync pattern.
const HeaderLen = 8

const (
	// ID is the first byte of every frame, the letter H.
	ID = 'H'

	// Version is the only protocol version any document or capture shows.
	Version = 1
)

// MaxPayload is the largest payload this library will accept or build. The length
// field is four bytes wide, so a corrupt one can ask for four gigabytes with nothing
// to contradict it; this cap is ours, not the protocol's. Media and file frames are
// the only payloads that come close to it.
const MaxPayload = 16 << 20

var (
	// ErrShortFrame means the buffer holds less than one whole frame. Read more and
	// try again; it is not a protocol error.
	ErrShortFrame = errors.New("howen: incomplete frame")

	// ErrHeader means the first two bytes are not an H-protocol header.
	ErrHeader = errors.New("howen: not an H-protocol frame header")

	// ErrPayloadTooLarge means a payload is longer than MaxPayload.
	ErrPayloadTooLarge = errors.New("howen: payload larger than MaxPayload")
)

// A Frame is one message off the wire: its type, and the payload the header measured.
type Frame struct {
	Type Type

	// Payload aliases the buffer the frame was parsed from and stays valid as long as
	// that buffer does.
	Payload []byte
}

// AppendFrame appends payload, with its header, to dst and returns the extended slice.
func AppendFrame(dst []byte, t Type, payload []byte) ([]byte, error) {
	if len(payload) > MaxPayload {
		return dst, fmt.Errorf("%w: %d bytes", ErrPayloadTooLarge, len(payload))
	}
	var header [HeaderLen]byte
	header[0] = ID
	header[1] = Version
	binary.LittleEndian.PutUint16(header[2:4], uint16(t))
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(payload)))
	dst = append(dst, header[:]...)
	return append(dst, payload...), nil
}

// ParseFrame reads one frame from the front of buf. The returned payload aliases buf,
// and n is how many bytes the frame took, so the next frame starts at buf[n:].
//
// A frame whose header is wrong returns ErrHeader with n = 0; [Resync] finds where the
// next one could start. A frame whose length does not fit in buf yet returns
// ErrShortFrame, which means read more rather than give up.
func ParseFrame(buf []byte) (f Frame, n int, err error) {
	if len(buf) < HeaderLen {
		return Frame{}, 0, ErrShortFrame
	}
	if buf[0] != ID || buf[1] != Version {
		return Frame{}, 0, ErrHeader
	}
	t := Type(binary.LittleEndian.Uint16(buf[2:4]))
	length := int64(binary.LittleEndian.Uint32(buf[4:8]))
	if length > MaxPayload {
		return Frame{}, 0, fmt.Errorf("%w: %s declares %d bytes", ErrPayloadTooLarge, t, length)
	}
	total := HeaderLen + int(length)
	if len(buf) < total {
		return Frame{}, 0, ErrShortFrame
	}
	return Frame{Type: t, Payload: buf[HeaderLen:total]}, total, nil
}

// Resync returns where the next frame could begin after one that did not parse, or -1
// if nothing in buf could. It searches from buf[1:], so it always moves forward, and it
// skips an H that whatever of its header is already in buf rules out: the version byte,
// the type's direction, a length over MaxPayload. An H too close to the end of buf for
// those bytes to be there cannot be ruled out yet and is returned as a candidate: read
// more and try again.
//
// Resynchronising is a guess, not a recovery. The protocol has no checksum, so a byte
// inside a payload can look exactly like a header, and the only real confirmation is
// that the frames after it keep parsing.
func Resync(buf []byte) int {
	for i := 1; i < len(buf); i++ {
		if buf[i] != ID {
			continue
		}
		h := buf[i:]
		if len(h) > 1 && h[1] != Version {
			continue
		}
		if len(h) >= 4 && Type(binary.LittleEndian.Uint16(h[2:4])).Direction() == Reserved {
			continue
		}
		if len(h) >= HeaderLen && int64(binary.LittleEndian.Uint32(h[4:8])) > MaxPayload {
			continue
		}
		return i
	}
	return -1
}

// A FrameReader reads whole frames off a connection. TCP read boundaries have nothing
// to do with frame boundaries, so Next blocks until a frame is complete.
type FrameReader struct {
	r      io.Reader
	header [HeaderLen]byte
	buf    bytes.Buffer
}

const (
	// prealloc is the payload size up to which a declared length is trusted enough to
	// allocate before the bytes arrive.
	prealloc = 64 << 10

	// retain is the largest buffer a FrameReader keeps between frames. One big media
	// frame must not leave a connection holding that much for the rest of its life.
	retain = 1 << 20
)

// NewFrameReader wraps r. Give it a *bufio.Reader if r is a bare connection.
func NewFrameReader(r io.Reader) *FrameReader {
	return &FrameReader{r: r}
}

// Next returns the next frame. Its payload aliases the reader's own buffer and stays
// valid until the following call to Next. At the end of the stream it returns io.EOF.
//
// A reader cannot resynchronise: once bytes have been consumed from a stream they are
// gone, and a wrong header means the stream is no longer trustworthy, so Next returns
// ErrHeader and the connection should be closed. Code that wants to resynchronise owns
// its own buffer and uses [ParseFrame] with [Resync].
func (fr *FrameReader) Next() (Frame, error) {
	if _, err := io.ReadFull(fr.r, fr.header[:]); err != nil {
		return Frame{}, err
	}
	if fr.header[0] != ID || fr.header[1] != Version {
		return Frame{}, ErrHeader
	}
	t := Type(binary.LittleEndian.Uint16(fr.header[2:4]))
	length := int64(binary.LittleEndian.Uint32(fr.header[4:8]))
	if length > MaxPayload {
		return Frame{}, fmt.Errorf("%w: %s declares %d bytes", ErrPayloadTooLarge, t, length)
	}
	// The length is the sender's claim, so the buffer grows with the bytes that arrive
	// and not with the number the header asks for.
	if fr.buf.Cap() > retain {
		fr.buf = bytes.Buffer{}
	}
	fr.buf.Reset()
	if length <= prealloc {
		fr.buf.Grow(int(length))
	}
	if _, err := io.CopyN(&fr.buf, fr.r, length); err != nil {
		// A header that promised bytes makes any end of stream a truncation; a clean EOF
		// belongs only between frames, where ReadFull above reports it.
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return Frame{}, err
	}
	payload := fr.buf.Bytes()
	return Frame{Type: t, Payload: payload}, nil
}
