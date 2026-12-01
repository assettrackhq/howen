// Command fake-mdvr pretends to be a Howen ME series mobile DVR speaking the
// H-protocol, so that a platform can be written and tested without a recorder on a
// desk.
//
// It connects out to a signal server the way a real recorder does, registers, and then
// waits: nothing arrives until the server subscribes, which is the habit of this
// protocol that catches out a platform written against another one. Once subscribed it
// sends status frames, raises and clears alarms, announces the files an alarm leaves
// behind, and answers file searches and transfers.
//
//	fake-mdvr -server 127.0.0.1:6608
//	fake-mdvr -server 127.0.0.1:6608 -alarm 20s          # raise an alarm, then clear it
//	fake-mdvr -server 127.0.0.1:6608 -unknown-block      # a block newer than the document
//	fake-mdvr -server 127.0.0.1:6608 -bare-numbers       # unquoted JSON numbers
//	fake-mdvr -server 127.0.0.1:6608 -split-writes -reconnect 5s
//
// The misbehaviour is the point: every firmware habit a server has to survive is a
// flag, so it can be handled on purpose instead of in production.
//
// Every payload it sends is built here by hand, from the field tables, rather than
// through the library: the library decodes status, alarms and media and never encodes
// them, and a platform never sends one. That makes this command a second
// implementation of the same layout rather than a round trip through one, which is
// worth having — a disagreement between the two is a bug in one of them, and
// main_test.go is where they are held against each other.
package main

import (
	"flag"
	"log"
	"net"
	"os"
	"time"
)

type config struct {
	server    string
	dn        string
	session   string
	firmware  string
	channels  int
	heartbeat time.Duration
	status    time.Duration
	alarm     time.Duration
	alarmFor  time.Duration
	reconnect time.Duration

	unknownBlock bool
	bareNumbers  bool
	splitWrites  bool
	noAlarmBlock bool
}

func main() {
	var cfg config
	flag.StringVar(&cfg.server, "server", "", "signal server to connect to, as host:port (required)")
	flag.StringVar(&cfg.dn, "dn", "H0100000001", "device number to present at registration")
	flag.StringVar(&cfg.session, "session", "28081102", "session number to generate at registration")
	flag.StringVar(&cfg.firmware, "firmware", "2.6.0", "firmware version to report")
	flag.IntVar(&cfg.channels, "channels", 4, "how many camera channels to report, 1 to 15")
	flag.DurationVar(&cfg.heartbeat, "heartbeat", 20*time.Second, "how often to send a heartbeat")
	flag.DurationVar(&cfg.status, "status", 10*time.Second, "how often to send a status frame once subscribed, 0 to never")
	flag.DurationVar(&cfg.alarm, "alarm", 0, "how often to raise an alarm once subscribed, 0 to never")
	flag.DurationVar(&cfg.alarmFor, "alarm-for", 5*time.Second, "how long an alarm lasts before it is cleared")
	flag.DurationVar(&cfg.reconnect, "reconnect", 0, "reconnect after this long when the link drops, 0 to exit")
	flag.BoolVar(&cfg.unknownBlock, "unknown-block", false,
		"add a content block no public document describes, as firmware newer than V2.6 does")
	flag.BoolVar(&cfg.bareNumbers, "bare-numbers", false,
		"write JSON numbers unquoted; the document's own samples quote every one of them")
	flag.BoolVar(&cfg.splitWrites, "split-writes", false,
		"write every frame in two halves, so a server that assumes one frame per read fails")
	flag.BoolVar(&cfg.noAlarmBlock, "no-alarm-block", false,
		"leave the binary status block off alarms, as a subscription with ei unset asks")
	flag.Parse()

	if cfg.server == "" {
		flag.Usage()
		os.Exit(2)
	}
	if cfg.channels < 1 || cfg.channels > 15 {
		log.Fatal("channels must be 1 to 15: the registration carries it in one nibble")
	}

	for {
		conn, err := net.Dial("tcp", cfg.server)
		if err != nil {
			log.Print(err)
		} else {
			log.Printf("connected to %s as %s", cfg.server, cfg.dn)
			d := &device{cfg: cfg, conn: conn, started: time.Now()}
			if err := d.run(); err != nil {
				log.Print(err)
			}
			conn.Close()
		}
		if cfg.reconnect <= 0 {
			return
		}
		log.Printf("reconnecting in %s", cfg.reconnect)
		time.Sleep(cfg.reconnect)
	}
}
