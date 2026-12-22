package board

import (
	"math"

	"tailchess/internal/chess"
	"tailchess/internal/kit/fx"
)

// The squares and the frame: wood in truecolor, one plain colour where the terminal has a palette.

// grainStep is how much one level of the grain changes the colour of a square, and grainLevels
// how many levels there are on each side of it. The grain must never compete with a highlight.
const (
	grainStep   = 0.024
	grainLevels = 3
	grainKinds  = 4 // how many different squares there are of each colour
)

// tileKey is a square as it is painted: its colour with the highlights in it, its size in pixels,
// its kind of grain and the piece that stands on it.
type tileKey struct {
	c     col
	n     int
	kind  int
	piece chess.Piece
}

// tileLimit bounds the squares that a palette keeps: a breathing square passes through several
// shades, and each of them is a square of its own.
const tileLimit = 512

// tile is a square in n by n pixels. Most of a board is the same in each frame, so a frame is
// mostly copies of these.
func (p *painter) tile(l Layout, pal *palette, key tileKey) []col {
	if t := pal.tiles[key]; t != nil {
		return t
	}
	n := key.n
	var out []col
	switch {
	case key.piece != chess.NoPiece:
		empty := key
		empty.piece = chess.NoPiece
		one := painter{flat: p.flat, w: l.SqW, h: l.SqH, px: append([]col(nil), p.tile(l, pal, empty)...)}
		one.shadow(l, pal, key.piece, 0, 0, 0)
		one.piece(l, pal, key.piece, 0, 0)
		out = one.px
	case p.flat:
		out = make([]col, n*n)
		for i := range out {
			out[i] = key.c
		}
	default:
		out = pal.grain(key.c, n, key.kind)
	}
	if len(pal.tiles) >= tileLimit {
		clear(pal.tiles)
	}
	pal.tiles[key] = out
	return out
}

func (p *palette) grain(c col, n, kind int) []col {
	out := make([]col, n*n)
	var shades [2*grainLevels + 1]col
	for i := range shades {
		shades[i] = shaded(c, grainStep*float64(i-grainLevels))
	}
	// A square is a tile of its own: light on the two edges towards the light, and a joint in
	// the shadow on the two others. A large tile has a softer second line inside the first.
	lit, dim := shaded(c, 0.2), shaded(c, -0.26)
	lit2, dim2 := shaded(c, 0.07), shaded(c, -0.09)
	size := float64(n)
	for y := range n {
		for x := range n {
			u, v := float64(x)/size, float64(y)/size
			// Long streaks along the ranks, which bend a little.
			bend := 0.12 * noise(u*1.6, v*1.2, uint64(kind)*7+1)
			g := 0.65*noise(u*1.3, (v+bend)*7, uint64(kind)*7+2) + 0.35*noise(u*2.6, (v+bend)*16, uint64(kind)*7+3)
			i := int(math.Floor((g-0.5)*2.6*(grainLevels+0.5)+0.5)) + grainLevels
			// The pores: short dark strokes along the grain, a few to a square.
			if n >= 16 && noise(u*3.1, (v+bend)*float64(n)*0.5, uint64(kind)*7+4) > 0.8 {
				i -= 2
			}
			k := shades[min(max(i, 0), 2*grainLevels)]
			switch {
			case y == n-1 || x == n-1:
				k = dim
			case y == 0 || x == 0:
				k = lit
			case n >= 24 && (y == n-2 || x == n-2):
				k = mix(k, dim2, 0.6)
			case n >= 24 && (y == 1 || x == 1):
				k = mix(k, lit2, 0.6)
			}
			out[y*n+x] = k
		}
	}
	return out
}

// shaded is a colour with more light (f above 0) or less.
func shaded(c col, f float64) col {
	if f < 0 {
		return mix(c, isRGB, -f)
	}
	return mix(c, isRGB|0xffffff, f)
}

// noise is smooth value noise, 0 to 1.
func noise(x, y float64, seed uint64) float64 {
	x0, y0 := math.Floor(x), math.Floor(y)
	at := func(dx, dy float64) float64 {
		return fx.HashFrac(uint64(x0+dx+64)<<16|uint64(y0+dy+64), seed)
	}
	ease := func(t float64) float64 { return t * t * (3 - 2*t) }
	u, v := ease(x-x0), ease(y-y0)
	top := at(0, 0)*(1-u) + at(1, 0)*u
	bot := at(0, 1)*(1-u) + at(1, 1)*u
	return top*(1-v) + bot*v
}

// frame paints the wood around the board, as wide as the coordinates that are written on it. The
// squares lie a little deeper than the wood: it throws a shadow on the left and above, and
// catches the light on the right. Below the board there is no line, since a character of the
// coordinates has a cell of one colour.
func (p *painter) frame(l Layout, pal *palette) {
	x0, y0 := cellW*(l.X-frameW), cellH*(l.Y-frameH)
	w, h := cellW*(8*l.SqW+2*frameW), cellH*(8*l.SqH+2*frameH)
	in := cellW * frameW // the first pixel of the squares, across and down
	dark, lit := shaded(pal.frame, -0.7), shaded(pal.frame, 0.26)
	for y := range h {
		for x := range w {
			c := pal.frame
			switch beside := y >= in-1 && y < h-in; {
			case beside && x == in-1, y == in-1 && x >= in && x < w-in:
				c = dark
			case beside && x == w-in:
				c = lit
			}
			p.set(x0+x, y0+y, c)
		}
	}
}

// kindOf spreads the kinds of grain over the board.
func kindOf(sq chess.Square) int { return int(fx.HashFrac(uint64(sq), 41) * grainKinds) }
