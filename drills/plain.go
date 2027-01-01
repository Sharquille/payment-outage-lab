package drills

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/moov-io/iso8583"
	"github.com/moov-io/iso8583/field"

	"payment-outage-lab/cardmsg"
	"payment-outage-lab/pinlock"
)

// The page's own tools. Messages, Logs and Settings are here, Connections and
// Files have files of their own. They show what really happened, and nobody has
// to learn another program to read it.

// look reads something from the open drill for one of these tools.
func (b *Board) look(tool string, read func(*run) error) error {
	if !b.mu.TryLock() {
		return errBusy
	}
	defer b.mu.Unlock()
	if err := b.has(tool); err != nil {
		return err
	}
	return read(b.run)
}

func (b *Board) has(tool string) error {
	if b.drill == nil {
		return errors.New("start a lesson or case first")
	}
	if !slices.Contains(scenes[b.drill.id].Tools, tool) {
		return errors.New("this one is solved without that tool")
	}
	return nil
}

// talk is every card message that somebody on the network could read.
type talk struct {
	Exchanges []exchange `json:"exchanges"`
	Locked    int        `json:"locked"` // connections that nobody can read
}

// exchange is a question to a bank and what it said. Without an answer, nobody
// knows how the sale ended.
type exchange struct {
	To       string       `json:"to"` // who was asked, as the settings write it
	Question cardMessage  `json:"question"`
	Answer   *cardMessage `json:"answer,omitempty"`
}

type cardMessage struct {
	At     time.Time   `json:"at"`
	Type   string      `json:"type"`
	Fields []cardField `json:"fields"`
	Raw    string      `json:"raw"` // as it travelled
}

type cardField struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
	Value  string `json:"value"`
}

func (m cardMessage) field(number int) string {
	for _, f := range m.Fields {
		if f.Number == number {
			return f.Value
		}
	}
	return ""
}

// maxChecks is how many echo tests the page gets. They never stop coming.
const maxChecks = 100

// messages returns what the payment processor, the switch and the banks said to each
// other, the newest first.
func (l *lab) messages(ctx context.Context) (t talk, err error) {
	recording, err := l.recording(ctx, "", false)
	if err != nil {
		return t, err
	}
	out, err := l.tshark(ctx, "-n", "-r", recording,
		"-Y", fmt.Sprintf("tcp.port in {%d, %d, %d, %d} && tcp.len > 0 && !tcp.analysis.retransmission", l.ports.Bank, l.ports.Stranger, l.ports.Switch, l.ports.Harbour),
		"-T", "fields", "-e", "tcp.stream", "-e", "tcp.srcport", "-e", "frame.time_epoch", "-e", "ip.dst", "-e", "tcp.dstport", "-e", "tcp.payload")
	if err != nil {
		return t, err
	}
	all := []exchange{}
	locked := map[string]bool{}   // connections that are encrypted
	waiting := map[string]int{}   // questions without an answer, by what the answer must repeat
	unread := map[string][]byte{} // what each side of a connection has sent so far
	for line := range strings.Lines(string(out)) {
		packet := strings.Split(strings.TrimSpace(line), "\t")
		if len(packet) != 6 {
			return t, fmt.Errorf("unexpected answer from tshark: %q", line)
		}
		at, err := moment(packet[2])
		if err != nil {
			return t, err
		}
		sent, err := hex.DecodeString(strings.ReplaceAll(packet[5], ":", ""))
		if err != nil {
			return t, err
		}
		if locked[packet[0]] = locked[packet[0]] || encrypted(sent); locked[packet[0]] {
			continue
		}
		side := packet[0] + " " + packet[1]
		text := append(unread[side], sent...)
		for len(text) >= 2 { // two bytes say how long the message is
			end := 2 + int(text[0])<<8 + int(text[1])
			if len(text) < end {
				break
			}
			m, err := readMessage(text[2:end])
			text = text[end:]
			if err != nil {
				continue // not a card message
			}
			m.At = at
			// Digit 3 says who speaks: 0 and 2 ask or tell, 1 and 3 answer.
			key := packet[0] + " " + m.Type[:2] + " " + m.field(11)
			if m.Type[2] == '0' || m.Type[2] == '2' {
				waiting[key] = len(all)
				all = append(all, exchange{To: net.JoinHostPort(packet[3], packet[4]), Question: m})
			} else if i, asked := waiting[key]; asked {
				all[i].Answer = &m
				delete(waiting, key)
			}
		}
		unread[side] = text
	}
	slices.Reverse(all)
	checks := 0
	t.Exchanges = slices.DeleteFunc(all, func(e exchange) bool {
		if e.Question.Type != cardmsg.LineCheck {
			return false
		}
		checks++
		return checks > maxChecks
	})
	for _, yes := range locked {
		if yes {
			t.Locked++
		}
	}
	return t, nil
}

// moment reads a time the way that tshark writes it, in seconds.
func moment(text string) (time.Time, error) {
	seconds, err := strconv.ParseFloat(text, 64)
	return time.UnixMicro(int64(seconds * 1e6)).UTC(), err
}

// encrypted reports whether this is the start of a piece of TLS: a number from 20
// to 23, then 3. As the length of a card message, that would be far too long.
func encrypted(sent []byte) bool {
	return len(sent) > 1 && sent[0] >= 20 && sent[0] <= 23 && sent[1] == 3
}

func readMessage(text []byte) (m cardMessage, err error) {
	iso := iso8583.NewMessage(cardmsg.Spec)
	if err := iso.Unpack(text); err != nil {
		return m, err
	}
	if m.Type, err = iso.GetMTI(); err != nil || len(m.Type) != 4 {
		return m, errors.New("not a card message")
	}
	m.Raw = printable(text)
	list := 16           // the digits that say which fields follow
	if m.Raw[4] >= '8' { // the first of them says that there are more
		list = 32
	}
	m.Fields = append(m.Fields, cardField{1, cardmsg.Spec.Fields[1].Spec().Description, m.Raw[4 : 4+list]})
	fields := iso.GetFields()
	for _, n := range slices.Sorted(maps.Keys(fields)) {
		if n < 2 { // the type, and the list of the fields that follow
			continue
		}
		name := cardmsg.Spec.Fields[n].Spec().Description
		if chip, ok := fields[n].(*field.Composite); ok {
			parts := chip.GetSubfields()
			for _, tag := range slices.Sorted(maps.Keys(parts)) {
				value, err := parts[tag].String()
				if err != nil {
					return m, err
				}
				m.Fields = append(m.Fields, cardField{n, "From the chip: " + parts[tag].Spec().Description, value})
			}
			continue
		}
		value, err := fields[n].String()
		if err != nil {
			return m, err
		}
		if spec := fields[n].Spec(); spec.Pad != nil { // as it travels
			value = string(spec.Pad.Pad([]byte(value), spec.Length))
		}
		m.Fields = append(m.Fields, cardField{n, name, value})
	}
	return m, nil
}

// printable shows a message the way that Wireshark does: a dot for every byte
// that isn't a letter, a digit or a sign.
func printable(text []byte) string {
	return string(bytes.Map(func(c rune) rune {
		if c > unicode.MaxASCII || !unicode.IsPrint(c) {
			return '.'
		}
		return c
	}, text))
}

// logLine is one line that a part wrote down.
type logLine struct {
	Part string `json:"part"`
	Line string `json:"line"`
	at   time.Time
}

// maxLines is how many lines of each log the page gets.
const maxLines = 1000

// logLines joins the logs of all the parts, the newest line first.
func (l *lab) logLines() ([]logLine, error) {
	all := []logLine{}
	for _, name := range l.names {
		text, err := os.ReadFile(l.path("logs", name+".log"))
		if err != nil {
			return nil, err
		}
		lines := strings.Split(strings.TrimSpace(string(text)), "\n")
		at := time.Time{}
		for _, line := range lines[max(0, len(lines)-maxLines):] {
			var said struct{ Time time.Time }
			if json.Unmarshal([]byte(line), &said) == nil && !said.Time.IsZero() {
				at = said.Time
			} // a line without a time belongs to the one before it
			if line != "" {
				all = append(all, logLine{programs[name].title, line, at})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b logLine) int { return a.at.Compare(b.at) })
	slices.Reverse(all)
	return all, nil
}

// setting is one line of a part's settings, with the note above it.
type setting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Note  string `json:"note,omitempty"`

	Optional bool     `json:"optional,omitempty"` // it can be switched off
	Off      bool     `json:"off,omitempty"`
	List     bool     `json:"list,omitempty"`    // the value has more than one line
	Choices  []choice `json:"choices,omitempty"` // the files that it could be
}

// choice is a certificate or a key file, with what is in it.
type choice struct {
	File  string `json:"file"`
	About string `json:"about"`
}

type partSettings struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Settings []setting `json:"settings"`
}

// optional are the settings that a part also runs without.
var optional = map[string][]string{
	bankPart:     {"cert", "key"},
	harbourPart:  {"cert", "key"},
	companyPart:  {"bank-ca", "store-ca"},
	checkoutPart: {"settings-key", "web-shop-policy"},
	switchPart:   {"harbour-ca"},
}

func (l *lab) settingsOf(name string) (list []setting, err error) {
	text, err := os.ReadFile(l.confFile(name))
	if err != nil {
		return nil, err
	}
	var note []string
	for i, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSpace(line)
		comment, off := strings.CutPrefix(line, "#")
		key, value, ok := strings.Cut(comment, "=")
		s := setting{Name: strings.TrimSpace(key), Value: strings.TrimSpace(value), Off: off}
		s.Optional = slices.Contains(optional[name], s.Name)
		if off && !(ok && s.Optional) {
			if i > 0 { // the first line is about the file
				note = append(note, strings.TrimSpace(comment))
			}
			continue
		}
		if ok {
			s.Note = strings.Join(note, " ")
			if err := l.describe(name, &s); err != nil {
				return nil, err
			}
			list = append(list, s)
		}
		note = nil
	}
	return list, nil
}

// describe looks into the file that a setting names, so that nobody needs another
// program to read it.
func (l *lab) describe(name string, s *setting) error {
	if name == switchPart && s.Name == "routes" {
		text, err := os.ReadFile(l.path("settings", "routes.csv"))
		if err != nil {
			return err
		}
		s.List, s.Value, s.Note = true, "", ""
		for line := range strings.Lines(string(text)) {
			if comment, ok := strings.CutPrefix(line, "# "); ok {
				s.Note = strings.TrimSpace(s.Note + " " + comment)
			} else {
				s.Value += line
			}
		}
		return nil
	}
	folder, file := path.Split(s.Value)
	if folder != "certs/" {
		return nil
	}
	// Files that could be swapped start with the same word: bank.json and bank-2025.json.
	first := file[:max(0, strings.IndexAny(file, "-."))]
	files, err := filepath.Glob(l.path("certs", first+`[.\-]*`))
	if err != nil {
		return err
	}
	for _, other := range files {
		if about := aboutFile(other); about != "" && filepath.Ext(other) == path.Ext(file) {
			s.Choices = append(s.Choices, choice{"certs/" + filepath.Base(other), about})
		}
	}
	if !slices.ContainsFunc(s.Choices, func(c choice) bool { return c.File == s.Value }) {
		s.Choices = nil // a key, for example: there is nothing to say about it
	}
	return nil
}

// aboutFile says what is in a certificate or a file with a PIN key, or nothing.
func aboutFile(file string) string {
	text, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	if block, _ := pem.Decode(text); block != nil {
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return ""
		}
		about := "Belongs to: " + cert.Subject.CommonName + ". "
		names := slices.Clone(cert.DNSNames)
		for _, ip := range cert.IPAddresses {
			names = append(names, ip.String())
		}
		if len(names) > 0 {
			about += "Made for: " + strings.Join(names, ", ") + ". "
		}
		return about + "Signed by: " + cert.Issuer.CommonName + ". Runs out: " + cert.NotAfter.Local().Format("2 January 2006, 15:04") + "."
	}
	var keys struct {
		Bank    []byte `json:"pin_key"`
		Company []byte `json:"bank_pin"`
	}
	if json.Unmarshal(text, &keys) != nil {
		return ""
	}
	check, err := pinlock.CheckValue(append(keys.Bank, keys.Company...))
	if err != nil {
		return ""
	}
	return "The fingerprint of its PIN key: " + check + "."
}

func (b *Board) settings() (parts []partSettings, err error) {
	err = b.look(toolSettings, func(r *run) error {
		for _, name := range scenes[b.drill.id].Parts {
			list, err := r.settingsOf(name)
			if err != nil {
				return err
			}
			parts = append(parts, partSettings{name, programs[name].title, list})
		}
		return nil
	})
	return parts, err
}

const (
	maxSetting = 200
	maxList    = 2000
)

// save changes settings of one part and restarts it. A setting without a value is
// switched off. If the part doesn't start with them, the old settings come back, so
// that nobody is left with a dead one.
func (b *Board) save(name string, keys, values []string) error {
	return b.change("Saving, and restarting", func() error {
		if err := b.has(toolSettings); err != nil {
			return err
		}
		if b.resting {
			return errResting
		}
		if !slices.Contains(scenes[b.drill.id].Parts, name) || len(keys) != len(values) {
			return errors.New("there is no such part")
		}
		list, err := b.run.settingsOf(name)
		if err != nil {
			return err
		}
		for i, key := range keys {
			values[i] = strings.TrimSpace(strings.ReplaceAll(values[i], "\r\n", "\n")) // a browser sends both
			if err := allowed(list, key, values[i]); err != nil {
				return err
			}
		}
		putBack, err := keepFiles(b.run.confFile(name), b.run.path("settings", "routes.csv"))
		if err != nil {
			return err
		}
		for i, key := range keys {
			if name == switchPart && key == "routes" {
				err = os.WriteFile(b.run.path("settings", "routes.csv"), []byte(routesNote+values[i]+"\n"), 0o644)
			} else {
				err = b.run.set(name, key, values[i])
			}
			if err != nil {
				return errors.Join(err, putBack())
			}
		}
		if b.run.restart(name) == nil {
			return nil
		}
		if err := errors.Join(putBack(), b.run.restart(name)); err != nil {
			return err
		}
		return fmt.Errorf("the %s doesn't start with that. The old settings are back, and it is running again", strings.ToLower(programs[name].title))
	})
}

// allowed reports whether a setting may get this value.
func allowed(list []setting, key, value string) error {
	i := slices.IndexFunc(list, func(s setting) bool { return s.Name == key })
	if i < 0 {
		return errors.New("there is no such setting")
	}
	if value == "" && list[i].Optional {
		return nil
	}
	most := maxSetting
	if list[i].List {
		most, value = maxList, strings.ReplaceAll(value, "\n", "")
	}
	// A second line would be a second setting.
	if value == "" || len(value) > most || strings.ContainsFunc(value, unicode.IsControl) {
		return fmt.Errorf("%s needs a value, of at most %d characters", key, most)
	}
	return nil
}

// keepFiles remembers what is in some files, if they are there.
func keepFiles(files ...string) (putBack func() error, err error) {
	old := map[string][]byte{}
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err == nil {
			old[file] = text
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return func() (err error) {
		for file, text := range old {
			err = errors.Join(err, os.WriteFile(file, text, 0o644))
		}
		return err
	}, nil
}
