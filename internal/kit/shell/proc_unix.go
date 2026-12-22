//go:build unix

package shell

import (
	"os/exec"
	"syscall"
	"time"
)

// setPgid puts a job in a process group of its own, so stopping it stops what it started.
func setPgid(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// killGroup asks the group to stop, then makes it.
func killGroup(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	go func() {
		timer := time.NewTimer(300 * time.Millisecond)
		defer timer.Stop()
		<-timer.C
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}()
}
