// Command labfile writes the two EVE-NG Pro labs: a small one with only the
// three payment machines, and the full network.
//
// The files contain every key in the lab, so git ignores them. Run it
// from the project folder, after labcert.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/xml"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"
)

const version = "0.4.0" // tag of the Docker images, and part of the lab's name

type machine struct {
	name      string
	image     string // Docker image; empty for a Cisco router
	memory    int    // MB
	left, top int
	links     []string // networks, in port order
}

var small = []machine{
	{"pos-1", "pos", 64, 150, 200, []string{"shared"}},
	{"gateway-1", "gateway", 64, 450, 200, []string{"shared"}},
	{"bank-1", "bank", 64, 750, 200, []string{"shared"}},
}

var full = []machine{
	{"pos-1", "pos", 64, 100, 120, []string{"checkout"}},
	{"guest-1", "guest", 64, 100, 420, []string{"guest"}},
	{"store-edge", "", 4096, 320, 270, []string{"checkout", "guest", "store-a", "store-b"}},
	{"isp-a", "isp", 256, 560, 120, []string{"store-a", "pay-a"}},
	{"isp-b", "isp", 256, 560, 420, []string{"store-b", "pay-b"}},
	{"pay-edge", "", 4096, 800, 270, []string{"pay-a", "pay-b", "gateway", "bank"}},
	{"gateway-1", "gateway", 64, 1040, 120, []string{"gateway"}},
	{"bank-1", "bank", 64, 1040, 420, []string{"bank"}},
}

func main() {
	out := flag.String("out", "eve", "folder to write to")
	flag.Parse()
	log.SetFlags(0)
	check(os.MkdirAll(*out, 0o755))
	// EVE-NG ignores an import whose name it already has, so the version is in
	// the name. It can't open a lab with dots in its name.
	suffix := strings.ReplaceAll(version, ".", "-")
	write(*out, "payment-lab-small-"+suffix, small, true)
	write(*out, "payment-lab-"+suffix, full, false)
}

// write saves name.zip, which EVE-NG's import page accepts.
func write(dir, name string, machines []machine, isSmall bool) {
	settings := struct {
		Small                                             bool
		CA, Cert, Key, GatewayKeys, Checkout, Cards, Bank string
	}{
		isSmall, read("certs/ca.pem"), read("certs/gateway.pem"), read("certs/gateway-key.pem"),
		read("certs/gateway.json"), read("certs/STORE001.json"), read("certs/cards.json"), read("certs/bank.json"),
	}

	var nodes, networks, configs strings.Builder
	ids := map[string]int{}
	for i, m := range machines {
		id := i + 1
		file := "network/" + m.name + ".sh"
		if m.image == "" {
			file = "network/" + m.name + ".cfg"
		}
		var config bytes.Buffer
		check(template.Must(template.ParseFiles(file)).Execute(&config, settings))
		fmt.Fprintf(&configs, "      <config id=\"%d\">%s</config>\n", id, base64.StdEncoding.EncodeToString(config.Bytes()))

		port := "eth%d"
		first := 0
		if m.image != "" {
			fmt.Fprintf(&nodes, `      <node id="%d" name="%s" type="docker" template="docker" image="payment-lab-%s:%s" ethernet="%d" ram="%d" cpu="1" console="telnet" e0dhcp="0" dock_ipv6="0" delay="0" sat="-1" icon="Misc-2D-Docker-S.svg" width="0" config="1" left="%d" top="%d">`+"\n",
				id, m.name, m.image, version, len(m.links), m.memory, m.left, m.top)
		} else {
			port, first = "Gi%d", 1
			fmt.Fprintf(&nodes, `      <node id="%d" name="%s" type="qemu" template="csr1000vng" image="csr1000vng-universalk9.17.03.05-serial" console="telnet" cpu="1" cpulimit="1" ram="%d" ethernet="%d" uuid="%s" firstmac="50:00:00:%02x:00:00" qemu_options="-machine type=pc-1.0,accel=kvm -cpu Nehalem -serial mon:stdio -nographic -no-user-config -nodefaults -rtc base=utc" qemu_version="5.2.0" qemu_arch="x86_64" qemu_nic="vmxnet3" eth_format="Gi{1}" delay="0" sat="-1" icon="Router_FW.png" width="0" config="1" left="%d" top="%d">`+"\n",
				id, m.name, m.memory, len(m.links), uuid(), id, m.left, m.top)
		}
		for n, link := range m.links {
			if ids[link] == 0 {
				ids[link] = len(ids) + 1
				// EVE-NG draws a hidden network with two machines as a plain line.
				visible := 0
				if isSmall {
					visible = 1
				}
				fmt.Fprintf(&networks, `      <network id="%d" type="bridge" name="%s" left="450" top="400" visibility="%d" icon="lan.png"/>`+"\n", ids[link], link, visible)
			}
			fmt.Fprintf(&nodes, `        <interface id="%d" name="%s" type="ethernet" network_id="%d"/>`+"\n", n, fmt.Sprintf(port, n+first), ids[link])
		}
		nodes.WriteString("      </node>\n")
	}

	lab := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<lab name="%s" id="%s" version="1" scripttimeout="600" lock="0">
  <topology>
    <nodes>
%s    </nodes>
    <networks>
%s    </networks>
  </topology>
  <objects>
    <configs>
%s    </configs>
  </objects>
</lab>
`, name, uuid(), nodes.String(), networks.String(), configs.String())
	check(xml.Unmarshal([]byte(lab), new(struct{})))

	path := filepath.Join(dir, name+".zip")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	check(err)
	z := zip.NewWriter(f)
	entry, err := z.CreateHeader(&zip.FileHeader{Name: name + ".unl", Method: zip.Deflate, Modified: time.Now()})
	check(err)
	_, err = entry.Write([]byte(lab))
	check(err)
	check(z.Close())
	check(f.Close())
	fmt.Println("wrote", path)
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func read(file string) string {
	b, err := os.ReadFile(file)
	check(err)
	return strings.TrimSpace(string(b))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
