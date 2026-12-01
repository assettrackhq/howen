`status-0x1041.bin` is the one real frame any public source prints: the status frame in
Howen's quick-start guide, given there as hex with a field-by-field reading. The bytes
here are that frame, header and all, 139 bytes of which 131 are payload.

It is the fixture `status_test.go` checks every named field against, and the seed the
fuzz corpus starts from. The device number, session, coordinates and disk serial in it are
the vendor's own sample values, not a vehicle of ours.

Everything the simulator under `cmd/fake-mdvr` sends is generated rather than captured:
its serials, sessions, coordinates, ICCIDs and file names are stand-ins.
