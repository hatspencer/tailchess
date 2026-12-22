package ui

import (
	"strings"
	"testing"
)

// The identity palette is text: a service or an instance name. So it is held to the body text
// ratio on every background a theme can put it on, the theme's own for a full theme, and a
// white and a near-black terminal for the two that follow the terminal. This is the contrast
// test extended to the colours the palette gained, as theme_test.go asks of any new colour.
func TestIdentityColoursAreLegibleOnEveryBackground(t *testing.T) {
	const body = 4.5
	for i, c := range identityPalette {
		for _, th := range Themes() {
			if !th.Full() {
				continue
			}
			shade := c.Light
			if th.Dark {
				shade = c.Dark
			}
			if got := contrast(shade, th.Bg.Dark); got < body {
				t.Errorf("identity %d (%s) on %s (%s) is %.2f:1, want %.1f:1", i, shade, th.Name, th.Bg.Dark, got, body)
			}
		}
		for bg, shade := range map[string]string{"#ffffff": c.Light, "#000000": c.Dark, "#1e1e1e": c.Dark, "#2e3440": c.Dark} {
			if got := contrast(shade, bg); got < body {
				t.Errorf("identity %d (%s) on a terminal background %s is %.2f:1, want %.1f:1", i, shade, bg, got, body)
			}
		}
	}
}

// Two identities that look alike are one identity. Held to the same twenty degrees the status
// slots are.
func TestIdentityColoursAreDistinguishable(t *testing.T) {
	for i, a := range identityPalette {
		for j, b := range identityPalette {
			if j <= i {
				continue
			}
			for side, pair := range map[string][2]string{"light": {a.Light, b.Light}, "dark": {a.Dark, b.Dark}} {
				if d := hueGap(pair[0], pair[1]); d < 20 {
					t.Errorf("identities %d and %d are %.0f degrees apart on the %s side, want 20", i, j, d, side)
				}
			}
		}
	}
}

// Never a verdict hue: on every theme, no identity sits within twenty degrees of that theme's
// PASS, FAIL or WARN, and at least five are left. The gold theme's WARN is the orange of the
// palette, which is the case this exists for.
func TestNoIdentityLooksLikeAVerdictOnAnyTheme(t *testing.T) {
	forceTruecolor(t)
	t.Cleanup(func() { _ = SetTheme(DefaultTheme) })
	for _, th := range Themes() {
		if err := SetTheme(th.Name); err != nil {
			t.Fatal(err)
		}
		set := identitySet()
		if len(set) < 5 {
			t.Errorf("%s leaves %d identity colours, want at least 5", th.Name, len(set))
		}
		dark := !th.Full() || th.Dark
		for _, c := range set {
			shade := c.Light
			if dark {
				shade = c.Dark
			}
			for name, v := range map[string]AdaptiveColor{"PASS": ColorGreen, "FAIL": ColorRed, "WARN": ColorYellow} {
				vs := v.Light
				if dark {
					vs = v.Dark
				}
				if d := hueApart(shade, vs); d < verdictGap {
					t.Errorf("%s: identity %s is %.0f degrees from %s %s", th.Name, shade, d, name, vs)
				}
			}
		}
	}
}

// Six names shown side by side get six colours.
func TestSixNamesGetDistinctColours(t *testing.T) {
	names := []string{"alpha", "beta", "beta-two", "gamma", "delta", "epsilon"}
	ids := NewIdentities(names...)
	seen := map[int]string{}
	for _, n := range names {
		slot := ids.slot[n]
		if other, dup := seen[slot]; dup {
			t.Errorf("%s and %s share identity colour %d", n, other, slot)
		}
		seen[slot] = n
	}
}

// Stable: the assignment depends on the set of names, not on the order they were seen in, and a
// name the view did not declare still gets the colour its hash picks.
func TestIdentitiesAreAFunctionOfTheNames(t *testing.T) {
	a := NewIdentities("192.0.2.5", "192.0.2.7", "192.0.2.9")
	b := NewIdentities("192.0.2.9", "192.0.2.5", "192.0.2.7", "192.0.2.5", "")
	for _, n := range []string{"192.0.2.5", "192.0.2.7", "192.0.2.9"} {
		if a.slot[n] != b.slot[n] {
			t.Errorf("%s got colour %d once and %d once", n, a.slot[n], b.slot[n])
		}
	}
	if _, ok := b.slot[""]; ok {
		t.Error("an empty name was given a colour")
	}
	if got, want := (Identities{}).Style("rounds").GetForeground(), NewIdentities().Style("rounds").GetForeground(); got != want {
		t.Errorf("an undeclared name is %v in one view and %v in another", got, want)
	}
	// More names than colours still gives every name a colour, sharing only once none is left.
	many := NewIdentities("a", "b", "c", "d", "e", "f", "g", "h", "i")
	if len(many.slot) != 9 {
		t.Errorf("%d names placed, want 9", len(many.slot))
	}
}

// A tint colours a pipeline label and nothing else: the glyph and the bar keep the state's
// colour, so a passed node is still green where green means passed.
func TestATintColoursTheLabelNotTheStatus(t *testing.T) {
	forceTruecolor(t)
	tint := NewIdentities("widgets").Style("widgets")
	row := Pipeline([]Node{{Label: "widgets", State: NodePassed, Bar: 1, Tint: &tint}}, 80, 0)[0]
	if !strings.Contains(row, tint.Render("widgets")) {
		t.Errorf("the label is not in the tint:\n%q", row)
	}
	if strings.Contains(row, StyleGreen.Render("widgets")) {
		t.Errorf("the label kept the state colour:\n%q", row)
	}
	if !strings.Contains(row, StyleGreen.Render("✔")) {
		t.Errorf("the glyph lost the state colour:\n%q", row)
	}
}
