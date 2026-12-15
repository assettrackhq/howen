# howen — the Howen H-protocol in Go

[![Go Reference](https://pkg.go.dev/badge/github.com/assettrackhq/howen.svg)](https://pkg.go.dev/github.com/assettrackhq/howen)
[![CI](https://github.com/assettrackhq/howen/actions/workflows/ci.yml/badge.svg)](https://github.com/assettrackhq/howen/actions/workflows/ci.yml)
[![Licence](https://img.shields.io/badge/licence-Apache--2.0-blue.svg)](LICENSE)

The H-protocol is what a Howen Technologies ME series mobile DVR speaks to its platform:
an eight-byte header, little-endian throughout, carrying JSON for signalling and three
binary frames — status, alarm and media. The vendor calls it the "Howen Protocol", its
own documents title it *H Protocol*, and every frame on the wire begins with the letter
`H`, which is the whole of its sync pattern. This library is that protocol in Go, with no
dependencies.

It is **not** a JT/T 808 dialect. The envelope is its own, every multi-byte field is
little-endian, and the bodies are JSON objects rather than TLV, so no part of an 808 stack
applies to it — even though the same recorder can be configured to speak 808 on a second
server slot, which is [assettrackhq/jt808](https://github.com/assettrackhq/jt808).

What is here: the envelope and a resynchroniser, the message catalogue, the binary status
frame `0x1041` with every block that has a documented layout, the alarm frame `0x1051`
with its JSON and its event codes, media packets, and the file search, transfer and
notification bodies. No sockets, no device registry, no transcoding — those stay in the
application. [docs/PROTOCOL.md](docs/PROTOCOL.md) is the write-up it was built from, with
every claim marked as confirmed by a capture, confirmed by the document, or unconfirmed.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/img/frame-dark.svg">
    <img alt="The H-protocol frame: the letter H as a constant first byte, a version byte of 0x01, the message type as a little-endian uint16, the payload length as a little-endian uint32 covering the payload alone, then exactly that many bytes. There is no start flag, no escaping, no checksum and no sequence number, and message types are grouped by direction: 0x0000-0x0FFF both ways, 0x1000-0x3FFF device to server, 0x4000-0x6FFF server to device" src="docs/img/frame-light.svg">
  </picture>
</p>

```bash
go get github.com/assettrackhq/howen
```

```go
zone := time.UTC // the wire carries no zone: these are the recorder's own clock

frames := howen.NewFrameReader(bufio.NewReader(conn))
for {
	frame, err := frames.Next()
	if err != nil {
		return err // a FrameReader cannot resynchronise; the link has to go
	}

	switch frame.Type {
	case howen.Heartbeat:
		send(conn, howen.Heartbeat, nil)

	case howen.Register:
		var reg howen.Registration
		if err := json.Unmarshal(frame.Payload, &reg); err != nil {
			return err
		}
		sendJSON(conn, howen.RegisterAck, howen.Ack{Session: reg.Session, Code: howen.CodeSuccess})

		// A registered recorder sends nothing but heartbeats until the server
		// subscribes. Neither subscription has an interval field: how often status
		// arrives is the recorder's own setting.
		sendJSON(conn, howen.StatusSubscribe, howen.StatusSubscription{
			Session: reg.Session, Content: howen.ContentSupported,
		})
		sendJSON(conn, howen.AlarmSubscribe, howen.AlarmSubscription{
			Session: reg.Session, Content: howen.ContentSupported,
		})

	case howen.StatusData:
		status, err := howen.ParseStatus(frame.Payload, zone)
		if status.Incomplete != nil {
			// Firmware newer than the document set a bit this library cannot
			// size. Everything before it is decoded and valid: keep it.
			log.Print(status.Incomplete)
		} else if err != nil {
			return err
		}
		if loc := status.Location; loc != nil && loc.Fix != howen.NoFix {
			log.Printf("%.6f %.6f, %.0f km/h, %d satellites",
				loc.Latitude, loc.Longitude, loc.Speed, loc.Satellites)
		}

	case howen.AlarmData:
		alarm, err := howen.ParseAlarm(frame.Payload, zone)
		if err != nil {
			return err
		}
		// A start and an end arrive as two separate messages.
		if alarm.Triggered() {
			log.Printf("%s, clip %s", alarm.Event.Describe(), alarm.Recording)
		}
	}
}
```

The whole example — a telematics server that accepts the link, answers the registration,
subscribes, reads status and alarms and pulls the clips it is told about — is in
[example_test.go](example_test.go).

## Two links on one recorder

A recorder holds **two separate TCP connections**: a signal link carrying registration,
subscriptions, status and alarms, and a media link carrying live video, playback, audio,
files and serial pass-through. Each is registered on its own, `0x1001` for the signal link
and `0x1002` for a media link, and a recorder opens one media connection per purpose. The
session number the signal link established is the only thing tying them together, and a
link with nothing on it for thirty seconds counts as offline.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/img/links-dark.svg">
    <img alt="A Howen recorder keeps two TCP links to the platform: a signal link that registers with 0x1001, is answered with 0x4001, is subscribed to status with 0x4040 and to alarms with 0x4050, and then carries 0x1041 status, 0x1051 alarms and 0x0001 heartbeats; and a media link that registers with 0x1002 saying whether it is live, playback, audio, file or serial, and then carries 0x0011 packets of H.264 video, G.726 audio, file bytes or serial bytes" src="docs/img/links-light.svg">
  </picture>
</p>

Registration carries a device number and an optional GUID the document itself marks as
reserved. There is **no secret, no signature and no challenge anywhere in the protocol**,
so a device number is a label and never proof: anything that can open a socket can claim
one. Keep the access control above this library.

## What the caller has to do

This library is a codec: it holds no socket, no goroutine and no timer, so everything that
belongs to a connection belongs to the code that owns it. A server built on it needs three
things the library cannot supply.

- **Set a read deadline** before every `FrameReader.Next` (`conn.SetReadDeadline`) and
  renew it as frames arrive. `Next` blocks until a frame is complete, so a device that
  sends a header and stops holds the goroutine, and the memory read so far, for as long as
  the connection stays open.
- **Recover from a panic per connection**, with `defer recover()` at the top of the
  goroutine that serves one. No input is known to make a decoder panic, and the fuzz
  targets keep it that way, but one bad frame should cost one connection and not the
  process.
- **Refuse unknown devices before reading payloads.** The first frame on a link is
  registration, and the only thing known about a sender at that point is a number it
  chose. Check it against the devices you serve, close the connection on a miss, and
  read nothing larger than a registration until it passes. `MaxPayload` bounds one frame,
  not a connection's worth of them.

The decoders cap what they allocate, so a small body cannot ask for a large slice:
`MaxFiles` bounds a file search answer and `MaxChannels` a channel list, and `FrameReader`
grows its buffer with the bytes that arrive rather than with the length a header declares.

## Status: a bitmask and the blocks whose bits are set

`0x1041` is a session, a timestamp, a sixteen-bit content mask, and then the blocks the
mask names, back to back in bit order. Nothing has a fixed offset — a block whose bit is
clear is absent entirely — so a bit this library did not know would shift everything after
it.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/img/status-dark.svg">
    <img alt="A 0x1041 status frame: a one-byte session length, the session, a six-byte timestamp, a sixteen-bit content mask, then the blocks whose bits are set, in bit order. Bit 0 is location at 26 bytes, 1 the g-sensor, 2 basic inputs at 4 bytes, 3 module health, 4 fuel which no published version implements, 5 the mobile network at 5 bytes, 6 WiFi, 7 disks, 8 alarm state, 9 temperature and humidity, 10 the odometer; bits 11 and up have no documented size, so decoding stops at the first unknown bit and reports how many bytes went unread" src="docs/img/status-light.svg">
  </picture>
</p>

**An unknown bit is not an error.** `ParseStatus` stops at the first content bit it cannot
size, reports it in `Status.Incomplete` with the number of bytes left unread, and returns
everything it decoded before it — with a nil error, because that is the ordinary result on
firmware newer than the 2017 document, not a failure. A decoder that threw the frame away
would lose the position, the inputs and the odometer sitting in front of the unknown
block. Discarding frames is the one behaviour this library exists to avoid.

## Alarms, and the event codes that outgrew the document

`0x1051` is a session, a JSON object and an optional binary status block. The JSON names
the event, when it started, when it ended, and the clip and the still the recorder has
already saved for it; the `det` object carries whatever that particular event measured.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/img/alarm-dark.svg">
    <img alt="A 0x1051 alarm frame: a one-byte session length, the session, the JSON length as a little-endian uint32, the JSON body, then whatever is left, which is a binary status block whose layout depends on the ei field of the alarm subscription. The JSON carries no et field while the alarm runs and an et field when it ends, so a start and an end are two separate messages" src="docs/img/alarm-light.svg">
  </picture>
</p>

The `ec` field is the moving part. V2.6 ends at 22; devices in the field reach 44, plus two
notifications in the range 768–769, and the whole driver- and road-facing set — DMS and
ADAS alike, distraction, phone use, smoking, fatigue, forward collision, lane departure,
pedestrian — arrives as `ec` 30 with a sub-code rather than as codes of its own. `Event`
reads the bare, quoted, hex and composite `"30_33"` forms, names what is published and
leaves the rest as a number. Mapping a code onto a product's own event types is policy,
and policy does not belong in a codec.

Every scalar in the JSON is read through a tolerant type, because the same field arrives
quoted on one firmware and bare on the next, and `0x4000` and `16384` are both seen for the
device type.

## Layout

```
.
├── *.go              package howen — the envelope, the catalogue, status, alarms, media, files
├── cmd/fake-mdvr/    a recorder that does not exist, for testing a server
├── testdata/         the one real frame any public source prints
├── docs/
│   ├── PROTOCOL.md   the write-up: the envelope, the blocks, the event codes, what is unconfirmed
│   └── img/          the diagrams in this README
└── .github/          CI, the issue template, contributing and security
```

## What is in the package

| File | What is in it |
|---|---|
| `frame.go` | The eight-byte envelope: `ParseFrame`, `AppendFrame`, a `FrameReader` for a connection, and `Resync` for a buffer that has lost its place. |
| `types.go` | The message catalogue, from `Register` and `Heartbeat` to `PTZ` and `DiskFormat`, and the direction ranges that rule a byte out of being a header. |
| `message.go` | The bodies every link needs: `Registration`, `MediaRegistration`, `Ack`, the two subscriptions, the `Errno` code list, and `AppendJSON`. |
| `status.go` | `ParseStatus` and the ten content blocks the document sizes: location, g-sensor, inputs and doors, module health, mobile network, WiFi, disks, alarm state, climate, odometer. |
| `alarm.go` | `ParseAlarm`, the alarm JSON, the `det` union, and `Event` with the published code names and the sub-codes `ec` 30 carries. |
| `media.go` | `ParseMedia` and the twelve-byte media header: I-frames, P-frames, G.726 audio, serial and file bytes, and the zero-length packet that ends a transfer. |
| `file.go` | File search, transfer and notification: the paging the `err` code drives, channel and storage lists, and the file types. |
| `json.go`, `clock.go` | The tolerant scalars every body is built from, and the timestamp format the protocol prints two different ways for the same field. |

## Commands

| Command | What it is for |
|---|---|
| `cmd/fake-mdvr` | A recorder that does not exist. It registers, heartbeats, reports status once subscribed and raises alarms — and every firmware habit from docs/PROTOCOL.md is a flag, so a server can be held against an undocumented content block, unquoted JSON numbers, frames split across writes and alarms with no binary block, on purpose. |

```bash
go run ./cmd/fake-mdvr -server 127.0.0.1:6608 -status 5s -alarm 30s
```

```bash
go run ./cmd/fake-mdvr -server 127.0.0.1:6608 -unknown-block -bare-numbers -split-writes
```

A server that survives the second line is a server that will survive firmware it has never
seen.

## Confirmed and unconfirmed

This was written from the vendor's own documents and one real frame, not from hardware we
own, and the difference is marked rather than smoothed over. The envelope, the status frame
and its blocks were checked byte for byte against the 139-byte capture Howen's own quick
start prints — three of the vendor's decimal conversions beside that hex are wrong, and the
bytes are not. The JSON signalling, the alarm frame and the code tables are from the
document's text. Doc comments say when a field or a value is unconfirmed, and
[docs/PROTOCOL.md](docs/PROTOCOL.md) ends with the full list of both. A capture that settles
one of them is the most useful thing anyone can send;
[CONTRIBUTING.md](.github/CONTRIBUTING.md) says what to send, and a status frame carrying a
block above bit 11 would be the single most useful of all.

## Ownership of bytes

`ParseFrame` returns a payload that aliases the caller's buffer, and `FrameReader.Next`
returns one valid until the next call — copy what you keep. The decoders copy what they
keep for you: a decoded `Status`, `Alarm` or `MediaPacket` holds no reference to the frame
it came from, so the frame can be reused the moment it returns.

## Correctness

The decoders read bytes that arrive over the public internet from devices nobody controls,
and the protocol has no checksum, so a length field is the only thing saying where a frame
ends. Every block is bounds-checked through one sticky-error cursor, every length is capped
at `MaxPayload`, every list at `MaxFiles` or `MaxChannels`, a status field out of range is
`ErrStatusInvalid`, and no input returns a panic. A frame that does not add up returns an error
saying where it stopped, never a half-decoded value with no warning.

The golden fixture under `testdata/` is the real frame, replayed through the framing and
every block decoder and asserted field by field. Four fuzz targets cover the exposed
surfaces — the header, the status frame, the alarm frame and the media header — and
`cmd/fake-mdvr` is held against the library: the simulator writes its frames by hand from
the field tables while the decoder reads them back, so anything one writes and the other
cannot read is a bug in one of them — the unknown content block and the unquoted JSON
numbers included.

```bash
go test ./...
go test -run '^$' -fuzz '^FuzzParseStatus$' -fuzztime 30s .
```

## Getting the video into your own software

This package reads the Howen H-protocol; it is a library, not a server you can point
recorders at. Where the firmware offers a second server slot set to JT/T 808, terminate
that link yourself with [jt808](https://github.com/assettrackhq/jt808), or send it to a
hosted gateway such as FleetSight (built on jt808, in early access, $3 a camera a month)
and read events, clips and vehicles over an HTTP API with alert webhooks, while Howen VSS keeps
the first slot.
Both routes, with the endpoints and webhook events, are laid out at
https://fleetsight.app/developers/.

A third route: run the whole platform yourself.
[fleetsight](https://github.com/assettrackhq/fleetsight) terminates JT/T 808, JT/T 1078 and
T/JSATL12 on one VM with Postgres and a web console with live video, alarm clips and trips,
AGPL-3.0.

## Licence

Apache-2.0. The two Howen documents this was built from are the vendor's own and are not
redistributed here; see [NOTICE](NOTICE).
