package ui

import "tailchess/internal/kit/tool"

// defaultWarn is the shared WARN shade the terminal-following themes inherit.
var defaultWarn = baseYellow

// Options is everything about the look that differs between tools. The tool passes it once,
// through Configure, before printing anything; every field is optional.
type Options struct {
	// Brand is the banner: the wordmark, the strip, the slogans and the tagline. Zero draws
	// the tool's own name in the box font (see BoxBrand).
	Brand Brand
	// DefaultTheme is the tool's own theme, in force when nothing has been chosen. Zero keeps
	// the kit's lime, Lime.
	DefaultTheme Theme
	// Themes are themes the tool keeps for itself beside the shared ones.
	Themes []Theme
	// Aliases are former names of the tool's own themes and the theme each now reaches, so a
	// stored choice survives a theme the tool renames or retires.
	Aliases map[string]string
	// Warn is the WARN shade the terminal-following themes inherit; a full theme always names
	// its own. Zero keeps yellow, #ca8a04 on light and #facc15 on dark. A tool whose accent
	// is amber or gold passes an orange (#c2410c / #fb923c), because an amber accent one
	// shade from a yellow WARN stops reading as a warning. Give it an ANSI pick as well
	// (ANSI: "3"): without one, a sixteen-colour terminal gets the hex's nearest index, which
	// for an orange is red, and a warning that renders as FAIL's colour is worse than none.
	Warn AdaptiveColor
	// Reveal is how the wordmark comes onto the screen where animation is allowed. Zero
	// keeps RevealCondense; RevealDecode decodes it out of falling glyphs.
	Reveal RevealStyle
}

// Configure applies o and rebuilds the styles, so a style read after it is the tool's.
//
// Order matters: the brand, the default theme, the extra themes, the aliases and the WARN
// shade all feed the palette that InitColor builds the styles from at the end.
func Configure(o Options) {
	if !o.Brand.IsZero() {
		SetBrand(o.Brand)
	}
	if o.DefaultTheme.Name != "" || !o.DefaultTheme.Accent.IsZero() {
		SetDefaultTheme(o.DefaultTheme)
	}
	for _, t := range o.Themes {
		RegisterTheme(t)
	}
	for from, to := range o.Aliases {
		RegisterAlias(from, to)
	}
	SetRevealStyle(o.Reveal)
	baseYellow = defaultWarn
	if !o.Warn.IsZero() {
		baseYellow = o.Warn
	}
	// No terminal query here: Configure runs from the tool's init, before the dispatcher
	// knows whether this run is --json, --no-color or piped. The dispatcher's InitColor is the
	// one call allowed to ask.
	initColor(lastNoColor, false)
}

// The colour decisions read the tool's environment variables (<PREFIX>_FORCE_COLOR, the
// profile a parent handed down), so they are made again once the tool is known.
func init() {
	tool.OnSet(func() {
		envNames()
		initColor(lastNoColor, false)
	})
}
