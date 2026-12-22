package ui

import "sync/atomic"

// Helpers for packages that draw their own effects (the fx drawing kit, a tool's own
// full-screen views) and need the palette as numbers rather than as styles: to interpolate
// between two stops, to check a contrast, or to know when a cache of styles built from the
// palette has gone stale.

// paletteVersion counts palette rebuilds. InitColor bumps it, so every theme switch and every
// colour-profile change moves it.
var paletteVersion atomic.Uint64

// PaletteVersion changes whenever the palette or the colour profile does. A cache of styles
// derived from the palette is valid exactly as long as this number is unchanged.
func PaletteVersion() uint64 { return paletteVersion.Load() }

// Motion reports whether a wide, continuous effect may be drawn: AnimEnabled with a slow link
// taken into account. Glyph-sized effects should keep asking AnimEnabled alone.
func Motion() bool { return motion() }

// SurfaceMotion reports whether a full-screen surface may move: Motion, and the tool animates
// its surface (PartSurface). A surface asks this before it starts its frame clock.
func SurfaceMotion() bool { return motion() && PartAnimates(PartSurface) }

// Background is the colour effects are drawn on: the theme's background when it paints one,
// otherwise a typical dark or light terminal, slightly lifted off pure black and white so a
// contrast check against it errs strict. Use it to blend a glow toward nothing.
func Background() string {
	if active.Full() {
		return Hex(active.Bg)
	}
	if HasDarkBackground() {
		return "#1e1e1e"
	}
	return "#f5f5f5"
}

// Mix blends two #rrggbb colours in sRGB, frac 0 giving a and 1 giving b.
func Mix(a, b string, frac float64) string { return mix(a, b, frac) }

// Contrast is the WCAG contrast ratio between two #rrggbb colours, 1 to 21.
func Contrast(a, b string) float64 { return fxContrast(a, b) }

// Luminance is the WCAG relative luminance of a #rrggbb colour, 0 for black and 1 for white.
func Luminance(hex string) float64 { return fxLuminance(hex) }

// RampRest is the index of the ramp stop that equals the accent in a ramp of n stops: the
// resting shade every animated surface returns to.
func RampRest(n int) int {
	if n <= 1 {
		return 0
	}
	return int(fracRest*float64(n-1) + 0.5)
}
