package howen

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"time"
)

// A cursor walks a binary frame with a sticky error: the first read that runs past the
// end records the error and every read after it returns a zero value. The block
// decoders can therefore read a block straight through and have the caller check once,
// which is why none of them can read past the end of the buffer.
type cursor struct {
	b   []byte
	i   int
	loc *time.Location
	err error
}

// take returns the next n bytes, or nil once the cursor has failed.
func (c *cursor) take(n int) []byte {
	if c.err != nil {
		return nil
	}
	if n < 0 || len(c.b)-c.i < n {
		c.err = fmt.Errorf("%w: wanted %d bytes at offset %d, %d left",
			ErrStatusTruncated, n, c.i, len(c.b)-c.i)
		return nil
	}
	v := c.b[c.i : c.i+n]
	c.i += n
	return v
}

// bytes returns the next n bytes as a copy, for values the decoded struct keeps.
func (c *cursor) bytes(n int) []byte {
	v := c.take(n)
	if v == nil {
		return nil
	}
	out := make([]byte, n)
	copy(out, v)
	return out
}

func (c *cursor) u8() uint8 {
	v := c.take(1)
	if v == nil {
		return 0
	}
	return v[0]
}

func (c *cursor) u16() uint16 {
	v := c.take(2)
	if v == nil {
		return 0
	}
	return binary.LittleEndian.Uint16(v)
}

func (c *cursor) i16() int16 {
	return int16(c.u16())
}

func (c *cursor) u32() uint32 {
	v := c.take(4)
	if v == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(v)
}

// addr4 reads a four-byte IPv4 address. These are the one place in the protocol where
// the bytes are in address order rather than little-endian.
func (c *cursor) addr4() netip.Addr {
	v := c.take(4)
	if v == nil {
		return netip.Addr{}
	}
	return netip.AddrFrom4([4]byte(v))
}

// invalid records a field whose bytes are present but cannot be what they claim.
func (c *cursor) invalid(format string, args ...any) {
	if c.err == nil {
		c.err = fmt.Errorf("%w: %s at offset %d", ErrStatusInvalid, fmt.Sprintf(format, args...), c.i)
	}
}

// time6 reads a six-byte device timestamp: year since 2000, month, day, hour, minute,
// second, each a plain byte. They are binary, not BCD, which the one real capture
// settles: the year byte is 0x12 for 2018, and the second byte 0x20 for 32 seconds.
//
// A field out of range fails the cursor with [ErrStatusInvalid]: time.Date would
// normalise month 13 into January of the next year and hide the corruption.
func (c *cursor) time6() time.Time {
	v := c.take(6)
	if v == nil {
		return time.Time{}
	}
	year, month, day := 2000+int(v[0]), time.Month(v[1]), int(v[2])
	// The day is checked in UTC so that a zone's skipped hour cannot move it.
	if month < time.January || month > time.December ||
		day < 1 || time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Day() != day ||
		v[3] > 23 || v[4] > 59 || v[5] > 59 {
		c.invalid("device time %d-%d-%d %d:%d:%d", year, v[1], v[2], v[3], v[4], v[5])
		return time.Time{}
	}
	return time.Date(year, month, day, int(v[3]), int(v[4]), int(v[5]), 0, c.loc)
}

// remaining is how many bytes are left unread.
func (c *cursor) remaining() int { return len(c.b) - c.i }

// location reads the 26-byte location block.
func (c *cursor) location() *Location {
	const (
		halfTurn = 1 << 0
		west     = 1 << 1
		belowSea = 1 << 2
		mileage  = 1 << 3
		south    = 1 << 4
	)
	info := c.u8()
	loc := &Location{Fix: FixType(c.u8())}
	loc.Time = c.time6()
	loc.Heading = int(c.u8())
	if info&halfTurn != 0 {
		loc.Heading += 180
	}
	loc.Satellites = int(c.u8())
	loc.Speed = float64(c.u16()) / 100
	loc.Altitude = float64(c.u16()) / 100
	if info&belowSea != 0 {
		loc.Altitude = -loc.Altitude
	}
	loc.Accuracy = c.u16()
	loc.Longitude = c.degreesMinutes("longitude", 180, info&west != 0)
	loc.Latitude = c.degreesMinutes("latitude", 90, info&south != 0)
	loc.HasMileage = info&mileage != 0
	if loc.Heading > 359 {
		c.invalid("heading %d", loc.Heading)
	}
	return loc
}

// degreesMinutes reads the protocol's split coordinate, a degree byte and a four-byte
// minute count, as decimal degrees. Minutes arrive multiplied by ten thousand, and
// sixty of them make a degree, hence 600000. A minute count of a whole degree or more,
// or a coordinate past limit degrees, fails the cursor with [ErrStatusInvalid].
func (c *cursor) degreesMinutes(axis string, limit float64, negative bool) float64 {
	deg, minutes := c.u8(), c.u32()
	v := float64(deg) + float64(minutes)/600000
	if minutes >= 600000 || v > limit {
		c.invalid("%s %d degrees %d minutes", axis, deg, minutes)
		return 0
	}
	if negative {
		return -v
	}
	return v
}

// gsensor reads the g-sensor block: an identifier byte, then the readings it claims.
func (c *cursor) gsensor() *GSensor {
	id := c.u8()
	g := &GSensor{
		HasAcceleration: id&1 != 0,
		HasTilt:         id&2 != 0,
		HasImpact:       id&4 != 0,
	}
	if g.HasAcceleration {
		g.X = float64(c.i16()) / 100
		g.Y = float64(c.i16()) / 100
		g.Z = float64(c.i16()) / 100
	}
	if g.HasTilt {
		g.Tilt = float64(c.i16()) / 100
	}
	if g.HasImpact {
		g.Impact = float64(c.i16()) / 100
	}
	return g
}

// basic reads the four-byte basic status block.
func (c *cursor) basic() *Basic {
	in, doors := c.u8(), c.u8()
	return &Basic{
		ACC:       in&(1<<0) != 0,
		Brake:     in&(1<<1) != 0,
		TurnLeft:  in&(1<<2) != 0,
		TurnRight: in&(1<<3) != 0,
		Forward:   in&(1<<4) != 0,
		Reverse:   in&(1<<5) != 0,

		Doors: DoorSet(in>>6&0x03 | (doors&0x0f)<<2),

		PrivateMode:  doors&(1<<4) != 0,
		WiFiActive:   doors&(1<<5) != 0,
		MobileActive: doors&(1<<6) != 0,
		Sleeping:     doors&(1<<7) != 0,

		Custom: c.u16(),
	}
}

// modules reads the module working status block.
func (c *cursor) modules() *Modules {
	id := c.u16()
	m := &Modules{}
	for i, field := range []*ModuleState{&m.Mobile, &m.Positioning, &m.WiFi, &m.GSensor} {
		if id&(1<<i) != 0 {
			*field = ModuleState(c.u8())
		}
	}
	if id&(1<<4) != 0 {
		m.Recording = ChannelSet(c.u16())
	}
	return m
}

// network reads the mobile network block, which is a fixed five bytes: see
// [MobileNetwork] for why its identifier byte is not a presence mask.
func (c *cursor) network() *MobileNetwork {
	c.u8() // identifier, described nowhere and zero in the one real capture
	n := &MobileNetwork{Signal: c.u8(), Type: c.u8()}
	c.take(2) // reserved
	return n
}

// wifi reads the WiFi block, whose length depends on its identifier byte and on the
// length of the SSID.
func (c *cursor) wifi() *WiFi {
	id := c.u8()
	w := &WiFi{}
	if id&(1<<0) != 0 {
		w.Signal = c.u8()
	}
	if id&(1<<1) != 0 {
		w.Address = c.addr4()
	}
	if id&(1<<2) != 0 {
		w.Gateway = c.addr4()
	}
	if id&(1<<3) != 0 {
		w.Netmask = c.addr4()
	}
	if id&(1<<4) != 0 {
		w.SSID = trimTerminator(c.bytes(int(c.u8())))
	}
	return w
}

// disks reads the hard disk block: one ten-byte group per bit set in the identifier
// byte. The capture proves the identifier drives the length — one bit set, one group
// present, and a frame seventy bytes shorter than a fixed eight groups would need.
func (c *cursor) disks() []Disk {
	id := c.u8()
	var disks []Disk
	for slot := 0; slot < 8; slot++ {
		if id&(1<<slot) == 0 {
			continue
		}
		disks = append(disks, Disk{
			Slot:  slot + 1,
			ID:    c.u8(),
			State: DiskState(c.u8()),
			Size:  c.u32(),
			Free:  c.u32(),
		})
	}
	return disks
}

// alarm reads the alarm block: a four-byte word, then a channel word for each of the
// first four bits that is set.
func (c *cursor) alarm() *AlarmStatus {
	a := &AlarmStatus{Flags: AlarmFlag(c.u32())}
	for i, set := range []*ChannelSet{&a.VideoLoss, &a.Motion, &a.VideoBlind, &a.InputTrigger} {
		if a.Flags&(1<<i) != 0 {
			*set = ChannelSet(c.u16())
		}
	}
	return a
}

// climate reads the temperature and humidity block, a validity word followed by the
// readings it marks valid.
func (c *cursor) climate() *Climate {
	id := c.u16()
	cl := &Climate{}
	for i, t := range []*Temperature{&cl.Inside, &cl.Outside, &cl.Motor, &cl.Device} {
		if id&(1<<i) != 0 {
			*t = Temperature{Celsius: float64(c.i16()) / 100, Valid: true}
		}
	}
	for i, h := range []*Humidity{&cl.InsideHumidity, &cl.OutsideHumidity} {
		if id&(1<<(4+i)) != 0 {
			*h = Humidity{Percent: c.u8(), Valid: true}
		}
	}
	return cl
}

// statistics reads the odometer block. Its flag is two bytes wide, not one like the
// flags above it, and bit 0 covers both readings at once: the document says so, and the
// one independent implementation agrees. The capture cannot confirm it, because the
// device that produced it was not subscribed to this block.
func (c *cursor) statistics() *Statistics {
	s := &Statistics{HasMileage: c.u16()&1 != 0}
	if s.HasMileage {
		s.Total = c.u32()
		s.Today = c.u32()
	}
	return s
}
