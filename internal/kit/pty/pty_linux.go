//go:build linux

package pty

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// open implements the Linux pseudo-terminal allocation sequence.
//
// Opening /dev/ptmx yields a new master; the matching slave is /dev/pts/N where N comes
// from TIOCGPTN. TIOCSPTLCK unlocks it — a freshly allocated slave is locked, and opening
// it before unlocking fails with EIO, which is a confusing way to discover that the order
// matters.
//
// O_NOCTTY is set on both ends because the caller (typically a Bubble Tea program) already
// owns a terminal, or deliberately has none. Without it, opening a terminal device in a
// process that has no controlling terminal would acquire one, and signals meant for the
// child's terminal could then be delivered here instead.
func open() (master, slave *os.File, err error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open /dev/ptmx: %w", err)
	}

	// Nothing after this point may leak the master on an error path.
	defer func() {
		if err != nil {
			_ = m.Close()
		}
	}()

	n, err := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	if err != nil {
		return nil, nil, fmt.Errorf("TIOCGPTN: %w", err)
	}

	if err := unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		return nil, nil, fmt.Errorf("unlockpt: %w", err)
	}

	name := fmt.Sprintf("/dev/pts/%d", n)
	s, err := os.OpenFile(name, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", name, err)
	}

	return m, s, nil
}

func setSize(f *os.File, size Size) error {
	return unix.IoctlSetWinsize(int(f.Fd()), unix.TIOCSWINSZ, &unix.Winsize{
		Row: uint16(size.Rows),
		Col: uint16(size.Cols),
	})
}
