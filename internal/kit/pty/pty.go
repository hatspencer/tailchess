// Package pty allocates pseudo-terminals, with no dependency beyond golang.org/x/sys/unix:
// Open returns a master and a slave, SetSize tells the child its window size.
//
// # What this is for, and what it is not for
//
// An interactive shell that captures its children's output into a scrollable pane gives each
// child a stdout that is not a terminal. Nearly every command-line tool checks exactly that
// and turns its colour off, so the pane fills with grey text on a terminal perfectly capable
// of colour.
//
// The tool's *own* commands are better handled without a pseudo-terminal: the parent resolves
// the colour profile and the background against a real terminal and hands both down as
// environment variables. That is not a workaround for the lack of a pty; it is strictly better
// for a program you control, because the child is told the answers instead of having to
// negotiate for them. A program that believes it has a terminal will ask that terminal what
// its background is (OSC 11), and over a pty the thing being asked is the parent; if nobody
// answers, the child waits out its query timeout and then guesses.
//
// What environment variables cannot do is reach a tool that has never heard of yours: `git
// log`, `jq`, `ls`. For those the only signal that works is the one they actually check:
// whether fd 1 is a terminal. The convention variables (FORCE_COLOR, CLICOLOR_FORCE) help for
// some and are worth setting anyway as a fallback layer, but git is the counterexample that
// decides the question:
//
//	plain pipe:             plain
//	CLICOLOR_FORCE=1:       plain
//	git -c color.ui=always: coloured
//
// git honours its own configuration, not the BSD convention. A per-tool list of flags would
// have to grow forever and would still be wrong for the next tool; a terminal is correct for
// all of them at once.
//
// # The cost, and where it is paid
//
// A terminal invites the child to do terminal things (draw progress with carriage returns,
// move the cursor, erase a line), and any of that written into a pane would scribble over the
// frame. The reader must filter: keep SGR colour (and OSC 8 links) and discard every other
// control sequence, so the pane still receives clean lines.
//
// Two more things the caller must handle:
//
//   - Allocation can fail, because pseudo-terminals are a limited system resource. Treat that
//     as ordinary and fall back to a pipe: grey output is a far smaller problem than a shell
//     that cannot run a command.
//   - On Linux a read from the master returns EIO, not io.EOF, once the child has exited and
//     the last slave descriptor is closed. Map it to EOF.
//
// # Usage
//
//	master, slave, err := pty.Open()
//	if err != nil {
//		// fall back to a pipe
//	}
//	_ = pty.SetSize(slave, pty.Size{Rows: 24, Cols: width})
//	cmd.Stdout, cmd.Stderr = slave, slave
//	err = cmd.Start()
//	_ = slave.Close() // or reads on master never see the child's exit
//	// read master until EOF (or EIO)
//
// The creack/pty module does the same job; this is the zero-dependency option, about eighty
// lines of ioctl.
package pty

import "os"

// Open allocates a pseudo-terminal and returns both ends.
//
// The master is what the parent reads the child's output from. The slave is what the
// child gets as its stdout and stderr; the parent must close its own copy once the
// child has started, exactly as with the write end of a pipe, or reads on the master
// will never report the child's exit.
func Open() (master, slave *os.File, err error) {
	return open()
}

// Size is a terminal's dimensions.
type Size struct {
	Rows, Cols int
}

// SetSize sets the window size reported to the child.
//
// Worth doing rather than leaving the default: a fresh pseudo-terminal reports 0x0, and
// a tool that lays out for the terminal width either falls back to a built-in guess or
// pads to zero columns. Telling the child the pane's real width is what makes its own
// wrapping agree with the pane's.
func SetSize(f *os.File, size Size) error {
	return setSize(f, size)
}
