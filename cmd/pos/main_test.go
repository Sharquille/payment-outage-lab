package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A hung program still accepts connections, because the operating system does
// that for it. The customer must not wait the full 10 seconds.
func TestHungPaymentProcessorIsGivenUpOnQuickly(t *testing.T) {
	t.Parallel()
	hung, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hung.Close()
	began := time.Now()
	resp, err := httpClient(nil, nil).Get("https://" + hung.Addr().String())
	if err == nil {
		resp.Body.Close()
		t.Fatal("got an answer from a hung server")
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("gave up after %v", took)
	}
}

func TestParseDollars(t *testing.T) {
	for in, want := range map[string]int64{"20": 2000, "20.00": 2000, "0.05": 5, "1234.56": 123456} {
		if got, err := parseDollars(in); err != nil || got != want {
			t.Errorf("parseDollars(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", ".50", "20.5", "20.", "20.005", "-1.00", "+1.00", "1.-5", "1.2.3", "abc"} {
		if got, err := parseDollars(in); err == nil {
			t.Errorf("parseDollars(%q) = %d, want an error", in, got)
		}
	}
}

// A card terminal that can't reach the payment processor makes a connection every two
// seconds, for as long as it is left on.
func TestTheKeysStopAtTheirLimit(t *testing.T) {
	f, err := os.OpenFile(filepath.Join(t.TempDir(), "tls-keys.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for size, want := range map[int64]int64{0: 4, maxKeys + 1: maxKeys + 1} {
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		if n, err := (keyFile{f}).Write([]byte("key\n")); n != 4 || err != nil {
			t.Errorf("wrote %d, %v: the connection would fail", n, err)
		}
		if info, err := f.Stat(); err != nil || info.Size() != want {
			t.Errorf("from %d the file grew to %d, %v", size, info.Size(), err)
		}
	}
}
