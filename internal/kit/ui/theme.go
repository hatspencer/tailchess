package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
)

// Themes.
//
// A theme is the whole palette, not an accent: the background the terminal is painted, the
// text drawn on it, the surface the bars sit on, the dim shade that separates supporting
// detail from findings, the five status colours, the accent, and the ramp the animations
// move through.
//
// Two kinds of theme live here and the difference matters.
//
// The default, "lime", and "violet" follow the terminal. They set no background, and every colour it does set is an
// adaptive light/dark pair, so it inherits whatever scheme the person already had open. That
// is why such a theme is an accent and nothing else: a theme that does not own the background
// cannot safely name a text colour, because it does not know what the text will sit on.
//
// Every other theme owns its background, and is only ever in force because someone chose it. It paints the terminal through OSC 11 (see
// background.go), pins every colour to one value rather than a pair, and declares Dark so
// that adaptive colours elsewhere in the program resolve against the theme's background
// instead of the terminal's. Owning the background is what makes a real theme possible: once
// the background is known, the text colour, the surfaces and the status shades can all be
// tuned to it.
//
// The status vocabulary keeps its meaning in every theme: PASS is the success slot, FAIL the
// failure slot, and so on, always in that role, always behind the same glyph. What a theme
// may change is the shade, so that a green on a near-black forest background is not the same
// green as on white paper. It may not change which slot means what. A transcript pasted into
// a ticket therefore still reads correctly for whoever opens it, and the glyph carries it on
// a sixteen-colour terminal and under NO_COLOR where the shade is gone anyway.
//
// One consequence of a theme owning its accent hue: in a green theme the accent and PASS are
// both green, and in a red theme the accent and FAIL are both red. That is inherent to
// wanting a green theme rather than an oversight. The glyphs are what distinguish them, which
// is the same thing that makes the palette survive a terminal with no colour at all.

// Theme is one colour scheme.
//
// A zero-valued colour means "not set by this theme": the shared palette value is used
// instead. That is how the two terminal-following themes get a full palette without naming
// a background they do not own.
type Theme struct {
	// Name is what the user types: lower case, one word.
	Name string
	// Summary is the one-line description in a theme listing.
	Summary string

	// Bg is the terminal background. Zero for a theme that follows the terminal's own,
	// and the flag that tells everything else which kind of theme this is: Full reports it.
	Bg AdaptiveColor
	// Dark is whether Bg is a dark background. Only meaningful when Bg is set, and it is
	// what InitColor uses as the background so that every adaptive colour in the rest of
	// the program resolves against the theme rather than the terminal.
	Dark bool
	// Fg is body text, Dim is supporting detail, Surface is the background of the bars
	// that frame a full-screen view.
	Fg      AdaptiveColor
	Dim     AdaptiveColor
	Surface AdaptiveColor

	// The status slots. Their meaning is fixed; only the shade belongs to the theme.
	Pass AdaptiveColor
	Fail AdaptiveColor
	Warn AdaptiveColor
	Info AdaptiveColor
	Step AdaptiveColor

	// Accent is the brand colour: the wordmark, the prompt, the active tab, the
	// selected row.
	Accent AdaptiveColor
	// OnAccent is text drawn on top of Accent.
	OnAccent AdaptiveColor
	// Link is the colour of a hyperlink's label, drawn bold (see StyleLink for why not
	// underlined).
	Link AdaptiveColor
	// Ramp is Accent from its darkest shade to white-hot: what the animations move
	// through. Eleven stops, and the one at fracRest must be Accent exactly on both
	// backgrounds — it is the shade every cell outside a moving highlight is painted in,
	// and a stop that merely resembles the accent makes the whole wordmark change colour
	// the instant a sweep begins. A test pins every theme to that.
	//
	// The terminal-following theme has a hand-tuned ramp, with a light and a dark side.
	// Every full theme builds one with ramp(), which interpolates and therefore cannot get
	// the resting stop wrong.
	Ramp []AdaptiveColor
}

// Full reports whether the theme owns its background, and therefore whether it paints the
// terminal and pins its colours rather than adapting to what is already there.
func (t Theme) Full() bool { return !t.Bg.IsZero() }

// ramp builds the eleven animation stops by interpolating dark to accent over the first
// five and accent to hot over the last seven, sharing the accent stop.
//
// Generated rather than written out, because eleven hand-picked stops per theme is a wall
// of hex in which the one stop that has to be exactly the accent is the easiest to get
// wrong, and getting it wrong makes the whole wordmark change colour when a sweep starts.
// Here that stop is the input, so it cannot drift.
func ramp(dark, accent, hot string) []AdaptiveColor {
	const rest = 4
	out := make([]AdaptiveColor, 11)
	for i := range out {
		switch {
		case i < rest:
			out[i] = fixed(mix(dark, accent, float64(i)/rest))
		case i == rest:
			out[i] = fixed(accent)
		default:
			out[i] = fixed(mix(accent, hot, float64(i-rest)/float64(len(out)-1-rest)))
		}
	}
	return out
}

// mix blends two #rrggbb colours, frac 0 giving a and 1 giving b.
//
// Blended per channel in sRGB rather than in linear light. Linear is the physically correct
// way to mix two colours, and it is the wrong one here: these stops are steps along a
// gradient a terminal will draw, and sRGB steps look evenly spaced to the eye, which is the
// only property that matters for an animation.
func mix(a, b string, frac float64) string {
	ar, ag, ab := rgb(a)
	br, bg, bb := rgb(b)
	blend := func(x, y int) int {
		v := float64(x) + (float64(y)-float64(x))*frac
		switch {
		case v < 0:
			return 0
		case v > 255:
			return 255
		}
		return int(v + 0.5)
	}
	return fmt.Sprintf("#%02x%02x%02x", blend(ar, br), blend(ag, bg), blend(ab, bb))
}

// rgb splits #rrggbb. A malformed value yields black, which is visible in the swatch
// listing rather than silent, and a test renders every theme's ramp.
func rgb(hex string) (int, int, int) {
	if len(hex) != 7 || hex[0] != '#' {
		return 0, 0, 0
	}
	v, err := strconv.ParseInt(hex[1:], 16, 64)
	if err != nil {
		return 0, 0, 0
	}
	return int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)
}

// DefaultTheme is the name of the theme in force when nothing has been chosen: the tool's own,
// set with SetDefaultTheme. The kit's lime until a tool sets one. "default" always resolves to
// it, whatever its name.
var DefaultTheme = builtinDefault

// builtinDefault is the name of the kit's own default, lime, which a tool with its own
// identity theme replaces.
const builtinDefault = "lime"

// defaultAlias is the name that always reaches the tool's default theme.
const defaultAlias = "default"

// aliases are names a theme used to answer to, so a stored preference written before a
// rename keeps resolving. Empty in the kit; a tool that retires or renames one of its own
// themes adds the old name with RegisterAlias (or Options.Aliases), and a test such as
// TestNoTwoFullThemesLookAlike keeps the set from growing near-duplicates that would need one.
var aliases = map[string]string{}

// RegisterAlias makes from reach the theme to, for a tool that retires a theme of its own and
// wants the name a user stored to keep working. A name that is a theme is left alone: an alias
// never shadows a real theme.
func RegisterAlias(from, to string) {
	from, to = strings.ToLower(strings.TrimSpace(from)), strings.ToLower(strings.TrimSpace(to))
	if _, taken := themes[from]; taken || from == "" || to == "" {
		return
	}
	aliases[from] = to
}

// Aliases is every former name and the theme it reaches, for a listing that wants to say where
// a retired name went.
func Aliases() map[string]string {
	out := make(map[string]string, len(aliases))
	for k, v := range aliases {
		out[k] = v
	}
	return out
}

// Lime is the kit's built-in default: it follows the terminal and sets a lime accent.
var Lime = themes[builtinDefault]

// Midnight is the painted counterpart of Lime: lime green on rich royal black.
var Midnight = themes["midnight"]

// Violet is the terminal-following theme: it paints nothing and changes only the accent.
var Violet = themes["violet"]

// themes is every theme by name. A map for lookup; Themes() gives the display order.
//
// Deliberately few: the default and violet, which follow the terminal, and four that paint it:
// midnight, forest and mono on dark backgrounds, paper on a light one. A tool adds its own with RegisterTheme or Options.Themes; the contrast
// and distinctness tests in theme_test.go hold every registered theme to the same floors.
var themes = map[string]Theme{
	builtinDefault: lime,
	"midnight":     midnight,
	"violet": {
		Name:    "violet",
		Summary: "follows your terminal, violet accent",
		// No background, no text colour, no status shades: this theme inherits the
		// terminal's scheme and changes only the accent.
		//
		// Violet-600 on light, violet-400 on dark: the same Tailwind pairing as the status
		// colours, and deliberately not one of them.
		Accent: AdaptiveColor{Light: "#7c3aed", Dark: "#a78bfa"},
		// White on the deep violet a light theme gets, near-black on the pale violet a
		// dark theme gets.
		OnAccent: AdaptiveColor{Light: "#ffffff", Dark: "#1e1b4b"},
		// Links follow the accent here: violet cannot be mistaken for a FAIL line, which
		// is the reason a red-accented theme moves them to blue.
		Link: AdaptiveColor{Light: "#7c3aed", Dark: "#a78bfa"},
		Ramp: []AdaptiveColor{
			{Light: "#2e1065", Dark: "#4c1d95"},
			{Light: "#4c1d95", Dark: "#5b21b6"},
			{Light: "#5b21b6", Dark: "#6d28d9"},
			{Light: "#6d28d9", Dark: "#8b5cf6"},
			{Light: "#7c3aed", Dark: "#a78bfa"}, // fracRest, and Accent exactly
			{Light: "#8b5cf6", Dark: "#b8a3fc"},
			{Light: "#a78bfa", Dark: "#c4b5fd"},
			{Light: "#c4b5fd", Dark: "#d4c8fe"},
			{Light: "#ddd6fe", Dark: "#ddd6fe"},
			{Light: "#ede9fe", Dark: "#ede9fe"},
			{Light: "#f5f3ff", Dark: "#f5f3ff"},
		},
	},

	// The full themes. Each paints its own background, so each names every colour.

	"forest": {
		Name:    "forest",
		Summary: "deep green on near-black bark, emerald accent",
		Bg:      fixed("#071512"), Dark: true,
		Fg: fixed("#d8e9df"), Dim: fixed("#6d9081"), Surface: fixed("#0e2a22"),
		// PASS is a lighter, yellower green than the accent's emerald. They are the same
		// hue family and that is unavoidable in a green theme; the ✔ is what separates
		// them, and STEP moves to indigo so that the one status colour left in the blue
		// half of the wheel does not sit next to the accent either.
		Pass: fixed("#5eeb9b"), Fail: fixed("#f87171"), Warn: fixed("#fbbf24"),
		Info: fixed("#22d3ee"), Step: fixed("#a5b4fc"),
		Accent: fixed("#34d399"), OnAccent: fixed("#042318"), Link: fixed("#7dd3fc"),
		Ramp: ramp("#052e1c", "#34d399", "#ecfdf5"),
	},
	"paper": {
		Name:    "paper",
		Summary: "black ink on off-white paper, blue accent",
		Bg:      fixed("#fbfaf7"), Dark: false,
		Fg: fixed("#22272e"), Dim: fixed("#6b7280"), Surface: fixed("#ecebe5"),
		// Every colour here is a 700-weight rather than a 400: on a near-white background
		// the bright shades every dark theme uses have almost no contrast, which is the
		// single most common way a "light mode" ends up unreadable.
		Pass: fixed("#15803d"), Fail: fixed("#b91c1c"), Warn: fixed("#a16207"),
		Info: fixed("#0e7490"), Step: fixed("#4338ca"),
		Accent: fixed("#1d4ed8"), OnAccent: fixed("#fbfaf7"), Link: fixed("#1d4ed8"),
		Ramp: ramp("#172554", "#1d4ed8", "#eff6ff"),
	},
	"mono": {
		Name:    "mono",
		Summary: "greyscale chrome on charcoal, only meaning is coloured",
		Bg:      fixed("#101317"), Dark: true,
		Fg: fixed("#d5dae1"), Dim: fixed("#6b7480"), Surface: fixed("#1b2027"),
		// The status colours are the only hues in the theme, and they are left at their
		// usual shades on purpose: with grey chrome there is nothing for them to clash
		// with, so this is the theme in which a verdict is hardest to miss.
		Pass: fixed("#4ade80"), Fail: fixed("#f87171"), Warn: fixed("#fbbf24"),
		Info: fixed("#22d3ee"), Step: fixed("#60a5fa"),
		Accent: fixed("#94a3b8"), OnAccent: fixed("#0b0e12"), Link: fixed("#60a5fa"),
		// A grey ramp is also the only one that survives a sixteen-colour terminal: every
		// hue ramp collapses to one flat ANSI colour there and stops animating, while grey
		// still has black, two greys and white to move through.
		Ramp: ramp("#334155", "#94a3b8", "#f8fafc"),
	},
}

// active is the theme in force. Set before InitColor builds the styles.
var active = themes[DefaultTheme]

// Themes lists every theme: the default first, then the dark themes, the light ones and the ones
// that follow the terminal, each group by name.
//
// Grouped rather than one alphabet, because dark or light is the first thing anyone choosing a
// theme decides, and in a single alphabet the light rows were scattered through the dark ones.
func Themes() []Theme {
	out := make([]Theme, 0, len(themes))
	for _, t := range themes {
		out = append(out, t)
	}
	group := func(t Theme) int {
		switch {
		case t.Name == DefaultTheme:
			return 0
		case t.Full() && t.Dark:
			return 1
		case t.Full():
			return 2
		}
		return 3
	}
	sort.Slice(out, func(i, j int) bool {
		if gi, gj := group(out[i]), group(out[j]); gi != gj {
			return gi < gj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ThemeNames is the names in Themes order, for completion and error messages.
func ThemeNames() []string {
	all := Themes()
	out := make([]string, len(all))
	for i, t := range all {
		out[i] = t.Name
	}
	return out
}

// LookupTheme finds a theme by name, case-insensitively, so `Forest` works as well as
// `forest`. "default" names the tool's default theme, whatever it is called, and a former
// name registered with RegisterAlias reaches the theme it became.
func LookupTheme(name string) (Theme, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if t, ok := themes[key]; ok {
		return t, true
	}
	if key == defaultAlias {
		key = DefaultTheme
	} else if to, ok := aliases[key]; ok {
		key = to
	}
	t, ok := themes[key]
	return t, ok
}

// SetDefaultTheme makes t the tool's own theme, the one in force when nothing has been chosen,
// listed first and reached by "default" too. The kit's lime stays registered only when t is
// lime itself.
//
// Called before InitColor builds the styles (Configure does). If the active theme was the
// previous default, t becomes active.
func SetDefaultTheme(t Theme) {
	if t.Name == "" {
		t.Name = defaultAlias
	}
	wasDefault := active.Name == DefaultTheme
	if DefaultTheme == builtinDefault && t.Name != builtinDefault {
		delete(themes, builtinDefault)
	}
	themes[t.Name] = t
	DefaultTheme = t.Name
	if wasDefault {
		active = t
	}
}

// RegisterTheme adds a theme a tool keeps for itself, beside the shared ones. A name already
// taken is replaced, which is how a tool overrides a shared palette.
func RegisterTheme(t Theme) { themes[t.Name] = t }

// ActiveTheme is the theme the styles were last built from.
func ActiveTheme() Theme { return active }

// SetTheme makes a theme current and rebuilds every style from it.
//
// It rebuilds rather than waiting for the next InitColor because the two are called
// from different places: the dispatcher sets the theme once at startup, and an interactive
// session sets it again when a command run inside it changes the preference. Either
// way the styles in force must be the theme's, so the rebuild belongs here.
//
// It also repaints the terminal, because a full theme's background is part of the theme
// and applying half of one would leave dark text on a light terminal.
func SetTheme(name string) error {
	t, ok := LookupTheme(name)
	if !ok {
		return fmt.Errorf("unknown theme %q. Themes: %s", name, strings.Join(ThemeNames(), ", "))
	}
	active = t
	// Never a terminal query from here: the dispatcher sets the configured theme before its
	// own InitColor has settled --json and --no-color. A background already learned is kept.
	initColor(lastNoColor, false)
	PaintTerminal()
	return nil
}

// applyTheme copies the active theme into the palette. Called from InitColor before
// the styles are built, so a style always reflects the theme in force.
//
// A colour the theme leaves zero keeps the shared value, which is how the two
// terminal-following themes get a full palette without naming a background.
func applyTheme() {
	ColorAccent = active.Accent
	ColorOnAccent = active.OnAccent
	ColorLink = active.Link
	AccentRamp = active.Ramp

	ColorGreen = or(active.Pass, baseGreen)
	ColorRed = or(active.Fail, baseRed)
	ColorYellow = or(active.Warn, baseYellow)
	ColorCyan = or(active.Info, baseCyan)
	ColorBlue = or(active.Step, baseBlue)
	ColorText = or(active.Fg, baseText)
	ColorGray = or(active.Dim, baseGray)
	ColorSurface = or(active.Surface, baseSurface)
	ColorBg = active.Bg
}

// or is the theme's colour when it set one, the shared palette's otherwise.
func or(themed, base AdaptiveColor) AdaptiveColor {
	if themed.IsZero() {
		return base
	}
	return themed
}

// Swatch renders a theme as one row for the theme listing: its name on a block of its accent,
// then its background, filled edge to edge, carrying the ramp, the five status glyphs in their
// own shades, a link label, body and dim text, and the summary.
//
// Painted as one continuous block rather than as coloured fragments on the terminal's own
// background, because the background is most of what a theme is. A listing that showed only
// accents was the reason this model was rebuilt: a light theme and a dark theme with the same
// accent produced the same swatch, so the one thing worth choosing between was the one thing
// not shown.
//
// A theme that follows the terminal is deliberately drawn without a filled row. That is the
// truth about it: it has no background of its own, and the gap in the listing is what says so.
//
// The badge is padded to the longest theme name, so a listing of several lines up as a column
// and the rows sit under each other, which is what makes them comparable.
func Swatch(t Theme) string { return SwatchReserving(t, 0) }

// SwatchReserving is Swatch narrowed by the columns a caller has already spent on the same row,
// for a listing that puts a marker or a badge in front of every swatch. Without it each row
// comes out that much wider than the budget, so the rows wrap on an eighty-column terminal.
func SwatchReserving(t Theme, reserve int) string {
	nameWidth := 0
	for _, name := range ThemeNames() {
		nameWidth = max(nameWidth, len(name))
	}
	badge := PaletteStyle(t.OnAccent, t.Accent, true).
		Render(" " + t.Name + strings.Repeat(" ", nameWidth-len(t.Name)) + " ")

	// Every segment carries the background itself rather than relying on an outer style: an
	// inner style ends with a full reset, which would cut an outer background short at the
	// first coloured cell. Same reason StyleSurface exists.
	bg := AdaptiveColor{}
	if t.Full() {
		bg = t.Bg
	}
	seg := func(fg AdaptiveColor) lipgloss.Style { return PaletteStyle(fg, bg, false) }

	var b strings.Builder
	b.WriteString(seg(AdaptiveColor{}).Render("  "))
	for _, c := range t.Ramp {
		b.WriteString(seg(c).Render("█"))
	}
	b.WriteString(seg(AdaptiveColor{}).Render("  "))
	// The five slots in the order they appear in a transcript, each behind the glyph that
	// carries the meaning when there is no colour at all.
	for _, s := range []struct {
		glyph string
		color AdaptiveColor
	}{
		{"✔", or(t.Pass, baseGreen)},
		{"✘", or(t.Fail, baseRed)},
		{"▲", or(t.Warn, baseYellow)},
		{"·", or(t.Info, baseCyan)},
		{"▸", or(t.Step, baseBlue)},
	} {
		b.WriteString(seg(s.color).Render(s.glyph + " "))
	}
	// Not underlined. Lip Gloss styles an underlined string one character
	// at a time to control where the line stops, so "link" would come out as four separate
	// escape sequences instead of one, x15 rows, for a cue the label already gives.
	b.WriteString(seg(t.Link).Render("link"))
	b.WriteString(seg(or(t.Fg, baseText)).Render("  Aa"))
	b.WriteString(seg(or(t.Dim, baseGray)).Render(" aa  "))

	// The summary is cut to what is left of the row rather than allowed to run past it.
	// Uncut, a long summary wraps, and a wrapped row of background colour reads as two
	// broken themes rather than as one that did not fit.
	room := swatchWidth() - reserve - ansi.StringWidth(badge) - ansi.StringWidth(b.String())
	b.WriteString(seg(or(t.Dim, baseGray)).Render(clip(t.Summary, room)))

	// Filled to the width so the row reads as the theme rather than as a stripe with a
	// ragged end. Measured rather than counted: the row is escape sequences and multi-byte
	// glyphs, and len() on that is not a column count.
	if t.Full() {
		if pad := swatchWidth() - reserve - ansi.StringWidth(badge) - ansi.StringWidth(b.String()); pad > 0 {
			b.WriteString(seg(AdaptiveColor{}).Render(strings.Repeat(" ", pad)))
		}
	}
	return badge + b.String()
}

// clip cuts a string to at most n cells, marking a cut with an ellipsis. Measured in cells, so
// a wide rune or an escape sequence cannot push the row past its budget.
func clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	return ansi.Truncate(s, n, "…")
}

// swatchWidth is how wide a swatch row is drawn.
//
// Four columns short of the terminal, which is the two-space indent the listing adds on the
// left plus the same again on the right so the rows do not touch the edge. Clamped at the
// bottom because a very narrow terminal should get a short row rather than a negative one, and
// at the top because a full-width row on a 300-column window is a wall of colour.
func swatchWidth() int {
	w := platform.TermCols() - 4
	switch {
	case w < 60:
		return 60
	case w > 120:
		return 120
	}
	return w
}
