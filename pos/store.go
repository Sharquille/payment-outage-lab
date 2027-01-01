package pos

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"payment-outage-lab/safefile"
)

// What an unfinished Entry is waiting for. A finished one has its Status here.
const (
	Asked    = "asked"     // sent for approval, no answer yet; cancelled if the checkout restarts
	ToCancel = "to cancel" // must be cancelled
	ToSend   = "to send"   // approved by the card, not yet sent to the bank
	NotPaid  = "not paid"  // the bank turned down an offline sale: the store lost this money
	// Stuck is an offline sale that the payment processor can't open, because its key
	// has changed. It counts as lost, and is still sent again in case the key
	// comes back.
	Stuck = "stuck"
)

// historySize is how many finished sales a checkout remembers.
const historySize = 500

// Entry is one sale on the checkout's disk. It never holds a PIN or a readable
// card number.
type Entry struct {
	ID     string    `json:"id"`
	State  string    `json:"state"`
	Cents  int64     `json:"cents"`
	Last4  string    `json:"last4"`
	Since  time.Time `json:"since"`
	Code   string    `json:"code,omitempty"`   // the bank's response code
	Reason string    `json:"reason,omitempty"` // why the card or the store refused
	// Approval is the bank's proof that it said yes.
	Approval string `json:"approval,omitempty"`
	Sealed   []byte `json:"sealed,omitempty"`
	Steps    []Step `json:"steps"` // every State so far; put fills this in
}

// Step is one change of an Entry's State.
type Step struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
}

func (e Entry) finished() bool {
	return slices.Contains([]Status{Approved, Declined, Cancelled, Offline}, Status(e.State))
}

// Store keeps sales on disk, one file each, so they survive a restart or a
// power cut.
type Store struct {
	dir  string
	lock *os.File
	keep int // finished sales to remember

	mu      sync.Mutex // a report may be read while a sale is running
	entries map[string]Entry
}

// OpenStore opens the folder and keeps other checkouts out of it until Close.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lock, err := safefile.Lock(filepath.Join(dir, "lock"))
	if err != nil {
		return nil, fmt.Errorf("another checkout is using %s: %w", dir, err)
	}
	s := &Store{dir: dir, lock: lock, keep: historySize, entries: map[string]Entry{}}
	files, err := filepath.Glob(filepath.Join(dir, "sale-*.json"))
	for _, file := range files {
		var e Entry
		if err = safefile.Read(file, &e); err != nil {
			err = fmt.Errorf("%s: %w", file, err)
			break
		}
		s.entries[e.ID] = e
	}
	if err != nil {
		lock.Close()
		return nil, err
	}
	return s, nil
}

// Close lets another checkout use the folder. The system does the same if the
// program is killed.
func (s *Store) Close() error { return s.lock.Close() }

// List returns the unfinished sales and the ones the store lost, oldest first.
func (s *Store) List() []Entry {
	return slices.DeleteFunc(s.History(), Entry.finished)
}

// History returns every sale the checkout remembers, oldest first.
func (s *Store) History() []Entry {
	s.mu.Lock()
	list := slices.Collect(maps.Values(s.entries))
	s.mu.Unlock()
	slices.SortFunc(list, oldestFirst)
	return list
}

func oldestFirst(a, b Entry) int {
	return cmp.Or(a.Since.Compare(b.Since), strings.Compare(a.ID, b.ID))
}

func (s *Store) get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	return e, ok
}

// WaitingCents is the money at risk: offline sales the bank hasn't seen.
func (s *Store) WaitingCents() (total int64) {
	for _, e := range s.List() {
		if e.State == ToSend {
			total += e.Cents
		}
	}
	return total
}

func (s *Store) file(id string) string { return filepath.Join(s.dir, "sale-"+id+".json") }

// put saves e and drops the oldest finished sales beyond the ones to keep.
func (s *Store) put(e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.entries[e.ID]
	e.Steps = before.Steps
	if e.State != before.State {
		e.Steps = append(slices.Clone(e.Steps), Step{e.State, time.Now().UTC()})
	}
	if err := safefile.Write(s.file(e.ID), e); err != nil {
		return fmt.Errorf("save sale: %w", err)
	}
	s.entries[e.ID] = e

	var finished []Entry
	for _, e := range s.entries {
		if e.finished() {
			finished = append(finished, e)
		}
	}
	if len(finished) <= s.keep {
		return nil
	}
	return s.drop(slices.MinFunc(finished, oldestFirst).ID)
}

// remove forgets a sale that turned out never to have started.
func (s *Store) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[id]; !ok {
		return nil
	}
	return s.drop(id)
}

func (s *Store) drop(id string) error {
	if err := safefile.Remove(s.file(id)); err != nil {
		return fmt.Errorf("clear offline sale: %w", err)
	}
	delete(s.entries, id)
	return nil
}
