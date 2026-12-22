package ui

import (
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
)

// The effects layer.
//
// anim.go animates the chrome: the wordmark, the rules, the spinner's colour. This file is
// what a command reaches for at the moment something happens: a verdict lands, a table
// arrives, a long job finishes. Every effect here is built on the same three things the rest of
// the package uses, the accent ramp, the theme's status colours and the elapsed-time clock,
// so a run looks like one piece rather than like two animation systems sharing a terminal.
//
// The rules from anim.go hold, plus four of its own:
//
//  1. The settled frame is the plain output, byte for byte. An effect is handed the lines
//     the command would have printed and prints exactly those when it cannot animate, and
//     draws them as its last frame when it can. Off a terminal, under --json, NO_COLOR,
//     TERM=dumb, CI, <PREFIX>_NO_ANIM, <PREFIX>_NO_FX or the animate preference off,
//     nothing in this file emits a single extra byte.
//
//  2. Effects run after the work, never instead of it, and they share one budget per
//     process: fxBudget. A command that earns a cascade and a celebration gets both inside
//     the budget, not one after the other on top of it. Whatever is left when an effect asks
//     is what it gets, and below fxMinGrant it does not start at all.
//
//  3. Any key ends the current effect on its settled frame and turns the rest off for the
//     process. The key is not consumed: it stays in the terminal's input queue for whatever
//     reads next, so typing ahead of a finishing command never loses a character.
//
//  4. The terminal is always handed back. The cursor is hidden only for the length of an
//     effect, and both it and the input mode are restored by a deferred end, by
//     ResetTerminal on the dispatcher's forced-quit path, by a panic unwinding
//     (RestoreOnPanic), and by the effect's own interrupt watch: Ctrl-C during an effect
//     settles it and hands the terminal back before the signal is allowed to end the
//     process, even in a program that installed no handler of its own.

// EnvNoFx turns off the finishing effects alone: bursts, glitches, cascades, comets. The
// spinner, the wordmark and the rules keep animating. For someone who likes a live terminal
// but wants a command to end the instant its work does.
// EnvNoFx is declared in env.go, derived from the tool's prefix.

const (
	// fxBudget is everything the effects may add to one run, summed.
	fxBudget = 400 * time.Millisecond
	// fxMinGrant is the shortest an effect is worth playing. Below it the frames are a
	// flicker, which reads as a rendering fault rather than as an animation.
	fxMinGrant = 80 * time.Millisecond
)

var (
	// fxTerm is the writer that counts as the terminal. A package variable so a test can
	// stand a buffer in for it and watch every frame.
	fxTerm io.Writer = os.Stdout
	// fxFrame is one frame: about sixty a second.
	fxFrame = 16 * time.Millisecond
	// fxSleep is time.Sleep, indirected so tests do not wait.
	fxSleep = time.Sleep
	// fxKeyWatch is keyWatch, indirected so a test can press a key.
	fxKeyWatch = keyWatch

	fxMu      sync.Mutex
	fxSpent   time.Duration
	fxSkipped bool
	// fxUnbounded lifts the budget, for an effects showcase, whose whole purpose is the
	// effects.
	fxUnbounded bool

	// fxCancel is closed by the dispatcher on the first Ctrl-C, so an effect in flight
	// settles at once instead of drawing over the "interrupting" line.
	fxCancel atomic.Pointer[<-chan struct{}]

	// fxRestore is the hand-back for the effect currently on screen, nil between effects.
	fxRestore atomic.Pointer[func()]
)

// SetFxCancel hands the effects layer the dispatcher's interrupt channel: an effect in flight
// stops when it closes, and the effect leaves the signal to the dispatcher instead of
// delivering it again. Nil hands it back (the dispatcher's run is over).
func SetFxCancel(done <-chan struct{}) {
	if done == nil {
		fxCancel.Store(nil)
		return
	}
	fxCancel.Store(&done)
}

// SetFxUnbounded lifts the per-process budget. Only the effects showcase sets it.
func SetFxUnbounded(on bool) {
	fxMu.Lock()
	fxUnbounded = on
	fxMu.Unlock()
}

// FxEnabled reports whether effects may draw on the terminal right now.
func FxEnabled() bool { return fxEnabledFor(fxTerm) }

// fxEnabledFor is the gate. It is motion() — a terminal, colour, the animate preference,
// not captured, not over SSH — and then everything that marks the output as being read by
// something other than a person watching it.
func fxEnabledFor(w io.Writer) bool {
	if w != fxTerm || !motion() || !PartAnimates(PartEffects) {
		return false
	}
	if InShellPane() || JSONMode() || Quiet() {
		return false
	}
	if os.Getenv(EnvNoFx) != "" || platform.InCI() {
		return false
	}
	return true
}

func fxInterrupted() bool {
	p := fxCancel.Load()
	if p == nil || *p == nil {
		return false
	}
	select {
	case <-*p:
		return true
	default:
		return false
	}
}

// fxGrant is how long an effect that wants want may run, zero meaning "do not start".
func fxGrant(want time.Duration) time.Duration {
	fxMu.Lock()
	defer fxMu.Unlock()
	if fxSkipped || fxInterrupted() {
		return 0
	}
	if fxUnbounded {
		return want * 2
	}
	g := min(want, fxBudget-fxSpent)
	if g < fxMinGrant {
		return 0
	}
	return g
}

func fxCharge(d time.Duration, skipped bool) {
	fxMu.Lock()
	fxSpent += d
	if skipped {
		fxSkipped = true
	}
	fxMu.Unlock()
}

// fxLive reports whether effects may draw and nobody has skipped them.
func fxLive() bool {
	fxMu.Lock()
	skipped := fxSkipped
	fxMu.Unlock()
	return !skipped && !fxInterrupted() && FxEnabled()
}

// resetFx puts the budget back, for tests.
func resetFx() {
	fxMu.Lock()
	fxSpent, fxSkipped, fxUnbounded = 0, false, false
	fxMu.Unlock()
}

// restoreFx runs the hand-back for an effect in flight. Called by ResetTerminal.
func restoreFx() {
	if h := fxRestore.Load(); h != nil {
		(*h)()
	}
}

// fxSession is one effect's hold on the terminal: the cursor hidden, the input in
// character mode so a single key can be seen, and the hand-back registered.
type fxSession struct {
	w       io.Writer
	restore func()
	pending func() bool
	pressed bool
	once    sync.Once

	// sigs is the effect's own interrupt watch, caught holds the signal it saw.
	sigs   chan os.Signal
	caught atomic.Pointer[os.Signal]
}

func fxBegin(w io.Writer) *fxSession {
	restore, pending := fxKeyWatch()
	s := &fxSession{w: w, restore: restore, pending: pending, sigs: make(chan os.Signal, 1)}
	end := s.end
	fxRestore.Store(&end)
	// Ctrl-C while the cursor is hidden and the input is in character mode. A program with
	// a handler of its own (SetFxCancel) gets the signal as well and decides what happens;
	// one without would otherwise die here with the cursor gone and echo off, so the effect
	// catches it, settles, hands the terminal back, and then lets the signal finish its job.
	signal.Notify(s.sigs, os.Interrupt, syscall.SIGTERM)
	_, _ = fmt.Fprint(w, "\x1b[?25l")
	return s
}

// stop reports whether the effect should settle now: a key, an interrupt.
func (s *fxSession) stop() bool {
	if fxInterrupted() || s.signalled() {
		return true
	}
	if !s.pressed && s.pending() {
		s.pressed = true
	}
	return s.pressed
}

func (s *fxSession) signalled() bool {
	if s.caught.Load() != nil {
		return true
	}
	select {
	case sig := <-s.sigs:
		s.caught.Store(&sig)
		return true
	default:
		return false
	}
}

func (s *fxSession) end() {
	s.once.Do(func() {
		signal.Stop(s.sigs)
		s.restore()
		_, _ = fmt.Fprint(s.w, "\x1b[?25h")
		fxRestore.Store(nil)
		s.signalled()
		if sig := s.caught.Load(); sig != nil && fxCancel.Load() == nil {
			// Nobody else is handling it: deliver it again now the terminal is back, so
			// Ctrl-C still ends the program. Where a process cannot signal itself, exit the
			// way a shell reports an interrupted command.
			if p, err := os.FindProcess(os.Getpid()); err != nil || p.Signal(*sig) != nil {
				os.Exit(130)
			}
		}
	})
}

// fxPlay draws an effect of rows lines in place and leaves settled on screen.
//
// frame is called with t running from 0 toward 1 over the granted time and returns the
// block at that instant; it must be a pure function of t. settled is what is left behind,
// and is exactly what is printed, one line each, when the effect cannot run. A nil settled
// makes the effect transient: the block is erased and the cursor left where it began, so
// whatever prints next lands where it would have without the effect.
func fxPlay(w io.Writer, want time.Duration, rows int, frame func(t float64) []string, settled []string) {
	plain := func() {
		for _, l := range settled {
			_, _ = fmt.Fprint(w, l+"\n")
		}
	}
	if !fxEnabledFor(w) || rows <= 0 || platform.TermRows() < rows+2 {
		plain()
		return
	}
	grant := fxGrant(want)
	if grant == 0 {
		plain()
		return
	}

	// One column short of the width: a line that fills the last column leaves the cursor in
	// the pending-wrap state, and terminals disagree about what the next "\n" does there, so
	// a full-width frame can push every later rewind one row off.
	cols := termWidthOr(80) - 1
	s := fxBegin(w)
	defer s.end()

	start := time.Now()
	drawn := false
	var b strings.Builder
	for {
		el := time.Since(start)
		if el >= grant || s.stop() {
			break
		}
		lines := frame(float64(el) / float64(grant))
		b.Reset()
		if drawn {
			fmt.Fprintf(&b, "\x1b[%dA\r", rows)
		}
		for i := 0; i < rows; i++ {
			l := ""
			if i < len(lines) {
				l = lines[i]
			}
			b.WriteString(ansi.Truncate(l, cols, "") + "\x1b[0m\x1b[K\n")
		}
		_, _ = fmt.Fprint(w, b.String())
		drawn = true
		fxSleep(fxFrame)
	}

	b.Reset()
	if drawn {
		fmt.Fprintf(&b, "\x1b[%dA\r", rows)
	}
	for _, l := range settled {
		b.WriteString(l + "\x1b[K\n")
	}
	if drawn {
		b.WriteString("\x1b[J")
	}
	_, _ = fmt.Fprint(w, b.String())
	fxCharge(time.Since(start), s.pressed)
}

// ── palette ─────────────────────────────────────────────────────────────────
//
// No colour in this file is a literal. Marks come from the accent ramp, filtered to the
// stops that clear the 3:1 mark ratio against a full theme's own background, so a comet's
// tail fades through the shades a reader can still see rather than into the background.
// The celebration colours are the theme's accent and its non-failure status slots, which
// the theme tests already hold to the same ratio. On a theme that follows the terminal the
// background is unknown and the whole ramp is used, as anim.go does.

var (
	// fxMarks is the usable ramp, coolest first.
	fxMarks []lipgloss.Style
	// fxMarkColors is the same stops as colours, for tests and for backgrounds.
	fxMarkColors []AdaptiveColor
	// fxParty is the celebration palette, in rainbow order.
	fxParty       []lipgloss.Style
	fxPartyColors []AdaptiveColor
	// fxGlitch is the failure palette: the failure slot, body text and the dim shade.
	fxGlitch []lipgloss.Style
)

// initFx rebuilds the palette. Called from initAnim, so it always agrees with the theme
// and the colour profile in force.
func initFx() {
	fxMarkColors = fxMarkColors[:0]
	for _, c := range AccentRamp {
		if !active.Full() || fxContrast(Hex(c), Hex(active.Bg)) >= 3 {
			fxMarkColors = append(fxMarkColors, c)
		}
	}
	if len(fxMarkColors) == 0 {
		fxMarkColors = append(fxMarkColors, ColorAccent)
	}
	fxMarks = make([]lipgloss.Style, len(fxMarkColors))
	for i, c := range fxMarkColors {
		fxMarks[i] = PaletteStyle(c, AdaptiveColor{}, true)
	}

	fxPartyColors = []AdaptiveColor{ColorAccent, ColorCyan, ColorBlue, ColorGreen, ColorYellow}
	fxParty = make([]lipgloss.Style, len(fxPartyColors))
	for i, c := range fxPartyColors {
		fxParty[i] = PaletteStyle(c, AdaptiveColor{}, true)
	}
	fxGlitch = []lipgloss.Style{
		PaletteStyle(ColorRed, AdaptiveColor{}, true),
		PaletteStyle(ColorText, AdaptiveColor{}, true),
		PaletteStyle(ColorGray, AdaptiveColor{}, false),
	}
}

func fxContrast(a, b string) float64 {
	la, lb := fxLuminance(a), fxLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func fxLuminance(hex string) float64 {
	r, g, b := rgb(hex)
	lin := func(v int) float64 {
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// ── easing and helpers ──────────────────────────────────────────────────────

func easeOutCubic(t float64) float64 { t = clamp01(t); u := 1 - t; return 1 - u*u*u }

func easeInOutSine(t float64) float64 { return -(math.Cos(math.Pi*clamp01(t)) - 1) / 2 }

// easeOutBack overshoots and settles, which is what makes a landing read as a landing.
func easeOutBack(t float64) float64 {
	t = clamp01(t)
	const c1 = 1.70158
	const c3 = c1 + 1
	u := t - 1
	return 1 + c3*u*u*u + c1*u*u
}

func clamp01(t float64) float64 { return math.Max(0, math.Min(1, t)) }

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// unit is a hash folded to [0,1), for a per-particle or per-cell choice that is random to
// look at and identical on every frame.
func unit(seed ...uint64) float64 {
	h := uint64(0x2545f4914f6cdd1d)
	for _, s := range seed {
		h = hash64(h ^ s)
	}
	return float64(h>>11) / float64(1<<53)
}

// cutStyled is cells [left, right) of a styled string, closed so no colour leaks past it.
func cutStyled(s string, left, right int) string {
	if right <= left {
		return ""
	}
	return ansi.Cut(s, left, right) + "\x1b[0m"
}
