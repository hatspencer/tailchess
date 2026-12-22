package ui

import (
	"image/color"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Colour values, the colour profile and the background.
//
// Lip Gloss v2 has no global renderer: a style renders full-fidelity escapes and leaves
// downsampling to whoever writes the result, and it never asks the terminal anything on its
// own. That moves two decisions into this package, which is where they belong anyway:
//
//   - which profile the output gets (truecolor, 256, 16, none), decided once by InitColor and
//     applied when a style is built, so every string this package hands out is already right
//     for the terminal and can be written with plain fmt;
//   - whether the background is dark, decided once by InitColor without ever risking a hang:
//     a full theme says so itself, a parent process can hand its answer down, COLORFGBG is
//     read when a terminal sets it, and only then, on a real terminal at both ends, is the
//     terminal asked.
//
// The compat package of Lip Gloss is deliberately not imported: its init function queries
// the terminal's background on every program start, which is exactly the hang the order
// above exists to avoid.

// AdaptiveColor is a pair of #rrggbb colours, one for a light background and one for a dark
// one. Either side may be empty, in which case the other is used.
//
// ANSI and ANSIDark are the explicit sixteen-colour picks, the index "0" to "15", used instead
// of the hex when the profile is sixteen colours: ANSI on either background, ANSIDark (when set)
// in its place on a dark one. Both empty means x/ansi's conversion of the hex, which goes
// through the 256-colour cube and a fixed table from there, and is a poor guess for the shades
// in this palette: this yellow (and an amber) lands on bright red and this grey on blue. On a sixteen-colour
// terminal the index is the right thing to name anyway, since the terminal's own scheme decides
// what each index looks like and was chosen for its own background.
//
// It implements color.Color, resolved against the background InitColor decided, so it can be
// passed straight to a Lip Gloss style. That path renders at full fidelity; Color() is the
// same colour downsampled to the profile in force, and absent when colour is off, which is
// what every style in this package is built from.
type AdaptiveColor struct {
	Light string
	Dark  string
	// ANSI and ANSIDark are decimal indices into the terminal's sixteen colours.
	ANSI     string
	ANSIDark string
}

// IsZero reports whether neither side is set: "not set by this theme".
func (c AdaptiveColor) IsZero() bool { return c.Light == "" && c.Dark == "" }

// ansiIndex is the explicit sixteen-colour pick that applies against the background in force,
// "" for none.
func (c AdaptiveColor) ansiIndex() string {
	if darkBG.Load() && c.ANSIDark != "" {
		return c.ANSIDark
	}
	if c.ANSI != "" {
		return c.ANSI
	}
	return c.ANSIDark
}

// Hex is the side that applies against the background in force.
func (c AdaptiveColor) Hex() string { return Hex(c) }

// RGBA implements color.Color with the side that applies. A zero colour is black, which is
// why the package's own code asks IsZero before using one.
func (c AdaptiveColor) RGBA() (r, g, b, a uint32) {
	return lipgloss.Color(Hex(c)).RGBA()
}

// Color is the colour as a style should be given it: the side that applies, downsampled to
// the profile in force. With colour off, or for a zero colour, it is lipgloss.NoColor, which a
// style renders as nothing at all.
func (c AdaptiveColor) Color() color.Color {
	if c.IsZero() {
		return lipgloss.NoColor{}
	}
	if Profile() == colorprofile.ANSI {
		if i := c.ansiIndex(); i != "" {
			return lipgloss.Color(i)
		}
	}
	return HexColor(Hex(c))
}

// fixed is one colour, the same on any background: what a theme that owns its background
// uses, since there is no longer anything to adapt to.
func fixed(hex string) AdaptiveColor { return AdaptiveColor{Light: hex, Dark: hex} }

var (
	// profile is the colour depth styles are built for. NoTTY when colour is off.
	profile atomic.Uint32
	// darkBG is whether adaptive colours resolve to their dark side.
	darkBG atomic.Bool
)

func init() { darkBG.Store(true) }

// Profile is the colour profile the package's styles are built for: NoTTY when colour is off,
// otherwise what the terminal supports (or what a parent process handed down).
func Profile() colorprofile.Profile { return colorprofile.Profile(profile.Load()) }

// ProgramProfile is the profile to hand a Bubble Tea program (tea.WithColorProfile): Profile,
// so the program draws with exactly the colour this package decided on, but never below ASCII.
// NoTTY makes the renderer strip every SGR attribute, and with colour off a program still
// needs reverse video and bold to show a selection; those are attributes, not colours, and
// NO_COLOR does not ask for them to go.
func ProgramProfile() colorprofile.Profile { return max(Profile(), colorprofile.ASCII) }

// HasDarkBackground reports whether adaptive colours resolve to their dark side: the theme's
// own background when it paints one, otherwise the terminal's as InitColor determined it.
// It never queries the terminal; InitColor did that, once, if it was needed at all.
func HasDarkBackground() bool { return darkBG.Load() }

// Hex resolves an adaptive colour to the #rrggbb it renders as against the background in
// force: the theme's own when it paints one, the terminal's otherwise.
func Hex(c AdaptiveColor) string {
	if darkBG.Load() {
		if c.Dark != "" {
			return c.Dark
		}
		return c.Light
	}
	if c.Light != "" {
		return c.Light
	}
	return c.Dark
}

// HexColor is a #rrggbb colour downsampled to the profile in force, for code that builds its
// own styles from computed colours (gradients, glows). lipgloss.NoColor when colour is off.
func HexColor(hex string) color.Color {
	p := Profile()
	if p <= colorprofile.ASCII || hex == "" {
		return lipgloss.NoColor{}
	}
	c := p.Convert(lipgloss.Color(hex))
	if c == nil {
		return lipgloss.NoColor{}
	}
	return c
}

// Writer wraps w so whatever is written through it is downsampled to the profile in force,
// and stripped of every escape sequence when colour is off. The package's own styles are
// already built for the profile, so this is the safety net for styles a caller built itself
// with plain Lip Gloss, which renders at full fidelity: the Printer writes through it.
func Writer(w io.Writer) io.Writer {
	p := Profile()
	if p == colorprofile.TrueColor {
		return w
	}
	return &colorprofile.Writer{Forward: w, Profile: p}
}

// Colour inheritance for captured children.
//
// A process whose stdout is a pipe cannot see the terminal, so it cannot know how many
// colours are available or whether the background is light. Normally that is fine: no
// terminal means no colour. But a parent that captures a child's output and renders it
// beside its own chrome (an interactive shell running subcommands in a pseudo-terminal or a
// pipe) needs the child to produce exactly what the parent would have produced: a child
// limited to sixteen colours next to truecolor chrome looks like a rendering fault, and a
// light-background user gets the dark palette on half the screen.
//
// EnvColorProfile and EnvDarkBackground carry the parent's answer. They are read only when
// colour is already forced, so they cannot turn colour on somewhere it should be off; they
// only decide what kind of colour is produced once the decision to produce it has been made.

// ColorEnviron describes the current terminal for a child process.
//
// It reports what this process actually resolved rather than re-detecting, so the child is
// guaranteed to agree with the parent. Nil when colour is off. A parent that wants its child
// coloured also sets EnvForceColor=1.
func ColorEnviron() []string {
	if !colorEnabled.Load() {
		return nil
	}
	return []string{
		EnvColorProfile + "=" + profileName(Profile()),
		EnvDarkBackground + "=" + boolDigit(HasDarkBackground()),
	}
}

// inheritedProfile reads EnvColorProfile.
func inheritedProfile() (colorprofile.Profile, bool) {
	switch os.Getenv(EnvColorProfile) {
	case "truecolor":
		return colorprofile.TrueColor, true
	case "256":
		return colorprofile.ANSI256, true
	case "16":
		return colorprofile.ANSI, true
	case "none":
		return colorprofile.ASCII, true
	}
	return colorprofile.ASCII, false
}

// inheritedDarkBackground reads EnvDarkBackground.
func inheritedDarkBackground() (bool, bool) {
	switch os.Getenv(EnvDarkBackground) {
	case "1":
		return true, true
	case "0":
		return false, true
	}
	return false, false
}

func profileName(p colorprofile.Profile) string {
	switch p {
	case colorprofile.TrueColor:
		return "truecolor"
	case colorprofile.ANSI256:
		return "256"
	case colorprofile.ANSI:
		return "16"
	default:
		return "none"
	}
}

func boolDigit(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// detectProfile is the colour depth of stdout, for a process that has decided to emit colour.
//
// colorprofile reads TERM, COLORTERM, terminfo and tmux, never the terminal itself. When
// colour was forced it is asked as if stdout were the terminal (the pipe is only standing in
// for one, as in `tchess x | less -R`), with NO_COLOR removed, since forcing already overrode
// it. Whatever it says, a process that decided on colour gets at least sixteen.
func detectProfile(forced bool) colorprofile.Profile {
	env := os.Environ()
	if forced {
		kept := env[:0:0]
		for _, kv := range env {
			if !strings.HasPrefix(kv, "NO_COLOR=") {
				kept = append(kept, kv)
			}
		}
		env = append(kept, "TTY_FORCE=1")
	}
	p := colorprofile.Detect(os.Stdout, env)
	if p < colorprofile.ANSI {
		p = colorprofile.ANSI
	}
	return p
}

// colorFGBGDark reads the background index out of COLORFGBG, "fg;bg" or "fg;default;bg". The
// sixteen-colour convention: 0 to 6 and 8 are dark, 7 and 9 to 15 light. rxvt, Konsole and
// iTerm2 set it.
func colorFGBGDark(v string) (dark, ok bool) {
	parts := strings.Split(v, ";")
	if len(parts) < 2 {
		return false, false
	}
	bg, err := strconv.Atoi(strings.TrimSpace(parts[len(parts)-1]))
	if err != nil || bg < 0 || bg > 15 {
		return false, false
	}
	return bg <= 6 || bg == 8, true
}

// The terminal is asked about its background at most once per process.
var (
	queryOnce sync.Once
	queried   atomic.Bool
	queryDark = true
	// queryBackground is the actual question, indirected so tests never touch a terminal.
	queryBackground = func() bool { return lipgloss.HasDarkBackground(os.Stdin, os.Stdout) }
)

// terminalDark is the terminal's own answer, asked only when both stdin and stdout are a
// terminal. It sends OSC 11 and reads the reply with stdin in raw mode, waiting up to Lip
// Gloss's timeout for a terminal that never answers (tmux without passthrough, some SSH hops).
//
// It must run before any full-screen program starts: inside one, the reply is eaten by the
// program's own input reader and the query waits out its whole timeout. InitColor, called by
// the dispatcher before any command runs, is where that is guaranteed.
//
// Without permission to ask it returns the answer an earlier call got, if any, so a style
// rebuild after the query (a theme switch) keeps the background the terminal reported.
func terminalDark(canQuery bool) bool {
	if !canQuery {
		if queried.Load() {
			return queryDark
		}
		return true
	}
	queryOnce.Do(func() {
		queryDark = queryBackground()
		queried.Store(true)
	})
	return queryDark
}
