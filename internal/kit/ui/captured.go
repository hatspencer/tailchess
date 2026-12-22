package ui

import (
	"os"
	"sync/atomic"
)

// Captured output.
//
// A command's output normally goes to the terminal, and the animated surfaces here write
// directly to stdout with cursor movement because that is the only way to redraw a block in
// place. When a caller runs a command in this process to collect its output (to record it,
// to re-render it, to put it in a report), those writes bypass the collection and land on the
// real terminal, out of order with everything around them and mixed into a transcript that is
// supposed to be one command's.
//
// This is the in-process twin of EnvShell=1, which solves exactly the same problem for a
// command run as a child of the tool's own interactive shell. Same rule, second mechanism: an
// environment variable cannot be set for a function call in the same process, and a boolean
// cannot be set for a child process.
//
// It suppresses the redraws and leaves everything else alone: a captured run still prints its
// findings, still colours them, and still writes its final still frame. What it does not do is
// move the cursor, because the cursor does not belong to it.
var captured atomic.Bool

// SetCaptured marks output as being collected by a caller in this process. Callers must
// restore it, so a command that runs another does not leave the flag set for the rest of the
// process.
func SetCaptured(on bool) { captured.Store(on) }

// Captured reports whether output is being collected in this process.
func Captured() bool { return captured.Load() }

// InShellPane reports whether this process is a child of the tool's own interactive shell,
// writing into a pane the shell captures and re-renders. Such a pane is a line buffer: it
// keeps colour and strips cursor movement, because "go back up and overwrite" cannot be
// honoured by something that appends lines. An animation that reached it would not look
// broken — it would land as one complete copy of the artwork per frame, scrolling the pane —
// so every animated surface here draws its still frame instead.
func InShellPane() bool { return os.Getenv(EnvShell) == "1" }
