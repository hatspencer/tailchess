package splash

import (
	"fmt"
	"math"
	"strconv"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"tailchess/internal/kit/fx"
	"tailchess/internal/kit/ui"
)

// pixel is one square of a frame. The zero pixel is empty: the terminal's own background.
type pixel struct {
	hex string
	// lit says whether the pixel is drawn when there is no colour to tell it from its
	// neighbours: the dark squares of the board and the knight's eye are not.
	lit bool
	// shade says that the pixel is a light square of the board. Without colour, a cell of two
	// such pixels is a light shade, so the squares show and the letters stay solid.
	shade bool
}

// grid is a picture of two pixel rows to a cell row.
type grid struct {
	w, h int
	px   []pixel
}

// grids are the pictures of earlier frames, for their memory. One holds the largest frame so
// far until the garbage collector takes it.
var grids = sync.Pool{New: func() any { return &grid{} }}

// newGrid is an empty picture. Give it back with free.
func newGrid(w, h int) *grid {
	g := grids.Get().(*grid)
	g.w, g.h = w, h
	if n := w * h; cap(g.px) < n {
		g.px = make([]pixel, n)
	} else {
		g.px = g.px[:n]
		clear(g.px)
	}
	return g
}

func (g *grid) free() { grids.Put(g) }

func (g *grid) set(x, y int, p pixel) {
	if x >= 0 && y >= 0 && x < g.w && y < g.h {
		g.px[y*g.w+x] = p
	}
}

// inkwell keeps the inks between frames: to format a colour costs more than to write it. An ink
// belongs to one colour profile. The colours are the blends of a few shades, so there are some
// hundreds of them.
var inkwell = struct {
	sync.Mutex
	depth colorprofile.Profile
	inks  map[[2]string]*fx.Ink
}{}

const inkLimit = 4096

// rows renders the grid, each row exactly w cells and complete in itself: it opens its own
// colours and closes them, which is what lets Bubble Tea skip a row that did not change. A cell
// of one colour is a space on that colour, the cheapest cell for Bubble Tea and the terminal.
func (g *grid) rows() []string {
	mono := ui.Profile() <= colorprofile.ASCII
	well := &inkwell
	well.Lock()
	defer well.Unlock()
	if d := ui.Profile(); well.inks == nil || well.depth != d || len(well.inks) > inkLimit {
		well.depth, well.inks = d, map[[2]string]*fx.Ink{}
	}
	var b, run []byte
	out := make([]string, g.h/2)
	for r := range out {
		b, run = b[:0], run[:0]
		var cur [2]string
		flush := func() {
			if cur == ([2]string{}) || len(run) == 0 {
				b = append(b, run...)
			} else {
				k, ok := well.inks[cur]
				if !ok {
					k = ink(cur[0], cur[1])
					well.inks[cur] = k
				}
				b = append(b, k.Paint(string(run))...)
			}
			run = run[:0]
		}
		for x := range g.w {
			t, u := g.px[2*r*g.w+x], g.px[(2*r+1)*g.w+x]
			var k [2]string
			c := " "
			switch {
			case mono:
				c = monoCell(t, u)
			case t.hex == "" && u.hex == "":
			case u.hex == "":
				k, c = [2]string{t.hex, ""}, "▀"
			case t.hex == "":
				k, c = [2]string{u.hex, ""}, "▄"
			case t.hex == u.hex:
				k = [2]string{"", t.hex}
			default:
				k, c = [2]string{t.hex, u.hex}, "▀"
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

// monoCell is the cell of two pixels without colour: blocks for the lit pixels, a light shade
// for a cell of the board, and a space for all others.
func monoCell(t, u pixel) string {
	switch {
	case t.lit && u.lit:
		return "█"
	case t.lit:
		return "▀"
	case u.lit:
		return "▄"
	case t.shade && u.shade:
		return "░"
	}
	return " "
}

func ink(fg, bg string) *fx.Ink {
	if ui.Profile() == colorprofile.ANSI256 {
		fg, bg = neutral(fg), neutral(bg)
	}
	st := lipgloss.NewStyle()
	if fg != "" {
		st = st.Foreground(ui.AdaptiveColor{Light: fg, Dark: fg, ANSI: sixteen(fg)}.Color())
	}
	if bg != "" {
		st = st.Background(ui.AdaptiveColor{Light: bg, Dark: bg, ANSI: sixteen(bg)}.Color())
	}
	return fx.NewInk(st)
}

// neutral is hex without its hue when it has nearly none. The 256 colours have a fine ramp of
// greys, but the nearest one to a bluish grey can be a loud blue.
func neutral(hex string) string {
	if hex == "" {
		return ""
	}
	r, g, b, _ := lipgloss.Color(hex).RGBA()
	r, g, b = r>>8, g>>8, b>>8
	if max(r, g, b)-min(r, g, b) > 36 {
		return hex
	}
	v := (3*r + 6*g + b) / 10
	return fmt.Sprintf("#%02x%02x%02x", v, v, v)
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

// blend is one use of mix.
type blend struct {
	a, b string
	f    float64
}

var blends = struct {
	sync.Mutex
	hex map[blend]string
}{hex: map[blend]string{}}

// mix is ui.Mix with a memory: a frame blends thousands of pixels from some dozens of shades,
// and to format a colour is most of the work.
func mix(a, b string, f float64) string {
	k := blend{a, b, f}
	blends.Lock()
	defer blends.Unlock()
	c, ok := blends.hex[k]
	if !ok {
		if len(blends.hex) >= inkLimit {
			clear(blends.hex)
		}
		c = ui.Mix(a, b, f)
		blends.hex[k] = c
	}
	return c
}

// quant rounds a blend to eighths, so that a frame has some dozens of colours and not some
// thousands.
func quant(f float64) float64 { return math.Round(fx.Clamp01(f)*8) / 8 }
