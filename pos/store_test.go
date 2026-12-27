package pos

import (
	"testing"
	"time"
)

// Finished sales make way for newer ones. A sale that still needs something, or
// that the store lost money on, never does.
func TestOldFinishedSalesAreForgotten(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.keep = 2
	for i, sale := range []struct{ id, state string }{
		{"A", ToSend}, {"B", string(Approved)}, {"C", NotPaid}, {"D", string(Declined)}, {"E", string(Approved)}, {"F", string(Offline)},
	} {
		if err := s.put(Entry{ID: sale.id, State: sale.state, Since: time.Unix(int64(i), 0)}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(s *Store) {
		t.Helper()
		got := ""
		for _, e := range s.History() {
			got += e.ID
		}
		if got != "ACEF" {
			t.Errorf("remembered %q, want %q", got, "ACEF")
		}
	}
	check(s)
	s.Close()
	if s, err = OpenStore(dir); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check(s)
}
