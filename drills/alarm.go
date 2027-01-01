package drills

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// alarm asks the learner for a Wireshark filter that would have caught the
// fault. Real monitoring tools are judged the same way: what did they miss,
// and how often did they cry wolf?
type alarm struct {
	Ask     string
	Bad     string // matches every packet that the alarm may match
	Key     string // tells one event from another; the sale ID if empty
	Example string
	Why     string
}

// score is how a learner's filter did on the drill's own recording.
type score struct {
	Caught      int `json:"caught"`
	Events      int `json:"events"`
	FalseAlarms int `json:"false_alarms"`
	FirstFalse  int `json:"first_false,omitempty"` // a packet number to look at
}

func (s score) perfect() bool { return s.Events > 0 && s.Caught == s.Events && s.FalseAlarms == 0 }

const maxFilter = 300

// try runs a filter over the recording so far.
func (r *run) try(ctx context.Context, a *alarm, filter string) (s score, err error) {
	filter = strings.TrimSpace(filter)
	if filter == "" || len(filter) > maxFilter {
		return s, fmt.Errorf("type a filter of at most %d characters", maxFilter)
	}
	recording, err := r.recording(ctx, "", false)
	if err != nil {
		return s, err
	}
	// Both filters have to see the same packets, and the recording still grows.
	file := r.path("alarm.pcap")
	if err := copyFile(file, recording); err != nil {
		return s, err
	}
	key := a.Key
	if key == "" {
		key = "card.sale"
	}
	bad, err := r.matching(ctx, file, r.fill(a.Bad), key)
	if err != nil {
		return s, err
	}
	hits, err := r.matching(ctx, file, filter, key)
	if err != nil {
		return s, err
	}
	events, caught := map[string]bool{}, map[string]bool{}
	for _, event := range bad {
		if event != "" {
			events[event] = true
		}
	}
	for packet, event := range hits {
		if events[event] { // any packet of a bad sale gives it away
			caught[event] = true
		} else if _, ok := bad[packet]; !ok {
			s.FalseAlarms++
			if s.FirstFalse == 0 || packet < s.FirstFalse {
				s.FirstFalse = packet
			}
		}
	}
	s.Caught, s.Events = len(caught), len(events)
	return s, nil
}

// matching returns the packets a filter matches, with one field of each.
func (l *lab) matching(ctx context.Context, file, filter, field string) (map[int]string, error) {
	args := []string{
		"-X", "lua_script:" + filepath.Join(filepath.Dir(l.bin), "packets", "card-messages.lua"),
		"-r", file, "-Y", filter, "-T", "fields", "-e", "frame.number", "-e", field,
	}
	for _, port := range []int{l.ports.Bank, l.ports.Stranger, l.ports.Switch, l.ports.Harbour} {
		args = append(args, "-d", fmt.Sprintf("tcp.port==%d,card", port))
	}
	out, err := l.tshark(ctx, args...)
	if err != nil {
		return nil, err
	}
	found := map[int]string{}
	for line := range strings.Lines(string(out)) {
		number, value, _ := strings.Cut(strings.TrimRight(line, "\n"), "\t")
		packet, err := strconv.Atoi(number)
		if err != nil {
			return nil, fmt.Errorf("unexpected answer from tshark: %q", line)
		}
		found[packet] = value
	}
	return found, nil
}

// tshark runs the part of Wireshark that has no window.
func (l *lab) tshark(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var said bytes.Buffer
	cmd := exec.CommandContext(ctx, wiresharkTool("tshark"), args...)
	cmd.Stderr = &said
	out, err := cmd.Output()
	// The last packet may be half written, which tshark calls "cut short".
	if err != nil && !strings.Contains(said.String(), "cut short") {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("this needs tshark, which comes with Wireshark")
		}
		for line := range strings.Lines(said.String()) {
			if problem, ok := strings.CutPrefix(line, "tshark: "); ok {
				return nil, fmt.Errorf("Wireshark doesn't understand this filter: %s", strings.TrimSpace(problem))
			}
		}
		return nil, fmt.Errorf("tshark: %w", err)
	}
	return out, nil
}

// wiresharkTool finds a program that comes with Wireshark.
func wiresharkTool(name string) string {
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return "/Applications/Wireshark.app/Contents/MacOS/" + name
}
