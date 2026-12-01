# Security

## What counts

This library reads bytes that arrive over the public internet from devices nobody
controls. The H-protocol has no authentication at all — a registration carries a device
number and a session number the device picks itself, and there is no secret anywhere in
the protocol — and the media link accepts whatever connects to it. Both are exposed
surfaces, and the following are vulnerabilities rather than bugs:

- a panic on any input: index out of range, slice bounds, nil dereference
- an allocation a short or malformed frame can drive unbounded, including a declared
  payload length that the four-byte length field lets reach four gigabytes
- a read that escapes the frame it came with, or hands back another connection's bytes

What is not a vulnerability here: a device number being accepted as an identity. The
protocol has no way to prove one, this is documented in the package documentation, in
README.md and in docs/PROTOCOL.md, and the access control belongs in the application
above the library.

The simulator under `cmd/` is a development tool, and is out of scope.

## Reporting

Use GitHub's private vulnerability reporting:
<https://github.com/assettrackhq/howen/security/advisories/new>. The report stays private
until an advisory is published, and it stays attached to the code.

Send the frame. The bytes matter more than the description. Expect a first reply within a
few working days.

Please do not open a public issue for something that crashes a server.
