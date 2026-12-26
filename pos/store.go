package pos

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"payment-outage-lab/safefile"
)

// What an Entry is waiting for.
const (
	Asked    = "asked"     // sent for approval, no answer yet; cancelled if the checkout restarts
	ToCancel = "to cancel" // must be cancelled
	ToSend   = "to send"   // approved by the card, not yet sent to the bank
	NotPaid  = "not paid"  // the bank turned down a saved sale: the store lost this money
)

// Entry is one unfinished sale on the checkout's disk. It never holds a PIN or
// a readable card number.
type Entry struct {
	ID     string    `json:"id"`
	State  string    `json:"state"`
	Cents  int64     `json:"cents"`
	Last4  string    `json:"last4"`
	Since  time.Time `json:"since"`
	Code   string    `json:"code,omitempty"` // why the bank didn't pay
	Sealed []byte    `json:"sealed,omitempty"`
}

// Store keeps unfinished sales on disk, one file each, so they survive a
// restart or a power cut.
type Store struct {
	dir     string
	lock    *os.File
	entries map[string]Entry
}

// OpenStore opens the folder and keeps other checkouts out of it until Close.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("another checkout is using %s: %w", dir, err)
	}
	s := &Store{dir: dir, lock: lock, entries: map[string]Entry{}}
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

// List returns the unfinished sales, oldest first.
func (s *Store) List() []Entry {
	var list []Entry
	for _, e := range s.entries {
		list = append(list, e)
	}
	slices.SortFunc(list, func(a, b Entry) int {
		return cmp.Or(a.Since.Compare(b.Since), strings.Compare(a.ID, b.ID))
	})
	return list
}

// waitingCents is the money at risk: saved sales the bank hasn't seen.
func (s *Store) waitingCents() (total int64) {
	for _, e := range s.entries {
		if e.State == ToSend {
			total += e.Cents
		}
	}
	return total
}

func (s *Store) file(id string) string { return filepath.Join(s.dir, "sale-"+id+".json") }

func (s *Store) put(e Entry) error {
	if err := safefile.Write(s.file(e.ID), e); err != nil {
		return fmt.Errorf("save sale: %w", err)
	}
	s.entries[e.ID] = e
	return nil
}

func (s *Store) remove(id string) error {
	if err := safefile.Remove(s.file(id)); err != nil {
		return fmt.Errorf("clear saved sale: %w", err)
	}
	delete(s.entries, id)
	return nil
}
