package pos

import (
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/json"
)

// SealingKey is the kind of key that seals offline sales.
var SealingKey = hpke.DHKEM(ecdh.X25519())

// SavedSale is a sale only the payment processor can read, so a stolen checkout
// gives away no card numbers.
type SavedSale struct {
	ID       string `json:"id"`
	Terminal string `json:"terminal"`
	Sealed   []byte `json:"sealed"`
}

func seal(key hpke.PublicKey, req SaleRequest) (SavedSale, error) {
	s := SavedSale{ID: req.ID, Terminal: req.Terminal}
	plain, err := json.Marshal(req)
	if err != nil {
		return s, err
	}
	s.Sealed, err = hpke.Seal(key, hpke.HKDFSHA256(), hpke.AES256GCM(), s.label(), plain)
	return s, err
}

// Open returns the sale. It fails if anything was changed after sealing.
func (s SavedSale) Open(key hpke.PrivateKey) (SaleRequest, error) {
	var req SaleRequest
	plain, err := hpke.Open(key, hpke.HKDFSHA256(), hpke.AES256GCM(), s.label(), s.Sealed)
	if err != nil {
		return req, err
	}
	return req, json.Unmarshal(plain, &req)
}

func (s SavedSale) label() []byte { return []byte("offline sale " + s.Terminal + " " + s.ID) }
