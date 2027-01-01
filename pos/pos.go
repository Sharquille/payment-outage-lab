// Package pos is the SDK a shop app uses to take card payments.
package pos

import (
	"bytes"
	"context"
	"crypto/hpke"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"payment-outage-lab/chip"
	"payment-outage-lab/pinlock"
)

// Status is where a sale ended up.
type Status string

const (
	Approved  Status = "approved"
	Saved     Status = "saved" // the card approved it offline; the bank hasn't seen it yet
	Declined  Status = "declined"
	Cancelled Status = "cancelled" // no charge remains; safe to try a new sale
	Unknown   Status = "unknown"   // may be charged; a cancel is saved and will be sent
	Offline   Status = "offline"   // no line to the bank, and not allowed offline; no charge
)

// How a card pays, if it isn't in the card terminal.
const (
	Tapped = "tap"
	Online = "online" // the customer types the number in a web shop
)

type SaleRequest struct {
	ID       string          `json:"id"`
	Terminal string          `json:"terminal"`
	Card     string          `json:"card"`
	Amount   int64           `json:"amount"`        // cents
	PIN      *pinlock.Locked `json:"pin,omitempty"` // only for cards whose PIN the bank checks
	Proof    chip.Proof      `json:"proof,omitzero"`
	Entry    string          `json:"entry,omitempty"`
	// Confirmation proves that the customer said yes in the bank's app.
	Confirmation string `json:"confirmation,omitempty"`
}

type CancelRequest struct {
	ID       string `json:"id"`
	Terminal string `json:"terminal"`
	Amount   int64  `json:"amount,omitempty"` // cents, if the checkout still knows
}

type Result struct {
	Status   Status `json:"status"`
	Code     string `json:"code,omitempty"`     // the bank's response code
	Approval string `json:"approval,omitempty"` // the bank's approval code
	Reason   string `json:"reason,omitempty"`   // for the cashier, when the bank wasn't involved
}

// Settled is an offline sale or cancel that has now been dealt with.
type Settled struct {
	Entry
	Result Result
}

// Limits is how much the store will risk while the bank can't be reached.
type Limits struct {
	PerSale int64 // cents
	Waiting int64 // cents, over all offline sales
	Tap     int64 // cents, the largest sale without a PIN; 0 turns taps off
}

var (
	// errRejected means the gateway refused the request itself. Trying again
	// would not help.
	errRejected = errors.New("gateway rejected the request")
	// errCantOpen means the gateway doesn't have the key to an offline sale.
	errCantOpen = errors.New("gateway can't open the offline sale")

	saleIDFormat = regexp.MustCompile(`^[A-Z0-9]{12}$`)
)

// Keys are a checkout's own secrets, loaded when it is set up.
type Keys struct {
	Pad     []byte `json:"pad"`     // the PIN pad's key
	Gateway []byte `json:"gateway"` // the payment processor's public key
}

// Client is one checkout. It handles one customer at a time.
type Client struct {
	GatewayURL string
	GatewayKey hpke.PublicKey // seals offline sales
	Terminal   string
	HTTP       *http.Client // its Timeout must be longer than the gateway's wait for the bank
	Pad        *pinlock.Pad
	Store      *Store
	Limits     Limits
	Settings   SettingsSource
	Log        *slog.Logger

	mu sync.Mutex
}

// NewSaleID returns a random tracking number that follows the sale through
// every system.
func NewSaleID() string { return rand.Text()[:12] }

func ValidSaleID(id string) bool { return saleIDFormat.MatchString(id) }

// Pay takes one payment with the card in the card terminal. If the bank can't be
// reached, the card may approve a small sale itself. If the outcome is unclear, Pay
// cancels the sale.
func (c *Client) Pay(ctx context.Context, id string, card *chip.Chip, pin string, cents int64) (Result, error) {
	return c.pay(ctx, id, card, cents, func(sale chip.Sale, req *SaleRequest) (err error) {
		if req.Proof, err = card.Start(sale, pin); err != nil || !card.NeedsBankPIN() {
			return err
		}
		locked, err := c.Pad.Lock(pin, card.Number())
		req.PIN = &locked
		return err
	})
}

// Tap takes one payment without a PIN, up to the limit for that.
func (c *Client) Tap(ctx context.Context, id string, card *chip.Chip, cents int64) (Result, error) {
	return c.pay(ctx, id, card, cents, func(sale chip.Sale, req *SaleRequest) (err error) {
		if cents > c.Limits.Tap {
			return chip.Refusal("too much for a tap, so insert the card")
		}
		req.Entry = Tapped
		req.Proof, err = card.Tap(sale)
		return err
	})
}

// PayOnline takes one payment in a web shop, where there is no card and no PIN.
// The customer may have confirmed it in the bank's app.
func (c *Client) PayOnline(ctx context.Context, id string, card *chip.Chip, confirmed bool, cents int64) (Result, error) {
	return c.pay(ctx, id, card, cents, func(sale chip.Sale, req *SaleRequest) error {
		req.Entry = Online
		if confirmed {
			req.Confirmation = card.Confirm(sale)
			c.Log.Info("customer said yes in the bank's app", "sale", id, "terminal", c.Terminal, "proof", "sent to the payment processor")
		}
		return nil
	})
}

// pay takes one payment. start gets what the bank needs from the card or the
// customer.
//
// The sale is on the disk before it is sent, so a checkout that crashes
// halfway knows to cancel it later.
func (c *Client) pay(ctx context.Context, id string, card *chip.Chip, cents int64, start func(chip.Sale, *SaleRequest) error) (Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !ValidSaleID(id) || cents < 1 {
		return Result{}, errors.New("a sale needs an ID of 12 capital letters or digits, and an amount above zero")
	}
	// Asking again could replace a finished sale's record, or cancel it.
	if e, ok := c.Store.get(id); ok {
		return Result{}, fmt.Errorf("sale %s is already on this checkout (%s)", id, e.State)
	}
	log := c.Log.With("sale", id, "terminal", c.Terminal)
	log.Info("sale started", "cents", cents)

	sale := chip.Sale{ID: id, Terminal: c.Terminal, Cents: cents}
	req := SaleRequest{ID: id, Terminal: c.Terminal, Card: card.Number(), Amount: cents}
	entry := Entry{ID: id, State: Asked, Cents: cents, Last4: last4(req.Card), Since: time.Now().UTC()}
	if err := start(sale, &req); err != nil {
		return c.refuse(log, entry, Declined, err)
	}
	if err := c.Store.put(entry); err != nil {
		return Result{}, err
	}

	result, sent, err := c.post(ctx, "/v1/sales", req)
	switch {
	case errors.Is(err, errRejected):
		log.Error("sale rejected", "error", err.Error())
		return Result{}, errors.Join(err, c.Store.remove(id))
	case err != nil && !sent && ctx.Err() == nil: // a sale the shop stopped must not go ahead offline
		log.Warn("payment processor unreachable", "error", err.Error())
		return c.payOffline(log, card, sale, req, entry)
	case err != nil:
		log.Warn("result unknown, reversing", "error", err.Error())
		return c.cancel(ctx, entry)
	case result.Status == Offline:
		log.Warn("bank unreachable")
		return c.payOffline(log, card, sale, req, entry)
	}
	log.Info("sale finished", "status", result.Status, "code", result.Code, "approval", result.Approval)
	if result.Status == Approved && req.Entry != Online {
		err = card.BankApproved()
	}
	return result, errors.Join(err, c.finish(entry, result))
}

// finish keeps a sale that needs nothing more, for the report.
func (c *Client) finish(e Entry, r Result) error {
	e.State, e.Code, e.Reason, e.Approval, e.Sealed = string(r.Status), r.Code, r.Reason, r.Approval, nil
	return c.Store.put(e)
}

// payOffline is only used when the bank can't have seen the sale. It keeps the
// same sale ID, so even a surprise duplicate would be charged once.
func (c *Client) payOffline(log *slog.Logger, card *chip.Chip, sale chip.Sale, req SaleRequest, entry Entry) (Result, error) {
	var err error
	switch {
	case req.Entry != "":
		err = chip.Refusal("the bank can't be reached, and only an inserted card can pay without it")
	case sale.Cents > c.Limits.PerSale:
		err = chip.Refusal("too large to sell offline")
	case c.Store.WaitingCents()+sale.Cents > c.Limits.Waiting:
		err = chip.Refusal("too much money is already waiting to be sent")
	default:
		req.Proof, err = card.ApproveOffline(sale)
	}
	if err != nil {
		return c.refuse(log, entry, Offline, err)
	}
	req.PIN = nil
	sealed, err := seal(c.GatewayKey, req)
	if err != nil {
		return Result{}, err
	}
	entry.State, entry.Sealed = ToSend, sealed.Sealed
	if err := c.Store.put(entry); err != nil {
		return Result{}, err
	}
	log.Info("sale saved", "cents", sale.Cents, "waiting_cents", c.Store.WaitingCents())
	return Result{Status: Saved}, nil
}

// refuse turns a card's or the store's refusal into a result. Any other error
// is passed on.
func (c *Client) refuse(log *slog.Logger, entry Entry, status Status, err error) (Result, error) {
	var reason chip.Refusal
	if !errors.As(err, &reason) {
		return Result{}, errors.Join(err, c.Store.remove(entry.ID))
	}
	log.Info("sale refused at the checkout", "status", status, "reason", string(reason))
	result := Result{Status: status, Reason: string(reason)}
	return result, c.finish(entry, result)
}

// Cancel undoes a sale. If the cancel can't be confirmed now it returns
// Unknown, and SendSaved keeps trying.
func (c *Client) Cancel(ctx context.Context, id string) (Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !ValidSaleID(id) {
		return Result{}, errors.New("sale ID must be 12 capital letters or digits")
	}
	entry, ok := c.Store.get(id)
	if !ok {
		entry = Entry{ID: id, Since: time.Now().UTC()}
	}
	return c.cancel(ctx, entry)
}

func (c *Client) cancel(ctx context.Context, entry Entry) (Result, error) {
	entry.State, entry.Sealed = ToCancel, nil
	if err := c.Store.put(entry); err != nil {
		return Result{Status: Unknown}, err
	}
	result, err := c.sendCancel(ctx, entry)
	if err != nil || result.Status != Cancelled {
		return Result{Status: Unknown, Reason: "reversal saved, will be sent again"}, err
	}
	return result, nil
}

// sendCancel, like sendSale, tries once. It returns Offline if the line is down
// and Unknown if the answer was lost; either way the entry stays on the disk.
func (c *Client) sendCancel(ctx context.Context, e Entry) (Result, error) {
	log := c.Log.With("sale", e.ID, "terminal", c.Terminal)
	result, sent, err := c.post(ctx, "/v1/cancels", CancelRequest{e.ID, c.Terminal, e.Cents})
	if err != nil {
		log.Warn("reversal not confirmed", "error", err.Error())
		if sent {
			return Result{Status: Unknown}, nil
		}
		return Result{Status: Offline}, nil
	}
	log.Info("reversal confirmed")
	return result, c.finish(e, result)
}

// Online reports whether a sale made now would reach the bank. Unlike the rest
// of Client, it doesn't wait for a sale in progress.
func (c *Client) Online(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.GatewayURL+"/v1/line", nil)
	if err != nil {
		return false
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusNoContent
}

// SendSaved sends every waiting sale and cancel once, oldest first, and returns
// the ones that are finished. Call it when the line is known to be up. It stops
// early if the line goes down, but not if only one of the banks is away, or if
// the disk is full.
func (c *Client) SendSaved(ctx context.Context) ([]Settled, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var done []Settled
	var failed error
	for _, e := range c.Store.List() {
		var result Result
		var err error
		switch e.State {
		case NotPaid:
			continue
		case ToSend, Stuck:
			result, err = c.sendSale(ctx, e)
		default:
			result, err = c.sendCancel(ctx, e)
		}
		if err != nil { // only its record; the next one may be a refund
			failed = errors.Join(failed, err)
			continue
		}
		switch result.Status {
		case Offline:
			if !c.Online(ctx) {
				return done, failed
			}
			continue
		case Unknown:
			continue
		}
		done = append(done, Settled{e, result})
	}
	return done, failed
}

func (c *Client) sendSale(ctx context.Context, e Entry) (Result, error) {
	log := c.Log.With("sale", e.ID, "terminal", c.Terminal)
	result, sent, err := c.post(ctx, "/v1/saved-sales", SavedSale{e.ID, c.Terminal, e.Sealed})
	switch {
	case err != nil && !sent, err == nil && result.Status == Offline:
		log.Warn("offline sale still waiting, no line to the bank")
		return Result{Status: Offline}, nil
	case errors.Is(err, errCantOpen):
		log.Error("offline sale can't be opened by the payment processor")
		if e.State == Stuck {
			return Result{Status: Unknown}, nil
		}
		e.State = Stuck
		return Result{Status: Unknown}, c.Store.put(e)
	case err != nil:
		// The bank charges each sale ID once, so sending it again is safe.
		log.Warn("offline sale still waiting", "error", err.Error())
		return Result{Status: Unknown}, nil
	}
	log.Info("offline sale finished", "status", result.Status, "code", result.Code)
	if result.Status == Declined {
		e.State, e.Code, e.Sealed = NotPaid, result.Code, nil
		return result, c.Store.put(e)
	}
	return result, c.finish(e, result)
}

func last4(card string) string { return card[len(card)-4:] }

// post reports sent as false only when no connection to the gateway was made,
// so the gateway cannot have seen the request.
func (c *Client) post(ctx context.Context, path string, body any) (result Result, sent bool, err error) {
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	payload, err := json.Marshal(body)
	if err != nil {
		return result, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.GatewayURL+path, bytes.NewReader(payload))
	if err != nil {
		return result, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return result, connected.Load(), err
	}
	defer resp.Body.Close()
	reply, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return result, true, err
	}
	switch {
	case resp.StatusCode == http.StatusUnprocessableEntity:
		return result, true, errCantOpen
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return result, true, fmt.Errorf("%w: %s", errRejected, strings.TrimSpace(string(reply)))
	case resp.StatusCode != http.StatusOK:
		return result, true, fmt.Errorf("gateway answered %s", resp.Status)
	}
	if err := json.Unmarshal(reply, &result); err != nil {
		return result, true, fmt.Errorf("unreadable answer: %w", err)
	}
	if result.Status == "" {
		return result, true, errors.New("answer has no status")
	}
	return result, true, nil
}
