package ui

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"strings"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
)

// Painting the terminal.
//
// A theme that owns its background has to put that background somewhere, and there are only
// two ways to do it.
//
// The first is to set a background on every style and pad every line to the terminal width.
// That was rejected: it multiplies the escape sequences in every line of every transcript,
// it leaves a ragged edge wherever a line is measured wrong, it cannot reach the blank space
// below the last line, and it makes a copied transcript carry colour into wherever it was
// pasted.
//
// The second is OSC 11, which sets the terminal's own default background, and OSC 10 for the
// default foreground. Everything printed afterwards sits on the theme without carrying a
// single extra byte, the region below the output is painted too, `less -R` and a redirected
// file stay clean, and turning the theme off is one more escape sequence rather than a
// re-render. That is what this file does.
//
// The cost is that it changes the terminal rather than the output, so two rules follow and
// neither is optional: it must never run when the output is not a terminal we own, and it
// must always be undone before the process exits.
//
// Inside a Bubble Tea program the program owns the terminal, and a sequence written to
// stderr behind its renderer's back can land in the middle of a frame. There the theme
// travels in the View instead (ThemeColors fills View.BackgroundColor and ForegroundColor):
// the renderer sets them, puts them back after an Exec or a suspend, and resets them on exit.
// A program that does so calls SetViewPaints(true) for as long as it runs, which turns
// PaintTerminal into a no-op so a theme change made inside it cannot write OSC 11 directly.

// EnvNoBg disables painting the terminal while leaving the theme's colours alone.
//
// Separate from NO_COLOR, and separate from the remembered switch, because it answers a
// different complaint: "my terminal already has the background I want, give me the theme's
// text colours on top of it". Most often that is a terminal that ignores OSC 11 — Apple's
// Terminal.app is the common one — where painting silently does nothing and the theme's
// text colours are then the only half that arrives.
// EnvNoBg is declared in env.go, derived from the tool's prefix.

// bgPref is the remembered choice: a preference that keeps a theme's palette without
// letting it repaint the terminal.
var bgPref = true

// viewPaints is set while a full-screen program carries the theme in its View.
var viewPaints atomic.Bool

// SetViewPaints records whether a running Bubble Tea program paints the terminal through its
// View (ThemeColors). While it is on PaintTerminal writes nothing; the program's renderer
// owns the background.
func SetViewPaints(on bool) { viewPaints.Store(on) }

// painted records whether this process has changed the terminal, so ResetTerminal is a
// no-op when there is nothing to undo and cannot emit a reset into a pipe. Atomic because
// the hand-back runs from a signal handler's goroutine as well as from main.
var painted atomic.Bool

// bgOut is where the sequences go, indirected so a test can read them.
//
// stderr, not stdout. stdout is the command's document — the thing a caller pipes into jq or
// reads as a report — and an escape sequence in it corrupts that even though it produces no
// visible characters. stderr is where every other piece of decoration already goes.
var bgOut io.Writer = os.Stderr

// SetPaintBackground records whether a full theme may repaint the terminal.
func SetPaintBackground(on bool) { bgPref = on }

// bgEnabled reports whether painting is allowed right now.
//
// Colour being enabled is the load-bearing condition: it already accounts for NO_COLOR,
// TERM=dumb, --no-color and a non-terminal stdout, and painting the terminal is exactly as
// wrong in all four cases as emitting a colour escape would be. The stream the sequences are
// written to (stderr) must be a terminal as well: `tchess x 2>log` keeps stdout a terminal,
// and the escapes would otherwise end up in the log. A captured child of the tool's
// own shell is excluded separately: its stdout is a pipe the session reads and re-renders, so
// an OSC there would either be stripped as noise or, worse, forwarded and applied twice.
func bgEnabled() bool {
	if !colorEnabled.Load() || !bgPref {
		return false
	}
	if os.Getenv(EnvNoBg) != "" {
		return false
	}
	// The parent forces colour for its children and tells them so; only the parent owns the
	// terminal, so only the parent paints.
	if os.Getenv(EnvColorProfile) != "" {
		return false
	}
	return platform.IsTTY() && platform.IsStderrTTY()
}

// ThemeColors is the background and foreground the active theme paints, for a Bubble Tea
// program's View.BackgroundColor and ForegroundColor. ok is false, and both colours nil,
// whenever PaintTerminal would not paint: a theme that follows the terminal, colour off,
// stderr or stdout not a terminal, the preference or <PREFIX>_NO_BG off, a child of the shell.
// fg may be nil with ok true when the theme names no text colour.
func ThemeColors() (bg, fg color.Color, ok bool) {
	if !bgEnabled() || !active.Full() {
		return nil, nil, false
	}
	b := Hex(active.Bg)
	if b == "" {
		return nil, nil, false
	}
	bg = lipgloss.Color(b)
	if f := Hex(active.Fg); f != "" {
		fg = lipgloss.Color(f)
	}
	return bg, fg, true
}

// PaintTerminal applies the active theme's background and foreground to the terminal.
//
// Called by SetTheme, so every path that changes the theme repaints: the dispatcher at
// startup and a theme change inside an interactive session. A theme that follows the terminal resets instead of painting, which is
// what makes switching from a full theme back to `default` restore what was there before.
//
// A no-op while a program paints through its View (SetViewPaints).
func PaintTerminal() {
	if !bgEnabled() || viewPaints.Load() {
		return
	}
	if !active.Full() {
		ResetTerminal()
		return
	}
	bg, fg := Hex(active.Bg), Hex(active.Fg)
	if bg == "" {
		return
	}
	// x/ansi's builders terminate with BEL rather than ST (ESC backslash): both are valid,
	// every terminal that supports these sequences at all accepts BEL, and a few older ones
	// mishandle ST and print the backslash.
	var b strings.Builder
	b.WriteString(ansi.SetBackgroundColor(bg))
	if fg != "" {
		b.WriteString(ansi.SetForegroundColor(fg))
	}
	_, _ = fmt.Fprint(bgOut, b.String())
	painted.Store(true)
}

// ResetTerminal puts the terminal's own background and foreground back.
//
// This is the single hand-back hook for the whole package: it shows a cursor an effect hid,
// restores the input mode an effect changed, and undoes OSC 11/10 painting. Idempotent, and
// a no-op if nothing needs undoing, so the dispatcher defers it unconditionally, calls it on
// its signal path (a deferred call does not run when a signal ends the process), and
// RestoreOnPanic calls it on a panic. It has to run on every exit path: a process that dies
// having repainted the terminal leaves the shell prompt in the theme's colours, which looks
// like the theme leaked rather than like a crash, and nothing the person types afterwards
// will put it back.
func ResetTerminal() {
	// An effect on screen is handed back first: the cursor it hid and the input mode it
	// changed. A no-op between effects, so this still emits nothing into a pipe.
	restoreFx()
	if liveCursorHidden.Swap(false) {
		_, _ = fmt.Fprint(os.Stdout, "\x1b[?25h")
	}
	if !painted.Swap(false) {
		return
	}
	// OSC 111 and 110 reset the background and the foreground to the terminal's configured
	// values, rather than to a colour we would have to have remembered. Guessing white or
	// black here would be worse than not resetting at all.
	_, _ = fmt.Fprint(bgOut, ansi.ResetBackgroundColor+ansi.ResetForegroundColor)
}
