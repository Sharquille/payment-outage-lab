package drills

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// How a try to reach another program ended.
const (
	connected = "Connected"
	turnedOff = "Refused"    // nobody listens on that port
	noReply   = "No reply"   // the call was lost on the way
	mute      = "Silent"     // it picked up, and never said a word
	quiet     = "Went quiet" // it talked before, and then left a question unanswered
	hungUp    = "Hung up"    // it heard the first words, and closed the line
	brokenOff = "Broken off" // the caller didn't like the certificate
)

// connection is one or more calls in a row, to the same address and with the same
// end.
type connection struct {
	To     string    `json:"to"` // as the settings write it
	Result string    `json:"result"`
	Times  int       `json:"times"`
	First  time.Time `json:"first"`
	Last   time.Time `json:"last"`

	// What a stranger on the network saw of the last one.
	Asked    string `json:"asked,omitempty"`
	Answered string `json:"answered,omitempty"`

	locked bool
}

// call is one connection, as it was recorded.
type call struct {
	to             string
	at             time.Time
	open, off      bool // picked up, or refused
	locked         bool
	closed         string // who hung up first: caller or called
	caller, called side
	callerPort     string
	waits          time.Time // when the caller asked what nobody has answered yet
}

// side is what one of the two sent.
type side struct {
	said    bool
	first   []byte // its first piece of encrypted text
	biggest []byte // the most telling one: a sale is longer than an echo test
	whole   bool   // the biggest one is real text, not a greeting
}

func (s *side) hear(sent []byte) {
	s.said = true
	text := !encrypted(sent) || sent[0] == 23
	for rest := sent; s.first == nil && len(rest) >= 5 && encrypted(rest); {
		end := min(len(rest), 5+int(rest[3])<<8+int(rest[4]))
		if rest[0] == 23 || rest[0] == 21 {
			s.first = rest[:end]
		}
		rest = rest[end:]
	}
	if text && !s.whole || text == s.whole && len(sent) > len(s.biggest) {
		s.biggest, s.whole = sent, text
	}
}

// maxSeen is how much of a message the page shows.
const maxSeen = 400

func (s *side) seen() string { return printable(s.biggest[:min(len(s.biggest), maxSeen)]) }

func (c *call) result() string {
	switch {
	case c.off:
		return turnedOff
	case !c.open:
		return noReply
	// Whoever breaks off a TLS connection says why in an alert. It is 2 bytes long,
	// or 19 once it is locked. Nothing else that a caller says first is that short.
	case c.locked && len(c.caller.first) > 0 && len(c.caller.first) <= 5+19:
		return brokenOff
	case c.caller.said && !c.called.said && c.closed == "called":
		return hungUp
	case c.caller.said && !c.called.said:
		return mute
	case !c.locked && !c.waits.IsZero() && time.Since(c.waits) > patience:
		return quiet
	}
	return connected
}

// patience is how long an answer may take. The slowest healthy one takes much less.
const patience = 2 * time.Second

const maxConnections = 200

// connections returns who tried to reach whom, the newest first.
func (l *lab) connections(ctx context.Context) ([]connection, error) {
	recording, err := l.recording(ctx, "", false)
	if err != nil {
		return nil, err
	}
	var ports []string
	for _, port := range l.ports.cards() {
		ports = append(ports, strconv.Itoa(port))
	}
	out, err := l.tshark(ctx, "-n", "-r", recording, "-Y", "tcp.port in {"+strings.Join(ports, ", ")+"} && !tcp.analysis.retransmission",
		"-T", "fields", "-e", "tcp.stream", "-e", "tcp.srcport", "-e", "ip.dst", "-e", "tcp.dstport", "-e", "frame.time_epoch", "-e", "tcp.flags", "-e", "tcp.payload")
	if err != nil {
		return nil, err
	}
	calls := map[string]*call{}
	var inOrder []*call
	for line := range strings.Lines(string(out)) {
		packet := strings.Split(strings.TrimRight(line, "\n"), "\t")
		if len(packet) != 7 {
			return nil, fmt.Errorf("unexpected answer from tshark: %q", line)
		}
		at, err := moment(packet[4])
		if err != nil {
			return nil, err
		}
		flags, err := strconv.ParseUint(packet[5], 0, 16)
		if err != nil {
			return nil, err
		}
		end, begin, reset, confirm := flags&1 != 0, flags&2 != 0, flags&4 != 0, flags&16 != 0
		c := calls[packet[0]]
		if c == nil {
			if !begin || confirm {
				continue // it began before the recording
			}
			c = &call{to: net.JoinHostPort(packet[2], packet[3]), at: at, callerPort: packet[1]}
			calls[packet[0]], inOrder = c, append(inOrder, c)
			continue
		}
		who, name := &c.caller, "caller"
		if packet[1] != c.callerPort {
			who, name = &c.called, "called"
		}
		c.open = c.open || begin && confirm
		c.off = c.off || reset && !c.open
		if packet[6] != "" {
			sent, err := hex.DecodeString(strings.ReplaceAll(packet[6], ":", ""))
			if err != nil {
				return nil, err
			}
			c.locked = c.locked || name == "caller" && encrypted(sent)
			who.hear(sent)
			switch {
			case name == "called":
				c.waits = time.Time{}
			case c.waits.IsZero():
				c.waits = at
			}
		}
		if (end || reset) && c.closed == "" {
			c.closed = name
		}
	}
	all := []connection{}
	last := map[string]int{} // the newest line about each address
	for _, c := range inOrder {
		result := c.result()
		i, known := last[c.to]
		if !known || all[i].Result != result || all[i].locked != c.locked {
			i = len(all)
			last[c.to] = i
			all = append(all, connection{To: c.to, Result: result, First: c.at, locked: c.locked})
		}
		all[i].Times++
		all[i].Last, all[i].Asked, all[i].Answered = c.at, c.caller.seen(), c.called.seen()
	}
	slices.SortStableFunc(all, func(a, b connection) int { return b.Last.Compare(a.Last) })
	return all[:min(len(all), maxConnections)], nil
}
