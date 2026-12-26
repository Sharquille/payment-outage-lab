// Package cardmsg defines the ISO 8583 messages the gateway and bank exchange.
package cardmsg

import (
	"fmt"
	"io"
	"net"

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
	Sale           = "0200"
	SaleReply      = "0210"
	SavedSale      = "0220" // the card already approved it offline
	SavedSaleReply = "0230"
	Cancel         = "0420"
	CancelReply    = "0430"
	LineCheck      = "0800" // "are you there?"
	LineCheckReply = "0810"
)

// Response codes, field 39.
const (
	Approved          = "00"
	InvalidSale       = "12" // the sale was already cancelled
	UnknownCard       = "14"
	InsufficientFunds = "51"
	WrongPIN          = "55"
	SecurityProblem   = "63" // the card's proof or the locked PIN doesn't check out
	PINBlocked        = "75"
	BankUnavailable   = "91"
	Duplicate         = "94" // same reference, different card or amount
)

const (
	Purchase = "000000" // processing code, field 3
	USD      = "840"    // currency, field 49
	EchoTest = "301"    // kind of line check, field 70
)

// Message holds the ISO 8583 fields this lab uses.
type Message struct {
	Type           string      `iso8583:"0"`
	Card           string      `iso8583:"2"`
	ProcessingCode string      `iso8583:"3"`
	Amount         int64       `iso8583:"4"` // cents
	SentAt         string      `iso8583:"7"` // MMDDhhmmss, UTC
	Trace          string      `iso8583:"11"`
	SaleID         string      `iso8583:"37"`
	Approval       string      `iso8583:"38"`
	Code           string      `iso8583:"39"`
	Terminal       string      `iso8583:"41"`
	Currency       string      `iso8583:"49"`
	PIN            string      `iso8583:"52"` // locked for the bank; empty if the chip checked it
	Chip           *chip.Proof `iso8583:"55"`
	LineCheck      string      `iso8583:"70"`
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
		11: fixed(6, "Trace number"),
		37: fixed(12, "Sale ID"),
		38: fixed(6, "Approval code"),
		39: fixed(2, "Response code"),
		41: fixed(8, "Terminal ID"),
		49: fixed(3, "Currency"),
		// Usually 8 bytes, but a PIN locked with AES needs 16.
		52: field.NewHex(&field.Spec{
			Length: 16, Description: "Locked PIN", Enc: encoding.Binary, Pref: prefix.Binary.Fixed,
		}),
		55: field.NewComposite(&field.Spec{
			Length: 255, Description: "Chip data", Pref: prefix.ASCII.LLL,
			Tag: &field.TagSpec{Enc: encoding.BerTLVTag, Sort: sort.StringsByHex},
			Subfields: map[string]field.Field{
				"9F26": tag(8, "Cryptogram"),
				"9F27": tag(1, "Card's decision"),
				"9F34": tag(3, "PIN check"),
			},
		}),
		70: fixed(3, "Line check"),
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
