package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
)

// SpinnerFrames is a braille spinner. It is one cell wide in every terminal,
// unlike the block and arrow sets, which are double-width in some fonts and make
// the line jitter as they animate.
var SpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// SpinnerPeriod is how long one frame lasts.
//
// Exported because it is the cadence every animated surface has to share: this progress
// line, a shell's status strip, a live table. Since the frame is chosen from elapsed
// time, a redraw interval that is not the frame interval does not slow the spin down, it
// makes it uneven: redrawing every 120 ms advances 1.2 frames per redraw, and redrawing
// once a second advances ten — which is not a spin at all, but a glyph changing to an
// unrelated one. Tick everything on this, so one redraw is exactly one frame everywhere.
const SpinnerPeriod = 100 * time.Millisecond

// Spinner picks a frame from an elapsed duration rather than from a counter the
// caller has to keep.
//
// Driving it off the clock is what lets several independent things animate in step:
// a live table redraws every row on one tick, and a frame counter per row would leave
// them visibly out of phase. It also means a dropped or coalesced tick
// skips a frame instead of stalling the animation.
func Spinner(elapsed time.Duration) string {
	return SpinnerFrames[int(elapsed/SpinnerPeriod)%len(SpinnerFrames)]
}

// Elapsed renders a duration the way a person reads a wait: seconds up to a
// minute, then minutes and seconds. Milliseconds are noise while you are waiting
// and are dropped.
func Elapsed(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// Progress is a live status line for a long operation. It occupies exactly ONE
// line, and only when there is a terminal to draw on.
//
// # Why not Bubble Tea
//
// The operations this wraps are ordinary line-oriented output: cloning a repo,
// compiling, probing a server. A Bubble Tea program takes over the whole screen,
// which means everything printed before it has to be reprinted inside it and
// everything after it starts on a cleared screen. A single line rewritten with a
// carriage return composes with the plain output above and below it, which is what
// a transcript you intend to paste into a ticket needs.
//
// Bubble Tea earns its place where rows genuinely update out of order and there is no
// useful line-by-line rendering, a table of parallel jobs for instance.
//
// # Resizing
//
// The line is not told about a window resize: it reads the width on every redraw and
// is cut one column short of it, so a narrower window gets a shorter line on the next
// frame. What it cannot do is repair a frame already drawn: a line that was full width
// before the window shrank has been rewrapped by the terminal onto two rows, and the
// carriage return only reaches the second. The cost is one stale row of spinner in the
// scrollback, which is why nothing here listens for SIGWINCH.
//
// # Why it degrades rather than disabling
//
// Piped into a file or into `less`, carriage returns and the erase-to-end-of-line
// sequence are recorded literally, and a spinner becomes thousands of lines of
// escape codes. Detecting that and falling back to one plain line at the start
// keeps the information in a form that survives redirection — which matters
// because the output of an update or an install is exactly what someone pastes when
// it fails.
type Progress struct {
	label string
	start time.Time
	live  bool
	// w is where the line goes: stdout for StartProgress, the caller's writer otherwise.
	w io.Writer

	mu      sync.Mutex
	stopped bool
	done    chan struct{}

	// lastLine is the most recent output line from the operation, shown after the
	// elapsed counter so the spinner says what is happening rather than only that
	// something is.
	lastLine string

	// frac is how far through the operation is, negative while unknown. shown is the bar's
	// displayed fill, which eases toward frac rather than jumping to it, and drawnAt is when
	// it was last moved.
	frac    float64
	shown   float64
	drawnAt time.Time
}

// StartProgress begins a progress line on stdout. Always arrange for Stop to be called,
// normally with defer.
func StartProgress(label string) *Progress { return StartProgressTo(os.Stdout, label) }

// StartProgressTo begins a progress line on w: the writer a command was handed, so the line
// follows the command's output wherever that goes. It only animates when w is this process's
// own stdout on a terminal; any other writer (a buffer, the shell's capture, a pipe) gets the
// one plain start line, and under --json nothing at all, because stdout then carries only
// the document.
func StartProgressTo(w io.Writer, label string) *Progress {
	p := &Progress{
		label: label,
		start: time.Now(),
		w:     w,
		// The same conditions the rest of the package uses to decide on colour: a
		// real terminal, not TERM=dumb, and NO_COLOR unset. Reusing ColorEnabled
		// keeps `--no-color` and NO_COLOR from having to be handled twice. Captured
		// output is excluded too: this line rewrites itself with a carriage return, and
		// a caller gathering the output does not own the cursor (captured.go).
		live: w == io.Writer(os.Stdout) && platform.IsTTY() && ColorEnabled() && !Captured() && !JSONMode(),
		done: make(chan struct{}),
		frac: -1,
	}

	if !p.live {
		// Captured, the line is dropped rather than printed: it is a substitute for a
		// spinner, not a finding, and on stdout it would land outside the buffer the caller
		// is collecting into and read as output of whatever ran next. Under --json it would
		// corrupt the document.
		if !p.quiet() {
			_, _ = fmt.Fprintf(w, "  %s %s...\n", StyleInfo.Render("·"), label)
		}
		return p
	}

	go p.animate()
	return p
}

func (p *Progress) animate() {
	// One redraw per spinner frame, or the reduced rate over SSH; see tick.go. With the
	// track drawing, four redraws per frame: still a whole number, so the spinner stays
	// even, and enough that the comet glides rather than steps.
	interval := TickInterval()
	if trackOn() {
		interval = SpinnerPeriod / 4
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-p.done:
			return
		case <-ticker.C:
			p.draw()
		}
	}
}

func (p *Progress) draw() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return
	}

	elapsed := time.Since(p.start)
	// The spinner pulses through the accent ramp rather than sitting on one colour, and
	// the label is dropped to plain text. Between them the eye lands on the moving glyph
	// instead of on the wording, which does not change for the length of the operation.
	line := fmt.Sprintf("  %s %s %s",
		Pulse(elapsed).Render(Spinner(elapsed)),
		p.label,
		StyleDim.Render("("+Elapsed(elapsed)+")"))

	if trackOn() {
		line += "  " + p.track(elapsed)
	}

	if p.lastLine != "" {
		line += "  " + StyleDim.Render(p.lastLine)
	}

	// \r back to column zero, draw, then erase to end of line so a shorter line does
	// not leave the tail of a longer one behind it.
	_, _ = fmt.Fprintf(p.w, "\r%s\x1b[K", truncateVisible(line, termWidthOr(120)))
}

// Line reports an output line from the operation.
//
// On a terminal it is folded into the progress line and replaced by the next one:
// a build's warnings are worth glancing at but not worth scrolling for. Without a
// terminal it is printed, because that is the only place it can go.
func (p *Progress) Line(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}

	if !p.live {
		if !p.quiet() {
			_, _ = fmt.Fprintf(p.w, "    %s\n", StyleDim.Render(text))
		}
		return
	}

	p.mu.Lock()
	p.lastLine = text
	p.mu.Unlock()
}

// Stop ends the progress line, clearing it so the caller's own result line takes
// its place. Safe to call more than once, which is what makes a deferred Stop plus
// an explicit one on the success path harmless.
func (p *Progress) Stop() {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	p.stopped = true
	p.mu.Unlock()

	close(p.done)

	if p.live {
		_, _ = fmt.Fprint(p.w, "\r\x1b[K")
	}
}

// quiet reports whether the plain fallback lines are dropped: always under --json, whose
// stdout must hold one document and nothing else whichever writer stands in for it, and on
// stdout while it is captured. Otherwise a writer the caller chose is always written to.
func (p *Progress) quiet() bool {
	if JSONMode() {
		return true
	}
	return p.w == io.Writer(os.Stdout) && Captured()
}

// trackOn reports whether the progress line carries its comet or bar. The track is an
// effect, so it follows the effects gate; with it off the line is what it always was.
func trackOn() bool { return FxEnabled() }

// track is the comet while the length of the work is unknown, and the smooth bar once
// SetFraction has said how far along it is. Called with the lock held.
func (p *Progress) track(elapsed time.Duration) string {
	if p.frac < 0 {
		return cometAt(TrackWidth, elapsed)
	}
	now := time.Now()
	if !p.drawnAt.IsZero() {
		k := float64(now.Sub(p.drawnAt)) / float64(120*time.Millisecond)
		p.shown += (p.frac - p.shown) * min(1, k)
	}
	p.drawnAt = now
	return barAt(p.shown, TrackWidth, elapsed)
}

// SetFraction reports how far through the operation is, done of total. The bar eases to
// it. Ignored off a terminal, where there is no bar.
func (p *Progress) SetFraction(done, total int) {
	if total <= 0 {
		return
	}
	p.mu.Lock()
	p.frac = clamp01(float64(done) / float64(total))
	p.mu.Unlock()
}

// waiter is the Waiting line on screen, if any.
var waiter atomic.Pointer[Progress]

// Waiting is a progress line for a network wait inside a command whose plain output must
// not gain a line. Unlike StartProgress it has no fallback: off an interactive terminal it
// draws nothing and prints nothing, so a transcript is the same with or without it.
//
// The first line any Printer writes ends it, and so do Errorf and Hint, so a caller cannot
// leave it drawing over its own output. Stop is still safe to defer.
func Waiting(label string) *Progress {
	p := &Progress{label: label, start: time.Now(), w: os.Stdout, done: make(chan struct{}), frac: -1}
	if !FxEnabled() {
		p.stopped = true
		return p
	}
	p.live = true
	if old := waiter.Swap(p); old != nil {
		old.Stop()
	}
	go p.animate()
	return p
}

// haltWaiter clears a Waiting line before anything else writes to the terminal.
func haltWaiter() {
	if p := waiter.Swap(nil); p != nil {
		p.Stop()
	}
}

func termWidthOr(fallback int) int {
	if w := platform.TermCols(); w > 0 {
		return w
	}
	return fallback
}

// truncateVisible shortens a styled line so it occupies fewer than width cells, counting
// cells rather than bytes or runes: escape sequences count for nothing and a wide rune for
// two. One cell short of the width on purpose, because a line that fills the last column
// leaves the cursor waiting to wrap, and the next carriage return then lands on the row
// below. A cut line ends with a reset, so it never leaves the terminal mid-colour.
func truncateVisible(s string, width int) string {
	if width <= 1 {
		return s
	}
	if ansi.StringWidth(s) < width {
		return s
	}
	return ansi.Truncate(s, width-1, "") + "\x1b[0m"
}
