package ui

import (
	"math"
	"testing"
)

// The shared set is deliberately small: the default and one more that follow the terminal,
// three painted dark themes and a painted light one. A tool adds its own with RegisterTheme; this pins the kit's.
func TestTheSharedSetIsCurated(t *testing.T) {
	want := []string{"forest", "midnight", "mono", "paper", "violet"}
	for _, name := range want {
		if _, ok := themes[name]; !ok {
			t.Errorf("theme %q is missing", name)
		}
	}
	if got := len(Themes()); got != len(want)+1 {
		t.Errorf("%d themes, want the %d shared ones and the default: %v", got, len(want), ThemeNames())
	}
}

// Every registered alias points at a real theme and never shadows one.
func TestEveryAliasPointsAtARealTheme(t *testing.T) {
	for from, to := range Aliases() {
		if _, ok := themes[to]; !ok {
			t.Errorf("alias %s points at %q, which is not a theme", from, to)
		}
		if _, ok := themes[from]; ok {
			t.Errorf("alias %s shadows a real theme", from)
		}
	}
}

// Two full themes on the same side, dark or light, must not be the same look a shade apart.
//
// Measured in Oklab, where a distance is roughly how different two colours look, over the two
// things a swatch row is: its background and its accent. Every dark background here is a near
// black, so in practice the accent decides; the threshold sits just under teal against emerald,
// the closest pair that still reads as two themes.
func TestNoTwoFullThemesLookAlike(t *testing.T) {
	const apart = 0.08
	var full []Theme
	for _, th := range Themes() {
		if th.Full() {
			full = append(full, th)
		}
	}
	for i, a := range full {
		for _, b := range full[i+1:] {
			if a.Dark != b.Dark {
				continue
			}
			da := oklabDistance(a.Accent.Dark, b.Accent.Dark)
			db := oklabDistance(a.Bg.Dark, b.Bg.Dark)
			if d := math.Hypot(da, db); d < apart {
				t.Errorf("%s and %s are %.3f apart (accent %.3f, background %.3f), want %.2f: fold one into the other",
					a.Name, b.Name, d, da, db, apart)
			}
		}
	}
}

// The listing groups dark, then light, then terminal-following, after the default.
func TestThemesAreGroupedDarkLightFollowing(t *testing.T) {
	all := Themes()
	if all[0].Name != DefaultTheme {
		t.Fatalf("first theme %q, want the default", all[0].Name)
	}
	rank := func(th Theme) int {
		switch {
		case th.Full() && th.Dark:
			return 1
		case th.Full():
			return 2
		}
		return 3
	}
	for i := 2; i < len(all); i++ {
		if rank(all[i]) < rank(all[i-1]) {
			t.Errorf("%s is listed after %s, out of its group", all[i].Name, all[i-1].Name)
		}
	}
	light := 0
	for _, th := range all {
		if th.Full() && !th.Dark {
			light++
		}
	}
	if light < 1 {
		t.Errorf("%d light themes, want at least one", light)
	}
}

// oklabDistance is the Euclidean distance between two #rrggbb colours in Oklab.
func oklabDistance(a, b string) float64 {
	l1, a1, b1 := oklab(a)
	l2, a2, b2 := oklab(b)
	return math.Sqrt((l1-l2)*(l1-l2) + (a1-a2)*(a1-a2) + (b1-b2)*(b1-b2))
}

// oklab converts #rrggbb to Björn Ottosson's Oklab.
func oklab(hex string) (float64, float64, float64) {
	ri, gi, bi := rgb(hex)
	lin := func(v int) float64 {
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	r, g, b := lin(ri), lin(gi), lin(bi)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s
}

// A tool's own default replaces lime, is listed first, and "default" reaches it.
func TestAToolsDefaultThemeReplacesLime(t *testing.T) {
	own := Theme{
		Name:     "ownbrand",
		Summary:  "follows your terminal, orange accent",
		Accent:   AdaptiveColor{Light: "#c2410c", Dark: "#fb923c"},
		OnAccent: AdaptiveColor{Light: "#fff7ed", Dark: "#1c0a03"},
		Link:     AdaptiveColor{Light: "#0e7490", Dark: "#67e8f9"},
		Ramp:     Violet.Ramp,
	}
	saved, savedName := themes, DefaultTheme
	themes = map[string]Theme{}
	for k, v := range saved {
		themes[k] = v
	}
	t.Cleanup(func() {
		themes, DefaultTheme = saved, savedName
		_ = SetTheme(savedName)
	})
	_ = SetTheme(DefaultTheme)
	SetDefaultTheme(own)
	if ActiveTheme().Name != "ownbrand" || DefaultTheme != "ownbrand" {
		t.Fatalf("active %q, default %q; want ownbrand", ActiveTheme().Name, DefaultTheme)
	}
	if names := ThemeNames(); names[0] != "ownbrand" {
		t.Errorf("Themes() lists %v; the default must come first", names)
	}
	if th, ok := LookupTheme("Default"); !ok || th.Name != "ownbrand" {
		t.Errorf("`default` resolves to %q, want ownbrand", th.Name)
	}
	if _, ok := themes[builtinDefault]; ok {
		t.Error("lime is still listed beside the tool's own default")
	}
	if _, ok := themes["violet"]; !ok {
		t.Error("violet went with the kit default; it is a shared theme")
	}
}

// The ramp of a terminal-following theme is hand written, and a sweep reads as motion only if
// brightness climbs the whole way, on both sides. The generated ramps are covered by
// TestGeneratedRampIsMonotonicAndAnchored; this holds the hand-written ones to the same.
func TestHandWrittenRampsClimb(t *testing.T) {
	for _, th := range Themes() {
		if th.Full() {
			continue
		}
		for i := 1; i < len(th.Ramp); i++ {
			if luminance(th.Ramp[i].Dark) < luminance(th.Ramp[i-1].Dark) {
				t.Errorf("%s: dark stop %d (%s) is darker than %d (%s)",
					th.Name, i, th.Ramp[i].Dark, i-1, th.Ramp[i-1].Dark)
			}
			if luminance(th.Ramp[i].Light) < luminance(th.Ramp[i-1].Light) {
				t.Errorf("%s: light stop %d (%s) is darker than %d (%s)",
					th.Name, i, th.Ramp[i].Light, i-1, th.Ramp[i-1].Light)
			}
		}
	}
}

// Text on the accent block holds the body ratio on both sides of a terminal-following theme
// too: the badge is the one thing that cannot be read from context, whatever paints the
// background behind it.
func TestOnAccentIsLegibleOnTerminalFollowingThemes(t *testing.T) {
	for _, th := range Themes() {
		if th.Full() {
			continue
		}
		for _, pair := range [][2]string{{th.OnAccent.Light, th.Accent.Light}, {th.OnAccent.Dark, th.Accent.Dark}} {
			if got := contrast(pair[0], pair[1]); got < 4.5 {
				t.Errorf("%s: OnAccent %s on Accent %s is %.2f:1, want 4.5:1", th.Name, pair[0], pair[1], got)
			}
		}
	}
}

func TestPaletteHelpersAgreeWithTheTheme(t *testing.T) {
	before := PaletteVersion()
	if err := SetTheme("forest"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetTheme(DefaultTheme) })
	if PaletteVersion() == before {
		t.Error("a theme switch did not move the palette version")
	}
	if got := Background(); got != "#071512" {
		t.Errorf("Background() = %s, want forest's own", got)
	}
	if got := Hex(ColorAccent); got != "#34d399" {
		t.Errorf("Hex(accent) = %s, want forest's emerald", got)
	}
	if got := Mix("#000000", "#ffffff", 0.5); got != "#808080" {
		t.Errorf("Mix = %s", got)
	}
	if c := Contrast("#000000", "#ffffff"); c < 20.9 || c > 21.1 {
		t.Errorf("Contrast(black, white) = %.2f", c)
	}
	if RampRest(11) != 4 || RampRest(1) != 0 {
		t.Errorf("RampRest(11) = %d", RampRest(11))
	}
}
