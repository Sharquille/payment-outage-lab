// Command labcert makes everything secret in the lab: the certificates, the PIN
// and card keys, and the pretend cards. It never saves the
// certificate authority's private key, so nothing else can be signed with it.
//
// Running it again replaces the whole set. Sales that a checkout saved with the
// old set can't be sent after that.
package main

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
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
	"payment-outage-lab/cardmsg"
	"payment-outage-lab/cardswitch"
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
	bankPIN      bool     // only the bank can check the PIN
	refuse       string   // the bank's code for every sale
	blocked      []string // kinds of shop that the customer doesn't want
}{
	{"approve", "4111111111111111", 100_000_00, false, "", []string{gambling}},
	{"bankpin", "5555555555554444", 100_000_00, true, "", nil},
	{"decline", "4000000000000002", 0, false, "", nil},
	{"expired", "4000000000000069", 100_000_00, false, cardmsg.ExpiredCard, nil},
	{"lost", "4000000000009987", 100_000_00, false, cardmsg.LostCard, nil},
	{"stolen", "4000000000009979", 100_000_00, false, cardmsg.StolenCard, nil},
	{"noreason", "4000000000000119", 100_000_00, false, cardmsg.DoNotHonor, nil},
}

const gambling = "7995" // merchant category code

const testPIN = "1234"

func main() {
	dir := flag.String("dir", "certs", "folder to write to")
	terminals := flag.String("terminals", "STORE001", "checkouts to make PIN pad keys for")
	hosts := flag.String("hosts", "localhost,127.0.0.1,10.70.1.10,10.70.1.20", "names and addresses the gateway and the settings server answer on")
	bankHosts := flag.String("bank-hosts", "localhost,127.0.0.1,10.70.2.10,10.70.2.30", "names and addresses the banks answer on")
	drills := flag.Bool("drills", false, "also make what the drills need: a switch, a second bank, terminal settings and bad certificates")
	flag.Parse()

	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Payment outage lab CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caKey := newECKey()
	caDER := must(x509.CreateCertificate(rand.Reader, ca, ca, caKey.Public(), caKey))

	check(os.MkdirAll(*dir, 0o755))
	save := func(name, kind string, der []byte, mode os.FileMode) {
		check(os.WriteFile(filepath.Join(*dir, name), pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), mode))
	}
	serial := int64(1)
	issue := func(file, name, hosts string, until time.Time, use x509.ExtKeyUsage, key *ecdsa.PrivateKey) {
		serial++
		leaf := &x509.Certificate{
			SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: name},
			NotBefore: until.AddDate(-1, 0, 0).Add(-time.Hour), NotAfter: until,
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{use},
		}
		for h := range strings.SplitSeq(hosts, ",") {
			if ip := net.ParseIP(h); ip != nil {
				leaf.IPAddresses = append(leaf.IPAddresses, ip)
			} else if h != "" {
				leaf.DNSNames = append(leaf.DNSNames, h)
			}
		}
		save(file, "CERTIFICATE", must(x509.CreateCertificate(rand.Reader, leaf, ca, key.Public(), caKey)), 0o644)
	}
	saveKey := func(file string, key *ecdsa.PrivateKey) {
		save(file, "PRIVATE KEY", must(x509.MarshalPKCS8PrivateKey(key)), 0o600)
	}

	save("ca.pem", "CERTIFICATE", caDER, 0o644)
	gatewayKey, bankKey := newECKey(), newECKey()
	saveKey("gateway-key.pem", gatewayKey)
	issue("gateway.pem", "gateway", *hosts, ca.NotAfter, x509.ExtKeyUsageServerAuth, gatewayKey)
	saveKey("bank-key.pem", bankKey)
	issue("bank.pem", "bank", *bankHosts, ca.NotAfter, x509.ExtKeyUsageServerAuth, bankKey)
	for t := range strings.SplitSeq(*terminals, ",") {
		key := newECKey()
		saveKey(t+"-key.pem", key)
		issue(t+".pem", t, "", ca.NotAfter, x509.ExtKeyUsageClientAuth, key)
	}
	if *drills {
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		issue("gateway-expired.pem", "gateway", *hosts, midnight, x509.ExtKeyUsageServerAuth, gatewayKey)
		issue("gateway-other-name.pem", "gateway", "pay.example.com", ca.NotAfter, x509.ExtKeyUsageServerAuth, gatewayKey)
	}
	saveKeys(*dir, strings.Split(*terminals, ","), *drills)
	if *drills {
		saveKey("settings-key.pem", gatewayKey)
		issue("settings.pem", "settings", *hosts, ca.NotAfter, x509.ExtKeyUsageServerAuth, gatewayKey)
		saveTerminalSettings(*dir, strings.Split(*terminals, ","))
	}
}

// saveTerminalSettings signs each checkout's settings. The signing key is thrown
// away, so the settings can't be changed without anyone noticing.
func saveTerminalSettings(dir string, terminals []string) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	check(err)
	check(safefile.Write(filepath.Join(dir, "settings-signer.json"), public))
	folder := filepath.Join(dir, "terminal-settings")
	check(os.MkdirAll(folder, 0o755))
	for _, t := range terminals {
		body := must(json.MarshalIndent(pos.Settings{Version: 7, OfflineSaleLimit: 40_00, OfflineTotalLimit: 150_00}, "", "  "))
		check(os.WriteFile(filepath.Join(folder, t+".json"), body, 0o644))
		signature := base64.StdEncoding.EncodeToString(ed25519.Sign(private, body))
		check(os.WriteFile(filepath.Join(folder, t+".sig"), []byte(signature), 0o644))
	}
}

// saveKeys writes one file for each part of the lab, holding only what that
// part should know.
func saveKeys(dir string, terminals []string, twoBanks bool) {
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
		settings.Accounts = append(settings.Accounts, bank.Account{Number: c.number, Cents: c.cents, PIN: testPIN, ChipKey: key, Refuse: c.refuse, Blocked: c.blocked})
		card := chip.Card{Name: c.name, Number: c.number, PIN: testPIN, Key: key}
		if c.bankPIN {
			card.PIN = ""
		}
		wallet = append(wallet, card)
	}
	check(safefile.Write(filepath.Join(dir, "bank.json"), settings))
	if twoBanks {
		// Behind a switch, each bank has its own cards and its own PIN key.
		ours, theirs := bank.Settings{PINKey: newKey()}, bank.Settings{PINKey: newKey()}
		for i, account := range settings.Accounts {
			if cards[i].bankPIN {
				theirs.Accounts = append(theirs.Accounts, account)
			} else {
				ours.Accounts = append(ours.Accounts, account)
			}
		}
		check(safefile.Write(filepath.Join(dir, "our-bank.json"), ours))
		check(safefile.Write(filepath.Join(dir, "harbour-bank.json"), theirs))
		check(safefile.Write(filepath.Join(dir, "switch.json"), cardswitch.Keys{
			In: company.BankPIN, Banks: map[string][]byte{cardswitch.OurBank: ours.PINKey, cardswitch.HarbourBank: theirs.PINKey},
		}))
	}
	check(safefile.Write(filepath.Join(dir, "cards.json"), wallet))
}

func newECKey() *ecdsa.PrivateKey { return must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader)) }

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
