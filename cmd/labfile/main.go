// Command labfile writes the two EVE-NG Pro labs: the full network, and a small
// one where the support desk runs every program by itself. With -docker it
// writes what each machine of scripts/docker.sh has to run instead.
//
// The full lab holds the keys to its own machines, so git ignores it. Every run
// makes new ones. Run it from the project folder.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/xml"
	"flag"
	"fmt"
	"html"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
	"time"
)

const version = "0.7.1" // tag of the Docker images, and part of the lab's name

type machine struct {
	name    string
	image   string // Docker image; empty for a Cisco router
	icon    icon
	memory  int      // MB
	x, y    int      // centre of the picture on the map
	links   []string // networks, in port order
	address string   // shown on the map
}

// icon is one of EVE-NG's own flat drawings, and the size to draw it.
type icon struct {
	file          string
	width, height int
}

var (
	computer = icon{"PC-2D-Desktop-Generic-S.svg", 65, 52}
	support  = icon{"PC-2D-Desktop-Linux-S.svg", 65, 52}
	laptop   = icon{"PC-2D-Laptop-Generic-S.svg", 70, 49}
	router   = icon{"Router-2D-FW-S.svg", 52, 52}
	internet = icon{"Generic_Cloud.svg", 84, 51}
	server   = icon{"Server-2D-Generic-S.svg", 34, 52}
	secure   = icon{"Server-2D-SEC-S.svg", 34, 52}
	switches = icon{"Switch-2D-L3-Generic-S.svg", 52, 52}
	joint    = icon{"Switch-2D-L2-Generic-S.svg", 38, 38}
)

// corner is where EVE-NG must put the top left of a picture to centre it on x
// and y. It centres the picture over the name, so a long name moves it.
func (i icon) corner(name string, x, y int) (left, top int) {
	return x - max(i.width, 11*len(name)/2)/2, y - i.height/2
}

// lines is the network that only the support desk uses.
const lines = "desk"

var small = []machine{
	{"desk", "desk", support, 2048, 230, 230, []string{lines}, ""},
}

var full = []machine{
	{"checkout", "pos", computer, 64, 95, 150, []string{"checkout", lines}, "10.50.10.10"},
	{"guest-wifi", "guest", laptop, 64, 95, 390, []string{"guest", lines}, "10.50.30.10"},
	{"store-edge", "", router, 4096, 275, 270, []string{"checkout", "guest", "store-a", "store-b", lines}, "10.50.10.1"},
	{"provider-a", "isp", internet, 256, 465, 150, []string{"store-a", "pay-a", lines}, "main line"},
	{"provider-b", "isp", internet, 256, 465, 390, []string{"store-b", "pay-b", lines}, "backup line"},
	{"pay-edge", "", router, 4096, 750, 270, []string{"pay-a", "pay-b", "gateway", "cards", lines}, "firewall"},
	{"payment-processor", "gateway", secure, 64, 655, 150, []string{"gateway", lines}, "10.70.1.10"},
	{"settings-server", "settings", server, 64, 860, 150, []string{"gateway", lines}, "10.70.1.20"},
	{"switch", "switch", switches, 64, 1145, 270, []string{"cards", lines}, "10.70.2.20"},
	{"bank", "bank", server, 64, 1145, 150, []string{"cards", lines}, "10.70.2.10"},
	{"harbour-bank", "bank", server, 64, 1145, 390, []string{"cards", lines}, "10.70.2.30"},
	{"desk", "desk", support, 2048, 465, 575, []string{lines}, "start here"},
}

// Networks with more than two machines, and where to draw them. The desk's own
// network stays hidden: its cables would cross the whole map.
var shared = map[string]struct{ x, y, hidden int }{
	"gateway": {750, 150, 0},
	"cards":   {1000, 270, 0},
	lines:     {465, 760, 1},
}

// zones are the coloured areas on the full map.
var zones = []struct {
	title, note              string
	left, top, width, height int
	colour                   string // red, green and blue
}{
	{"The shop", "10.50.10.0/24 and guest Wi-Fi 10.50.30.0/24", 20, 40, 330, 430, "22, 163, 74"},
	{"The internet", "", 365, 40, 200, 430, "100, 116, 139"},
	{"The payment processor", "10.70.1.0/24", 580, 40, 340, 430, "217, 119, 6"},
	{"The banks and the switch", "10.70.2.0/24", 935, 40, 280, 430, "124, 58, 237"},
	{"Your desk", "Click desk to begin.", 365, 490, 555, 160, "37, 99, 235"},
}

// notes sit beside the desk.
var notes = []string{
	"It has a cable to every machine, on its own network 10.99.0.0/24.",
	"Those cables are hidden. The lab's list of networks can show them.",
}

// keys let the desk work on the other machines.
type keys struct{ DeskKey, DeskPublic, HostKey, HostPublic string }

// DeskLines is the desk's key in short lines, for a Cisco router.
func (k keys) DeskLines() (list []string) {
	for part := range slices.Chunk([]byte(k.DeskPublic), 72) {
		list = append(list, string(part))
	}
	return list
}

func main() {
	out := flag.String("out", "eve", "folder to write to")
	docker := flag.String("docker", "", "write the machines' files for Docker to this folder, and list their images and networks")
	flag.Parse()
	log.SetFlags(0)
	var k keys
	k.DeskKey, k.DeskPublic = newKey("rsa")
	k.HostKey, k.HostPublic = newKey("ed25519")
	if *docker != "" {
		forDocker(*docker, k)
		return
	}
	check(os.MkdirAll(*out, 0o755))
	// EVE-NG ignores an import whose name it already has, so the version is in
	// the name. It can't open a lab with dots in its name.
	suffix := strings.ReplaceAll(version, ".", "-")
	write(*out, "payment-lab-small-"+suffix, small, keys{})
	write(*out, "payment-lab-"+suffix, full, k)
}

// forDocker writes name.sh for each machine. The file called machines has a line
// for each: its name, its image, its memory in MB, and its networks in port order.
func forDocker(dir string, k keys) {
	check(os.MkdirAll(dir, 0o700)) // the files hold keys
	var list strings.Builder
	for _, m := range full {
		image, memory := m.image, m.memory
		if image == "" {
			image, memory = "router", 256 // Linux needs much less than Cisco
		}
		check(os.WriteFile(filepath.Join(dir, m.name+".sh"), config("network/"+m.name+".sh", k), 0o600))
		fmt.Fprintln(&list, m.name, image, memory, strings.Join(m.links, " "))
	}
	check(os.WriteFile(filepath.Join(dir, "machines"), []byte(list.String()), 0o600))
}

// config fills in the keys in a machine's file.
func config(file string, k keys) []byte {
	var out bytes.Buffer
	check(template.Must(template.ParseFiles(file, "network/ssh.inc", "network/router.inc")).Execute(&out, k))
	return out.Bytes()
}

func newKey(kind string) (private, public string) {
	dir, err := os.MkdirTemp("", "labfile")
	check(err)
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", kind, "-N", "", "-C", "", "-f", file).CombinedOutput(); err != nil {
		log.Fatalf("ssh-keygen: %v: %s", err, out)
	}
	return read(file), read(file + ".pub")
}

// write saves name.zip, which EVE-NG's import page accepts.
func write(dir, name string, machines []machine, k keys) {
	var nodes, networks, configs strings.Builder
	ids := map[string]int{}
	for i, m := range machines {
		id := i + 1
		file := "network/" + m.name + ".sh"
		if m.image == "" {
			file = "network/" + m.name + ".cfg"
		}
		fmt.Fprintf(&configs, "      <config id=\"%d\">%s</config>\n", id, base64.StdEncoding.EncodeToString(config(file, k)))

		left, top := m.icon.corner(m.name, m.x, m.y)
		port := "eth%d"
		first := 0
		if m.image != "" {
			image, console := "payment-lab-"+m.image+":"+version, "telnet"
			if m.image == "desk" {
				console = "rdp"
			}
			fmt.Fprintf(&nodes, `      <node id="%d" name="%s" type="docker" template="docker" image="%s" ethernet="%d" ram="%d" cpu="1" console="%s" e0dhcp="0" dock_ipv6="0" delay="0" sat="-1" icon="%s" width="%d" config="1" left="%d" top="%d">`+"\n",
				id, m.name, image, len(m.links), m.memory, console, m.icon.file, m.icon.width, left, top)
		} else {
			port, first = "Gi%d", 1
			fmt.Fprintf(&nodes, `      <node id="%d" name="%s" type="qemu" template="csr1000vng" image="csr1000vng-universalk9.17.03.05-serial" console="telnet" cpu="1" cpulimit="1" ram="%d" ethernet="%d" uuid="%s" firstmac="50:00:00:%02x:00:00" qemu_options="-machine type=pc-1.0,accel=kvm -cpu Nehalem -serial mon:stdio -nographic -no-user-config -nodefaults -rtc base=utc" qemu_version="5.2.0" qemu_arch="x86_64" qemu_nic="vmxnet3" eth_format="Gi{1}" delay="0" sat="-1" icon="%s" width="%d" config="1" left="%d" top="%d">`+"\n",
				id, m.name, m.memory, len(m.links), uuid(), id, m.icon.file, m.icon.width, left, top)
		}
		for n, link := range m.links {
			if ids[link] == 0 {
				ids[link] = len(ids) + 1
				// EVE-NG draws a hidden network with two machines as a plain line.
				place, visible := shared[link], 0
				if place.x > 0 {
					visible = 1
				}
				left, top := joint.corner(link, place.x, place.y)
				fmt.Fprintf(&networks, `      <network id="%d" type="bridge" name="%s" left="%d" top="%d" visibility="%d" hideme="%d" icon="%s" width="%d"/>`+"\n",
					ids[link], link, left*visible, top*visible, visible, place.hidden, joint.file, joint.width)
			}
			label := "0.15" // how far along the cable the port's name sits
			if link == "cards" && m.image != "" {
				label = "0.38" // clear of the address below the machine
			}
			fmt.Fprintf(&nodes, `        <interface id="%d" name="%s" type="ethernet" network_id="%d" vid="1" color="#334155" style="Solid" linkstyle="Straight" labelpos="0.5" stub="0" width="1" curviness="10" beziercurviness="150" round="0" midpoint="0.5" srcpos="%s" dstpos="0.85"/>`+"\n",
				n, fmt.Sprintf(port, n+first), ids[link], label)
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
    <textobjects>
%s    </textobjects>
    <configs>
%s    </configs>
  </objects>
</lab>
`, name, uuid(), nodes.String(), networks.String(), drawings(machines), configs.String())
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

// drawings are the coloured areas and the labels, as EVE-NG Pro saves them.
func drawings(machines []machine) string {
	const grey = "#475569"
	var out strings.Builder
	id := 0
	add := func(kind, name, body string) {
		fmt.Fprintf(&out, "      <textobject id=\"%d\" name=\"%s\" type=\"%s\"><data>%s</data></textobject>\n",
			id, html.EscapeString(name), kind, base64.StdEncoding.EncodeToString([]byte(body)))
	}
	text := func(words, colour, place string, top, size, weight int) {
		id++
		add("text", words, fmt.Sprintf(`<div id="customText%[1]d" class="customText customShape context-menu ck ck-content resizable-content" data-jtk-managed="customText%[1]d" style="z-index:1000; cursor:move; display:inline; %[2]s height:auto; visibility:visible; position:absolute; top:%[3]dpx; font-weight:%[4]d; font-size:%[5]dpx; line-height:1.2; color:%[6]s;"><p>%[7]s</p></div>`,
			id, place, top, weight, size, colour, html.EscapeString(words)))
	}
	from := func(left int) string { return fmt.Sprintf("width:auto; left:%dpx;", left) }
	centred := func(x int) string { return fmt.Sprintf("width:120px; text-align:center; left:%dpx;", x-60) }
	if len(machines) < 2 {
		return ""
	}
	for _, z := range zones {
		id++
		add("square", z.title, fmt.Sprintf(`<div id="customShape%[1]d" class="customShape context-menu resizable-content" data-jtk-managed="customShape%[1]d" style="display:inline; z-index:998; width:%[2]dpx; height:%[3]dpx; visibility:visible; position:absolute; left:%[4]dpx; top:%[5]dpx;"><svg width="%[2]dpx" height="%[3]dpx"><rect x="2" y="2" width="%[6]dpx" height="%[7]dpx" rx="14" ry="14" fill="rgba(%[8]s, 0.08)" stroke="rgba(%[8]s, 0.7)" stroke-width="1.5"></rect></svg></div>`,
			id, z.width, z.height, z.left, z.top, z.width-4, z.height-4, z.colour))
		text(z.title, "rgb("+z.colour+")", from(z.left+14), z.top+6, 17, 700)
		if z.note != "" {
			text(z.note, grey, from(z.left+14), z.top+30, 12, 400)
		}
	}
	for _, m := range machines {
		text(m.address, grey, centred(m.x), m.y+m.icon.height/2+21, 12, 400) // under the name
	}
	for i, note := range notes {
		text(note, grey, from(530), 560+18*i, 12, 400)
	}
	return out.String()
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
