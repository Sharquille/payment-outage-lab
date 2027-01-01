// Package pinlock locks a PIN at the PIN pad, re-locks it at the payment
// processor, and opens it at the bank.
//
// The pad uses AES DUKPT (ANSI X9.24-3): every PIN gets its own key, worked out
// from the pad's key and a counter. The encrypted PIN is an ISO 9564 format 4
// block, which also depends on the card number, so it is no use with another
// card. Real systems do the work of Relock and Open inside a sealed hardware
// box; here it is ordinary code.
package pinlock

import (
	stdaes "crypto/aes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	dukpt "github.com/moov-io/dukpt/pkg"
	"github.com/moov-io/dukpt/pkg/aes"
	"github.com/moov-io/pinblock/encryption"
	"github.com/moov-io/pinblock/formats"

	"payment-outage-lab/safefile"
)

// Locked is a PIN as it leaves the PIN pad, in hexadecimal.
type Locked struct {
	Block string `json:"block"`
	KSN   string `json:"ksn"` // terminal ID and counter: which one-time key was used
}

// PadKey returns the key loaded into one checkout's PIN pad. The payment
// processor can work it out again from its base key and the terminal ID.
func PadKey(base []byte, terminal string) ([]byte, error) {
	if len(terminal) != 8 {
		return nil, errors.New("terminal ID must be 8 characters")
	}
	return aes.DerivationOfInitialKey(base, []byte(terminal))
}

// CheckValue is a short fingerprint of a key: the first 3 bytes of an AES-CMAC
// over 16 zero bytes, as in ANSI X9.24. Two companies compare it to see that
// they hold the same key without showing the key.
func CheckValue(key []byte) (string, error) {
	block, err := stdaes.NewCipher(key)
	if err != nil {
		return "", err
	}
	b := make([]byte, stdaes.BlockSize)
	block.Encrypt(b, b)
	// The message is all zeros, so CMAC's last step encrypts its first subkey:
	// b shifted left by one bit.
	carry := b[0] >> 7
	for i := range b {
		b[i] <<= 1
		if i+1 < len(b) {
			b[i] |= b[i+1] >> 7
		}
	}
	b[len(b)-1] ^= carry * 0x87
	block.Encrypt(b, b)
	return strings.ToUpper(hex.EncodeToString(b[:3])), nil
}

// Pad is one checkout's PIN pad.
type Pad struct {
	key  []byte
	ksn  []byte
	file string // remembers the counter
}

// NewPad starts a pad that carries on from the counter saved in file.
func NewPad(terminal string, key []byte, file string) (*Pad, error) {
	var counter uint32
	if err := safefile.Read(file, &counter); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("PIN pad counter: %w", err)
	}
	return &Pad{key: key, ksn: binary.BigEndian.AppendUint32([]byte(terminal), counter), file: file}, nil
}

// Lock encrypts a PIN with a key that is never used again. The new counter is
// on the disk before the key is used, so a crash can't bring a key back.
func (p *Pad) Lock(pin, card string) (Locked, error) {
	next, err := dukpt.GenerateNextAesKsn(p.ksn)
	if err != nil {
		return Locked{}, err
	}
	if err := safefile.Write(p.file, dukpt.GetAesTcFromKsn(next)); err != nil {
		return Locked{}, fmt.Errorf("PIN pad counter: %w", err)
	}
	p.ksn = next
	key, err := aes.DeriveCurrentTransactionKey(p.key, next)
	if err != nil {
		return Locked{}, err
	}
	block, err := aes.EncryptPin(key, next, pin, card, aes.KeyAES256Type)
	if err != nil {
		return Locked{}, err
	}
	return Locked{Block: hex.EncodeToString(block), KSN: hex.EncodeToString(next)}, nil
}

// Relock turns a PIN locked by a checkout's pad into one only the bank can open.
func Relock(base, bankKey []byte, terminal string, l Locked, card string) (string, error) {
	ksn, err := hex.DecodeString(l.KSN)
	if err != nil || len(ksn) != 12 || string(ksn[:8]) != terminal {
		return "", errors.New("PIN was not locked by this terminal")
	}
	block, err := hex.DecodeString(l.Block)
	if err != nil {
		return "", errors.New("encrypted PIN is not hexadecimal")
	}
	padKey, err := PadKey(base, terminal)
	if err != nil {
		return "", err
	}
	key, err := aes.DeriveCurrentTransactionKey(padKey, ksn)
	if err != nil {
		return "", err
	}
	pin, err := aes.DecryptPin(key, ksn, block, card, aes.KeyAES256Type)
	if err != nil {
		return "", err
	}
	f, err := bankFormat(bankKey)
	if err != nil {
		return "", err
	}
	return f.Encode(pin, card)
}

// Translate turns a PIN locked with one shared key into one locked with
// another, for a switch that passes it on.
func Translate(from, to []byte, block, card string) (string, error) {
	pin, err := Open(from, block, card)
	if err != nil {
		return "", err
	}
	f, err := bankFormat(to)
	if err != nil {
		return "", err
	}
	return f.Encode(pin, card)
}

// Open returns the PIN from a block made by Relock.
func Open(bankKey []byte, block, card string) (string, error) {
	f, err := bankFormat(bankKey)
	if err != nil {
		return "", err
	}
	return f.Decode(block, card)
}

func bankFormat(key []byte) (formats.Format, error) {
	cipher, err := encryption.NewAesECB(key)
	if err != nil {
		return nil, err
	}
	return formats.NewISO4(cipher), nil
}
