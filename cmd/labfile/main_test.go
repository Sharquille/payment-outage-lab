package main

import "testing"

// Every machine needs its own start-up file in the network folder, and making the
// files panics without it.
func TestEveryMachineHasItsFiles(t *testing.T) {
	t.Chdir("../..")
	var k keys
	k.DeskKey, k.DeskPublic = newKey("rsa")
	k.HostKey, k.HostPublic = newKey("ed25519")
	forDocker(t.TempDir(), k)
}
