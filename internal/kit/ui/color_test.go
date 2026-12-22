package ui

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
)

// The background is decided without asking the terminal whenever anything else can answer:
// a full theme, a parent, COLORFGBG. And a process whose stdin is not a terminal never asks,
// because nobody is there to reply and the query would wait out its timeout.
func TestTheBackgroundIsNeverQueriedWithoutATerminal(t *testing.T) {
	forceTruecolor(t)
	asked := 0
	prev := queryBackground
	queryBackground = func() bool { asked++; return false }
	t.Cleanup(func() { queryBackground = prev; _ = SetTheme(DefaultTheme) })

	if err := SetTheme("violet"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvDarkBackground, "")
	t.Setenv("COLORFGBG", "0;15")
	InitColor(false)
	if HasDarkBackground() {
		t.Error("COLORFGBG said light and the background is dark")
	}
	t.Setenv("COLORFGBG", "")
	t.Setenv(EnvDarkBackground, "0")
	InitColor(false)
	if HasDarkBackground() {
		t.Error("the parent said light and the background is dark")
	}
	t.Setenv(EnvDarkBackground, "")
	InitColor(false)
	if !HasDarkBackground() {
		t.Error("with nothing to go on the background is not the dark default")
	}
	if asked != 0 && !isTerminal(os.Stdin) {
		t.Errorf("the terminal was asked %d times with stdin not a terminal", asked)
	}

	// A full theme decides for itself, whatever the terminal says.
	t.Setenv("COLORFGBG", "0;15")
	if err := SetTheme("forest"); err != nil {
		t.Fatal(err)
	}
	if !HasDarkBackground() {
		t.Error("forest paints a dark background but adaptive colours resolve light")
	}
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// With colour off a palette style renders text unchanged: not even bold leaks through.
func TestPaletteStylesAreEmptyWithColourOff(t *testing.T) {
	t.Setenv("TCHESS_FORCE_COLOR", "")
	InitColor(true)
	t.Cleanup(func() { InitColor(false) })
	for name, got := range map[string]string{
		"pass":    StylePass.Render("x"),
		"bold":    StyleBold.Render("x"),
		"badge":   StyleBadge.Render("x"),
		"palette": PaletteStyle(ColorAccent, ColorSurface, true).Render("x"),
	} {
		if got != "x" {
			t.Errorf("%s rendered %q with colour off", name, got)
		}
	}
	if Profile() != colorprofile.NoTTY {
		t.Errorf("profile is %v with colour off", Profile())
	}
	if ColorEnviron() != nil {
		t.Error("a child is told about colour with colour off")
	}
}

// Styles are built for the profile in force, so nothing wider than the terminal can take
// reaches it, and the Writer downsamples whatever a caller styled itself.
func TestStylesFollowTheProfile(t *testing.T) {
	forceTruecolor(t)
	if !strings.Contains(StyleAccent.Render("x"), "38;2;") {
		t.Errorf("truecolor accent is %q", StyleAccent.Render("x"))
	}
	t.Setenv(EnvColorProfile, "256")
	InitColor(false)
	if got := StyleAccent.Render("x"); strings.Contains(got, "38;2;") || !strings.Contains(got, "38;5;") {
		t.Errorf("256-colour accent is %q", got)
	}
	var buf bytes.Buffer
	_, _ = Writer(&buf).Write([]byte("\x1b[38;2;255;0;0mred\x1b[m"))
	if strings.Contains(buf.String(), "38;2;") {
		t.Errorf("the Writer let a truecolor sequence through on a 256-colour profile: %q", buf.String())
	}
	if got := ColorEnviron(); len(got) != 2 || got[0] != EnvColorProfile+"=256" {
		t.Errorf("ColorEnviron() = %q", got)
	}
}

// The progress line is cut by cells: a wide rune counts for two, escapes for nothing, and the
// line stops one column short of the width.
func TestProgressTruncationCountsCells(t *testing.T) {
	line := "\x1b[1mab\x1b[0m界界界界界"
	got := truncateVisible(line, 8)
	if w := ansi.StringWidth(got); w > 7 {
		t.Errorf("cut to %d cells, want at most 7: %q", w, got)
	}
	if !strings.HasSuffix(got, "\x1b[0m") {
		t.Errorf("a cut line does not end with a reset: %q", got)
	}
	if short := "ok"; truncateVisible(short, 8) != short {
		t.Error("a short line was changed")
	}
}

// A live block hides the cursor while it is live and shows it at the end, and the hand-back
// shows it if the program ends in between.
func TestALiveBlockHandsTheCursorBack(t *testing.T) {
	var buf bytes.Buffer
	b := newLiveBlock(&buf, 2)
	b.Draw([]string{"one", "two"})
	if !strings.HasPrefix(buf.String(), "\x1b[?25l") || !liveCursorHidden.Load() {
		t.Fatalf("the first frame did not hide the cursor: %q", buf.String())
	}
	b.Done()
	if !strings.HasSuffix(buf.String(), "\x1b[?25h") || liveCursorHidden.Load() {
		t.Errorf("Done did not show the cursor: %q", buf.String())
	}
}

// On a sixteen-colour terminal every base colour is the index it names, not the hex value's
// automatic conversion, which turns this yellow (and an amber) into bright red and this grey
// into blue: a WARN that renders as FAIL's colour.
func TestSixteenColourPicks(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TCHESS_FORCE_COLOR", "1")
	t.Setenv(EnvColorProfile, "16")
	t.Cleanup(platform.SetTTYForTest(true))
	t.Cleanup(func() {
		t.Setenv(EnvColorProfile, "")
		t.Setenv(EnvDarkBackground, "")
		InitColor(false)
	})
	want := []struct {
		name        string
		c           AdaptiveColor
		light, dark ansi.BasicColor
	}{
		{"green", baseGreen, ansi.Green, ansi.Green},
		{"red", baseRed, ansi.Red, ansi.Red},
		{"yellow", baseYellow, ansi.Yellow, ansi.Yellow},
		{"cyan", baseCyan, ansi.Cyan, ansi.Cyan},
		{"blue", baseBlue, ansi.Blue, ansi.Blue},
		{"gray", baseGray, ansi.BrightBlack, ansi.BrightBlack},
		{"text", baseText, ansi.Black, ansi.BrightWhite},
		{"surface", baseSurface, ansi.White, ansi.Black},
	}
	for _, bg := range []struct {
		env  string
		dark bool
	}{{"0", false}, {"1", true}} {
		t.Setenv(EnvDarkBackground, bg.env)
		InitColor(false)
		if Profile() != colorprofile.ANSI || HasDarkBackground() != bg.dark {
			t.Fatalf("set up for 16 colours, dark=%v, and got %v, dark=%v", bg.dark, Profile(), HasDarkBackground())
		}
		for _, w := range want {
			pick := w.light
			if bg.dark {
				pick = w.dark
			}
			if got := w.c.Color(); got != pick {
				t.Errorf("%s on dark=%v is %v in 16 colours, want %v", w.name, bg.dark, got, pick)
			}
		}
	}
	// A colour without a pick still degrades to its nearest index rather than vanishing.
	if got := (AdaptiveColor{Light: "#7c3aed", Dark: "#a78bfa"}).Color(); got == nil {
		t.Error("a colour with no pick rendered as nothing")
	} else if _, ok := got.(ansi.BasicColor); !ok {
		t.Errorf("a colour with no pick is %T in 16 colours, want an ANSI index", got)
	}
}
