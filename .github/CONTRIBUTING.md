# Contributing

This library was written from Howen's own documents and from the one real frame a public
source prints, not from hardware we own. The vendor's English specification is from 2017
and firmware has moved on since: current recorders send event codes it does not list and
status blocks it does not describe. So the most useful thing you can send is bytes.

## What helps most

- **A frame the library gets wrong.** The whole frame as hex, or the JSON if the framing
  was fine, plus the recorder model, the firmware version from the `ver` field of the
  registration, and what you expected. One frame is enough to write a test from.
- **A status frame with a block above bit 11 in it.** This is the biggest hole. Current
  firmware fills bits 12 to 15 with CAN and FMS data, supply voltage, a driver identifier
  and Bluetooth state, and adds a second mask word whose position in the frame no public
  source shows. `ParseStatus` stops at the first such bit and says how many bytes it did
  not read; a capture of one closes the gap.
- **A capture that settles something unconfirmed.** docs/PROTOCOL.md ends with the list:
  where the mileage the location block promises actually goes, whether the channel words
  of the alarm block and the readings of the temperature block really are conditional,
  the disk `ID` field that is zero where the document promises 1 to 8, the body of the
  ibutton block, and the exact sub-codes under event 30. Each closes with one capture.
- **An event code the catalogue does not name.** The code, the `det` object, and what the
  vehicle was doing. Codes above 22 come from third-party platform tables rather than
  from the vendor, and those tables disagree with each other in places.
- **Firmware that behaves differently.** `cmd/fake-mdvr` is where a firmware habit goes
  so that a server can be held against it on purpose.

A request with no bytes in it is hard to act on, and will wait.

## Rules of the house

- **The library has no dependencies and never will.** `go.sum` must not appear; CI fails
  if it does. The standard library's `encoding/json` covers this protocol.
- **An unknown bit is not an error.** Firmware newer than the document is the normal
  case, so a frame the library cannot finish reading has to give back what it did read
  and say where it stopped. Throwing the whole frame away on an unknown block is the one
  behaviour this library exists to avoid.
- **Confirmed and unconfirmed stay marked.** If a change relies on a guess, say so in the
  doc comment and in docs/PROTOCOL.md. Smoothing over the difference is the one thing
  that would make this repository worse than no repository.
- **Event codes do not grow policy here.** What an event means for a fleet — how severe
  it is, whether it pulls video, who it notifies — belongs in the application above the
  library. This library names codes and decodes bodies.
- **The decoder does not crash.** It reads bytes from whatever can open a socket. A fix
  that touches the framing, the status frame, the alarm envelope or the media packet
  should run the fuzz targets.
- **A fix comes with a test that fails without it.** A new block layout comes with bytes
  in the test, and the simulator learns to send it.

## Before opening a pull request

```bash
gofmt -l .
go vet ./...
go test ./...
go build ./cmd/...
```

CI runs the same commands, plus a short fuzz run on each of the four exposed decoders.

## Licence

Apache-2.0, and there is no CLA: opening a pull request contributes the change under the
licence of the project, as section 5 of Apache-2.0 says.

## What to expect

This is maintained alongside a product rather than as a project of its own. Issues with
bytes in them get read first; the rest may sit for a while.
