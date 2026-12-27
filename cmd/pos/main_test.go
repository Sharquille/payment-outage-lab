package main

import (
	"net"
	"testing"
	"time"
)

// A hung program still accepts connections, because the operating system does
// that for it. The customer must not wait the full 10 seconds.
func TestHungPaymentCompanyIsGivenUpOnQuickly(t *testing.T) {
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
