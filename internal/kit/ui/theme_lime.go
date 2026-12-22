package ui

// lime is the kit's default: a lime accent on whatever the terminal already looks like.
//
// The default follows the terminal rather than painting it. Repainting someone's terminal
// background is a strong move for a tool they did not ask to restyle their window: it
// changes the colours of everything else in the scrollback, it fights a carefully chosen
// terminal scheme, and on a terminal that ignores OSC 11 only half of it arrives. So the
// default sets an accent and nothing else, as an adaptive light/dark pair, and the painted
// look is a theme people choose (midnight below, or any other full theme).
//
// Lime-800 on light, lime-400 on dark: lime-700 is only about 4.3:1 on a warm light
// background. Links are blue rather than the accent, because a green link next to a green
// PASS reads as another verdict.
var lime = Theme{
	Name:     builtinDefault,
	Summary:  "follows your terminal, lime accent, the default",
	Accent:   AdaptiveColor{Light: "#3f6212", Dark: "#a3e635"},
	OnAccent: AdaptiveColor{Light: "#ffffff", Dark: "#1a2e05"},
	Link:     AdaptiveColor{Light: "#1d4ed8", Dark: "#93c5fd"},
	Ramp:     adaptiveRamp(ramp("#1a2e05", "#3f6212", "#f7fee7"), ramp("#243f0a", "#a3e635", "#f7fee7")),
}

// adaptiveRamp pairs a ramp for light backgrounds with one for dark, stop by stop, for a
// terminal-following theme. Both come from ramp(), so the resting stop is the accent on
// either side.
func adaptiveRamp(light, dark []AdaptiveColor) []AdaptiveColor {
	out := make([]AdaptiveColor, len(light))
	for i := range light {
		out[i] = AdaptiveColor{Light: light[i].Light, Dark: dark[i].Dark}
	}
	return out
}

// midnight is lime green on a rich royal black: the painted counterpart of the default, for
// someone who wants the whole look. Choosing it repaints the terminal (OSC 11) for the run and
// hands the background back afterwards (background.go).
//
// The background is a near-black with a royal blue-purple undertone rather than a true black,
// which is what lets lime read as a jewel colour instead of a terminal from 1985: on #000 a
// saturated lime glares, on a black with a little indigo in it the same lime sits. The surface
// is one step up the same indigo, so the bars read as part of the room.
//
// The accent is Tailwind lime-400, the ramp climbs from a mossy dark lime through the accent to
// a lime-50 white-hot. Everything else steps around it. PASS is a cooler green, sixty degrees
// from the lime, so a verdict never reads as more chrome; WARN is orange rather than amber, because a
// yellow one hue from lime is not a second colour; FAIL is rose, INFO cyan, STEP a royal
// lavender that echoes the background, and links are a soft periwinkle blue. Dim is a
// lavender grey, the background's undertone again, at a ratio that reads as supporting text.
//
// TestMidnightContrast measures every one of them against the background, as
// TestFullThemeContrastIsLegible does for every full theme.
var midnight = Theme{
	Name:    "midnight",
	Summary: "lime green on rich royal black, painted",
	Bg:      fixed("#0c0a1f"), Dark: true,
	Fg: fixed("#e7e9f5"), Dim: fixed("#8b88b0"), Surface: fixed("#1a1638"),
	Pass: fixed("#4ade80"), Fail: fixed("#fb7185"), Warn: fixed("#fb923c"),
	Info: fixed("#22d3ee"), Step: fixed("#c4b5fd"),
	Accent: fixed("#a3e635"), OnAccent: fixed("#0c0a1f"), Link: fixed("#93c5fd"),
	Ramp: ramp("#243f0a", "#a3e635", "#f7fee7"),
}
