# Howen H-protocol — the wire

The H-protocol is the native protocol of Howen Technologies' ME series mobile DVRs: an
eight-byte binary header, little-endian throughout, carrying JSON for signalling and
three binary frames — status, alarm and media. The vendor calls it "Howen Protocol";
the header's first byte is the ASCII letter `H`, which is where the name used here comes
from.

It is **not** a JT/T 808 dialect. The envelope is its own, every multi-byte field is
little-endian rather than big-endian, and the payloads are JSON objects rather than TLV
bodies, so none of an 808 stack applies. Howen recorders do also speak JT/T 808 — there
is a `JTBASE` configuration block for exactly that — but that is a second, separate
protocol on a second server, and nothing in this document describes it.

## Sources

| Source | Licence | What it gives |
|---|---|---|
| Howen's own *H Protocol V2.6*, December 2017, English, published in [`Cale-Torino/MDVR`](https://github.com/Cale-Torino/MDVR) | None stated | The envelope, the message catalogue, the status blocks, the alarm JSON, the code tables |
| Howen's own *Quick Start* guide, same repository | None stated | One real `0x1041` frame printed as hex, with the vendor's own reading of it |
| [`peuanthinsan/ops-panel`](https://github.com/peuanthinsan/ops-panel) | MIT | An independent implementation of the same documents, read as a second opinion |
| Navixy and pilot-telematics event tables, public web | — | The event codes added after V2.6, and the `ec` = 30 sub-codes |

The two Howen documents are the vendor's own, published by a third party without a
licence. Neither is redistributed here and no text is copied from them: this library was
written from the behaviour they describe, and the one real frame was decoded from scratch
to check it. See [NOTICE](../NOTICE).

Every claim below is marked **confirmed by the capture**, **confirmed by the
specification** (its text, and nothing stronger), or **unconfirmed**. We own no
hardware. [Confirmed and unconfirmed](#confirmed-and-unconfirmed) collects what is still
open.

## Two links on one recorder

A recorder holds **two separate TCP connections** to the platform, and the server has to
keep them apart:

- The **signal link** opens with [`Register`](#registration) (`0x1001`) and carries
  signalling, status and alarms. One per device.
- A **media link** opens with `MediaRegister` (`0x1002`) and carries video, audio, file
  bytes or serial bytes. One per *purpose* — live, playback, audio, file, serial, search
  result — so a device uploading a clip while streaming has two of them.

The registration of a media link repeats the session number the signal link established,
which is the only thing tying the two together. A server that treats the media
connection as a continuation of the signal connection will misread both.

Nothing arrives unasked. A recorder that has registered and been accepted sends
heartbeats and nothing else until the server subscribes; a link with no traffic for 30
seconds counts as offline, and the device suppresses its own heartbeat while other
traffic is flowing. *Confirmed by the specification.*

## The envelope

```
offset  size  value
0       1     0x48 ('H')   constant
1       1     0x01         protocol version
2..3    2     uint16 LE    message type
4..7    4     uint32 LE    payload length — the payload alone
8..     N     payload      exactly N bytes
```

There is no start flag, no escaping, no checksum and no sequence number. **The letter
`H` is the entire sync pattern.** A payload byte can look exactly like a header, so
resynchronising after a bad frame is a guess that only the frames after it can confirm.
*Confirmed by the capture.*

The length field is four bytes wide, so a corrupt one can ask for four gigabytes with
nothing to contradict it. This library caps payloads at 16 MiB; that cap is ours, not
the protocol's.

Message types are grouped by **direction**, not by subject:

| Range | Direction |
|---|---|
| `0x0000`–`0x0FFF` | Both ways: heartbeat, media data |
| `0x1000`–`0x3FFF` | Recorder to server |
| `0x4000`–`0x6FFF` | Server to recorder |
| `0x7000` and above | Assigned to nothing |

An answer mirrors its request with the direction nibble swapped: a status subscription
goes out as `0x4040` and comes back as `0x1040`. The ranges hold for every type, named
in the document or not, which makes them worth checking — a type from the server range
arriving on a server is not a recorder talking. *Confirmed by the specification.*

## The message catalogue

| Type | Name | Body |
|---|---|---|
| `0x0001` | Heartbeat | Empty, both directions |
| `0x0011` | Media data | Binary, see [the media channel](#the-media-channel) |
| `0x1001` / `0x4001` | Register / answer | JSON |
| `0x1002` / `0x4002` | Media register / answer | JSON |
| `0x4010` / `0x1010` | Live preview / answer | JSON |
| `0x4011` | Force I-frame | Marked not implemented in V2.6 |
| `0x4020` / `0x1020` | Snapshot / answer | JSON |
| `0x4030` / `0x1030` | Audio / answer | JSON |
| `0x4040` / `0x1040` | Status subscribe / answer | JSON |
| `0x1041` | **Status data** | Binary, see [status data](#status-data-0x1041) |
| `0x4050` / `0x1050` | Alarm subscribe / answer | JSON |
| `0x1051` | **Alarm data** | JSON with an optional binary tail |
| `0x1052` | Upgrade status | Absent from V2.6; body unconfirmed |
| `0x4060` / `0x1060` | File search / result | JSON, paged |
| `0x4070` / `0x1070` | Playback / answer | JSON |
| `0x4071` | Playback seek | JSON |
| `0x4080` / `0x1080` | Serial passthrough / answer | JSON |
| `0x4090` / `0x1090` | File transfer / answer | JSON |
| `0x4091` / `0x1091` | FTP transfer / answer | Marked not implemented in V2.6 |
| `0x1092` | File notification | JSON, unasked |
| `0x1093` | File notification, second form | Absent from V2.6; body unconfirmed |
| `0x40A0` / `0x10A0` | Configuration read or write / answer | JSON |
| `0x4100`–`0x4108` | Control: PTZ, output, reboot, reset, time sync, record, alarm reset, vehicle, disk format | JSON |
| `0x1100` | Control answer | The one answer the whole control group shares |

The control commands have no answer of their own except where the document remarks
otherwise, so a confirmation arrives on `0x1100` or not at all. V2.6 marks `0x4011`,
`0x4091`, `0x4104`, `0x4105` and `0x4106` not implemented. *Confirmed by the
specification.*

Every answer carries an `err` field from one code list:

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Duplicated session number |
| 2 | Invalid parameter |
| 3 | Invalid command |
| 4 | Device busy |
| 5 | Connection lost |
| 6 | Related file does not exist |
| 7 | Disk does not exist |
| **8** | **More data follows** |
| **9** | **File search finished** |
| 10 | Device is not authorized |
| 255 | Unknown error — added in revision 3.1, so older firmware cannot send it |

Codes 8 and 9 are not failures: they are the paging protocol of a
[file search](#file-search-transfer-and-notification). Code 10 is the recorder refusing
the server, which is about its own licensing — the protocol has no credentials.

## Registration

`0x1001`, JSON. The one message in the protocol where the **device** chooses the session
number that every later message repeats.

| Field | Meaning | Trap |
|---|---|---|
| `dn` | Device number, the recorder's own identifier | Also appears in the RTMP stream name |
| `guid` | "The one and only ID" | Marked *temporarily reserved*; recorders have been seen to omit it |
| `ss` | Session number | Generated by the device here, echoed by the server in every answer |
| `at` | Access network | 0 unknown, 1 wired, 2 WiFi, 3 2G, 4 3G, 5 4G, 6 5G, 7 WiFi + mobile proxy, 8 cable + mobile proxy |
| `mb` | SIM number | |
| `dt` | Device type, two bytes | The **top nibble is the channel count**: `0x4000` is a four-channel recorder. Arrives as `"0x4000"`, `"16384"` or `16384` |
| `dtu` | Device clock | Documented as `2017-01-01 00:10:11`, but the vendor's own sample sends epoch seconds `"1483200611"`. Both forms occur |
| `ap` | Access point name, WiFi mode | Optional |
| `ver` | Firmware version | Optional, and the only field that says which dialect of this protocol the recorder speaks |

The answer, `0x4001`, is `ss` + `err`.

**The device number is a label, not a credential.** There is no secret, no signature and
no challenge anywhere in the protocol, so anything that can open a socket can claim any
device number. Access control belongs above this protocol, not in it.

A media link registers with `0x1002`: `ss`, `dn`, `at`, `mt` (the purpose: 1 live, 2
playback, 3 audio, 4 file, 5 serial, 6 search result), `ch` (the channel, from 1), and
for `mt` = 4 also `of` and `ft`. `of` is a byte offset, which means **resuming an
interrupted file transfer is a first-class feature**, not a workaround.
*Confirmed by the specification; the `of` resume is unconfirmed in practice.*

A server's order of business is therefore: accept the TCP connection, wait for `0x1001`,
answer `0x4001` with `err` = 0, subscribe to status with `0x4040` and alarms with
`0x4050`, then live on heartbeats and read `0x1041` and `0x1051` as they arrive.

## Subscriptions

`0x4040` carries `ss` and `ct`, a 16-bit content mask naming the blocks the recorder
should include in its status frames. **There is no interval field anywhere in the
message**: how often status arrives is the recorder's own setting, not the server's
choice.

`0x4050` is the same shape for alarms, plus `ei`, which the document explains only as
deciding "if the status info contains session number", for compatibility with an older
version. It changes the layout of the binary block an alarm carries, which is why this
library hands that block back as bytes instead of guessing at it.

## Status data (`0x1041`)

```
[session length 1B][session N B][device time 6B][mask uint16 LE][blocks, in bit order]
```

- The session length **includes the terminator**, so an empty session still costs one
  byte.
- The device time is **six plain binary bytes, not BCD**: year since 2000, month, day,
  hour, minute, second. The capture settles it — the year byte is `0x12` for 2018, which
  in BCD would be 12, and the seconds byte is `0x20` for 32 seconds, which in BCD would
  be 20. *Confirmed by the capture.*
- Then the blocks, strictly in bit order. **A block whose bit is clear is absent
  entirely.** No field in the frame has a fixed offset, and a block this library could
  not size would shift everything after it.

| Bit | Block | Size |
|---|---|---|
| 0 | Location | 26 B, fixed |
| 1 | G-sensor | 1 B + readings its own identifier claims |
| 2 | Basic status | 4 B, fixed |
| 3 | Module working status | 2 B + one byte per claimed module + 2 B if recording is claimed |
| 4 | Fuel | **No size anywhere.** V2.6 states it is not implemented |
| 5 | Mobile network | 5 B, fixed |
| 6 | WiFi | 1 B + the fields its identifier claims, SSID counted |
| 7 | Disks | 1 B + 10 B per set slot bit |
| 8 | Alarm | 4 B + 2 B per set bit of the low four |
| 9 | Temperature and humidity | 2 B + readings its validity word claims |
| 10 | Mileage statistics | 2 B + 8 B if its flag is set |
| 11 | iButton | **Body unconfirmed** |
| 12–15 | CAN bus, power, driver behaviour, Bluetooth | **Sizes unconfirmed**, later than V2.6 |

Bits 0–10 inclusive, minus the unimplemented bit 4, are what a decoder can size with
confidence: mask `0x07EF`.

**A mask bit a decoder does not know is not an error.** Modern firmware sets bits the
2017 document never described, and a decoder that throws the frame away loses the
location, the inputs and the odometer that were sitting in front of the unknown block.
This library stops at the first unknown bit, reports it with the number of bytes left
unread, and returns everything before it.

### Location, 26 bytes

| Offset | Field |
|---|---|
| 0 | Info flags: bit 0 heading ≥ 180, bit 1 west, bit 2 below sea level, bit 3 mileage present, bit 4 south |
| 1 | Fix type |
| 2–7 | Position time, same six-byte form |
| 8 | Heading ÷ 2 — add 180 when info bit 0 is set |
| 9 | Satellites |
| 10–11 | Speed × 100, km/h |
| 12–13 | Altitude × 100, m — negate on info bit 2 |
| 14–15 | Accuracy |
| 16 | Longitude, whole degrees |
| 17–20 | Longitude minutes × 10000 |
| 21 | Latitude, whole degrees |
| 22–25 | Latitude minutes × 10000 |

Sixty minutes make a degree, so the fraction is the minutes field over 600000. Info bit
3 promises a mileage reading, and **nothing in the document says where that reading
goes**: there is no room for it in 26 bytes and no extra field is described. *Confirmed
by the capture except the mileage flag, which the capture has clear.*

### G-sensor

An identifier byte, then the readings it claims: bit 0 three axes (X, Y, Z as int16 ×
100), bit 1 tilt, bit 2 impact. The capture carries identifier `0x07`, all three, so the
block is 11 bytes there. *Confirmed by the capture for `0x07` only.*

### Basic status, 4 bytes

Two flag bytes and a two-byte custom field. The first byte: bit 0 ACC, bit 1 brake, bit
2 left indicator, bit 3 right indicator, bit 4 forward gear, bit 5 reverse gear, bits
6–7 the first two door sensors. The second byte: bits 0–3 the remaining four door
sensors, bit 4 private mode, bit 5 WiFi active, bit 6 mobile active, bit 7 sleeping.

**The door bits are split across both bytes**, two at the top of the first and four at
the bottom of the second. It is the easiest field in the frame to get wrong.

### Module working status

A two-byte identifier, then one state byte for each of bits 0–3 — mobile, positioning,
WiFi, g-sensor — and a two-byte channel set on bit 4 saying which channels are
recording. The capture carries identifier `0x001F`, all five, so the block is 8 bytes
there and channels 1–4 are recording. *Confirmed by the capture for `0x001F` only.*

### Mobile network, 5 bytes

An identifier byte **described nowhere**, signal strength, network type, two reserved
bytes. The identifier is zero in the capture, which is what makes it clear it is not a
presence mask: if it were, the four bytes after it would be absent and the frame would
not add up. The block is a fixed five bytes. *Confirmed by the capture.*

### WiFi

An identifier byte, then: bit 0 signal, bit 1 address, bit 2 gateway, bit 3 netmask, bit
4 a counted SSID. The three addresses are four bytes each **in address order, not
little-endian** — the one place in the protocol where that is true. *Confirmed by the
specification.*

### Disks

An identifier byte whose eight bits are the eight slots, then a ten-byte group per set
bit: an ID byte, a state byte, size and free space as uint32. The capture has one bit
set, one group present and a frame seventy bytes shorter than eight fixed groups would
need, which proves the identifier drives the length. The ID byte is **0 in the capture
where the document promises 1–8**. *Confirmed by the capture; the ID field is
unconfirmed.*

### Alarm

A four-byte flag word, then a two-byte channel set for each of the first four flags that
is set — video loss, motion detection, video blind, input trigger — saying which
channels raised it. Every one of those four bits is set in the capture, so the capture
cannot distinguish "conditional" from "always four words". *Confirmed by the
specification; the conditionality is unconfirmed.*

### Temperature and humidity

A two-byte validity word, then an int16 × 100 Celsius reading for each of bits 0–3 —
inside, outside, motor, device — and a percentage byte for each of bits 4–5, inside and
outside humidity. Same caveat as the alarm block: the capture has every bit set.

### Mileage statistics

**A two-byte flag**, not one byte like the identifiers above it, and bit 0 covers both
readings at once: total and today's mileage as uint32. The document says so and the one
independent implementation agrees; the capture cannot confirm it, because the device
that produced it was not subscribed to this block.

## Alarm data (`0x1051`)

```
[session length 1B][session N B][JSON length 4B LE][JSON M B][status block R B or nothing]
```

The JSON body, with every number quoted in the vendor's samples:

| Field | Meaning |
|---|---|
| `dtu` | Device clock |
| `st` | Alarm start |
| `et` | Alarm end — **absent while the alarm is still running** |
| `ec` | Event code |
| `pa` | Snapshot file name, if one was taken |
| `ra` | Recording file name, if one was made |
| `det` | A detail object whose shape depends on `ec` |

A start and an end arrive as **two separate messages**, both repeating `st`; the end
message adds `et`. That is how a server tells an alarm that is over from one that is
still running, and there is no other marker.

The `det` object is a union, not a struct: `ch` channel, `vt` value, `tt` threshold,
`max`, `min`, `avg`, `cur`, `dt` direction, `num` a number plate or phone number, `st` a
state, `de` a duration, `fr` and `to` for a range, `cn` a card number, `up` boarding or
alighting, `ht` historical. Which of them appear depends on `ec`, and firmware sends
fields the document does not list. Every one of them is optional.

The trailing binary block is a status block whose layout depends on the `ei` field of the
alarm subscription — the field the document explains in half a sentence. There is no
length in front of it: it is whatever is left after the JSON. *Confirmed by the
specification.*

### Event codes

The codes count from 1. Navixy and pilot-telematics publish the same numbering for 1 to
22, and the constants in `alarm.go` follow it; an earlier reading of V2.6 as a list from
0 put every code one or more places off, with over speed at 5 and SOS at 21. No capture
in this repository raises an alarm, so the table rests on those two integrators until one
does. *Unconfirmed on the wire.*

| `ec` | Event | Source |
|---|---|---|
| 1 | Video loss | Navixy, pilot-telematics |
| 2 | Motion detection | Navixy, pilot-telematics |
| 3 | Video blind | Navixy, pilot-telematics |
| 4 | Input trigger — **carries a sub-code**: 1 panic button, 2 front door, 3 middle door, 4 rear door | Navixy, pilot-telematics |
| 5 | Emergency | Navixy, pilot-telematics |
| 6 | Low speed | Navixy, pilot-telematics |
| 7 | Over speed | Navixy, pilot-telematics |
| 8 | Low temperature | Navixy, pilot-telematics |
| 9 | High temperature | Navixy, pilot-telematics |
| 10 | Humidity | Navixy, pilot-telematics |
| 11 | Overtime stop | Navixy, pilot-telematics |
| 12 | Acceleration | Navixy, pilot-telematics |
| 13 | Geofence | Navixy, pilot-telematics |
| 14 | Route | Navixy, pilot-telematics |
| 15 | Abnormal door | Navixy, pilot-telematics |
| 16 | Storage | Navixy, pilot-telematics |
| 17 | Fatigue driving | Navixy, pilot-telematics |
| 18 | Fuel | Navixy, pilot-telematics |
| 19 | Abnormal ACC | Navixy, pilot-telematics |
| 20 | GPS module fault | Navixy, pilot-telematics |
| 21 | Front panel opened | Navixy, pilot-telematics |
| 22 | Card swiped | Navixy, pilot-telematics |
| 29 | Passenger counting | Later firmware |
| **30** | **The whole DMS and ADAS set, under one code with a sub-code** | Later firmware |
| 31 | ACC on | Later firmware |
| 43 | Trip end | Later firmware |
| 44 | GPS restored | Later firmware |
| 768, 769 | Trip and upgrade notifications | Later firmware |

Code 0 names nothing. An alarm whose `ec` is missing or empty is refused by `ParseAlarm`
with `ErrNoEvent` rather than read as zero.

`ec` = 30 is the important one: everything a driver-facing camera reports — phone use,
smoking, eyes off the road, yawning, no seat belt, no driver, forward collision, lane
departure, following too close, pedestrian ahead — arrives as code 30 with a sub-code
saying which. The `ec` field is then written as a composite string, `"30_33"`.

**The sub-code numbers are unconfirmed.** Navixy and pilot-telematics publish tables
that disagree with each other: phone use is 34 in one and 69 in the other. Howen's own
V3.9.5 document, which would settle it, is behind a Scribd account.

Mapping `ec` onto a product's own event types is policy. It belongs in the application,
not in a codec, which is why this library names what is published and leaves the rest as
a number.

## The media channel

`0x0011`, on a media link only:

```
offset  size  field
0..1    2     uint16 LE   data frame code
2..3    4     uint16 LE   channel, from 1
4..11   8     uint64 LE   milliseconds
12..    N     payload
```

| Code | Meaning |
|---|---|
| 1 | I-frame, H.264 |
| 2 | P-frame, H.264 |
| 3 | Audio, G.726 |
| 4 | Serial bytes |
| 5 | File data — **a zero-length packet means the transfer or playback is finished** |
| 6 | Status frame, playback only |
| 7 | Alarm frame, playback only |

Audio is G.726 and nothing else. Video is H.264 and nothing else; there is no field that
could say otherwise. *Confirmed by the specification.*

A live request (`0x4010`) **expires after 300 seconds** if nothing opens the media link
for it. Howen's own media server then publishes the stream under fixed names:

```
rtmp://<ip>:1935/live/live_<deviceID>_<channel, 2 digits>_<stream, 2 digits>
rtmp://<ip>:1935/live/voice_<deviceID>_<channel>
http://<ip>:8800/hls/live_<deviceID>_<channel>_<stream>.m3u8
http://<ip>:8800/stat
```

The device number appears in the stream name, which is worth knowing before choosing
device numbers.

## File search, transfer and notification

`0x4060` asks what the recorder has on disk: `st` and `et` for the range, `chl` as a
semicolon-separated channel list (`"1;2;5"`), `ft` for the file type, optionally `ml` for
the storage to look in and `srv` for a server. The answer comes back as several `0x1060`
messages, and **`err` is the paging protocol**: 8 means more follow, 9 means the search
is over and this message carries no files. Each `fi` entry has `st`, `et`, `chl`, `ft`,
`fn`, `fs` and `fd` — a name like `/mnt/sd1/xxxx.264`, a size and a duration.

| `ft` | File type |
|---|---|
| 1 | Recording |
| 2 | Alarm recording |
| 3 | Snapshot |
| 4 | Alarm snapshot |
| 5 | Upgrade |
| 6 | Log |
| 7 | Configuration |

`0x4090` moves a file: `act` (0 device to server, 1 server to device), `srv`, `ft`, `fn`,
`fs`, `fo`. The bytes travel as `0x0011` packets with data frame code 5, and a
zero-length packet ends the transfer.

`0x1092` is the device announcing, unasked, that a new file exists — an alarm clip, a
snapshot, a log. It names the type and the file, and the server decides whether to pull
it. A platform that only ever pulls what it asked for will never see an alarm clip.

Snapshots: `0x4020` takes `cl`, a channel list, and answers `0x1020` with `rl`, a list of
`{ch, fn}` pairs. The recorder may also be configured to upload snapshots over its own
FTP settings instead, in which case nothing about them crosses this protocol.

`0x4091` is an FTP transfer, marked not implemented in V2.6 — while the same document
says a firmware upgrade *is* an FTP transfer and has no command of its own.

## Configuration

`0x40A0` carries `ss` and `sc`, a **case-sensitive** dictionary of named parameter
blocks. An empty string as a value means *read this block*; anything else writes it.
V2.6 names 23 blocks:

```
CLOCK   DIALUP   DISPLAY  GSENSOR  IOSET    JTBASE   LOCAL   MOTIONDETECT
OSD     POWER    PTZ      RECORD   RSBASE   SERVER   SPEED   SSID
STORE   TEMP     TTX      UPGRADE  VIDEOOUT VOLTAGE  WIFI
```

`JTBASE` is the JT/T 808 server settings — the second protocol, configured over this
one.

One trap worth naming: `CLOCK`'s timezone is **a number from 0 to 103**, not an offset.
There are four calibration points per zone, so `"GMT+8 0"` is `"20"`. A server that
writes a timezone it computed from an offset, or that applies its own offset to a
timestamp a recorder already localised, double-shifts every time in the trip.

## One real frame, decoded

The quick-start guide prints one `0x1041` frame as hex: 139 bytes, of which 131 are
payload. It is in [`testdata/status-0x1041.bin`](../testdata/status-0x1041.bin) and it is
what this library's tests assert against.

```
session   len 33, "status-28081102-000001E96BDFB010"
time      2018-09-14 11:03:32
mask      0x03AF — bits 0, 1, 2, 3, 5, 7, 8, 9
location  speed 38.4 km/h, altitude 54 m, accuracy 9,
          113.935187 E, 22.563745 N
gsensor   identifier 0x07 — all three readings
modules   identifier 0x001F, channels 1-4 recording
network   identifier 0, fixed five bytes
disks     one slot, recording
alarm     flag word plus four channel words
climate   validity word plus all six readings
remainder 0 bytes
```

The remainder is what makes this frame worth having. Every block decoded above consumes
exactly as many bytes as the layout says, and the frame ends on the last one — which
means the layout above is not merely plausible, it is arithmetically forced.

Three of the vendor's own decimal conversions printed beside that hex are wrong. The
bytes are not.

## Confirmed and unconfirmed

**Confirmed by the capture:** the envelope; the six-byte timestamp being binary rather
than BCD; the mask driving which blocks are present; the location block's full layout;
the g-sensor block for identifier `0x07`; the basic status block; the module block for
identifier `0x001F`; the mobile network block being a fixed five bytes with an identifier
that is not a presence mask; the disk block's identifier driving its length.

**Confirmed by the specification only:** the whole JSON half — registration,
subscriptions, live view, snapshots, audio, playback, serial, file search and transfer,
configuration; the alarm frame's envelope and JSON; the code list; the WiFi block's
conditional fields and its address byte order; the media packet header and its data frame
codes; the mileage statistics block's two-byte flag.

**Unconfirmed:**

- Where the mileage reading promised by location info bit 3 goes. There is no room for it
  in the 26-byte block and no extra field is described.
- Whether the alarm block's four channel words and the temperature block's six readings
  are genuinely conditional. Every one of those bits is set in the only capture, so
  "conditional" and "always present" are indistinguishable from it.
- The disk block's `ID` field, which the document says is 1–8 and the capture has as 0.
- The iButton block's body, bit 11.
- The sizes of content bits 12–15, and where the second mask word the later blocks would
  need actually sits.
- Whether a recorder really resumes an interrupted upload with `of` at `mt` = 4.
- The exact sub-code numbers under `ec` = 30. Two public tables disagree.
- The bodies of `0x1052` and `0x1093`, which are absent from V2.6 and known only from a
  platform's parameter map.
- Whether `0x4011`, `0x4091`, `0x4104`, `0x4105` and `0x4106` are genuinely unimplemented
  or merely were in 2017.

Those close with hardware, or with one more capture from someone who has it. If you have
either, [CONTRIBUTING.md](../.github/CONTRIBUTING.md) says what to send — a status frame
carrying a block above bit 11 would be the single most useful thing.
