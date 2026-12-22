// Package splash draws the start-up splash of tchess and the wordmark that stays behind as
// the launcher's header.
//
// The splash: a chessboard rolls out from under the middle of the screen, the letters of the
// name move onto it the way chess pieces move, and a knight hops home over them. Where he
// lands, a wave of light runs through the word and the tagline appears.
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

	// The word stands on the board a little below the middle, because the knight needs the
	// room above it and the board and the tagline the room below. The base is an even pixel
	// row less one, like in the mark, so the header has the same cells as the last frame.
	depth := min(14, h/2)
	base := (h + (markPxH-depth)/4) / 2 * 2
	base = max(base, 14) + 1
	x0 := (w - markW) / 2

	drawBoard(g, p, x0, base, depth, t)
	drawLetters(g, p, x0, base-letterH, t)
	drawKnight(g, p, x0, base, t)

	rows := g.rows()
	tag := app.Tagline
	if f := quant((t - tagFrom) / tagFor); f > 0 {
		at := min((base+depth)/2+2, h-1)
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
	p.light = mix(p.bg, p.dim, 0.8)
	p.dark, p.glow = mix(p.bg, p.accent, 0.2), p.hot
	if ui.Profile() < colorprofile.TrueColor {
		// The 256 colours have no dark tints, only greys: a tinted square comes out olive
		// at one brightness and green at the next.
		p.dark, p.glow = mix(p.bg, p.dim, 0.2), p.text
	}
	return p
}

// squareW is the width of a square of the board where the word stands.
const squareW = 6

// boardRank is the rank of the board that pixel row k below the horizon shows, and how large
// a square is there: ranks grow towards the viewer.
func boardRank(k int) (rank int, size float64) {
	for r, y := 0, 0; ; r++ {
		if y += r + 1; k < y {
			return r, squareW + 0.55*float64(k)
		}
	}
}

// drawBoard draws the board in perspective, from the row the word stands on down to the
// viewer. It fades towards the sides and the front.
func drawBoard(g *grid, p palette, x0, base, depth int, t float64) {
	cx := float64(g.w) / 2
	reach := float64(markW)/2 + 14
	for k := range depth {
		rank, size := boardRank(k)
		for x := range g.w {
			wx := (float64(x) + 0.5 - cx) / size
			file := int(math.Floor(wx))
			// Square by square from the middle outwards, one rank after the other.
			at := boardFrom + (boardTo-boardFrom-0.2)*(math.Abs(float64(file)+0.5)/9+float64(rank)*0.1)
			u := (t - at) / 0.2
			if u <= 0 {
				continue
			}
			fade := 1 - float64(k)/float64(depth+1)
			if d := math.Abs(float64(x)-cx) * 6 / size; d > reach-14 {
				fade *= 1 - (d-reach+14)/14
			}
			if fade = quant(fade); fade <= 0 {
				continue
			}
			c, lit := p.dark, false
			if (file+rank)&1 == 0 {
				c, lit = p.light, fade > 0.2
			}
			if p.flat {
				if lit {
					g.set(x, base+k, pixel{c, true})
				}
				continue
			}
			// Without colour, a gap under the word keeps it apart from the board.
			lit = lit && k > 0
			// A square arrives bright and settles.
			c = mix(p.glow, c, 0.5+0.5*quant(u))
			g.set(x, base+k, pixel{mix(p.bg, c, fade), lit})
		}
	}
}

// approach is where a letter comes from, as an offset from its place, u of the way through
// its move. The moves are those of the pieces, one for each letter.
func approach(i int, u float64) (dx, dy float64) {
	r := 1 - fx.EaseOut(u)
	switch i {
	case 0: // a rook along the rank
		return -34 * r, 0
	case 1, 6: // a bishop
		return 18 * r, -18 * r
	case 2: // a pawn, straight ahead
		return 0, -16 * r
	case 4: // a bishop from the other side
		return -18 * r, -18 * r
	case 3, 5, 7: // a knight: two along, then one down
		side := 14.0
		if i == 5 {
			side = -14
		}
		return side * (1 - fx.EaseInOut(u/0.55)), -9 * (1 - fx.EaseInOut((u-0.45)/0.55))
	}
	return 34 * r, 0 // the other rook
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
			l.draw(g, x0+round(dx), y0+round(dy), func(int, int) pixel { return pixel{c, false} })
		}
	}
	for i, l := range letters {
		u := (t - start(i)) / letterFor
		if u <= 0 {
			continue
		}
		if u < 1 {
			dx, dy := approach(i, u)
			l.draw(g, x0+round(dx), y0+round(dy), func(_, y int) pixel { return pixel{p.letter(l, y), true} })
			continue
		}
		heat := quant(1 - (t-start(i)-letterFor)/coolFor)
		dip := 0
		if landed := t - hopLanding(i); landed >= 0 && landed < 0.09 {
			dip = 1 // the knight stands on it
		}
		l.draw(g, x0, y0+dip, func(x, y int) pixel {
			c := mix(p.letter(l, y), p.hot, 0.8*heat)
			return pixel{mix(c, p.hot, sweepAt(x, y, (t-home)/sweepFor)), true}
		})
		if dip == 1 {
			// The board is in front: a pressed letter does not cover it.
			for x := l.x; x < l.x+l.w; x++ {
				g.set(x0+x, y0+letterH, pixel{p.dark, false})
			}
		}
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
	return p.shade(c, 0.045*float64(y))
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

func drawKnight(g *grid, p palette, x0, base int, t float64) {
	if t <= hopFrom {
		return
	}
	y0 := base - knightH
	if t >= home {
		pose := pose{}
		if t < home+0.1 {
			pose.nod = true // he takes the landing with his neck
		}
		p.drawKnight(g, x0, y0, pose, func(x, y int) float64 {
			return max(0.8*quant(1-(t-home)/coolFor), sweepAt(x, y, (t-home)/sweepFor))
		})
		drawDust(g, p, x0+knightW/2, base, (t-home)/0.35)
		return
	}
	stops := [4][2]float64{{float64(markW + 14), -4}, {}, {}, {0, 0}}
	for n, i := range hopLetters {
		l := letters[i]
		stops[n+1] = [2]float64{float64(l.x+l.w/2) - knightW/2, -letterH + 1}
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
				c = mix(c, p.hot, heat(x, y-(knightH-letterH)))
			}
			px := x
			if how.left {
				px = knightW - 1 - x
			}
			g.set(x0+px, y0+y, pixel{c, lit})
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
		g.set(cx+round(side*far), base-round(up), pixel{c, u < 0.6})
	}
}

func round(v float64) int { return int(math.Floor(v + 0.5)) }
