//go:build !unix

package install

import (
	"os"
	"os/exec"
)

// detach is a no-op where there are no process groups to put the child in.
func detach(*exec.Cmd) {}

// ownGroup interrupts the child alone where there are no process groups.
func ownGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
}

// killGroup has no group to kill here.
func killGroup(int) {}
