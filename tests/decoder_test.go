package tests

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"payment-outage-lab/cardmsg"
)

// A busy line puts several messages in one packet. Wireshark has to show them all.
func TestDecoderReadsTwoMessagesInOnePacket(t *testing.T) {
	tshark, err := exec.LookPath("tshark")
	if err != nil {
		tshark = "/Applications/Wireshark.app/Contents/MacOS/tshark"
		if _, err := os.Stat(tshark); err != nil {
			t.Skip("needs tshark, which comes with Wireshark")
		}
	}
	packed := func(m cardmsg.Message) []byte {
		iso, err := cardmsg.Pack(m)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := iso.Pack()
		if err != nil {
			t.Fatal(err)
		}
		return append(binary.BigEndian.AppendUint16(nil, uint16(len(raw))), raw...)
	}
	sale := cardmsg.Message{
		Type: cardmsg.Sale, Card: goodCard, ProcessingCode: cardmsg.Purchase, Amount: 12_50,
		SaleID: "AAAAAAAAAAAA", Terminal: "STORE001", Currency: cardmsg.USD, Trace: "000001",
	}
	cancel := cardmsg.Message{
		Type: cardmsg.Cancel, ProcessingCode: cardmsg.Purchase, Amount: 20_00, SaleID: "BBBBBBBBBBBB",
		Terminal: "STORE001", Currency: cardmsg.USD, Trace: "000002", Original: cardmsg.Original(sale),
	}
	for name, c := range map[string]struct {
		messages []cardmsg.Message
		want     string
	}{
		"sale first":   {[]cardmsg.Message{sale, cancel}, "0200,0420|AAAAAAAAAAAA,BBBBBBBBBBBB|$12.50,$20.00\n"},
		"cancel first": {[]cardmsg.Message{cancel, sale}, "0420,0200|BBBBBBBBBBBB,AAAAAAAAAAAA|$20.00,$12.50\n"},
	} {
		t.Run(name, func(t *testing.T) {
			var data []byte
			for _, m := range c.messages {
				data = append(data, packed(m)...)
			}
			file := filepath.Join(t.TempDir(), "one-packet.pcap")
			if err := os.WriteFile(file, onePacket(data), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(tshark, "-X", "lua_script:../packets/card-messages.lua", "-r", file,
				"-T", "fields", "-E", "separator=|", "-e", "card.type", "-e", "card.sale", "-e", "card.amount")
			var problems bytes.Buffer
			cmd.Stderr = &problems
			if got, err := cmd.Output(); err != nil || string(got) != c.want {
				t.Errorf("got %q, want %q (%v)\n%s", got, c.want, err, problems.String())
			}
		})
	}
}

// onePacket is a recording of data on its way to the bank.
func onePacket(data []byte) []byte {
	tcp := binary.BigEndian.AppendUint16(nil, 40000)
	tcp = binary.BigEndian.AppendUint16(tcp, 5001)
	tcp = append(tcp, 0, 0, 0, 1, 0, 0, 0, 1, 5<<4, 0x18, 0xff, 0xff, 0, 0, 0, 0) // numbers, header size, PSH and ACK, window
	ip := binary.BigEndian.AppendUint16([]byte{0x45, 0}, uint16(20+len(tcp)+len(data)))
	ip = append(ip, 0, 0, 0, 0, 64, 6, 0, 0, 127, 0, 0, 1, 127, 0, 0, 1)
	packet := append(append(ip, tcp...), data...)

	file := binary.LittleEndian.AppendUint32(nil, 0xa1b2c3d4)
	file = binary.LittleEndian.AppendUint16(file, 2)
	file = binary.LittleEndian.AppendUint16(file, 4)
	for _, n := range []int{0, 0, 65535, 101, 0, 0, len(packet), len(packet)} { // 101 means the packet starts with its IP header
		file = binary.LittleEndian.AppendUint32(file, uint32(n))
	}
	return append(file, packet...)
}
