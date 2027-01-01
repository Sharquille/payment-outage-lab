// Package cardmsg defines the ISO 8583 messages the gateway and bank exchange.
package cardmsg

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/moov-io/iso8583"
	connection "github.com/moov-io/iso8583-connection"
	"github.com/moov-io/iso8583/encoding"
	"github.com/moov-io/iso8583/field"
	"github.com/moov-io/iso8583/network"
	"github.com/moov-io/iso8583/padding"
	"github.com/moov-io/iso8583/prefix"
	"github.com/moov-io/iso8583/sort"

	"payment-outage-lab/chip"
)

// Message types.
const (
	Hold           = "0100" // may this card pay? The bank holds the money
	HoldReply      = "0110"
	Sale           = "0200"
	SaleReply      = "0210"
	SavedSale      = "0220" // the card already approved it offline; with an auth ID, it captures a hold
	SavedSaleReply = "0230"
	Cancel         = "0420" // a reversal
	CancelReply    = "0430"
	LineCheck      = "0800" // "are you there?"
	LineCheckReply = "0810"
)

// Response codes, field 39.
const (
	Approved          = "00"
	DoNotHonor        = "05" // the bank gives no reason
	InvalidSale       = "12" // the sale was already cancelled
	UnknownCard       = "14"
	LostCard          = "41"
	StolenCard        = "43"
	InsufficientFunds = "51"
	ExpiredCard       = "54"
	WrongPIN          = "55"
	NotForThisCard    = "57" // such as a kind of shop that the customer has blocked
	NotAllowed        = "58" // the bank doesn't let this sender do that
	OverLimit         = "61"
	SecurityProblem   = "63" // the card's proof or the encrypted PIN doesn't check out
	NeedsCheck        = "65" // first make sure that it is the customer: a PIN, or a yes in the bank's app
	PINBlocked        = "75"
	BankUnavailable   = "91"
	NoRoute           = "92" // the switch doesn't know which bank the card belongs to
	Duplicate         = "94" // same reference, different card or amount
)

const (
	Purchase = "000000" // processing code, field 3
	USD      = "840"    // currency, field 49
	SignOn   = "001"    // field 70 of an echo test: let me in, I am number (field 32)
	EchoTest = "301"    // field 70 of an echo test: are you there?
	ChipRead = "051"    // field 22: the chip was read (05), and the card terminal can take a PIN (1)
	Tapped   = "071"    // field 22: the card was held against the card terminal
	Online   = "812"    // field 22: an order in a web shop (81), where nobody can take a PIN (2)
)

// How field 48 of an online order starts. The proof follows the first one.
const (
	Confirmed    = "05"
	NotConfirmed = "07"
)

// Message holds the ISO 8583 fields this lab uses.
type Message struct {
	Type           string      `iso8583:"0"`
	Card           string      `iso8583:"2"`
	ProcessingCode string      `iso8583:"3"`
	Amount         int64       `iso8583:"4"` // cents
	SentAt         string      `iso8583:"7"` // MMDDhhmmss, UTC
	Trace          string      `iso8583:"11"`
	ShopKind       string      `iso8583:"18"` // merchant category code
	Entry          string      `iso8583:"22"` // how the card was read
	Acquirer       string      `iso8583:"32"` // whose shop it is; only a switch needs it
	SaleID         string      `iso8583:"37"`
	Approval       string      `iso8583:"38"`
	Code           string      `iso8583:"39"`
	Terminal       string      `iso8583:"41"`
	ShopID         string      `iso8583:"42"`
	Shop           string      `iso8583:"43"` // made by Place
	Confirmation   string      `iso8583:"48"` // only for online orders: did the customer confirm it?
	Currency       string      `iso8583:"49"`
	PIN            string      `iso8583:"52"` // locked for the bank; empty if the chip checked it
	Chip           *chip.Proof `iso8583:"55"`
	LineCheck      string      `iso8583:"70"`
	Original       string      `iso8583:"90"` // in a cancel: the message it undoes, made by Original
}

// Place fills field 43: 23 characters for the shop's name, 13 for the city, and
// 2 each for the state and the country.
func Place(name, city, state, country string) string {
	return fmt.Sprintf("%-23.23s%-13.13s%-2.2s%-2.2s", name, city, state, country)
}

// ShopName reads the name back from field 43.
func ShopName(place string) string { return strings.TrimSpace(place[:min(len(place), 23)]) }

// Original fills field 90 from the message that a cancel undoes: its type,
// trace number, time and acquirer. Zeros stand for what isn't known.
func Original(sent Message) string {
	number := func(s string, length int) string { return strings.Repeat("0", max(0, length-len(s))) + s }
	return number(sent.Type, 4) + number(sent.Trace, 6) + number(sent.SentAt, 10) + number(sent.Acquirer, 11) + number("", 11)
}

// OriginalTrace reads the trace number back from field 90.
func OriginalTrace(original string) string {
	if len(original) < 10 {
		return ""
	}
	return original[4:10]
}

func fixed(length int, name string) field.Field {
	return field.NewString(&field.Spec{
		Length: length, Description: name, Enc: encoding.ASCII, Pref: prefix.ASCII.Fixed,
	})
}

func tag(length int, name string) field.Field {
	return field.NewHex(&field.Spec{
		Length: length, Description: name, Enc: encoding.Binary, Pref: prefix.BerTLV,
	})
}

// Spec lists the lab's fields. The library's Spec87 declares field 3 as an unpadded number, which cannot
// carry the processing code 000000.
var Spec = &iso8583.MessageSpec{
	Name: "Payment outage lab",
	Fields: map[int]field.Field{
		0: fixed(4, "Message type"),
		1: field.NewBitmap(&field.Spec{
			Length: 8, Description: "Bitmap", Enc: encoding.BytesToASCIIHex, Pref: prefix.Hex.Fixed,
		}),
		2: field.NewString(&field.Spec{
			Length: 19, Description: "Card number", Enc: encoding.ASCII, Pref: prefix.ASCII.LL,
		}),
		3: fixed(6, "Processing code"),
		4: field.NewNumeric(&field.Spec{
			Length: 12, Description: "Amount", Enc: encoding.ASCII, Pref: prefix.ASCII.Fixed, Pad: padding.Left('0'),
		}),
		7:  fixed(10, "Sent at"),
		11: fixed(6, "STAN"),
		18: fixed(4, "Merchant category"),
		22: fixed(3, "How the card was read"),
		32: field.NewString(&field.Spec{
			Length: 11, Description: "Acquirer", Enc: encoding.ASCII, Pref: prefix.ASCII.LL,
		}),
		37: fixed(12, "Sale ID"),
		38: fixed(6, "Auth ID"),
		39: fixed(2, "Response code"),
		41: fixed(8, "Terminal ID"),
		42: fixed(15, "Merchant ID"),
		43: fixed(40, "Merchant name and place"),
		48: field.NewString(&field.Spec{
			Length: 999, Description: "Customer's confirmation", Enc: encoding.ASCII, Pref: prefix.ASCII.LLL,
		}),
		49: fixed(3, "Currency"),
		// Usually 8 bytes, but a PIN locked with AES needs 16.
		52: field.NewHex(&field.Spec{
			Length: 16, Description: "Encrypted PIN", Enc: encoding.Binary, Pref: prefix.Binary.Fixed,
		}),
		55: field.NewComposite(&field.Spec{
			Length: 255, Description: "Chip data", Pref: prefix.ASCII.LLL,
			Tag: &field.TagSpec{Enc: encoding.BerTLVTag, Sort: sort.StringsByHex},
			Subfields: map[string]field.Field{
				"9F02": tag(6, "Amount"),
				"9F26": tag(8, "Cryptogram"),
				"9F27": tag(1, "Card's decision"),
				"9F34": tag(3, "PIN check"),
				"9F36": tag(2, "Card's sale counter"),
				"9F37": tag(4, "Random number"),
			},
		}),
		70: fixed(3, "Echo test"),
		90: fixed(42, "Original message"),
	},
}

// Dialer prepares a line to addr. Call Connect on it to open the line.
func Dialer(addr string, options ...connection.Option) (*connection.Connection, error) {
	return connection.New(addr, Spec, readLength, writeLength, options...)
}

// Answer starts reading messages from a line someone else opened.
func Answer(conn net.Conn, options ...connection.Option) (*connection.Connection, error) {
	return connection.NewFrom(conn, Spec, readLength, writeLength, options...)
}

// Serve answers lines until the listener is closed, then hangs them all up. A
// line that stays silent for longer than quiet is dropped.
func Serve(l net.Listener, quiet time.Duration, log *slog.Logger, handle func(*connection.Connection, *iso8583.Message)) error {
	var mu sync.Mutex
	lines := map[net.Conn]bool{}
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		for conn := range lines {
			conn.Close()
		}
	}()
	for {
		conn, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		mu.Lock()
		lines[conn] = true
		mu.Unlock()
		log := log.With("from", conn.RemoteAddr().String())
		log.Info("line opened")
		Answer(conn,
			connection.InboundMessageHandler(handle),
			connection.ReadTimeout(quiet),
			connection.ReadTimeoutHandler(func(c *connection.Connection) { c.TriggerFailure(errors.New("line went quiet")) }),
			connection.WithConnectionFailedHandler(func(_ *connection.Connection, err error) {
				log.Info("line closed", "reason", err.Error())
				conn.Close()
				mu.Lock()
				defer mu.Unlock()
				delete(lines, conn)
			}),
		)
	}
}

// Every message has its length in front of it, in two bytes.
func readLength(r io.Reader) (int, error) {
	h := network.NewBinary2BytesHeader()
	_, err := h.ReadFrom(r)
	return h.Length(), err
}

func writeLength(w io.Writer, length int) (int, error) {
	h := network.NewBinary2BytesHeader()
	h.SetLength(length)
	return h.WriteTo(w)
}

// Pack turns m into an ISO 8583 message.
func Pack(m Message) (*iso8583.Message, error) {
	iso := iso8583.NewMessage(Spec)
	if err := iso.Marshal(&m); err != nil {
		return nil, fmt.Errorf("build message: %w", err)
	}
	return iso, nil
}

// Unpack is the reverse of Pack.
func Unpack(iso *iso8583.Message) (m Message, err error) {
	return m, iso.Unmarshal(&m)
}
