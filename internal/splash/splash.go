// Package splash draws the start-up splash of tchess and the wordmark that stays behind as
// the launcher's header.
//
// The mark is a position on one rank of a chessboard: each letter of the name is a piece on
// its own square. art.go has the drawings.
//
// The splash: the board rolls out from the middle of the name's rank, the letters move to
// their squares the way chess pieces move, and a knight hops home over them. Where he lands,
// a wave of light runs through the word and the tagline appears.
//
// There is no clock and no state here. Every picture is a pure function of the size and the
// elapsed time, so a caller can show any moment of it, and the end of it when nothing moves.
package splash

import (
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"

	"tailchess/internal/app"
	"tailchess/internal/kit/fx"
	"tailchess/internal/kit/ui"
)

// Duration is how long the splash plays. From then on, Frame returns its last picture.
const Duration = 2600 * time.Millisecond

// Tick is a good interval between two frames of the splash.
const Tick = 33 * time.Millisecond

// TickFor is Tick for a terminal of w by h cells. Most cells of the splash change in a frame, so
// a very large terminal gets fewer of them. The splash is too short to measure its own time.
func TickFor(w, h int) time.Duration {
	switch cells := w * h; {
	case cells > 120_000:
		return 2 * Tick
	case cells > 60_000:
		return Tick * 3 / 2
	}
	return Tick
}

// The smallest terminal that the splash has room in.
const (
	minMargin = 2
	MinHeight = 16
)

// The timeline, in seconds.
const (
	boardFrom, boardTo   = 0.0, 0.75  // the board rolls out
	lettersFrom, stagger = 0.25, 0.07 // the letters start, one after the other
	letterFor            = 0.45       // one letter's move
	coolFor              = 0.35       // from hot to its own colour
	hopFrom, hopFor      = 1.02, 0.3  // the knight's three hops
	home                 = hopFrom + 3*hopFor
	sweepFor             = 0.55 // the wave that his landing starts
	tagFrom, tagFor      = home + 0.05, 0.4
)

// Fits reports whether the splash has room in a terminal of w by h cells.
func Fits(w, h int) bool { return w >= markW+2*minMargin && h >= MinHeight }

// Frame is the splash at the elapsed time: exactly h rows of exactly w cells. A terminal it
// does not fit in gets blank rows, never a clipped picture.
func Frame(w, h int, elapsed time.Duration) []string {
	if !Fits(w, h) {
		return fx.BlankLines(max(w, 0), h)
	}
	t := min(max(elapsed, 0), Duration).Seconds()
	p := newPalette()
	g := newGrid(p, w, h)
	defer g.free()

	// The mark is a little below the middle, because the knight needs the room above it and
	// the board and the tagline the room below. Its top is an even pixel row, like in the
	// header, so the header has the same cells as the last frame.
	depth := min(14, h/2)
	bottom := max((h+(markH-depth)/4)/2*2, 14) + 2
	top := bottom - markH
	x0 := (w - markW) / 2

	drawBoard(g, p, x0, top, depth, t)
	drawLetters(g, p, x0, top+rankY0, t)
	drawKnight(g, p, x0, top, t)

	rows := g.rows()
	tag := app.Tagline
	if f := quant((t - tagFrom) / tagFor); f > 0 {
		at := min((bottom+depth)/2+1, h-1)
		left := (w - len(tag)) / 2
		text := colours{fg: mix(p.bg, p.dim, f), hasFg: true}.ink().Paint(tag)
		rows[at] = strings.Repeat(" ", left) + text + strings.Repeat(" ", w-left-len(tag))
	}
	return rows
}

// View is Frame as one string.
func View(w, h int, elapsed time.Duration) string {
	return strings.Join(Frame(w, h, elapsed), "\n")
}

// palette is the theme's colours in the roles of the picture.
type palette struct {
	bg, text, dim, accent, hot rgb
	// white is the body of the white pieces: near to the text, with room for a highlight.
	white             rgb
	light, dark, glow rgb // the squares of the board, and one that just arrived
	// flat is on with sixteen colours: a shade is a jump to another colour there, so every
	// part of the picture keeps one, and an edge is a yes or a no.
	flat bool
	// plain is on when the accent has no usable shades: the colour depth is not true colour.
	plain bool
}

var black, white = rgb{}, rgb{255, 255, 255}

func newPalette() palette {
	bg, text := ui.Background(), ui.Hex(ui.ColorText)
	p := palette{
		bg: parseHex(bg), text: parseHex(text),
		dim: parseHex(ui.Hex(ui.ColorGray)), accent: parseHex(ui.Hex(ui.ColorAccent)),
		flat:  ui.Profile() == colorprofile.ANSI,
		plain: ui.Profile() < colorprofile.TrueColor,
	}
	p.hot = p.text
	if n := len(ui.AccentRamp); n > 0 {
		// The ramp ends in near-white, which is no highlight on a light background.
		p.hot = parseHex(fx.BestOn(bg, ui.Hex(ui.AccentRamp[n-1]), ui.Hex(ui.AccentRamp[0])))
	}
	// The squares are near to the background, so the two colours of the letters are clear on
	// the two colours of the squares.
	p.light = mix(p.bg, p.dim, 0.45)
	p.dark, p.glow = mix(p.bg, p.accent, 0.22), p.hot
	if p.plain {
		// The 256 colours have no dark tints, only greys: a tinted square comes out olive
		// at one brightness and green at the next.
		p.dark, p.glow = mix(p.bg, p.dim, 0.2), p.text
	}
	p.white = mix(p.text, p.bg, 0.12)
	if p.flat {
		p.white = p.text
	}
	return p
}

// tone is c, lighter for an f to 1 and darker for an f to -1.
func tone(c rgb, f float64) rgb {
	if f > 0 {
		return mix(c, white, f)
	}
	return mix(c, black, -f)
}

// square is the colour of a square of the board at the point u, v of it. The light comes from
// the upper left, so these edges are lighter and the two others are darker.
func (p palette) square(isLight bool, u, v float64) rgb {
	c := p.dark
	if isLight {
		c = p.light
	}
	switch {
	case p.flat:
		return c
	case v > tileH-1 || u > tileW-.5:
		return tone(c, -0.16)
	case v < 1 || u < .5:
		return tone(c, 0.1)
	}
	return tone(c, 0.04-0.012*v)
}

// The board around the rank of the word: how far it goes above the rank and to its sides
// before it is the background again.
const (
	boardAbove = tileH
	boardSide  = 18
)

// drawBoard draws the board from above. The rank of the word has its full colours below the
// word. The other squares fade with their distance from it: one rank above, and depth pixel
// rows below.
func drawBoard(g *grid, p palette, x0, top, depth int, t float64) {
	left, y0 := x0+rankX0, top+rankY0
	// The board is the background again before the edge of the screen cuts it.
	sideL, sideR := float64(min(boardSide, left+1)), float64(min(boardSide, g.w/2-left-rankW+1))
	type column struct {
		file int
		in   float64 // the point in the square
		far  float64 // from the middle of the word, in the time of the animation
		fade float64
	}
	cols := make([]column, g.w)
	for x := range cols {
		at := float64(x)/2 + .25 - float64(left)
		file := floorDiv(x-2*left, 2*tileW)
		c := column{file: file, in: at - float64(file*tileW), far: math.Abs(float64(file)-float64(len(word)/2)) / 9, fade: 1}
		switch {
		case at < 0:
			c.fade = 1 + at/sideL
		case at > float64(rankW):
			c.fade = 1 - (at-float64(rankW))/sideR
		}
		cols[x] = c
	}
	for y := max(y0-boardAbove, 0); y < min(y0+tileH+depth, g.h); y++ {
		rank, down := floorDiv(y-y0, tileH), 1.0
		switch {
		case rank < 0:
			down = 0.4 * float64(y-y0+boardAbove+1) / (boardAbove + 1)
		case rank > 0:
			down = 0.65 * (1 - float64(y-y0-tileH)/float64(depth+1))
		}
		for x, col := range cols {
			fade := quant(down * col.fade)
			if fade <= 0 {
				continue
			}
			// Square by square from the middle of the word outwards, one rank after the other.
			far := col.far + math.Abs(float64(rank))*0.1
			u := (t - boardFrom - (boardTo-boardFrom-0.2)*far) / 0.2
			if u <= 0 {
				continue
			}
			px, file := g.at(x, y), col.file
			isLight := lightSquare(file, rank)
			// Without colour, a light square is a shade: the squares of the word, and the
			// squares below them. The header has the first, so the two pictures agree.
			shade := isLight && (fade == 1 || rank > 0 && fade > 0.2)
			if p.flat {
				if shade {
					*px = pixel{c: p.light, on: true, shade: true}
				}
				continue
			}
			c := p.square(isLight, col.in, float64(y-y0-rank*tileH)+.5)
			// A square arrives bright and settles.
			if u < 1 {
				c = mix(p.glow, c, 0.5+0.5*quant(u))
			}
			*px = pixel{c: mix(p.bg, c, fade), on: true, shade: shade}
		}
	}
}

// drawRank draws the squares of the word, settled, with the mark's left edge at x0 and its
// top at top.
func (p palette) drawRank(g *grid, x0, top int) {
	for i := range len(word) {
		isLight := lightSquare(i, 0)
		if p.flat && !isLight {
			continue
		}
		for y := range tileH {
			for x := range 2 * tileW {
				if px := g.at(2*(x0+rankX0+i*tileW)+x, top+rankY0+y); px != nil {
					*px = pixel{c: p.square(isLight, float64(x)/2+.25, float64(y)+.5), on: true, shade: isLight}
				}
			}
		}
	}
}

// floorDiv is a/b rounded down, also for a negative a.
func floorDiv(a, b int) int {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}

// approach is where a letter comes from, as an offset from its place, u of the way through
// its move. The moves are those of the pieces, in whole squares, one for each letter. The
// first four letters have the moves of their own forms: rook, bishop, pawn and knight.
func approach(i int, u float64) (dx, dy float64) {
	r := 1 - fx.EaseOut(u)
	switch i {
	case 0: // a rook along the rank
		return -5 * tileW * r, 0
	case 1, 6: // a bishop
		return 3 * tileW * r, -3 * tileH * r
	case 2: // a pawn, two squares ahead from its own side
		return 0, 2 * tileH * r
	case 4: // a bishop from the other side
		return -3 * tileW * r, -3 * tileH * r
	case 3, 5, 7: // a knight: two along, then one down
		side := 2.0 * tileW
		if i == 5 {
			side = -side
		}
		return side * (1 - fx.EaseInOut(u/0.55)), -tileH * (1 - fx.EaseInOut((u-0.45)/0.55))
	}
	return 5 * tileW * r, 0 // the other rook
}

func drawLetters(g *grid, p palette, x0, y0 int, t float64) {
	start := func(i int) float64 { return lettersFrom + stagger*float64(i) }
	// Two echoes behind a moving letter show the way it came. They are behind every letter.
	for e := 2; e > 0; e-- {
		for i, l := range letters {
			u := (t - start(i)) / letterFor
			v := u - 0.12*float64(e)
			if u >= 1 || v <= 0 {
				continue
			}
			dx, dy := approach(i, v)
			f := 0.5 / float64(e)
			if p.flat {
				g.draw(l.sprite(), float64(x0+l.x)+dx, float64(y0)+dy, 1, func(texel, float64, float64) (rgb, bool) {
					return mix(p.bg, p.side(l), f), false
				})
				continue
			}
			g.draw(l.sprite(), float64(x0+l.x)+dx, float64(y0)+dy, f, func(texel, float64, float64) (rgb, bool) {
				return p.side(l), false
			})
		}
	}
	for i, l := range letters {
		u := (t - start(i)) / letterFor
		if u <= 0 {
			continue
		}
		if u < 1 {
			// A piece in the air has its shadow farther away.
			dx, dy := approach(i, u)
			p.drawLetter(g, l, float64(x0)+dx, float64(y0)+dy, 1+1.5*(1-u), nil)
			continue
		}
		heat := 0.8 * quant(1-(t-start(i)-letterFor)/coolFor)
		dip := 0.0
		if landed := t - hopLanding(i); landed >= 0 && landed < 0.12 {
			dip = 1 // the knight stands on it, and its square has the room
			if landed > 0.07 {
				dip = 0.5
			}
		}
		p.drawLetter(g, l, float64(x0), float64(y0)+dip, 1, func(x, y float64) float64 {
			return max(heat, sweepAt(x, y, (t-home)/sweepFor))
		})
	}
}

func (l letter) sprite() *sprite { return letterSprites()[l.r] }

// side is the colour of the side of a letter.
func (p palette) side(l letter) rgb {
	if l.accent {
		return p.accent
	}
	return p.white
}

// drawLetter puts the letter and its shadow on the grid. The mark's left edge is at x0 and the
// top of the rank at y0. The function heat says how hot a point of the mark is; nil is cold.
func (p palette) drawLetter(g *grid, l letter, x0, y0, shadow float64, heat func(x, y float64) float64) {
	s, x := l.sprite(), x0+float64(l.x)
	g.shadow(s, x+shadow/2, y0+shadow/2, 0.3)
	side := p.side(l)
	g.draw(s, x, y0, 1, func(t texel, x, y float64) (rgb, bool) {
		c, lit := p.paint(t, side)
		if heat != nil {
			c = mix(c, p.hot, heat(float64(l.x)+x, y))
		}
		return c, lit
	})
}

// paint is the colour of a texel of a piece, and whether it is lit. The colour side is the
// colour of the body.
func (p palette) paint(t texel, side rgb) (rgb, bool) {
	eye := float64(t.eye)
	if p.plain {
		// No blend of the accent with another colour.
		if t.accent >= .5 {
			side = p.accent
		}
		if p.flat && eye >= .5 {
			return p.bg, false
		}
	} else if t.accent > 0 {
		side = mix(side, p.accent, float64(t.accent))
	}
	c := side
	if !p.flat && !(p.plain && c == p.accent) {
		c = tone(c, float64(t.tone))
	}
	if !p.flat {
		c = mix(c, p.bg, eye)
	}
	return c, eye < .5
}

// sweepAt is how much the wave lights a point of the rank when it is f of the way through.
func sweepAt(x, y, f float64) float64 {
	if f <= 0 || f >= 1 {
		return 0
	}
	const half = 7
	head := -half + f*float64(markW+2*half+tileH)
	return quant(1 - math.Abs(x+tileH-y-head)/half)
}

// The knight's hops: from outside the word onto a letter near its end, onto one near its
// start, and home.
var hopLetters = [2]int{6, 3}

// hopLanding is when the knight lands on letter i, or a time that never comes.
func hopLanding(i int) float64 {
	for n, l := range hopLetters {
		if l == i {
			return hopFrom + hopFor*float64(n+1)
		}
	}
	return math.Inf(1)
}

func drawKnight(g *grid, p palette, x0, top int, t float64) {
	if t <= hopFrom {
		return
	}
	if t >= home {
		pose := pose{}
		if t < home+0.1 {
			pose.nod = true // he takes the landing with his neck
		}
		p.drawKnight(g, float64(x0), float64(top), pose, func(x, y float64) float64 {
			return max(0.8*quant(1-(t-home)/coolFor), sweepAt(x, y, (t-home)/sweepFor))
		})
		drawDust(g, p, x0+knightW/2, top+markH, (t-home)/0.35)
		return
	}
	stops := [4][2]float64{{float64(markW + 14), -4}, {}, {}, {0, 0}}
	for n, i := range hopLetters {
		stops[n+1] = [2]float64{float64(letters[i].x) + tileW/2. - knightW/2, 1 - tileH}
	}
	n := min(int((t-hopFrom)/hopFor), 2)
	u := (t-hopFrom)/hopFor - float64(n)
	a, b := stops[n], stops[n+1]
	x := a[0] + (b[0]-a[0])*u
	y := a[1] + (b[1]-a[1])*u - 4*7*u*(1-u)
	p.drawKnight(g, float64(x0)+x, float64(top)+y, pose{left: true}, func(float64, float64) float64 { return 0.3 })
}

// pose is how the knight stands.
type pose struct {
	left  bool // he looks to the left
	nod   bool // he bends his neck; only when he looks to the right
	blink bool
}

// bend moves a point of the knight's outline to its place in the pose. The foot stays where it
// is, and a nod turns the head around the neck, more at the top than at the chest.
func (p pose) bend(a point) point {
	if p.nod {
		const foot, head = 9.5, 5.0
		f := fx.EaseInOut((foot - a.y) / (foot - head))
		sin, cos := math.Sincos(0.2 * f)
		x, y := a.x-3.5, a.y-foot
		a = point{3.5 + x*cos - y*sin, foot + x*sin + y*cos + 0.15*f}
	}
	if p.left {
		a.x = knightW - a.x
	}
	return a
}

func (p palette) drawKnight(g *grid, x0, y0 float64, how pose, heat func(x, y float64) float64) {
	s := knightSprites()[pose{left: how.left, nod: how.nod}]
	g.draw(s, x0, y0, 1, func(t texel, x, y float64) (rgb, bool) {
		if how.blink && t.eye > 0 {
			// The lid is a shaded part of the head.
			t.tone, t.eye = t.tone-0.35*t.eye, 0
		}
		c, lit := p.paint(t, p.white)
		if lit {
			c = mix(c, p.hot, heat(x, y-rankY0))
		}
		return c, lit
	})
}

// draw puts a sprite on the grid with its upper left corner at a point in units, to the nearest
// half unit. The function paint gives the colour of a texel at a point of the sprite and whether
// it is lit. The factor alpha makes the sprite transparent.
func (g *grid) draw(s *sprite, x, y, alpha float64, paint func(t texel, x, y float64) (rgb, bool)) {
	g.cover(s, x, y, func(px *pixel, t texel, x, y float64) {
		a, solid := float64(t.a), t.a >= .5
		c, lit := paint(t, x, y)
		if g.flat || g.plain && c.vivid() {
			if !solid {
				return
			}
			a = 1
		}
		// An edge that is nearly all background is background.
		if a *= alpha; a < .1 {
			return
		}
		under := g.bg
		if px.on {
			under = px.c
		}
		px.c, px.on = mix(under, c, a), true
		if solid {
			px.lit, px.shade = lit, false
		}
	})
}

// shadow makes the picture darker where the sprite would be. The empty background has no
// shadow, because its colour is not known.
func (g *grid) shadow(s *sprite, x, y, f float64) {
	if g.flat {
		return
	}
	g.cover(s, x, y, func(px *pixel, t texel, _, _ float64) {
		if px.on {
			px.c = mix(px.c, black, f*float64(t.a))
		}
	})
}

// cover calls do for each pixel that the sprite covers, with the part of the sprite there and
// its middle in units.
func (g *grid) cover(s *sprite, x, y float64, do func(px *pixel, t texel, x, y float64)) {
	x0, y0 := round(2*x), round(2*y)
	for gy := floorDiv(y0, 2); 2*gy < y0+s.h; gy++ {
		for sx := range s.w {
			px := g.at(x0+sx, gy)
			if px == nil {
				continue
			}
			if t := s.pair(sx, 2*gy-y0); t.a > 0 {
				do(px, t, float64(sx)/2+.25, float64(2*gy-y0)/2+.5)
			}
		}
	}
}

// pair is the average of the texels at x, y and below it, which is the area of one pixel.
func (s *sprite) pair(x, y int) texel {
	var a, b texel
	if y >= 0 && y < s.h {
		a = s.t[y*s.w+x]
	}
	if y+1 >= 0 && y+1 < s.h {
		b = s.t[(y+1)*s.w+x]
	}
	n := a.a + b.a
	if n == 0 {
		return texel{}
	}
	m := func(u, v float32) float32 { return (u*a.a + v*b.a) / n }
	return texel{a: n / 2, tone: m(a.tone, b.tone), accent: m(a.accent, b.accent), eye: m(a.eye, b.eye)}
}

// drawDust is the puff to both sides of a landing.
func drawDust(g *grid, p palette, cx, base int, u float64) {
	if u <= 0 || u >= 1 {
		return
	}
	for i := range 14 {
		side := float64(i%2*2 - 1)
		far := 5 + 7*fx.HashFrac(uint64(i), 1)*fx.EaseOut(u) + 2*u
		up := 1 + 4*fx.HashFrac(uint64(i), 2)*4*u*(1-u)
		if px := g.at(round(2*(float64(cx)+side*far)), base-round(up)); px != nil {
			under := p.bg
			if px.on && !p.plain {
				under = px.c
			}
			*px = pixel{c: mix(p.hot, under, 0.2+0.8*quant(u)), on: true, lit: u < 0.6}
		}
	}
}

func round(v float64) int { return int(math.Floor(v + 0.5)) }
