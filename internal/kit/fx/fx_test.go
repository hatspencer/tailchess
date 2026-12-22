package fx

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

func TestMain(m *testing.M) {
	tool.Set(tool.Identity{Name: "tchess", EnvPrefix: "TCHESS"})
	os.Exit(m.Run())
}

// animate makes the test process a truecolor terminal with animation on.
func animate(t testing.TB) {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	t.Setenv(ui.EnvForceColor, "1")
	t.Setenv(ui.EnvColorProfile, "truecolor")
	t.Setenv(ui.EnvDarkBackground, "1")
	t.Setenv(ui.EnvNoAnim, "")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	// The common CI markers platform.InCI reads, so the suite also animates under CI.
	for _, k := range []string{"CI", "CONTINUOUS_INTEGRATION"} {
		t.Setenv(k, "")
	}
	restoreOut := platform.SetTTYForTest(true)
	restoreIn := platform.SetStdinTTYForTest(true)
	ui.SetAnimate(true)
	ui.InitColor(false)
	t.Cleanup(func() {
		restoreIn()
		restoreOut()
		ui.SetAnimate(true)
		_ = ui.SetTheme(ui.DefaultTheme)
		ui.InitColor(false)
	})
	if !ui.AnimEnabled() || !ui.Motion() {
		t.Fatal("animation did not switch on under the test terminal")
	}
}

func still(t testing.TB) {
	t.Helper()
	animate(t)
	ui.SetAnimate(false)
	ui.InitColor(false)
	if ui.AnimEnabled() {
		t.Fatal("animation is still on")
	}
}

func TestTickerHoldsThenScrolls(t *testing.T) {
	animate(t)
	if got := Ticker("short", 10, 5*time.Second); got != "short     " {
		t.Errorf("a fitting line is %q", got)
	}
	long := "0123456789abcdefghij"
	if got := Ticker(long, 10, 0); got != "0123456789" {
		t.Errorf("at the start the ticker shows %q", got)
	}
	if got := Ticker(long, 10, time.Second); got != "0123456789" {
		t.Errorf("inside the hold the ticker shows %q", got)
	}
	if Ticker(long, 10, 3*time.Second) == "0123456789" {
		t.Error("the ticker never moved")
	}
	cycle := tickerHold + time.Duration(float64(len(long)+len(tickerSep))/tickerSpeed*float64(time.Second))
	if got := Ticker(long, 10, cycle-200*time.Millisecond); !strings.Contains(got, "·") && !strings.Contains(got, "0") {
		t.Errorf("the end of a pass shows %q, want the separator or the restart", got)
	}
	still(t)
	if got := Ticker(long, 10, 9*time.Second); got != "012345678…" {
		t.Errorf("still, an overflowing line is %q", got)
	}
}

func TestEveryLineIsExactlyItsWidth(t *testing.T) {
	for _, mode := range []func(testing.TB){animate, still} {
		mode(t)
		for _, w := range []int{0, 1, 2, 7, 20, 80, 133} {
			for _, at := range []time.Duration{0, 700 * time.Millisecond, 3 * time.Second, 41 * time.Second} {
				for _, s := range []string{"", "go test", "日本語のツールの説明がとても長い場合でも幅は正確", "\x1b[1mbold\x1b[0m and a long tail that does not fit"} {
					tag := fmt.Sprintf("%q w=%d t=%v anim=%v", s, w, at, ui.AnimEnabled())
					if got := ansi.StringWidth(Ticker(s, w, at)); got != w {
						t.Errorf("Ticker %s is %d wide", tag, got)
					}
					if got := ansi.StringWidth(Fit(s, w)); got != w {
						t.Errorf("Fit %s is %d wide", tag, got)
					}
				}
			}
		}
	}
}

// The brighter write wins a cell, off-canvas writes are ignored, and every row is exactly the
// canvas width.
func TestCanvasKeepsTheBrighterWriteAndItsSize(t *testing.T) {
	animate(t)
	ink := NewInk(ui.StyleAccent)
	c := NewCanvas(6, 2)
	c.Put(1, 0, 'a', ink, 0.5)
	c.Put(1, 0, 'b', ink, 0.2)
	c.Put(-1, 0, 'x', ink, 9)
	c.Put(9, 9, 'x', ink, 9)
	c.PutF(2.6, 1.4, 'c', ink, 1)
	lines := c.Lines()
	if len(lines) != 2 {
		t.Fatalf("%d lines", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 6 {
			t.Errorf("row %d is %d wide", i, w)
		}
	}
	if got := ansi.Strip(lines[0]); got != " a    " {
		t.Errorf("row 0 = %q, the dimmer write won", got)
	}
	if got := ansi.Strip(lines[1]); got != "   c  " {
		t.Errorf("row 1 = %q, PutF did not round", got)
	}
	c.ClearBelow(0, 0, 5, 1, 0.8)
	if got := ansi.Strip(c.Lines()[0]); got != "      " {
		t.Errorf("ClearBelow left %q", got)
	}
	if NewCanvas(-1, -1).Lines() == nil {
		t.Error("a degenerate canvas must still render")
	}
}

func TestGradientHelpers(t *testing.T) {
	if got := Interpolate([]string{"#000000", "#ffffff"}, 3); got[1] != "#808080" || got[0] != "#000000" || got[2] != "#ffffff" {
		t.Errorf("Interpolate = %v", got)
	}
	if got := Fade("#000000", "#ffffff", 0.5, 2); got[0] != "#808080" || got[1] != "#ffffff" {
		t.Errorf("Fade = %v", got)
	}
	if HeatHex("#00ff00", "#ffff00", "#ff0000", 0.1) != "#00ff00" || HeatHex("#00ff00", "#ffff00", "#ff0000", 0.95) != "#ff0000" {
		t.Error("HeatHex ends are not pass and fail")
	}
	if BestOn("#000000", "#111111", "#eeeeee") != "#eeeeee" {
		t.Error("BestOn did not pick the higher contrast")
	}
	if Lift(0.5, 1) != 1 || Lift(0.5, 0) != 0.5 {
		t.Error("Lift ends are wrong")
	}
	if At(nil, 0.5) != nil {
		t.Error("At of no inks is not nil")
	}
	if Clamp01(-1) != 0 || Clamp01(2) != 1 || Phase(time.Second, 0, 0) != 0 {
		t.Error("the clamps are wrong")
	}
}

// Every full theme's glow is legible on its own background: the gradient never includes a stop
// under 3:1, so a sweep never passes through a shade nobody can read.
func TestGlowIsLegibleInEveryTheme(t *testing.T) {
	animate(t)
	for _, th := range ui.Themes() {
		if !th.Full() {
			continue
		}
		if err := ui.SetTheme(th.Name); err != nil {
			t.Fatal(err)
		}
		ramp := make([]string, len(ui.AccentRamp))
		for i, c := range ui.AccentRamp {
			ramp[i] = ui.Hex(c)
		}
		stops, restAt, _ := GlowStops(ramp, ui.Hex(ui.ColorAccent), ui.Background(), ui.Hex(ui.ColorText))
		if stops[restAt] != ui.Hex(ui.ColorAccent) {
			t.Errorf("%s: the resting stop is not the accent", th.Name)
		}
		for _, s := range stops {
			if c := ui.Contrast(s, ui.Background()); c < 3 {
				t.Errorf("%s: glow stop %s is %.2f:1 on %s", th.Name, s, c, ui.Background())
			}
		}
	}
}

func TestHashIsStableAndSpread(t *testing.T) {
	if a, b := Hash64(1), Hash64(1); a != b || a == Hash64(2) {
		t.Error("Hash64 is not a stable function")
	}
	if f := HashFrac(3, 4); f < 0 || f >= 1 {
		t.Errorf("HashFrac = %v", f)
	}
	if len(BlankLines(4, 3)) != 3 || BlankLines(4, 3)[0] != "    " {
		t.Error("BlankLines is not n rows of width spaces")
	}
}
