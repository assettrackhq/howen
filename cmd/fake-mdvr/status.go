package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"time"

	"github.com/assettrackhq/howen"
)

// The vehicle this fake is bolted into: a point in Shenzhen, heading east, with a speed
// that swings either side of the limit so that the over-speed alarm comes and goes.
const (
	homeLatitude  = 22.5431
	homeLongitude = 114.0579
	speedLimit    = 55.0
)

// statusPayload builds the body of a [howen.StatusData] frame: a counted session, the
// recorder's own clock, the content mask, and one block for each bit the mask carries,
// in bit order. A block whose bit is set and whose body is missing shifts every byte
// after it, which is why the order here is a loop over the bits rather than a list.
func (d *device) statusPayload(now time.Time, mask howen.Content) []byte {
	b := appendCounted(nil, d.cfg.session)
	b = appendTime6(b, now)
	b = binary.LittleEndian.AppendUint16(b, uint16(mask))

	for bit := 0; bit < 16; bit++ {
		if mask&(1<<bit) == 0 {
			continue
		}
		switch howen.Content(1 << bit) {
		case howen.ContentLocation:
			b = d.appendLocation(b, now)
		case howen.ContentGSensor:
			b = appendGSensor(b)
		case howen.ContentBasic:
			b = appendBasic(b)
		case howen.ContentModules:
			b = d.appendModules(b)
		case howen.ContentNetwork:
			b = appendNetwork(b)
		case howen.ContentWiFi:
			b = appendWiFi(b)
		case howen.ContentDisk:
			b = appendDisk(b)
		case howen.ContentAlarm:
			b = d.appendAlarmStatus(b, now)
		case howen.ContentClimate:
			b = appendClimate(b)
		case howen.ContentStatistics:
			b = d.appendStatistics(b, now)
		case howen.ContentCAN:
			// No public source gives this block a layout, so what goes here is
			// filler. The point of -unknown-block is that the server meets a bit
			// it cannot size and keeps the blocks before it, not that the bytes
			// mean anything.
			b = append(b, make([]byte, 8)...)
		}
	}
	return b
}

// speed is the vehicle's speed in km/h, swinging from 35 to 75 over two minutes.
func (d *device) speed(now time.Time) float64 {
	elapsed := now.Sub(d.started).Seconds()
	return 55 + 20*math.Sin(elapsed*math.Pi/60)
}

// appendLocation writes the 26-byte location block.
func (d *device) appendLocation(b []byte, now time.Time) []byte {
	elapsed := now.Sub(d.started).Seconds()
	longitude := homeLongitude + elapsed/3600*0.08 // eastwards at road speed

	const heading = 90 // due east, so the half-turn flag stays clear
	b = append(b, 0)   // info: northern, eastern, above sea level, no mileage
	b = append(b, byte(howen.FixGPS))
	b = appendTime6(b, now)
	b = append(b, heading, 11) // heading, satellites
	b = binary.LittleEndian.AppendUint16(b, uint16(math.Round(d.speed(now)*100)))
	b = binary.LittleEndian.AppendUint16(b, uint16(1250)) // altitude, 12.50 m
	b = binary.LittleEndian.AppendUint16(b, 8)            // the field the vendor calls accuracy
	b = appendDegrees(b, longitude)
	return appendDegrees(b, homeLatitude)
}

// appendDegrees writes a coordinate the way the protocol carries it: whole degrees in a
// byte, then minutes in hundred-thousandths in four. The sign lives in the info byte of
// the block, so only the magnitude is written here.
func appendDegrees(b []byte, v float64) []byte {
	v = math.Abs(v)
	degrees := math.Floor(v)
	minutes := math.Round((v - degrees) * 600000)
	b = append(b, byte(degrees))
	return binary.LittleEndian.AppendUint32(b, uint32(minutes))
}

// appendGSensor writes the g-sensor block with all three readings present, which is
// what the one real capture holds.
func appendGSensor(b []byte) []byte {
	b = append(b, 0x07) // acceleration, tilt and impact all present
	for _, g := range []float64{0.02, -0.05, 1.00, 1.50, 0.00} {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(math.Round(g*100))))
	}
	return b
}

// appendBasic writes the four-byte basic status block: ignition on, in forward gear,
// every door shut.
func appendBasic(b []byte) []byte {
	const doors = howen.DoorSet(0)
	in := byte(1<<0 | 1<<4) // ACC, forward
	in |= byte(doors&0x03) << 6
	return append(b, in, byte(doors>>2)&0x0f, 0, 0)
}

// appendModules writes the module working status block: every subsystem healthy and
// every channel recording.
func (d *device) appendModules(b []byte) []byte {
	b = binary.LittleEndian.AppendUint16(b, 0x1f) // all four states, plus recording
	b = append(b, byte(howen.ModuleNormal), byte(howen.ModuleNormal),
		byte(howen.ModuleNormal), byte(howen.ModuleNormal))
	return binary.LittleEndian.AppendUint16(b, uint16(1<<d.cfg.channels)-1)
}

// appendNetwork writes the five-byte mobile network block. Its first byte is not a
// presence mask: the capture has it at zero with both fields after it populated.
func appendNetwork(b []byte) []byte {
	return append(b, 0, 7, 5, 0, 0) // identifier, signal 7 of 10, network type, reserved
}

// appendWiFi writes the WiFi block with every field present, so that a server which
// reads the identifier byte as a length rather than a mask fails here.
func appendWiFi(b []byte) []byte {
	const ssid = "fake-mdvr"
	b = append(b, 0x1f) // signal, address, gateway, netmask and SSID all present
	b = append(b, 4)
	for _, addr := range []string{"192.168.1.50", "192.168.1.1", "255.255.255.0"} {
		ip := netip.MustParseAddr(addr).As4()
		b = append(b, ip[:]...) // address order, not little-endian, unlike the rest
	}
	return appendCounted(b, ssid)
}

// appendDisk writes the hard disk block with one slot filled. The identifier byte is
// what gives the block its length: one bit set, one ten-byte group.
func appendDisk(b []byte) []byte {
	b = append(b, 1<<0, 1, byte(howen.DiskRecording))
	b = binary.LittleEndian.AppendUint32(b, 61000) // size
	return binary.LittleEndian.AppendUint32(b, 12000)
}

// appendAlarmStatus writes the alarm block. A channel word follows for each of the
// first four bits that is set, and nothing follows the bits above them, so the block is
// four bytes when the vehicle is behaving and eight when it is not.
func (d *device) appendAlarmStatus(b []byte, now time.Time) []byte {
	var flags howen.AlarmFlag
	if d.speed(now) > speedLimit {
		flags |= howen.AlarmOverSpeed | howen.AlarmMotion
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(flags))
	if flags&howen.AlarmMotion != 0 {
		b = binary.LittleEndian.AppendUint16(b, 1<<0) // motion on channel 1
	}
	return b
}

// appendClimate writes the temperature and humidity block with every reading valid.
func appendClimate(b []byte) []byte {
	b = binary.LittleEndian.AppendUint16(b, 0x3f) // four temperatures, two humidities
	for _, c := range []float64{23.50, 18.00, 70.00, 41.25} {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(math.Round(c*100))))
	}
	return append(b, 45, 60)
}

// appendStatistics writes the odometer block. Its flag is two bytes wide, unlike the
// one-byte flags above it, and one bit covers both readings.
func (d *device) appendStatistics(b []byte, now time.Time) []byte {
	today := 42 + uint32(now.Sub(d.started).Hours()*60)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint32(b, 128456+today)
	return binary.LittleEndian.AppendUint32(b, today)
}

// alarmPayload builds the body of a [howen.AlarmData] frame: a counted session, the
// length of the JSON, the JSON, and the binary status block that a subscription with ei
// set asks for. A zero end time is an alarm starting; the same alarm ends as a second
// message with et filled in.
func (d *device) alarmPayload(start, end time.Time) []byte {
	now := start
	if !end.IsZero() {
		now = end
	}
	body := fmt.Sprintf(`{"dtu":%q,"st":%q,`, now.Format(howen.ClockLayout), start.Format(howen.ClockLayout))
	if !end.IsZero() {
		body += fmt.Sprintf(`"et":%q,`, end.Format(howen.ClockLayout))
	}
	body += fmt.Sprintf(`"ec":%s,"pa":%q,"ra":%q,"det":{"ch":%s,"vt":%s,"tt":%s}}`,
		d.num(int64(howen.EventOverSpeed)), d.snapshotName(start), d.clipName(start),
		d.num(1), d.float(d.speed(start)), d.float(speedLimit))

	b := appendCounted(nil, d.cfg.session)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(body)))
	b = append(b, body...)
	if d.cfg.noAlarmBlock {
		return b
	}
	// The blocks are the ones the alarm subscription's ct asked for. Its ei field is
	// explained only as whether the status information carries a session number, and
	// no public source shows the variant without one, so this always sends the session.
	mask := d.alarmBlockMask()
	if mask == 0 {
		return b
	}
	return append(b, d.statusPayload(now, mask)...)
}

// float renders a reading the way a recorder writes one, quoted unless the flag says
// otherwise, with two decimals.
func (d *device) float(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	if d.cfg.bareNumbers {
		return s
	}
	return `"` + s + `"`
}

// appendCounted writes a string the way the binary frames carry one: a length byte that
// counts the terminator, the bytes, then the terminator.
func appendCounted(b []byte, s string) []byte {
	b = append(b, byte(len(s)+1))
	b = append(b, s...)
	return append(b, 0)
}

// appendTime6 writes the six-byte device timestamp: year since 2000, month, day, hour,
// minute, second, each a plain byte rather than BCD.
func appendTime6(b []byte, t time.Time) []byte {
	return append(b, byte(t.Year()-2000), byte(t.Month()), byte(t.Day()),
		byte(t.Hour()), byte(t.Minute()), byte(t.Second()))
}
