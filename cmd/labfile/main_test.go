package main

import (
	"os"
	"strings"
	"testing"
)

// Every machine needs its own start-up file in the network folder, and making the
// files panics without it.
func TestEveryMachineHasItsFiles(t *testing.T) {
	t.Chdir("../..")
	var k keys
	k.DeskKey, k.DeskPublic = newKey("rsa")
	k.HostKey, k.HostPublic = newKey("ed25519")
	forDocker(t.TempDir(), k)
}

// The EVE-NG steps name the files and images that this version makes.
func TestTheStepsNameThisVersion(t *testing.T) {
	steps, err := os.ReadFile("../../docs/eve-ng.md")
	if err != nil {
		t.Fatal(err)
	}
	dashed := strings.ReplaceAll(version, ".", "-")
	for _, name := range []string{
		"eve/payment-lab-" + dashed + ".zip",
		"eve/payment-lab-small-" + dashed + ".zip",
		"payment-lab-$app:" + version,
		"payment-lab-desk:" + version,
	} {
		if !strings.Contains(string(steps), name) {
			t.Errorf("docs/eve-ng.md doesn't name %s", name)
		}
	}
}
