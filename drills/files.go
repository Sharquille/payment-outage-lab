package drills

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// compared is a folder that is in use, and one with the approved copies.
type compared struct{ Used, Approved string }

// copied is a file and its approved copy.
type copied struct {
	Name     string `json:"name"`
	Why      string `json:"why,omitempty"` // what it is there for
	Used     string `json:"used"`          // the fingerprints
	Approved string `json:"approved"`
	Lines    []line `json:"lines"`
}

// line is one line of the file that is in use. Added and Gone say how it differs from
// the approved copy.
type line struct {
	Text  string `json:"text"`
	Added bool   `json:"added,omitempty"`
	Gone  bool   `json:"gone,omitempty"`
}

// compare returns every approved file next to the one that is in use.
func (l *lab) compare(c compared) ([]copied, error) {
	files, err := os.ReadDir(l.path(c.Approved))
	if err != nil {
		return nil, err
	}
	var list []copied
	for _, file := range files {
		name := file.Name()
		used, err := os.ReadFile(l.path(c.Used, name))
		if errors.Is(err, os.ErrNotExist) {
			continue // the list of approved scripts, which isn't part of the shop
		}
		approved, approvedErr := os.ReadFile(l.path(c.Approved, name))
		if err := errors.Join(err, approvedErr); err != nil {
			return nil, err
		}
		f := copied{Name: name, Used: fingerprint(used), Approved: fingerprint(approved), Lines: differences(string(approved), string(used))}
		if i := slices.IndexFunc(shopScripts, func(s shopScript) bool { return s.file == name }); i >= 0 {
			f.Why = shopScripts[i].why
		}
		list = append(list, f)
	}
	return list, nil
}

// fingerprint is the start of a file's SHA-256. The whole one is too long to compare
// by eye.
func fingerprint(text []byte) string { return fmt.Sprintf("%x", sha256.Sum256(text))[:12] }

// differences finds the one place where two texts differ. The lines around it that
// are the same are left as they are.
func differences(approved, used string) (list []line) {
	was, is := strings.Split(strings.TrimRight(approved, "\n"), "\n"), strings.Split(strings.TrimRight(used, "\n"), "\n")
	top := 0
	for top < min(len(was), len(is)) && was[top] == is[top] {
		top++
	}
	end := 0
	for end < min(len(was), len(is))-top && was[len(was)-1-end] == is[len(is)-1-end] {
		end++
	}
	for _, text := range is[:top] {
		list = append(list, line{Text: text})
	}
	for _, text := range was[top : len(was)-end] {
		list = append(list, line{Text: text, Gone: true})
	}
	for _, text := range is[top : len(is)-end] {
		list = append(list, line{Text: text, Added: true})
	}
	for _, text := range is[len(is)-end:] {
		list = append(list, line{Text: text})
	}
	return list
}

// approve puts the approved copy of one file back in use.
func (b *Board) approve(name string) error {
	return b.change("Putting the approved copy back", func() error {
		if err := b.has(toolFiles); err != nil {
			return err
		}
		if b.resting {
			return errResting
		}
		c := scenes[b.drill.id].Files
		files, err := b.run.compare(c)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(files, func(f copied) bool { return f.Name == name }) {
			return errors.New("there is no such file")
		}
		text, err := os.ReadFile(b.run.path(c.Approved, name))
		if err != nil {
			return err
		}
		used := b.run.path(c.Used, name)
		if now, err := os.ReadFile(used); err == nil && bytes.Equal(now, text) {
			return nil
		}
		if err := os.WriteFile(used, text, 0o644); err != nil {
			return err
		}
		return b.run.place.send(b.run.lab)
	})
}
