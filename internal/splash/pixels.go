package splash

import (
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"tailchess/internal/kit/fx"
	"tailchess/internal/kit/ui"
)

// rgb is an opaque colour.
type rgb struct{ r, g, b uint8 }

func parseHex(hex string) rgb {
	r, g, b, _ := lipgloss.Color(hex).RGBA()
	return rgb{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
}

func (c rgb) hex() string { return fmt.Sprintf("#%02x%02x%02x", c.r, c.g, c.b) }

// mix is the blend of two colours, f 0 giving a and 1 giving b.
func mix(a, b rgb, f float64) rgb {
	k := int(fx.Clamp01(f)*256 + 0.5)
	m := func(a, b uint8) uint8 { return uint8((int(a)*(256-k) + int(b)*k + 128) >> 8) }
	return rgb{m(a.r, b.r), m(a.g, b.g), m(a.b, b.b)}
}

// vivid reports whether the colour has a clear hue. The 256 colours have a fine ramp of greys and
// few steps of each hue, so a blend of a grey and a vivid colour lands on another hue there.
func (c rgb) vivid() bool { return max(c.r, c.g, c.b)-min(c.r, c.g, c.b) > 36 }

// far is the squared distance of two colours.
func (c rgb) far(d rgb) int {
	r, g, b := int(c.r)-int(d.r), int(c.g)-int(d.g), int(c.b)-int(d.b)
	return r*r + g*g + b*b
}

// pixel is a quarter of a cell. The zero pixel is empty: the terminal's own background.
type pixel struct {
	c  rgb
	on bool // the pixel has a colour
	// lit says whether the pixel is drawn when there is no colour to tell it from its
	// neighbours: the dark squares of the board and the knight's eye are not.
	lit bool
	// shade says that the pixel is a light square of the board. Without colour, a cell of four
	// such pixels is a light shade, so the squares show and the letters stay solid.
	shade bool
}

// grid is a picture of two pixel columns and two pixel rows to a cell.
type grid struct {
	w, h int
	px   []pixel
	// bg is the colour that an empty pixel most probably has on screen.
	bg rgb
	// flat is on with sixteen colours: a cell then shows colours of its pixels, never a blend.
	// plain is on with 256 colours or fewer: that is then the rule for a vivid colour.
	flat, plain bool
}

// grids are the pictures of earlier frames, for their memory. One holds the largest frame so
// far until the garbage collector takes it.
var grids = sync.Pool{New: func() any { return &grid{} }}

// newGrid is an empty picture of w by h cells. Give it back with free.
func newGrid(p palette, w, h int) *grid {
	g := grids.Get().(*grid)
	g.w, g.h, g.bg, g.flat, g.plain = 2*w, 2*h, p.bg, p.flat, p.plain
	if n := g.w * g.h; cap(g.px) < n {
		g.px = make([]pixel, n)
	} else {
		g.px = g.px[:n]
		clear(g.px)
	}
	return g
}

func (g *grid) free() { grids.Put(g) }

// at is the pixel at a place, or nil outside the picture.
func (g *grid) at(x, y int) *pixel {
	if x < 0 || y < 0 || x >= g.w || y >= g.h {
		return nil
	}
	return &g.px[y*g.w+x]
}

// colours are the colours of one cell. An empty one is the background of the terminal.
type colours struct {
	fg, bg       rgb
	hasFg, hasBg bool
}

// inkwell keeps the inks between frames: to format a colour costs more than to write it. An ink
// belongs to one colour profile. A splash has some thousands of them, the mark some hundreds.
var inkwell = struct {
	sync.Mutex
	depth colorprofile.Profile
	inks  map[colours]*fx.Ink
}{}

const inkLimit = 1 << 14

// quadrants are the blocks by the quarters that they fill: 1 upper left, 2 upper right, 4 lower
// left, 8 lower right.
var quadrants = [16]string{" ", "▘", "▝", "▀", "▖", "▌", "▞", "▛", "▗", "▚", "▐", "▜", "▄", "▙", "▟", "█"}

// splits are the ways to divide a cell into two colours. Each one leaves the lower right
// quarter to the background, because the other half of them are the same pictures. The first
// ones win a draw: a half block is the most regular one in a font.
var splits = [...]int{3, 5, 1, 2, 4, 7, 6}

// rows renders the grid, each row exactly w/2 cells and complete in itself: it opens its own
// colours and closes them, which is what lets Bubble Tea skip a row that did not change.
func (g *grid) rows() []string {
	mono := ui.Profile() <= colorprofile.ASCII
	well := &inkwell
	well.Lock()
	defer well.Unlock()
	if d := ui.Profile(); well.inks == nil || well.depth != d || len(well.inks) > inkLimit {
		well.depth, well.inks = d, map[colours]*fx.Ink{}
	}
	var b, run []byte
	out := make([]string, g.h/2)
	for r := range out {
		b, run = b[:0], run[:0]
		var cur colours
		flush := func() {
			if cur == (colours{}) || len(run) == 0 {
				b = append(b, run...)
			} else {
				k, ok := well.inks[cur]
				if !ok {
					k = cur.ink()
					well.inks[cur] = k
				}
				b = append(b, k.Paint(string(run))...)
			}
			run = run[:0]
		}
		up, down := g.px[2*r*g.w:][:g.w], g.px[(2*r+1)*g.w:][:g.w]
		for x := 0; x < g.w; x += 2 {
			// Most cells of a large terminal are empty.
			var k colours
			c := " "
			if up[x].on || up[x+1].on || down[x].on || down[x+1].on {
				q := [4]pixel{up[x], up[x+1], down[x], down[x+1]}
				if mono {
					c = monoCell(q)
				} else {
					k, c = g.cell(&q)
				}
			}
			if k != cur {
				flush()
				cur = k
			}
			run = append(run, c...)
		}
		flush()
		out[r] = string(b)
	}
	return out
}

// cell is the block and the two colours that come nearest to four pixels: each colour is the
// average of the quarters that it covers, and the division with the least error wins. A cell of
// one colour is a space on that colour, the cheapest cell for Bubble Tea and the terminal.
func (g *grid) cell(q *[4]pixel) (colours, string) {
	set := 0
	for i := range q {
		if q[i].on {
			set |= 1 << i
		}
	}
	switch {
	case set == 0:
		return colours{}, " "
	case set != 15:
		// The empty quarters have no colour to give, so the whole background of the cell is empty.
		// A quarter that is near to the background can be empty too.
		best, least, fg := 0, math.MaxInt, rgb{}
		for m := set; ; m = (m - 1) & set {
			c, e := g.blend(q, m)
			for rest := set &^ m; rest != 0; rest &= rest - 1 {
				e += q[bits.TrailingZeros(uint(rest))].c.far(g.bg)
			}
			if e < least {
				best, least, fg = m, e, c
			}
			if m == 0 {
				break
			}
		}
		if best == 0 {
			return colours{}, " "
		}
		return colours{fg: fg, hasFg: true}, quadrants[best]
	}
	if q[0].c == q[1].c && q[0].c == q[2].c && q[0].c == q[3].c {
		return colours{bg: q[0].c, hasBg: true}, " "
	}
	// A difference that no eye sees is not worth a block.
	const same = 4 * 3 * 2 * 2
	if c, e := g.blend(q, 15); e <= same {
		return colours{bg: c, hasBg: true}, " "
	}
	best := g.split(q)
	k := colours{hasFg: true, hasBg: true}
	k.fg, _ = g.blend(q, best)
	k.bg, _ = g.blend(q, 15&^best)
	return k, quadrants[best]
}

// split is the one of splits with the least error.
func (g *grid) split(q *[4]pixel) int {
	best := 0
	if g.flat || g.plain && (q[0].c.vivid() || q[1].c.vivid() || q[2].c.vivid() || q[3].c.vivid()) {
		least := math.MaxInt
		for _, m := range splits {
			_, e := g.blend(q, m)
			_, f := g.blend(q, 15&^m)
			if e+f < least {
				best, least = m, e+f
			}
		}
		return best
	}
	// For averages, the least error is the largest sum of |sum of a part|² / size of the part,
	// and that needs no second look at the pixels.
	type sums [3]int
	var sum [16]sums
	for m := 1; m < 16; m++ {
		c, rest := q[bits.TrailingZeros(uint(m))].c, sum[m&(m-1)]
		sum[m] = sums{rest[0] + int(c.r), rest[1] + int(c.g), rest[2] + int(c.b)}
	}
	size := func(m int) int {
		s := &sum[m]
		// Twelve is a multiple of each number of quarters, so the division is exact.
		return (s[0]*s[0] + s[1]*s[1] + s[2]*s[2]) * (12 / bits.OnesCount(uint(m)))
	}
	most := -1
	for _, m := range splits {
		if v := size(m) + size(15&^m); v > most {
			best, most = m, v
		}
	}
	return best
}

// blend is the one colour for the quarters in m, and its error.
func (g *grid) blend(q *[4]pixel, m int) (rgb, int) {
	var r, gr, b, n int
	own := g.flat
	for i := m; i != 0; i &= i - 1 {
		c := q[bits.TrailingZeros(uint(i))].c
		r, gr, b, n = r+int(c.r), gr+int(c.g), b+int(c.b), n+1
		own = own || g.plain && c.vivid()
	}
	if n == 0 {
		return rgb{}, 0
	}
	sum := func(c rgb) (e int) {
		for i := m; i != 0; i &= i - 1 {
			e += q[bits.TrailingZeros(uint(i))].c.far(c)
		}
		return e
	}
	if own {
		best, least := rgb{}, math.MaxInt
		for i := m; i != 0; i &= i - 1 {
			c := q[bits.TrailingZeros(uint(i))].c
			if e := sum(c); e < least {
				best, least = c, e
			}
		}
		return best, least
	}
	c := rgb{uint8((r + n/2) / n), uint8((gr + n/2) / n), uint8((b + n/2) / n)}
	return c, sum(c)
}

// monoCell is the cell of four pixels without colour: blocks for the lit pixels, a light shade
// for a cell of the board, and a space for all others.
func monoCell(q [4]pixel) string {
	m, shade := 0, true
	for i, p := range q {
		if p.lit {
			m |= 1 << i
		}
		shade = shade && p.shade
	}
	if m == 0 && shade {
		return "░"
	}
	return quadrants[m]
}

func (k colours) ink() *fx.Ink {
	of := func(c rgb) ui.AdaptiveColor {
		if ui.Profile() == colorprofile.ANSI256 {
			c = neutral(c)
		}
		h := c.hex()
		return ui.AdaptiveColor{Light: h, Dark: h, ANSI: sixteen(h)}
	}
	st := lipgloss.NewStyle()
	if k.hasFg {
		st = st.Foreground(of(k.fg).Color())
	}
	if k.hasBg {
		st = st.Background(of(k.bg).Color())
	}
	return fx.NewInk(st)
}

// neutral is c without its hue when it has nearly none. The nearest one of the 256 colours to a
// bluish grey can be a loud blue.
func neutral(c rgb) rgb {
	if c.vivid() {
		return c
	}
	v := uint8((3*int(c.r) + 6*int(c.g) + int(c.b)) / 10)
	return rgb{v, v, v}
}

// sixteen is the index of the sixteen terminal colours nearest to a colour of this picture:
// by hue first, then by brightness. The general conversion goes through the 256 colours and
// lands the greys of the board on blue.
func sixteen(hex string) string {
	c := lipgloss.Color(hex)
	r16, g16, b16, _ := c.RGBA()
	r, g, b := float64(r16)/0xffff, float64(g16)/0xffff, float64(b16)/0xffff
	hi, lo := max(r, g, b), min(r, g, b)
	if hi-lo < 0.18 || hi < 0.2 {
		switch {
		case hi < 0.24:
			return "0"
		case hi < 0.62:
			return "8"
		case hi < 0.9:
			return "7"
		}
		return "15"
	}
	// Each channel in the upper third of the range is on: red 1, green 2, blue 4. A third and
	// not a half, so that lime is green and not yellow.
	limit, idx := lo+(hi-lo)*2/3, 0
	for i, v := range []float64{r, g, b} {
		if v > limit {
			idx |= 1 << i
		}
	}
	if hi > 0.85 {
		idx += 8
	}
	return strconv.Itoa(idx)
}

// quant rounds a blend to sixteenths, so that a frame has some hundreds of colours and not some
// thousands.
func quant(f float64) float64 { return math.Round(fx.Clamp01(f)*16) / 16 }
