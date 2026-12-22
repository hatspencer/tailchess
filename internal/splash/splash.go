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
	g := newGrid(w, 2*h)
	defer g.free()

	// The mark is a little below the middle, because the knight needs the room above it and
	// the board and the tagline the room below. Its top is an even pixel row, like in the
	// header, so the header has the same cells as the last frame.
	depth := min(14, h/2)
	bottom := max((h+(markPxH-depth)/4)/2*2, 14) + 2
	top := bottom - markPxH
	x0 := (w - markW) / 2

	drawBoard(g, p, x0, top, depth, t)
	drawLetters(g, p, x0, top+letterY0, t)
	drawKnight(g, p, x0, top, t)

	rows := g.rows()
	tag := app.Tagline
	if f := quant((t - tagFrom) / tagFor); f > 0 {
		at := min((bottom+depth)/2+1, h-1)
		left := (w - len(tag)) / 2
		text := ink(mix(p.bg, p.dim, f), "").Paint(tag)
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
	bg, text, dim, accent, hot string
	light, dark, glow          string // the squares of the board, and one that just arrived
	// flat is on with sixteen colours: a shade is a jump to another colour there, so every
	// part of the picture keeps one.
	flat bool
}

func newPalette() palette {
	p := palette{
		bg: ui.Background(), text: ui.Hex(ui.ColorText),
		dim: ui.Hex(ui.ColorGray), accent: ui.Hex(ui.ColorAccent),
		flat: ui.Profile() == colorprofile.ANSI,
	}
	p.hot = p.text
	if n := len(ui.AccentRamp); n > 0 {
		// The ramp ends in near-white, which is no highlight on a light background.
		p.hot = fx.BestOn(p.bg, ui.Hex(ui.AccentRamp[n-1]), ui.Hex(ui.AccentRamp[0]))
	}
	// The squares are near to the background, so the two colours of the letters are clear on
	// the two colours of the squares.
	p.light = mix(p.bg, p.dim, 0.45)
	p.dark, p.glow = mix(p.bg, p.accent, 0.22), p.hot
	if ui.Profile() < colorprofile.TrueColor {
		// The 256 colours have no dark tints, only greys: a tinted square comes out olive
		// at one brightness and green at the next.
		p.dark, p.glow = mix(p.bg, p.dim, 0.2), p.text
	}
	return p
}

// The board around the rank of the word: how far it goes above the rank and to its sides
// before it is the background again.
const (
	boardAbove = tileH
	boardSide  = 18
)

// drawBoard draws the board as a diagram shows it, flat. The rank of the word has its full
// colours below the word. The other squares fade with their distance from it: one rank above,
// and depth pixel rows below.
func drawBoard(g *grid, p palette, x0, top, depth int, t float64) {
	left, y0 := x0+rankX0, top+rankY0
	// The board is the background again before the edge of the screen cuts it.
	sideL, sideR := float64(min(boardSide, left+1)), float64(min(boardSide, g.w-left-rankW+1))
	for y := y0 - boardAbove; y < y0+tileH+depth; y++ {
		rank, down := floorDiv(y-y0, tileH), 1.0
		switch {
		case rank < 0:
			down = 0.4 * float64(y-y0+boardAbove+1) / (boardAbove + 1)
		case rank > 0:
			down = 0.65 * (1 - float64(y-y0-tileH)/float64(depth+1))
		}
		for x := range g.w {
			file := floorDiv(x-left, tileW)
			// Square by square from the middle of the word outwards, one rank after the other.
			far := math.Abs(float64(file)-float64(len(word)/2))/9 + math.Abs(float64(rank))*0.1
			u := (t - boardFrom - (boardTo-boardFrom-0.2)*far) / 0.2
			if u <= 0 {
				continue
			}
			fade := down
			switch {
			case x < left:
				fade *= 1 - float64(left-x)/sideL
			case x >= left+rankW:
				fade *= 1 - float64(x-left-rankW+1)/sideR
			}
			if fade = quant(fade); fade <= 0 {
				continue
			}
			light := lightSquare(file, rank)
			// Without colour, a light square is a shade: the squares of the word, and the
			// squares below them. The header has the first, so the two pictures agree.
			shade := light && (fade == 1 || rank > 0 && fade > 0.2)
			if p.flat {
				if shade {
					g.set(x, y, pixel{hex: p.light, shade: true})
				}
				continue
			}
			c := p.dark
			if light {
				c = p.light
			}
			// A square arrives bright and settles.
			c = mix(p.glow, c, 0.5+0.5*quant(u))
			g.set(x, y, pixel{hex: mix(p.bg, c, fade), shade: shade})
		}
	}
}

// drawRank draws the squares of the word, settled, with the mark's left edge at x0 and its
// top at top.
func (p palette) drawRank(g *grid, x0, top int) {
	for i := range len(word) {
		px := pixel{hex: p.light, shade: true}
		if !lightSquare(i, 0) {
			if p.flat {
				continue
			}
			px = pixel{hex: p.dark}
		}
		for y := range tileH {
			for x := range tileW {
				g.set(x0+rankX0+i*tileW+x, top+rankY0+y, px)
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
			c := mix(p.bg, p.letter(l, 3), 0.5/float64(e))
			l.draw(g, x0+round(dx), y0+round(dy), func(int, int) pixel { return pixel{hex: c} })
		}
	}
	for i, l := range letters {
		u := (t - start(i)) / letterFor
		if u <= 0 {
			continue
		}
		if u < 1 {
			dx, dy := approach(i, u)
			l.draw(g, x0+round(dx), y0+round(dy), func(_, y int) pixel { return pixel{hex: p.letter(l, y), lit: true} })
			continue
		}
		heat := quant(1 - (t-start(i)-letterFor)/coolFor)
		dip := 0
		if landed := t - hopLanding(i); landed >= 0 && landed < 0.09 {
			dip = 1 // the knight stands on it, and its square has the room
		}
		l.draw(g, x0, y0+dip, func(x, y int) pixel {
			c := mix(p.letter(l, y), p.hot, 0.8*heat)
			return pixel{hex: mix(c, p.hot, sweepAt(x, y, (t-home)/sweepFor)), lit: true}
		})
	}
}

// draw puts the letter on the grid with the mark's left edge at x0. The colour function gets
// the pixel's column in the mark and its row in the letter.
func (l letter) draw(g *grid, x0, y0 int, c func(x, y int) pixel) {
	for y, row := range l.art {
		for x, ch := range row {
			if ch == '#' {
				g.set(x0+l.x+x, y0+y, c(l.x+x, y))
			}
		}
	}
}

// letter is the settled colour of row y of a letter: lit from above.
func (p palette) letter(l letter, y int) string {
	c := p.text
	if l.accent {
		c = p.accent
	}
	return p.shade(c, 0.035*float64(y))
}

// shade is c, by f nearer to the background.
func (p palette) shade(c string, f float64) string {
	if p.flat || c == p.accent && ui.Profile() < colorprofile.TrueColor {
		return c
	}
	return mix(c, p.bg, f)
}

// sweepAt is how much the wave lights a pixel of the mark when it is f of the way through.
func sweepAt(x, y int, f float64) float64 {
	if f <= 0 || f >= 1 {
		return 0
	}
	const half = 7
	head := -half + f*float64(markW+2*half+letterH)
	d := math.Abs(float64(x) + float64(letterH-y) - head)
	return quant(1 - d/half)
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
	y0 := top + knightY0
	if t >= home {
		pose := pose{}
		if t < home+0.1 {
			pose.nod = true // he takes the landing with his neck
		}
		p.drawKnight(g, x0, y0, pose, func(x, y int) float64 {
			return max(0.8*quant(1-(t-home)/coolFor), sweepAt(x, y, (t-home)/sweepFor))
		})
		drawDust(g, p, x0+knightW/2, top+markPxH, (t-home)/0.35)
		return
	}
	stops := [4][2]float64{{float64(markW + 14), -4}, {}, {}, {0, 0}}
	for n, i := range hopLetters {
		l := letters[i]
		stops[n+1] = [2]float64{float64(l.x+l.w/2) - knightW/2, -letterH - 1}
	}
	n := min(int((t-hopFrom)/hopFor), 2)
	u := (t-hopFrom)/hopFor - float64(n)
	a, b := stops[n], stops[n+1]
	x := a[0] + (b[0]-a[0])*u
	y := a[1] + (b[1]-a[1])*u - 4*7*u*(1-u)
	p.drawKnight(g, x0+round(x), y0+round(y), pose{left: true}, func(int, int) float64 { return 0.3 })
}

// pose is how the knight stands.
type pose struct {
	left  bool // he looks to the left
	nod   bool // his head is one pixel down
	blink bool
}

func (p palette) drawKnight(g *grid, x0, y0 int, how pose, heat func(x, y int) float64) {
	for y, row := range knight {
		if how.nod {
			switch {
			case y == knightNeck:
				continue
			case y < knightNeck:
				y++
			}
		}
		for x, ch := range row {
			if ch == '.' {
				continue
			}
			c, lit := p.shade(p.text, 0.02*float64(y)), true
			switch ch {
			case 'm':
				c = p.accent
			case '+':
				c = mix(p.text, p.bg, 0.4)
			case 'b':
				c = p.shade(p.accent, 0.2)
			case 'o':
				if how.blink {
					c = mix(p.text, p.bg, 0.4)
				} else {
					c, lit = p.bg, false
				}
			}
			if lit {
				c = mix(c, p.hot, heat(x, y+knightY0-letterY0))
			}
			px := x
			if how.left {
				px = knightW - 1 - x
			}
			g.set(x0+px, y0+y, pixel{hex: c, lit: lit})
		}
	}
}

// drawDust is the puff to both sides of a landing.
func drawDust(g *grid, p palette, cx, base int, u float64) {
	if u <= 0 || u >= 1 {
		return
	}
	for i := range 10 {
		side := float64(i%2*2 - 1)
		far := 5 + 7*fx.HashFrac(uint64(i), 1)*fx.EaseOut(u) + 2*u
		up := 1 + 4*fx.HashFrac(uint64(i), 2)*4*u*(1-u)
		c := mix(p.hot, p.bg, quant(u))
		g.set(cx+round(side*far), base-round(up), pixel{hex: c, lit: u < 0.6})
	}
}

func round(v float64) int { return int(math.Floor(v + 0.5)) }
