package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/assettrackhq/howen"
)

// A device is one fake recorder on one signal link.
type device struct {
	cfg     config
	conn    net.Conn
	started time.Time

	// mu guards the registration and the two subscriptions, which the read loop sets
	// and the timers read.
	mu         sync.Mutex
	registered bool
	content    howen.Content
	alarms     bool
	alarmBlock howen.Content

	// writes serialises the frames the timers and the read loop both send.
	writes sync.Mutex
}

// run registers, then sends what it has been subscribed to until the link drops.
func (d *device) run() error {
	if err := d.send(howen.Register, d.registration(d.started)); err != nil {
		return err
	}

	read := make(chan error, 1)
	go func() { read <- d.read() }()

	heartbeat, stopHeartbeat := tick(d.cfg.heartbeat)
	defer stopHeartbeat()
	status, stopStatus := tick(d.cfg.status)
	defer stopStatus()
	alarm, stopAlarm := tick(d.cfg.alarm)
	defer stopAlarm()

	// clear is nil while no alarm is up, and a nil channel never fires in a select.
	var clear <-chan time.Time
	var since time.Time

	for {
		select {
		case err := <-read:
			return err

		case <-heartbeat:
			// A real recorder suppresses the heartbeat while other traffic is
			// flowing. This one does not, which is the easier case for a server.
			if err := d.send(howen.Heartbeat, nil); err != nil {
				return err
			}

		case now := <-status:
			mask := d.subscription()
			if mask == 0 {
				continue // registered and silent, because nobody has asked yet
			}
			if err := d.send(howen.StatusData, d.statusPayload(now, mask)); err != nil {
				return err
			}

		case now := <-alarm:
			if !d.alarmsWanted() || clear != nil {
				continue
			}
			since = now
			if err := d.send(howen.AlarmData, d.alarmPayload(since, time.Time{})); err != nil {
				return err
			}
			// The recorder saves a clip and a still of its own accord, and says so
			// without being asked.
			if err := d.send(howen.FileNotify, d.fileNotification(since)); err != nil {
				return err
			}
			clear = time.After(d.cfg.alarmFor)

		case now := <-clear:
			clear = nil
			// An alarm ends as a second message, the same event with et filled in.
			if err := d.send(howen.AlarmData, d.alarmPayload(since, now)); err != nil {
				return err
			}
		}
	}
}

// read answers the server until the link ends.
func (d *device) read() error {
	frames := howen.NewFrameReader(bufio.NewReader(d.conn))
	for {
		frame, err := frames.Next()
		if err != nil {
			return err
		}
		if err := d.handle(frame); err != nil {
			return err
		}
	}
}

// handle answers one frame from the server.
func (d *device) handle(frame howen.Frame) error {
	switch frame.Type {
	case howen.Heartbeat:
		return d.send(howen.Heartbeat, nil)

	case howen.RegisterAck:
		var ack howen.Ack
		if err := json.Unmarshal(frame.Payload, &ack); err != nil {
			return err
		}
		if err := d.mine(ack.Session); err != nil {
			return err
		}
		if err := ack.Code.Err(); err != nil {
			return err
		}
		d.mu.Lock()
		d.registered = true
		d.mu.Unlock()
		log.Printf("registration accepted, session %s", ack.Session)
		return nil

	case howen.StatusSubscribe:
		var sub howen.StatusSubscription
		if err := json.Unmarshal(frame.Payload, &sub); err != nil {
			return err
		}
		if err := d.subscribable(sub.Session); err != nil {
			return err
		}
		// A recorder sends the blocks it has, not the ones it was asked for, and
		// firmware newer than the document sends blocks nobody asked for at all.
		mask := sub.Content & howen.ContentSupported
		if d.cfg.unknownBlock {
			mask |= howen.ContentCAN
		}
		d.mu.Lock()
		d.content = mask
		d.mu.Unlock()
		log.Printf("status subscription: asked for %s, sending %s", sub.Content, mask)
		return d.send(howen.StatusSubscribeAck, d.ack())

	case howen.AlarmSubscribe:
		var sub howen.AlarmSubscription
		if err := json.Unmarshal(frame.Payload, &sub); err != nil {
			return err
		}
		if err := d.subscribable(sub.Session); err != nil {
			return err
		}
		d.mu.Lock()
		d.alarms = true
		d.alarmBlock = sub.Content & howen.ContentSupported
		d.mu.Unlock()
		log.Printf("alarm subscription accepted, status block %s", sub.Content)
		return d.send(howen.AlarmSubscribeAck, d.ack())

	case howen.FileSearch:
		var req howen.FileSearchRequest
		if err := json.Unmarshal(frame.Payload, &req); err != nil {
			return err
		}
		log.Printf("file search: channels %s, type %s", req.Channels, req.FileType)
		// The answer is paged, and every page but the last says that more follow.
		if err := d.send(howen.FileSearchResult, d.fileSearchPage(req)); err != nil {
			return err
		}
		return d.send(howen.FileSearchResult, d.fileSearchDone())

	case howen.FileTransfer:
		var req howen.FileTransferRequest
		if err := json.Unmarshal(frame.Payload, &req); err != nil {
			return err
		}
		log.Printf("asked to send %s to %s", req.Name, req.Server)
		// The file itself would go to req.Server over a second connection
		// registered with PurposeFile. This fake answers and sends nothing: a media
		// link is a program of its own.
		return d.send(howen.FileTransferAck, d.transferAnswer())

	case howen.PTZ, howen.Output, howen.Reboot, howen.Reset, howen.TimeSync,
		howen.RecordControl, howen.AlarmReset, howen.VehicleControl, howen.DiskFormat:
		log.Printf("control: %s", frame.Type)
		return d.send(howen.ControlAck, d.ack())

	default:
		// Not an error. The document is V2.6 and a platform may send anything.
		log.Printf("ignored %s, %d bytes", frame.Type, len(frame.Payload))
		return nil
	}
}

// send writes one frame, in two halves if the flag asks for it.
func (d *device) send(t howen.Type, payload []byte) error {
	frame, err := howen.AppendFrame(nil, t, payload)
	if err != nil {
		return err
	}
	d.writes.Lock()
	defer d.writes.Unlock()
	if !d.cfg.splitWrites {
		_, err = d.conn.Write(frame)
		return err
	}
	// TCP read boundaries have nothing to do with frame boundaries. Splitting inside
	// the header is the worse half of that, so that is where this splits.
	half := len(frame) / 2
	if _, err := d.conn.Write(frame[:half]); err != nil {
		return err
	}
	_, err = d.conn.Write(frame[half:])
	return err
}

// subscription is the status mask the server asked for, or zero if it has not asked.
func (d *device) subscription() howen.Content {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.content
}

// alarmBlockMask is the status mask the alarm subscription asked to carry with each alarm.
func (d *device) alarmBlockMask() howen.Content {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.alarmBlock
}

// mine refuses a message for another link's session. A recorder that took it would let a
// server that mixes up its sessions pass every test.
func (d *device) mine(session string) error {
	if session != d.cfg.session {
		return fmt.Errorf("server sent session %q on the link of session %q", session, d.cfg.session)
	}
	return nil
}

// subscribable refuses a subscription before registration or for another session.
func (d *device) subscribable(session string) error {
	d.mu.Lock()
	registered := d.registered
	d.mu.Unlock()
	if !registered {
		return errors.New("server subscribed before accepting the registration")
	}
	return d.mine(session)
}

// alarmsWanted reports whether the server has subscribed to alarms.
func (d *device) alarmsWanted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.alarms
}

// tick returns a channel that fires every d, or a nil channel if d is not positive,
// because a nil channel in a select simply never fires.
func tick(d time.Duration) (<-chan time.Time, func()) {
	if d <= 0 {
		return nil, func() {}
	}
	t := time.NewTicker(d)
	return t.C, t.Stop
}

// The JSON bodies. Every one of them is written out here rather than marshalled
// through the library, so that -bare-numbers can send what some firmware sends and the
// library's tolerance is tested rather than assumed.

// num renders a number the way the flag asks. Every sample in the document quotes its
// numbers, including the ones its own field tables call integers.
func (d *device) num(v int64) string {
	s := strconv.FormatInt(v, 10)
	if d.cfg.bareNumbers {
		return s
	}
	return `"` + s + `"`
}

// hexnum renders a number the way the document writes a mask or a device type, as
// "0x07ef". Bare mode writes the decimal instead, because a bare 0x07ef is not JSON.
func (d *device) hexnum(v uint64, digits int) string {
	if d.cfg.bareNumbers {
		return strconv.FormatUint(v, 10)
	}
	return fmt.Sprintf(`"0x%0*x"`, digits, v)
}

// registration is the body of a [howen.Register] frame. The device type carries the
// channel count in its top nibble, which is the one part of it the document explains.
func (d *device) registration(now time.Time) []byte {
	return []byte(fmt.Sprintf(`{"dn":%q,"ss":%q,"at":%s,"mb":%q,"dt":%s,"dtu":%q,"ver":%q}`,
		d.cfg.dn, d.cfg.session, d.num(int64(howen.Network4G)), "8946071210000000000",
		d.hexnum(uint64(d.cfg.channels)<<12, 4), now.Format(howen.ClockLayout), d.cfg.firmware))
}

// ack is the body every answer in the protocol shares.
func (d *device) ack() []byte {
	return []byte(fmt.Sprintf(`{"ss":%q,"err":%s}`, d.cfg.session, d.num(int64(howen.CodeSuccess))))
}

// fileSearchPage is one page of a file search answer, with more to follow.
func (d *device) fileSearchPage(req howen.FileSearchRequest) []byte {
	start := d.started.Add(-time.Hour)
	return []byte(fmt.Sprintf(
		`{"ss":%q,"err":%s,"fi":[{"st":%q,"et":%q,"chl":"1","ft":%s,"fn":%q,"fs":%s,"fd":%s}]}`,
		d.cfg.session, d.num(int64(howen.CodeMoreData)),
		start.Format(howen.ClockLayout), start.Add(time.Minute).Format(howen.ClockLayout),
		d.num(int64(req.FileType)), d.clipName(start), d.num(102400), d.num(60)))
}

// fileSearchDone closes a file search. The last page carries no file information.
func (d *device) fileSearchDone() []byte {
	return []byte(fmt.Sprintf(`{"ss":%q,"err":%s}`,
		d.cfg.session, d.num(int64(howen.CodeSearchFinished))))
}

// transferAnswer answers a file transfer request. The offset it reports need not be the
// one that was asked for.
func (d *device) transferAnswer() []byte {
	return []byte(fmt.Sprintf(`{"ss":%q,"err":%s,"of":%s}`,
		d.cfg.session, d.num(int64(howen.CodeSuccess)), d.num(0)))
}

// fileNotification announces the still an alarm left behind. The document's own sample
// leaves the session number out of this message, so this one does too.
func (d *device) fileNotification(now time.Time) []byte {
	return []byte(fmt.Sprintf(`{"ft":%s,"fn":%q}`,
		d.num(int64(howen.FileAlarmSnapshot)), d.snapshotName(now)))
}

func (d *device) clipName(t time.Time) string {
	return fmt.Sprintf("/mnt/sd1/%s_01.264", t.Format("20060102150405"))
}

func (d *device) snapshotName(t time.Time) string {
	return fmt.Sprintf("/mnt/sd1/%s_01.jpg", t.Format("20060102150405"))
}
