// Package window opens a terminal window on a Mac.
package window

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// Terminal opens a window that runs a script. The window can only be given a
// file, so that is what it gets, and the file deletes itself.
func Terminal(script string) error {
	file, err := os.CreateTemp("", "payment-lab-*.command")
	if err != nil {
		return err
	}
	_, err = file.WriteString("#!/bin/sh\nrm -f \"$0\"\nclear\n" + script + "\n")
	if err = errors.Join(err, file.Chmod(0o700), file.Close()); err == nil {
		err = exec.Command("open", "-a", "Terminal", file.Name()).Run()
	}
	if err != nil {
		os.Remove(file.Name())
		return fmt.Errorf("no terminal opened: %w", err)
	}
	return nil
}
