package shell

import (
	"hash/fnv"
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

// The home page's effects: a starfield that drifts behind the hero, a comet that runs along the
// rule under it and along each card's top edge, a shimmer through the title. Every effect is a
// pure function of the clock, and at rest (no motion) each one settles on a still frame that
// reads the same.

// pens is the palette resolved to #rrggbb for the background in force.
type pens struct {
	bg, fg, dim, accent, pass, warn, fail string
	ramp                                  []string
	motion                                bool
}

func newPens(motion bool) pens {
	p := pens{
		bg: ui.Background(), fg: ui.Hex(ui.ColorText), dim: ui.Hex(ui.ColorGray),
		accent: ui.Hex(ui.ColorAccent), pass: ui.Hex(ui.ColorGreen), warn: ui.Hex(ui.ColorYellow),
		fail: ui.Hex(ui.ColorRed), motion: motion,
	}
	for _, c := range ui.AccentRamp {
		p.ramp = append(p.ramp, ui.Hex(c))
	}
	if len(p.ramp) == 0 {
		p.ramp = []string{p.dim, p.accent, p.fg}
	}
	return p
}

func (p pens) rampAt(f float64) string {
	return p.ramp[int(clamp01(f)*float64(len(p.ramp)-1)+0.5)]
}

func (p pens) glow(c string, level float64) string {
	if !isHex(p.bg) || !isHex(c) {
		return c
	}
	return ui.Mix(p.bg, c, clamp01(level))
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func isHex(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(s[1:], 16, 32)
	return err == nil
}

type cell struct {
	r    rune
	hex  string
	bold bool
}

func blank(w int) []cell {
	out := make([]cell, max(w, 0))
	for i := range out {
		out[i].r = ' '
	}
	return out
}

// ink is a style in one #rrggbb colour, converted to the profile in force (Lip Gloss v2 renders
// full fidelity and leaves downsampling to the writer), and no style at all with colour off, so
// a plain frame carries no escape.
func ink(hex string, bold bool) lipgloss.Style {
	if !ui.ColorEnabled() {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().Foreground(ui.HexColor(hex)).Bold(bold)
}

// paint renders cells, one style per run of equal colour, spaces unstyled.
func paint(cells []cell) string {
	var b, run strings.Builder
	hex, bold := "", false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		if hex == "" {
			b.WriteString(run.String())
		} else {
			b.WriteString(ink(hex, bold).Render(run.String()))
		}
		run.Reset()
	}
	for _, c := range cells {
		r, h, bo := c.r, c.hex, c.bold
		if r == 0 {
			r = ' '
		}
		if r == ' ' {
			h, bo = "", false
		}
		if h != hex || bo != bold {
			flush()
			hex, bold = h, bo
		}
		run.WriteRune(r)
	}
	flush()
	return b.String()
}

func hashOf(s string, i int) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s + strconv.Itoa(i)))
	return h.Sum32()
}

// starfield scatters slow drifting stars over grid.
func starfield(p pens, grid [][]cell, t float64) {
	h := len(grid)
	if h == 0 {
		return
	}
	w := len(grid[0])
	stars := []rune{'.', '·', '∘', '⋆'}
	for i := 0; i < w*h/18; i++ {
		hs := hashOf("star", i)
		bx := float64(hs%1000) / 1000 * float64(w)
		by := float64(hs/1000%1000) / 1000 * float64(h)
		vx := 0.3 + float64(hs/7%100)/100*0.8
		vy := 0.05 + float64(hs/13%100)/100*0.2
		x := math.Mod(bx+t*vx+0.5*math.Sin(t*0.7+float64(i)), float64(w))
		y := math.Mod(by-t*vy+float64(h)*100, float64(h))
		cx, cy := int(x), int(y)
		if cx < 0 || cy < 0 || cx >= w || cy >= h {
			continue
		}
		b := float64(hs%100) / 100
		if p.motion {
			b = 0.5 + 0.5*math.Sin(t*1.6+float64(hs%628)/100)
		}
		grid[cy][cx] = cell{r: stars[int(b*float64(len(stars)-1)+0.5)], hex: p.glow(p.rampAt(0.15+0.5*b), 0.18+0.5*b*b)}
	}
}

// glowRule is the rule under the hero with a comet running along it.
func glowRule(p pens, w int, t float64) string {
	cells := make([]cell, max(w, 0))
	head := math.Mod(t*22, float64(w+24)) - 12
	for x := range cells {
		cells[x] = cell{r: '─', hex: p.glow(p.dim, 0.7)}
		if !p.motion {
			continue
		}
		switch d := float64(x) - head; {
		case d <= 0 && d > -18:
			f := 1 + d/18
			cells[x] = cell{r: '━', hex: p.rampAt(0.3 + 0.6*f*f), bold: f > 0.8}
		case d > 0 && d < 2:
			cells[x] = cell{r: '━', hex: p.fg, bold: true}
		}
	}
	return paint(cells)
}

// shimmer runs a highlight through s, letter by letter.
func shimmer(p pens, s string, t float64, bold bool) string {
	cells := make([]cell, 0, len(s))
	i := 0
	for _, r := range s {
		f := 0.55
		if p.motion {
			f = 0.35 + 0.65*math.Pow(math.Max(0, math.Sin(t*1.3-float64(i)*0.28)), 3)
		}
		cells = append(cells, cell{r: r, hex: p.rampAt(f), bold: bold})
		i++
	}
	return paint(cells)
}

// spaced writes a word with a space between letters, the hero's title face.
func spaced(s string) string {
	rs := []rune(strings.ToUpper(s))
	parts := make([]string, len(rs))
	for i, r := range rs {
		parts[i] = string(r)
	}
	return strings.Join(parts, " ")
}

// card is a rounded box w by h: the title on the top edge with a comet along it, the tag at
// the right end of that edge, the lines inside clipped to the width.
func card(p pens, title, tag string, lines []string, w, h int, t float64, phase int) []string {
	if w < 8 || h < 2 {
		return fit(nil, max(w, 0), max(h, 0))
	}
	edge := p.glow(p.dim, 0.75)
	top := make([]cell, w)
	for x := range top {
		top[x] = cell{r: '─', hex: edge}
	}
	top[0].r, top[w-1].r = '╭', '╮'
	if p.motion {
		head := math.Mod(t*16+float64(phase)*29, float64(w+20)) - 10
		for x := range top {
			if d := float64(x) - head; d <= 0 && d > -12 {
				f := 1 + d/12
				top[x].hex, top[x].bold = p.rampAt(0.3+0.6*f), f > 0.75
			}
		}
	}
	label := " " + ink(p.rampAt(0.75), true).Render(title) + " "
	lw := ansi.StringWidth(label)
	right := ""
	if tag != "" {
		right = " " + tag + " "
	}
	rw := ansi.StringWidth(right)
	if 3+lw+rw+2 > w {
		right, rw = "", 0
	}
	row := paint(top[:2]) + label
	if rw > 0 {
		row += paint(top[2+lw:w-rw-2]) + right + paint(top[w-2:])
	} else {
		row += paint(top[min(w, 2+lw):])
	}
	out := []string{pad(row, w)}
	side := ink(edge, false).Render("│")
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out = append(out, side+" "+pad(l, w-4)+" "+side)
	}
	return append(out, ink(edge, false).Render("╰"+strings.Repeat("─", w-2)+"╯"))
}

// join lays cards side by side, row by row.
func join(cards ...[]string) []string {
	if len(cards) == 0 {
		return nil
	}
	out := make([]string, len(cards[0]))
	for i := range out {
		var b strings.Builder
		for _, c := range cards {
			if i < len(c) {
				b.WriteString(c[i])
			}
		}
		out[i] = b.String()
	}
	return out
}

// fit is exactly h rows of exactly w cells.
func fit(rows []string, w, h int) []string {
	out := make([]string, max(h, 0))
	for i := range out {
		r := ""
		if i < len(rows) {
			r = rows[i]
		}
		out[i] = pad(r, w)
	}
	return out
}

// pad clips or pads a styled string to w cells.
func pad(s string, w int) string {
	n := ansi.StringWidth(s)
	if n > w {
		return ansi.Truncate(s, max(w, 0), "")
	}
	return s + strings.Repeat(" ", w-n)
}
