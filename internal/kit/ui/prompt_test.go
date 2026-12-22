package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A line editor counts every byte it cannot see through as a column. Unmarked, the escapes
// around a coloured segment put the cursor several columns to the right of where the prompt
// ends, on every line, which reads as a broken terminal.
func TestPromptEscapesAreMarkedForEachShell(t *testing.T) {
	s := "\x1b[1;31mwidgets\x1b[0m 50%"
	cases := map[PromptShell]string{
		PromptZsh:  "%{\x1b[1;31m%}widgets%{\x1b[0m%} 50%%",
		PromptBash: "\x01\x1b[1;31m\x02widgets\x01\x1b[0m\x02 50%",
		PromptFish: s,
		PromptRaw:  s,
	}
	for shell, want := range cases {
		if got := promptWrap(s, shell); got != want {
			t.Errorf("%q: promptWrap = %q, want %q", shell, got, want)
		}
	}
}

// zsh reads a lone % as the start of a prompt escape, so text that carries one, a mock
// profile name or a username, has to arrive doubled even when nothing is coloured.
func TestAPlainZshSegmentStillDoublesAPercent(t *testing.T) {
	p := NewPromptPainter(PromptZsh, true)
	if got := p.Paint(PromptWarn, "mock-100%"); got != "mock-100%%" {
		t.Errorf("Paint = %q, want the %% doubled and no escapes", got)
	}
}

func TestAPromptSegmentIsColouredOffATTY(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv(EnvColorProfile, "")
	p := NewPromptPainter(PromptZsh, false)
	got := p.Paint(PromptAccent, "widgets")
	if !strings.Contains(got, "\x1b[") {
		t.Fatalf("no colour in %q: a prompt is never a TTY, so off-TTY has to colour", got)
	}
	if !strings.HasPrefix(got, "%{") || !strings.HasSuffix(got, "%}") {
		t.Errorf("the escapes are not marked for zsh: %q", got)
	}
	// What the reader sees is exactly the text: strip the markers and the escapes.
	visible := ansi.Strip(strings.NewReplacer("%{", "", "%}", "").Replace(got))
	if visible != "widgets" {
		t.Errorf("visible text = %q, want widgets", visible)
	}
	// Terminal default foreground for plain text: no escape at all.
	if got := p.Paint(PromptText, "@someone"); got != "@someone" {
		t.Errorf("plain text was styled: %q", got)
	}
}

// --plain, NO_COLOR and TERM=dumb each turn every escape off.
func TestAPlainSegmentCarriesNoEscapes(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T) *PromptPainter{
		"--plain": func(t *testing.T) *PromptPainter { return NewPromptPainter(PromptBash, true) },
		"NO_COLOR": func(t *testing.T) *PromptPainter {
			t.Setenv("NO_COLOR", "1")
			return NewPromptPainter(PromptBash, false)
		},
		"TERM=dumb": func(t *testing.T) *PromptPainter {
			t.Setenv("NO_COLOR", "")
			t.Setenv("TERM", "dumb")
			return NewPromptPainter(PromptBash, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := setup(t)
			for _, role := range []PromptRole{PromptAccent, PromptMark, PromptDim, PromptWarn} {
				if got := p.Paint(role, "x"); got != "x" {
					t.Errorf("role %d painted %q, want x", role, got)
				}
			}
		})
	}
}

// An unknown shell is refused: unmarked escapes in zsh or bash break the cursor on every line.
func TestParsePromptShellRefusesAnUnknownShell(t *testing.T) {
	for _, ok := range []string{"zsh", "bash", "fish"} {
		if _, err := ParsePromptShell(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ksh", "ZSH", "powershell"} {
		if _, err := ParsePromptShell(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestColorFGBGReadsTheBackgroundIndex(t *testing.T) {
	cases := []struct {
		in       string
		dark, ok bool
	}{
		{"15;0", true, true},
		{"0;15", false, true},
		{"15;default;0", true, true},
		{"12;8", true, true},
		{"0;7", false, true},
		{"default;default", false, false},
		{"", false, false},
		{"15", false, false},
		{"1;99", false, false},
	}
	for _, c := range cases {
		dark, ok := colorFGBGDark(c.in)
		if dark != c.dark || ok != c.ok {
			t.Errorf("colorFGBGDark(%q) = %v, %v; want %v, %v", c.in, dark, ok, c.dark, c.ok)
		}
	}
}

// The prompt palette is drawn on the terminal's own background, which the tool does not know,
// so each colour is a pair and both halves are checked on two backgrounds each. Every run in a
// segment is bold, a glyph or supporting detail, so the mark ratio is the floor, as it is for
// a theme's accent and dim; on pure black and pure white the body ratio has to hold as well,
// because those are the backgrounds most prompts actually sit on.
func TestPromptColoursAreLegibleOnBothBackgrounds(t *testing.T) {
	const (
		body = 4.5
		mark = 3.0
	)
	colours := map[string]struct{ light, dark string }{
		"accent": {promptAccent.Light, promptAccent.Dark},
		"dim":    {promptDim.Light, promptDim.Dark},
		"warn":   {promptWarn.Light, promptWarn.Dark},
	}
	for name, c := range colours {
		for bg, want := range map[string]float64{"#000000": body, "#1f2937": mark} {
			if got := contrast(c.dark, bg); got < want {
				t.Errorf("%s: dark half %s on %s is %.2f:1, want at least %.1f", name, c.dark, bg, got, want)
			}
		}
		for bg, want := range map[string]float64{"#ffffff": body, "#f3f4f6": mark} {
			if got := contrast(c.light, bg); got < want {
				t.Errorf("%s: light half %s on %s is %.2f:1, want at least %.1f", name, c.light, bg, got, want)
			}
		}
	}
}

// Amber is the one status in a segment, so it must not read as the accent: an expired login
// next to a subject that is nearly the same hue looks like decoration. The status rule, 20
// degrees round the wheel, on both halves.
func TestTheWarningHueStandsApartFromTheAccent(t *testing.T) {
	for half, pair := range map[string][2]string{
		"dark":  {promptAccent.Dark, promptWarn.Dark},
		"light": {promptAccent.Light, promptWarn.Light},
	} {
		if !hued(pair[0]) {
			continue
		}
		if d := hueGap(pair[0], pair[1]); d < 20 {
			t.Errorf("%s half: accent %s and warn %s are %.0f degrees apart, want 20", half, pair[0], pair[1], d)
		}
	}
}

// SetPromptAccent replaces the accent and ignores a zero colour.
func TestSetPromptAccent(t *testing.T) {
	prev := promptAccent
	t.Cleanup(func() { promptAccent = prev })
	SetPromptAccent(AdaptiveColor{})
	if promptAccent != prev {
		t.Error("a zero accent replaced the prompt accent")
	}
	c := AdaptiveColor{Light: "#0e7490", Dark: "#22d3ee"}
	SetPromptAccent(c)
	if promptAccent != c {
		t.Error("SetPromptAccent did not take")
	}
}

// hued is whether a colour has a hue worth comparing: a grey's hue is an artefact of rounding.
func hued(hex string) bool {
	r, g, b := rgb(hex)
	hi, lo := max(r, g, b), min(r, g, b)
	return hi-lo > 25
}
