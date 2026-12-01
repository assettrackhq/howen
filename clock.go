package howen

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ClockLayout is how the signalling writes a timestamp: "2017-01-01 00:10:11", with no
// zone on it. The zone is the recorder's own, the one in its CLOCK configuration block,
// and nothing in the message says which it is — so the server has to know, which is why
// everything here takes a *time.Location.
const ClockLayout = "2006-01-02 15:04:05"

// A Clock is a timestamp as the JSON signalling carries it, kept in the form it arrived
// in. It is a string and not a time.Time because the same field arrives in two forms and
// because an empty one has a meaning of its own: an alarm whose end time is empty is a
// trigger, and the end arrives later as its own message.
//
// Keeping the raw text also keeps a device's own clock out of the decoder's decisions. A
// recorder with a dead GPS fix and a flat backup battery sends 2000-01-01, and that is
// information, not a parse error.
type Clock string

// NewClock formats t the way the devices expect, dropping any zone. Format it in the
// recorder's own zone, not the server's.
func NewClock(t time.Time) Clock { return Clock(t.Format(ClockLayout)) }

// Empty reports whether the field was absent or empty.
func (c Clock) Empty() bool { return strings.TrimSpace(string(c)) == "" }

// In resolves the timestamp in loc. Two forms appear in the wild and both are accepted:
// the document's own "2017-01-01 00:10:11", which is read in loc, and bare epoch
// seconds, which are absolute and ignore loc. The registration section of V2.6 prints
// both for the same field, so a server cannot pick one and refuse the other.
//
// An empty Clock returns the zero time and no error, and nil loc means UTC. Check
// [Clock.Empty] first where the difference matters.
func (c Clock) In(loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	s := strings.TrimSpace(string(c))
	if s == "" {
		return time.Time{}, nil
	}
	if !strings.ContainsAny(s, "-:") {
		secs, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return time.Time{}, fmt.Errorf("howen: %q is neither a timestamp nor epoch seconds: %w", s, err)
		}
		return time.Unix(secs, 0).In(loc), nil
	}
	t, err := time.ParseInLocation(ClockLayout, s, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("howen: %q is not a timestamp: %w", s, err)
	}
	return t, nil
}
