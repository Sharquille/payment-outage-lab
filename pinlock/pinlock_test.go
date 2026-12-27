package pinlock

import (
	"bytes"
	"testing"
)

// The expected values come from "openssl mac -cipher AES-256-CBC CMAC" over 16
// zero bytes. The two keys take different paths through CMAC's carry.
func TestCheckValue(t *testing.T) {
	for n, want := range map[byte]string{1: "AF9C53", 2: "CBDA87", 3: "530B95"} {
		if got, err := CheckValue(bytes.Repeat([]byte{n}, 32)); err != nil || got != want {
			t.Errorf("key of %ds: got %s, %v, want %s", n, got, err, want)
		}
	}
	if _, err := CheckValue([]byte("short")); err == nil {
		t.Error("a key of the wrong size has no check value")
	}
}
