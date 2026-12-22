//go:build unix

package install

import (
	"os/exec"
	"syscall"
)

// detach puts the child in its own process group, so a Ctrl-C at the terminal reaches the
// surface and not the update it started.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// ownGroup puts the child in a process group of its own and makes ctx's cancellation send
// SIGINT to that whole group rather than to the leader alone.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
}

// killGroup kills every process left in the group pid leads. A group with no members left is
// ESRCH, which is the ordinary case and ignored.
func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }
