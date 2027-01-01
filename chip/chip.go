// Package chip is a pretend chip card. It checks a PIN, keeps its own offline
// limits, and signs each sale so the bank can tell the card really took part.
package chip

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io/fs"

	"payment-outage-lab/safefile"
)

// What the card allows before it insists on reaching its bank.
const (
	MaxPINTries     = 3
	MaxOfflineSales = 5
	MaxOfflineCents = 100_00
)

// Values a card puts in a Proof. They are the codes real chip cards use.
const (
	AskBank         = "80"
	ApprovedOffline = "40"
	PINCheckedHere  = "010002" // the chip checked the PIN, and it was right
	PINForBank      = "020000" // the PIN is on its way to the bank
	NoPIN           = "1F0302" // a tap: nobody checked who holds the card
)

// Card is what is stored on a card when it is made.
type Card struct {
	Name   string `json:"name"`
	Number string `json:"number"`
	PIN    string `json:"pin,omitempty"` // empty if only the bank can check it
	Key    []byte `json:"key"`           // shared with the bank, for signing
}

// Sale is what the card signs.
type Sale struct {
	ID, Terminal string
	Cents        int64
}

// Proof shows the bank that the card agreed to a sale. Changing any part of
// the sale or the proof breaks Code. The numbers are EMV data tags.
type Proof struct {
	Decision string `json:"decision" iso8583:"9F27"`
	PINCheck string `json:"pin_check" iso8583:"9F34"`
	Amount   string `json:"amount" iso8583:"9F02"`
	Counter  string `json:"counter" iso8583:"9F36"` // goes up by one with every sale
	Random   string `json:"random" iso8583:"9F37"`  // makes every Code different
	Code     string `json:"code" iso8583:"9F26"`
}

// Refusal is the reason a card won't go ahead, in words for the cashier.
type Refusal string

func (r Refusal) Error() string { return string(r) }

type memory struct {
	Sales        uint16 `json:"sales"` // every sale started, whatever came of it
	WrongPINs    int    `json:"wrong_pins"`
	OfflineSales int    `json:"offline_sales"` // since the bank last approved a sale
	OfflineCents int64  `json:"offline_cents"`
}

// Chip is a card in use.
type Chip struct {
	card    Card
	file    string
	memory  memory
	started Sale
}

// Insert puts a card in the reader. The file is the card's own memory.
func Insert(card Card, file string) (*Chip, error) {
	c := &Chip{card: card, file: file}
	if err := safefile.Read(file, &c.memory); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("card memory: %w", err)
	}
	return c, nil
}

func (c *Chip) Number() string { return c.card.Number }

// NeedsBankPIN reports whether only the bank can check this card's PIN.
func (c *Chip) NeedsBankPIN() bool { return c.card.PIN == "" }

// Start begins a sale. A card that holds its PIN checks it now. The proof asks
// the bank to approve the sale.
func (c *Chip) Start(s Sale, pin string) (Proof, error) {
	c.started = Sale{}
	m := c.memory
	m.Sales++
	if err := c.remember(m); err != nil {
		return Proof{}, err
	}
	if !c.NeedsBankPIN() {
		if err := c.checkPIN(pin); err != nil {
			return Proof{}, err
		}
	}
	c.started = s
	return c.sign(AskBank, c.pinCheck()), nil
}

// Tap begins a sale without a PIN.
func (c *Chip) Tap(s Sale) (Proof, error) {
	c.started = Sale{}
	m := c.memory
	m.Sales++
	if err := c.remember(m); err != nil {
		return Proof{}, err
	}
	c.started = s
	return c.sign(AskBank, NoPIN), nil
}

func (c *Chip) checkPIN(pin string) error {
	m := c.memory
	if m.WrongPINs >= MaxPINTries {
		return Refusal("PIN blocked")
	}
	// The try is counted before the check, so pulling the card out early
	// doesn't win a free guess.
	m.WrongPINs++
	if err := c.remember(m); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(pin), []byte(c.card.PIN)) != 1 {
		if m.WrongPINs == MaxPINTries {
			return Refusal("wrong PIN, now blocked")
		}
		return Refusal(fmt.Sprintf("wrong PIN, tries left: %d", MaxPINTries-m.WrongPINs))
	}
	m.WrongPINs = 0
	return c.remember(m)
}

// ApproveOffline approves the sale given to Start without asking the bank.
func (c *Chip) ApproveOffline(s Sale) (Proof, error) {
	m := c.memory
	m.OfflineSales++
	m.OfflineCents += s.Cents
	switch {
	case s != c.started:
		return Proof{}, errors.New("card did not start this sale")
	case c.NeedsBankPIN():
		return Proof{}, Refusal("only the bank can check this card's PIN")
	case m.OfflineSales > MaxOfflineSales || m.OfflineCents > MaxOfflineCents:
		return Proof{}, Refusal("card has reached its offline limit")
	}
	if err := c.remember(m); err != nil {
		return Proof{}, err
	}
	return c.sign(ApprovedOffline, c.pinCheck()), nil
}

// BankApproved starts the offline limits again.
func (c *Chip) BankApproved() error {
	m := c.memory
	m.OfflineSales, m.OfflineCents = 0, 0
	return c.remember(m)
}

func (c *Chip) remember(m memory) error {
	if m == c.memory {
		return nil
	}
	if err := safefile.Write(c.file, m); err != nil {
		return fmt.Errorf("card memory: %w", err)
	}
	c.memory = m
	return nil
}

func (c *Chip) pinCheck() string {
	if c.NeedsBankPIN() {
		return PINForBank
	}
	return PINCheckedHere
}

func (c *Chip) sign(decision, pinCheck string) Proof {
	random := make([]byte, 4) // a real card gets this from the card terminal
	rand.Read(random)
	p := Proof{
		Decision: decision, PINCheck: pinCheck, Amount: fmt.Sprintf("%012d", c.started.Cents),
		Counter: fmt.Sprintf("%04X", c.memory.Sales), Random: fmt.Sprintf("%X", random),
	}
	p.Code = code(c.card.Key, c.started, p)
	return p
}

// Verify is the bank's side: it reports whether the card holding key signed
// exactly this sale.
func Verify(key []byte, s Sale, p Proof) bool {
	return hmac.Equal([]byte(p.Code), []byte(code(key, s, p)))
}

// Real cards sign with keys and rules set by their network. This lab uses
// HMAC-SHA256, cut to the 8 bytes the message has room for.
func code(key []byte, s Sale, p Proof) string {
	h := hmac.New(sha256.New, key)
	fmt.Fprintf(h, "%s|%s|%d|%s|%s|%s|%s|%s", s.Terminal, s.ID, s.Cents, p.Decision, p.PINCheck, p.Amount, p.Counter, p.Random)
	return fmt.Sprintf("%X", h.Sum(nil)[:8]) // capitals, as the bank's messages use
}

// Confirm is the customer saying yes in the bank's app, for an order in a web
// shop. The proof only fits this order. In real life the app talks to the bank, and
// the bank makes the proof. Here the app has the card's key, so it makes its own.
func (c *Chip) Confirm(s Sale) string { return confirmation(c.card.Key, s) }

// Confirmed is the bank's side of Confirm.
func Confirmed(key []byte, s Sale, proof string) bool {
	return hmac.Equal([]byte(proof), []byte(confirmation(key, s)))
}

func confirmation(key []byte, s Sale) string {
	h := hmac.New(sha256.New, key)
	fmt.Fprintf(h, "app|%s|%s|%d", s.Terminal, s.ID, s.Cents)
	return fmt.Sprintf("%X", h.Sum(nil)[:10])
}
