//go:build !unix

package shell

import (
	"os"
	"os/exec"
)

// The shell is built for Linux and macOS; this keeps the package building elsewhere, where a
// stopped job's children are not stopped with it.

func setPgid(*exec.Cmd) {}

func killGroup(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
