// Package howen implements the Howen H-protocol, the protocol Howen ME series mobile
// DVRs speak to a platform: an eight-byte header, little-endian throughout, carrying
// JSON for signalling and three binary frames — status, alarm and media.
//
// The protocol is not a JT/T 808 dialect. It has its own envelope, every multi-byte
// field is little-endian, and the payloads are JSON objects rather than TLV, so none
// of an 808 stack applies to it. A recorder holds two separate TCP connections to the
// platform, a signal link and a media link, each registered and kept alive on its own.
//
// # Ownership of bytes
//
// Nothing here owns the bytes it is handed. [ParseFrame] returns a payload that aliases
// the caller's buffer, and the decoders copy only what they keep: a session string, a
// JSON object, a media payload. A decoded [Status] holds no reference to the frame it
// came from, so the frame can be reused as soon as it returns.
//
// The decoders read bytes that arrive over the public internet from devices nobody
// controls, and the protocol has no checksum, so a length is the only thing that says
// where a frame ends. Every block is bounds-checked, every length is capped, and no
// input returns a panic. A frame that does not add up returns an error that says where
// it stopped, never a half-decoded value with no warning.
//
// # What the caller has to do
//
// The package holds no socket, goroutine or timer, so connection hygiene is the caller's.
// Set a read deadline before every [FrameReader.Next], because it blocks until a frame is
// complete. Recover from a panic per connection, so that one bad frame costs one
// connection and not the process. And refuse unknown devices before reading payloads: a
// device number is a label the sender chose, and [MaxPayload] bounds one frame, not the
// number of them.
//
// # Version tolerance
//
// The published document is V2.6, from December 2017, and devices in the field are
// years past it. A status frame is a bitmask followed by the blocks whose bits are set,
// so a bit this library does not know would shift everything after it. [ParseStatus]
// therefore stops at the first unknown content bit, reports it in [Status.Incomplete]
// with the number of bytes left unread, and returns everything it did decode. Nothing
// guesses at a block size, and nothing discards a frame for carrying a block newer than
// the document — on current firmware that would discard every frame.
//
// Event codes are the other moving part. The ec field reached 44 plus two notifications
// in the range 768-769 while the document still ends at 22, and the whole driver- and
// road-facing set, DMS and ADAS alike, arrives as ec 30 with a sub-code rather than as
// codes of its own. [Event] names what is published and leaves the rest as a number:
// mapping a code onto a product's own event types is policy, and policy does not belong
// in a codec.
//
// # What is confirmed
//
// The envelope, the status frame and the blocks it carries were checked byte for byte
// against the one real capture the vendor prints, 139 bytes with eight blocks present,
// which is in testdata and is what the tests assert. Three of the vendor's own decimal
// conversions beside that capture are wrong; the bytes are not. The JSON signalling,
// the alarm frame and the code tables are from the document's text, not from a capture.
// docs/PROTOCOL.md marks every claim one way or the other and lists what remains
// unconfirmed. We own no hardware.
//
// # Identity
//
// Registration carries a device number and an optional GUID the document itself marks
// as reserved. There is no secret, no signature and no challenge anywhere in the
// protocol, so a device number is a label and never proof: anything that can open a
// socket can claim one. Keep the access control above this library.
package howen
