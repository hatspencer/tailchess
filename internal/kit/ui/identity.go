package ui

import (
	"hash/fnv"
	"math"
	"sort"

	"charm.land/lipgloss/v2"
)

// Identity colours: which source, which instance.
//
// A view that merges several sources, the log lines of every instance or a timeline across
// every component, has a question the status colours must not answer: whose line is this. So it
// gets its own small palette, used only for names and never behind a status glyph, and the
// name is always printed beside the colour, so the colour is a shortcut and never the only
// carrier.
//
// Seven hues, Tailwind 700 on a light background and 400 on a dark one, the pairing the status
// colours use. Each is at least 4.5:1 on every theme's background, the ratio body text is held
// to, and at least twenty degrees from every other one: identity_test.go pins both.
//
// Never a verdict hue. PASS, FAIL and WARN keep their meaning wherever they appear, so a hue
// within twenty degrees of the active theme's shade of any of them is left out of that theme's
// set: an instance drawn in the orange a gold theme uses for WARN would read as a warning. At
// least five survive on every theme, which the test also pins.
var identityPalette = []AdaptiveColor{
	{Light: "#6d28d9", Dark: "#a78bfa"}, // violet
	{Light: "#a21caf", Dark: "#e879f9"}, // fuchsia
	{Light: "#be185d", Dark: "#f472b6"}, // pink
	{Light: "#c2410c", Dark: "#fb923c"}, // orange
	// lime-800 on light, not lime-700: #4d7c0f is only about 4.3:1 on a warm parchment
	// background, and identities are body text.
	{Light: "#3f6212", Dark: "#a3e635"}, // lime
	{Light: "#0f766e", Dark: "#2dd4bf"}, // teal
	{Light: "#0369a1", Dark: "#38bdf8"}, // sky
}

// verdictGap is how close, in degrees, an identity may sit to a verdict hue before it is left
// out: the threshold the status slots are held to among themselves.
const verdictGap = 20

// identitySet is the palette the active theme can use: every identity hue that is not within
// verdictGap of its PASS, FAIL or WARN. Compared on the shade that will render, which is the
// dark one unless the theme paints a light background.
func identitySet() []AdaptiveColor {
	dark := !active.Full() || active.Dark
	shade := func(c AdaptiveColor) string {
		if dark {
			return c.Dark
		}
		return c.Light
	}
	verdicts := []string{shade(ColorGreen), shade(ColorRed), shade(ColorYellow)}
	var out []AdaptiveColor
	for _, c := range identityPalette {
		ok := true
		for _, v := range verdicts {
			if hueApart(shade(c), v) < verdictGap {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, c)
		}
	}
	return out
}

// hueApart is the shorter way round the colour wheel between two #rrggbb colours, in degrees.
// A grey has no hue, so a grey against anything counts as far: it cannot be mistaken for a
// status colour by its hue.
func hueApart(a, b string) float64 {
	ha, oka := hueDegrees(a)
	hb, okb := hueDegrees(b)
	if !oka || !okb {
		return 180
	}
	d := math.Abs(ha - hb)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// hueDegrees is the HSV hue of a #rrggbb colour, and false for a grey or a malformed value.
func hueDegrees(hex string) (float64, bool) {
	if len(hex) != 7 || hex[0] != '#' {
		return 0, false
	}
	ri, gi, bi := rgb(hex)
	r, g, b := float64(ri)/255, float64(gi)/255, float64(bi)/255
	hi := math.Max(r, math.Max(g, b))
	lo := math.Min(r, math.Min(g, b))
	d := hi - lo
	if d == 0 {
		return 0, false
	}
	var h float64
	switch hi {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, true
}

// Identities assigns identity colours to one view's names.
//
// Stable and distinct. A name starts at the colour its hash picks, so the same source is the
// same colour from one run to the next, and moves to the next free colour when another name in
// the view already took it, so two sources on screen together are never one colour while
// there are colours left. The names are placed in sorted order, which makes the assignment a
// function of the set of names and not of the order the lines arrived in.
type Identities struct {
	colors []AdaptiveColor
	slot   map[string]int
}

// NewIdentities assigns colours to names from the active theme's set. Duplicates and empty
// names are ignored.
func NewIdentities(names ...string) Identities {
	uniq := map[string]bool{}
	for _, n := range names {
		if n != "" {
			uniq[n] = true
		}
	}
	sorted := make([]string, 0, len(uniq))
	for n := range uniq {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)

	ids := Identities{colors: identitySet(), slot: make(map[string]int, len(sorted))}
	if len(ids.colors) == 0 {
		return ids
	}
	taken := make([]bool, len(ids.colors))
	for _, n := range sorted {
		start := ids.hash(n)
		i := start
		for taken[i] {
			i = (i + 1) % len(ids.colors)
			if i == start {
				break
			}
		}
		taken[i] = true
		ids.slot[n] = i
	}
	return ids
}

func (ids Identities) hash(name string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return int(h.Sum32() % uint32(len(ids.colors)))
}

// Style is the colour of a name. A name the view did not declare gets the colour its hash
// picks, so it is still stable, only possibly shared. With no identity colour left, which no
// shipped theme reaches, a name is plain.
func (ids Identities) Style(name string) lipgloss.Style {
	if len(ids.colors) == 0 {
		ids.colors = identitySet()
		if len(ids.colors) == 0 {
			return lipgloss.NewStyle()
		}
	}
	i, ok := ids.slot[name]
	if !ok {
		i = ids.hash(name)
	}
	return PaletteStyle(ids.colors[i], AdaptiveColor{}, false)
}

// Render is the name in its colour.
func (ids Identities) Render(name string) string { return ids.Style(name).Render(name) }
