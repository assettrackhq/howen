package howen_test

import (
	"bufio"
	"encoding/json"
	"log"
	"net"
	"time"

	"github.com/assettrackhq/howen"
)

// Example is a whole telematics server: it accepts a signal link, answers the
// registration, subscribes to status and alarms, and reads both until the link closes.
//
// The subscriptions are the part a server written against another protocol tends to
// miss. A recorder that has registered and been accepted sends heartbeats and nothing
// else: no status, no alarms, no position, until the server asks for content. There is
// no interval field in either subscription, because how often status arrives is the
// recorder's own setting.
func Example() {
	// The signal link. A recorder opens a second connection, the media link, for
	// video and files, and registers it with [howen.MediaRegister].
	listener, err := net.Listen("tcp", ":6608")
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()

	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go serve(conn)
	}
}

// serve reads one signal link to the end.
func serve(conn net.Conn) {
	defer conn.Close()

	// Timestamps on the wire carry no zone: they are the recorder's own clock. The
	// zone comes from the fleet's records, not from the server's own locale.
	zone := time.UTC
	var session string

	frames := howen.NewFrameReader(bufio.NewReader(conn))
	for {
		frame, err := frames.Next()
		if err != nil {
			// A FrameReader cannot resynchronise. Once a header does not parse the
			// stream is no longer trustworthy, and the link has to go.
			log.Print(err)
			return
		}

		switch frame.Type {
		case howen.Heartbeat:
			// An empty body, in both directions. A link with nothing on it for
			// thirty seconds counts as offline.
			send(conn, howen.Heartbeat, nil)

		case howen.Register:
			var reg howen.Registration
			if err := json.Unmarshal(frame.Payload, &reg); err != nil {
				log.Print(err)
				return
			}
			session = reg.Session
			log.Printf("%s registered: %s, %d channels, firmware %s",
				reg.DeviceNumber, reg.Network, reg.Device.Channels(), reg.Firmware)

			// The device number is a label, not a credential — the protocol has no
			// secret anywhere — so whatever decides which recorders may connect
			// belongs here, above this library.
			sendJSON(conn, howen.RegisterAck, howen.Ack{Session: session, Code: howen.CodeSuccess})

			sendJSON(conn, howen.StatusSubscribe, howen.StatusSubscription{
				Session: session,
				Content: howen.ContentSupported,
			})
			sendJSON(conn, howen.AlarmSubscribe, howen.AlarmSubscription{
				Session: session,
				Content: howen.ContentSupported,
			})

		case howen.StatusData:
			status, err := howen.ParseStatus(frame.Payload, zone)
			switch {
			case status.Incomplete != nil:
				// The ordinary result on firmware newer than the document: the
				// frame carries a block this library cannot size, and every
				// block before it is decoded and valid. Keep those rather than
				// dropping the frame.
				log.Print(status.Incomplete)
			case err != nil:
				// The layout and the frame disagree. Values already decoded may
				// be wrong, so nothing here is worth keeping.
				log.Print(err)
				continue
			}

			if loc := status.Location; loc != nil && loc.Fix != howen.NoFix {
				log.Printf("%s %.6f %.6f %.0f km/h, %d satellites by %s",
					status.Time.Format(time.DateTime),
					loc.Latitude, loc.Longitude, loc.Speed, loc.Satellites, loc.Fix)
			}
			if basic := status.Basic; basic != nil && !basic.ACC {
				log.Print("ignition off")
			}
			if m := status.Modules; m != nil && m.Positioning == howen.ModuleAbnormal {
				log.Print("the positioning module reports itself faulty")
			}
			for _, disk := range status.Disks {
				if disk.State == howen.DiskAbnormal || disk.State == howen.DiskFull {
					log.Printf("disk %d: %s, %d MB of %d free",
						disk.Slot, disk.State, disk.Free, disk.Size)
				}
			}

		case howen.AlarmData:
			alarm, err := howen.ParseAlarm(frame.Payload, zone)
			if err != nil {
				log.Print(err)
				continue
			}

			// An alarm is two messages: one when it starts and one when it ends.
			// Only the first has an empty end time.
			if !alarm.Triggered() {
				log.Printf("%s cleared", alarm.Event.Describe())
				continue
			}
			started, err := alarm.Start.In(zone)
			if err != nil {
				log.Print(err)
			}
			log.Printf("%s at %s", alarm.Event.Describe(), started.Format(time.DateTime))
			if v := alarm.Detail.Value; v != nil {
				log.Printf("measured %s against a threshold of %s", v, alarm.Detail.Threshold)
			}

			// The recorder has already saved a clip and a still for the alarm and
			// named them here. Pulling them is a separate transfer, and the file
			// arrives on a media link the recorder opens for it.
			if alarm.Recording != "" {
				sendJSON(conn, howen.FileTransfer, howen.FileTransferRequest{
					Session:  alarm.Session,
					Action:   howen.TransferFromDevice,
					Server:   "198.51.100.10:6609",
					FileType: howen.FileAlarmRecording,
					Name:     alarm.Recording,
				})
			}

		case howen.FileNotify:
			// The recorder announcing a file nobody asked for: an alarm clip, a
			// snapshot, a log. The server decides whether to pull it.
			var note howen.FileNotification
			if err := json.Unmarshal(frame.Payload, &note); err != nil {
				log.Print(err)
				continue
			}
			if note.FileType != howen.FileAlarmSnapshot {
				continue
			}
			sendJSON(conn, howen.FileTransfer, howen.FileTransferRequest{
				Session:  session,
				Action:   howen.TransferFromDevice,
				Server:   "198.51.100.10:6609",
				FileType: note.FileType,
				Name:     note.Name,
			})
		}
	}
}

// send writes one frame.
func send(conn net.Conn, t howen.Type, payload []byte) {
	frame, err := howen.AppendFrame(nil, t, payload)
	if err != nil {
		log.Print(err)
		return
	}
	if _, err := conn.Write(frame); err != nil {
		log.Print(err)
	}
}

// sendJSON writes one frame whose body is JSON, which is every message in the protocol
// except status, alarm and media.
func sendJSON(conn net.Conn, t howen.Type, v any) {
	frame, err := howen.AppendJSON(nil, t, v)
	if err != nil {
		log.Print(err)
		return
	}
	if _, err := conn.Write(frame); err != nil {
		log.Print(err)
	}
}
