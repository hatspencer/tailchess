//go:build darwin

package pty

import (
	"bytes"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// open implements the Darwin pseudo-terminal allocation sequence.
//
// macOS also has /dev/ptmx, but the rest differs from Linux: rather than deriving the
// slave's name from a number, the kernel is asked for the name directly, and the grant
// and unlock steps are separate ioctls instead of a single TIOCSPTLCK.
//
//	TIOCPTYGRANT  grantpt  — set the slave's ownership and permissions for this user
//	TIOCPTYUNLK   unlockpt — allow the slave to be opened
//	TIOCPTYGNAME  ptsname  — write the slave's path into a 128-byte buffer
//
// Skipping the grant is the interesting failure, because it does not look like one: the
// slave still opens, but owned by the wrong user, and the child then cannot write to its
// own stdout.
func open() (master, slave *os.File, err error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open /dev/ptmx: %w", err)
	}

	defer func() {
		if err != nil {
			_ = m.Close()
		}
	}()

	if err := unix.IoctlSetInt(int(m.Fd()), unix.TIOCPTYGRANT, 0); err != nil {
		return nil, nil, fmt.Errorf("grantpt: %w", err)
	}
	if err := unix.IoctlSetInt(int(m.Fd()), unix.TIOCPTYUNLK, 0); err != nil {
		return nil, nil, fmt.Errorf("unlockpt: %w", err)
	}

	name, err := ptsname(m)
	if err != nil {
		return nil, nil, err
	}

	s, err := os.OpenFile(name, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", name, err)
	}

	return m, s, nil
}

// ptsname asks the kernel for the slave device's path.
//
// A raw ioctl because x/sys/unix has no typed helper for one that writes a string into a
// caller-supplied buffer. The buffer is 128 bytes because that is the size TIOCPTYGNAME
// is specified against; the kernel writes a NUL-terminated path into it.
func ptsname(f *os.File) (string, error) {
	var buf [128]byte

	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		f.Fd(),
		uintptr(unix.TIOCPTYGNAME),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if errno != 0 {
		return "", fmt.Errorf("ptsname: %w", errno)
	}

	if i := bytes.IndexByte(buf[:], 0); i >= 0 {
		return string(buf[:i]), nil
	}
	return string(buf[:]), nil
}

func setSize(f *os.File, size Size) error {
	return unix.IoctlSetWinsize(int(f.Fd()), unix.TIOCSWINSZ, &unix.Winsize{
		Row: uint16(size.Rows),
		Col: uint16(size.Cols),
	})
}
