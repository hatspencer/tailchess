package fx

import (
	"strings"

	"charm.land/lipgloss/v2"

	"tailchess/internal/kit/ui"
)

// Ink is one style reduced to the bytes it wraps text in, so painting a cell is two string
// concatenations rather than a style render.
type Ink struct {
	pre, suf string
}

// NewInk captures a style's wrapping. Only valid for styles without width, padding or borders.
func NewInk(st lipgloss.Style) *Ink {
	s := st.Render("X")
	i := strings.IndexByte(s, 'X')
	if i < 0 {
		return &Ink{}
	}
	return &Ink{pre: s[:i], suf: s[i+1:]}
}

// Paint wraps s. A nil ink paints nothing, which is what an unlit cell is.
func (k *Ink) Paint(s string) string {
	if k == nil || s == "" {
		return s
	}
	return k.pre + s + k.suf
}

// FgInks builds one ink per hex, optionally bold and optionally over a background.
//
// Each colour is downsampled to the profile ui decided on, and with colour off every ink is
// empty, bold included: Lip Gloss v2 renders whatever it is given at full fidelity, so an ink
// built from a raw colour would put truecolor escapes into a pipe.
func FgInks(hexes []string, bold bool, bg string) []*Ink {
	out := make([]*Ink, len(hexes))
	for i, h := range hexes {
		st := lipgloss.NewStyle()
		if ui.ColorEnabled() {
			st = st.Foreground(ui.HexColor(h)).Bold(bold)
			if bg != "" {
				st = st.Background(ui.HexColor(bg))
			}
		}
		out[i] = NewInk(st)
	}
	return out
}

// At picks the shade at fraction f of a ramp of inks, clamped.
func At(inks []*Ink, f float64) *Ink {
	if len(inks) == 0 {
		return nil
	}
	return inks[int(Clamp01(f)*float64(len(inks)-1)+0.5)]
}

// BestOn is whichever candidate contrasts more with bg.
func BestOn(bg string, candidates ...string) string {
	best, score := "#ffffff", -1.0
	for _, c := range candidates {
		if len(c) != 7 {
			continue
		}
		if s := ui.Contrast(c, bg); s > score {
			best, score = c, s
		}
	}
	return best
}

// GlowStops picks the ramp stops a gradient may use against bg: the accent, up to two legible
// stops on its cool side, and every contiguous legible stop on its hot side. Hot is whichever
// direction from the accent keeps contrast longer, which is brighter on a dark background and,
// for a ramp that washes out on paper, deeper. coolEnd is the dimmest stop on the cool side,
// legible or not, for ambient particles.
func GlowStops(ramp []string, accent, bg, text string) (stops []string, restAt int, coolEnd string) {
	rest := ui.RampRest(len(ramp))
	legible := func(i int) bool { return ui.Contrast(ramp[i], bg) >= 3 }
	count := func(dir int) int {
		n := 0
		for i := rest + dir; i >= 0 && i < len(ramp) && legible(i); i += dir {
			n++
		}
		return n
	}
	up, down := count(1), count(-1)
	dir := 1
	if down > up {
		dir = -1
	}
	if dir == 1 {
		coolEnd = ramp[0]
	} else {
		coolEnd = ramp[len(ramp)-1]
	}

	var cool []string
	for i, n := rest-dir, 0; i >= 0 && i < len(ramp) && n < 2 && legible(i); i, n = i-dir, n+1 {
		cool = append([]string{ramp[i]}, cool...)
	}
	stops = append(stops, cool...)
	restAt = len(stops)
	stops = append(stops, accent)
	for i := rest + dir; i >= 0 && i < len(ramp) && legible(i); i += dir {
		stops = append(stops, ramp[i])
	}
	if len(stops) == restAt+1 {
		// Nothing hotter is legible: brighten toward the body text instead, so a sweep still
		// has somewhere to go.
		stops = append(stops, ui.Mix(accent, text, 0.6))
	}
	return stops, restAt, coolEnd
}

// Interpolate spreads stops evenly over n shades.
func Interpolate(stops []string, n int) []string {
	out := make([]string, n)
	if len(stops) == 0 {
		return out
	}
	if len(stops) == 1 || n == 1 {
		for i := range out {
			out[i] = stops[0]
		}
		return out
	}
	for i := range out {
		f := float64(i) / float64(n-1) * float64(len(stops)-1)
		lo := int(f)
		if lo >= len(stops)-1 {
			lo = len(stops) - 2
		}
		out[i] = ui.Mix(stops[lo], stops[lo+1], f-float64(lo))
	}
	return out
}

// Fade is n shades from c blended with bg at floor up to c itself.
func Fade(bg, c string, floor float64, n int) []string {
	out := make([]string, n)
	for i := range out {
		f := 1.0
		if n > 1 {
			f = float64(i) / float64(n-1)
		}
		out[i] = ui.Mix(bg, c, floor+(1-floor)*f)
	}
	return out
}

// HeatHex is the heat colour at position f along a bar: pass for the first stretch, through
// warn, to fail at the far end.
func HeatHex(pass, warn, fail string, f float64) string {
	switch {
	case f < 0.4:
		return pass
	case f < 0.68:
		return ui.Mix(pass, warn, (f-0.4)/0.28)
	case f < 0.9:
		return ui.Mix(warn, fail, (f-0.68)/0.22)
	}
	return fail
}

// Lift raises a gradient position toward the hottest shade by amount 0..1.
func Lift(pos, amount float64) float64 {
	if amount <= 0 {
		return pos
	}
	if amount > 1 {
		amount = 1
	}
	return pos + (1-pos)*amount
}
