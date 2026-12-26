// Command labcert makes everything secret in the lab: the gateway's HTTPS
// certificate, the PIN and card keys, and the pretend cards. It never saves the
// certificate authority's private key, so nothing else can be signed with it.
//
// Running it again replaces the whole set. Sales that a checkout saved with the
// old set can't be sent after that.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"flag"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"payment-outage-lab/bank"
	"payment-outage-lab/chip"
	"payment-outage-lab/gateway"
	"payment-outage-lab/pinlock"
	"payment-outage-lab/pos"
	"payment-outage-lab/safefile"
)

// The card numbers are published test numbers. They belong to no one.
var cards = []struct {
	name, number string
	cents        int64
	bankPIN      bool // only the bank can check the PIN
}{
	{"approve", "4111111111111111", 100_000_00, false},
	{"bankpin", "5555555555554444", 100_000_00, true},
	{"decline", "4000000000000002", 0, false},
}

const testPIN = "1234"

func main() {
	dir := flag.String("dir", "certs", "folder to write to")
	terminals := flag.String("terminals", "STORE001", "checkouts to make PIN pad keys for")
	hosts := flag.String("hosts", "localhost,127.0.0.1,10.70.1.10", "names and addresses the gateway answers on")
	flag.Parse()

	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Payment outage lab CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "gateway"},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, h := range strings.Split(*hosts, ",") {
		if ip := net.ParseIP(h); ip != nil {
			leaf.IPAddresses = append(leaf.IPAddresses, ip)
		} else {
			leaf.DNSNames = append(leaf.DNSNames, h)
		}
	}

	caKey := must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	leafKey := must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	caDER := must(x509.CreateCertificate(rand.Reader, ca, ca, caKey.Public(), caKey))
	leafDER := must(x509.CreateCertificate(rand.Reader, leaf, ca, leafKey.Public(), caKey))
	keyDER := must(x509.MarshalPKCS8PrivateKey(leafKey))

	check(os.MkdirAll(*dir, 0o755))
	save := func(name, kind string, der []byte, mode os.FileMode) {
		check(os.WriteFile(filepath.Join(*dir, name), pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), mode))
	}
	save("ca.pem", "CERTIFICATE", caDER, 0o644)
	save("gateway.pem", "CERTIFICATE", leafDER, 0o644)
	save("gateway-key.pem", "PRIVATE KEY", keyDER, 0o600)
	saveKeys(*dir, strings.Split(*terminals, ","))
}

// saveKeys writes one file for each part of the lab, holding only what that
// part should know.
func saveKeys(dir string, terminals []string) {
	open := must(pos.SealingKey.GenerateKey())
	company := gateway.Keys{PadBase: newKey(), BankPIN: newKey(), Open: must(open.Bytes())}
	check(safefile.Write(filepath.Join(dir, "gateway.json"), company))

	for _, t := range terminals {
		keys := pos.Keys{Pad: must(pinlock.PadKey(company.PadBase, t)), Gateway: open.PublicKey().Bytes()}
		check(safefile.Write(filepath.Join(dir, t+".json"), keys))
	}

	settings := bank.Settings{PINKey: company.BankPIN}
	var wallet []chip.Card
	for _, c := range cards {
		key := newKey()
		settings.Accounts = append(settings.Accounts, bank.Account{Number: c.number, Cents: c.cents, PIN: testPIN, ChipKey: key})
		card := chip.Card{Name: c.name, Number: c.number, PIN: testPIN, Key: key}
		if c.bankPIN {
			card.PIN = ""
		}
		wallet = append(wallet, card)
	}
	check(safefile.Write(filepath.Join(dir, "bank.json"), settings))
	check(safefile.Write(filepath.Join(dir, "cards.json"), wallet))
}

func newKey() []byte {
	key := make([]byte, 32)
	rand.Read(key)
	return key
}

func must[T any](v T, err error) T {
	check(err)
	return v
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
