//go:build darwin || linux

package ui

import (
	"os"
	"sync"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// keyWatch puts the terminal's input into character mode for the length of an effect and
// returns the hand-back and a non-blocking "is a key waiting" check.
//
// Only ICANON and ECHO are cleared. Not term.MakeRaw: raw mode also clears OPOST, and with
// output processing off every "\n" an effect writes stops returning to column zero, so the
// frames would staircase across the screen. ISIG stays on, so Ctrl-C is still a signal and
// reaches the dispatcher's handler exactly as it does outside an effect.
//
// The key is polled, never read. It stays in the input queue, and restoring the mode with
// a plain set rather than a flushing one leaves it there for whatever reads next.
func keyWatch() (restore func(), pending func() bool) {
	none := func() bool { return false }
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return func() {}, none
	}
	old, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return func() {}, none
	}
	cbreak := *old
	cbreak.Lflag &^= unix.ICANON | unix.ECHO
	cbreak.Cc[unix.VMIN] = 1
	cbreak.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &cbreak); err != nil {
		return func() {}, none
	}
	var once sync.Once
	restore = func() {
		once.Do(func() { _ = unix.IoctlSetTermios(fd, ioctlSetTermios, old) })
	}
	pending = func() bool {
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, 0)
		return err == nil && n > 0 && fds[0].Revents&unix.POLLIN != 0
	}
	return restore, pending
}
