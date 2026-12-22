package board

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/chess"
	"tailchess/internal/kit/fx"
	"tailchess/internal/kit/ui"
)

// painter is the buffers and caches a frame is drawn with. There is one for the process, kept
// between frames so that a frame allocates little more than its rows; the lock is for tests
// and for a tool that draws a still frame beside a running program.
type painter struct {
	mu    sync.Mutex
	inks  inkwell
	stage stage

	flat  bool  // the terminal has a palette, and nothing between two of its colours
	w, h  int   // cells
	px    []col // 2w by 4h pixels
	over  []rune
	overC []col
	row   []byte // the row that is being written
	last  drawn
}

var shared painter

// Render draws the scene in exactly h rows of exactly w cells, the board in the middle. An
// area with no room for a board gets a notice. Each row is complete in itself: it sets its own
// colours and ends with a reset.
func Render(s Scene, w, h int) []string {
	w, h = max(w, 0), max(h, 0)
	l := s.Layout(w, h)
	if l.TooSmall {
		return notice(w, h)
	}
	p := &shared
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage.set(&s)
	if !ui.ColorEnabled() {
		return renderText(&s, l, &p.stage)
	}
	p.use(w, h)
	p.scene(&s, l, p.inks.palette(s.Theme, l.look(p.inks.depth), s.Blocks))
	return p.rows(setOf(s.Blocks))
}

func notice(w, h int) []string {
	rows := fx.BlankLines(w, h)
	if w == 0 || h == 0 {
		return rows
	}
	text := []string{"too small for a board", "needs 17x8"}
	if w < len(text[0]) {
		text[0] = "too small"
	}
	if h < 2 {
		text = text[:1]
	}
	for i, t := range text {
		t = ansi.Truncate(t, w, "")
		left := (w - len(t)) / 2
		rows[(h-len(text))/2+i] = strings.Repeat(" ", left) + t + strings.Repeat(" ", w-left-len(t))
	}
	return rows
}

// use makes the painter ready for an area of w by h cells at the present terminal.
func (p *painter) use(w, h int) {
	p.inks.use(ui.Profile())
	p.flat = p.inks.depth < colorprofile.TrueColor
	if p.w != w || p.h != h {
		p.w, p.h = w, h
		p.px, p.over, p.overC = make([]col, cellPx*w*h), make([]rune, w*h), make([]col, w*h)
		return
	}
	clear(p.px)
	clear(p.over)
}

func (p *painter) inside(x, y int) bool { return x >= 0 && y >= 0 && x < cellW*p.w && y < cellH*p.h }

func (p *painter) set(x, y int, c col) {
	if p.inside(x, y) {
		p.px[y*cellW*p.w+x] = c
	}
}

// blend lays c over a pixel with strength f.
func (p *painter) blend(x, y int, c col, f float64) {
	if !p.inside(x, y) {
		return
	}
	q := &p.px[y*cellW*p.w+x]
	switch {
	case *q != 0:
		*q = mix(*q, c, f)
	case f >= snapAt:
		*q = c // nothing to blend with: a faint speck off the board would be a bright one
	}
}

// cover lays c over a pixel of which a shape covers the part f. Without blends the pixel belongs
// to the shape when most of it does.
func (p *painter) cover(x, y int, c col, f float64) {
	if p.flat {
		if f >= 0.5 {
			p.set(x, y, c)
		}
		return
	}
	p.blend(x, y, c, f)
}

// put lays a character over a cell; the pixels under it stay its background.
func (p *painter) put(x, y int, r rune, c col) {
	if x >= 0 && y >= 0 && x < p.w && y < p.h {
		p.over[y*p.w+x], p.overC[y*p.w+x] = r, c
	}
}

func (p *painter) scene(s *Scene, l Layout, pal *palette) {
	st := &p.stage
	label := pal.label
	if l.Frame && pal.frame != 0 {
		label = pal.written
		p.frame(l, pal)
	}
	for sq := range chess.NoSquare {
		p.square(s, l, pal, sq)
	}
	if l.Coords {
		for i := range 8 {
			sq := l.squareOf(i, 7-i)
			p.put(l.X-gutterW, l.Y+(7-i)*l.SqH+(l.SqH-1)/2, rune('1'+sq.Rank()), label)
			p.put(l.X+i*l.SqW+(l.SqW-1)/2, l.Y+8*l.SqH, rune('a'+sq.File()), label)
		}
	}
	for sq := range chess.NoSquare {
		if q := st.pieces[sq]; q != chess.NoPiece && !st.marks[sq].stands {
			x, y := origin(l, float64(sq.File()), float64(sq.Rank()))
			if sq == s.Mate {
				p.fallen(l, pal, q, x, y, st.topple)
			} else {
				p.shadow(l, pal, q, x, y, 0)
				p.piece(l, pal, q, x, y)
			}
		}
	}
	for _, m := range st.morphs {
		p.morph(l, pal, m)
	}
	// All the shadows first, so that no piece in the air is darkened by another.
	for _, m := range st.moves {
		x, y := origin(l, m.x, m.y)
		p.shadow(l, pal, m.piece, x, y, m.lift)
	}
	for _, m := range st.moves {
		x, y := origin(l, m.x, m.y)
		p.piece(l, pal, m.piece, x, y-m.lift*float64(l.pixels()))
	}
	if s.Still {
		return
	}
	for _, a := range s.Anims {
		switch a := a.(type) {
		case CaptureAnim:
			if s.Now >= a.Start && s.Now < a.End() {
				p.shatter(l, pal, a, s.Now)
			}
		case OverAnim:
			if s.Now >= a.Start && s.Now < a.End() {
				p.confetti(l, pal, a, s.Now)
			}
		}
	}
}

// origin is the top left pixel of the position x, y on the board, in files and ranks.
func origin(l Layout, x, y float64) (px, py float64) {
	if l.Flip {
		x, y = 7-x, 7-y
	}
	return cellW * (float64(l.X) + x*float64(l.SqW)), cellH * (float64(l.Y) + (7-y)*float64(l.SqH))
}

func round(f float64) int { return int(math.Floor(f + 0.5)) }

func (p *painter) square(s *Scene, l Layout, pal *palette, sq chess.Square) {
	m := &p.stage.marks[sq]
	c := pal.square[0]
	if isDark(sq) {
		c = pal.square[1]
	}
	if m.last > 0 {
		c = mix(c, pal.last, 0.5*m.last)
	}
	if m.selected {
		c = mix(c, pal.selected, 0.65)
	}
	if m.won > 0 {
		c = mix(c, pal.won, 0.75*m.won)
	}
	if m.check && m.mate == 0 {
		c = mix(c, pal.check, 0.45+0.45*s.breath(checkPeriod))
	}
	if m.mate > 0 {
		c = mix(c, pal.check, 0.8*m.mate)
	}
	if m.flash > 0 {
		c = mix(c, pal.flash, m.flash)
	}

	r := l.Rect(sq)
	n := l.pixels()
	x0, y0 := cellW*r.X, cellH*r.Y-l.raise()
	glow := 0.0
	if m.cursor {
		glow = 0.7 + 0.3*s.breath(cursorPeriod)
	}
	framed := l.SqH > 1 && y0 >= 0
	if m.cursor && !framed {
		// No room for a frame: the whole square is the cursor.
		c = mix(c, pal.cursor, glow)
	}
	var ground []col
	if l.Style == Pixel {
		// A square without a mark under the piece comes with the piece on it, from the cache.
		q := chess.NoPiece
		if m.target == 0 && !m.cursor && sq != s.Mate {
			q, m.stands = p.stage.pieces[sq], true
		}
		ground = p.tile(l, pal, tileKey{c, n, kindOf(sq), q})
	}
	for y := max(-y0, 0); y < n; y++ {
		row := p.px[(y0+y)*cellW*p.w+x0:][:n]
		if ground != nil {
			copy(row, ground[y*n:])
			continue
		}
		for x := range row {
			row[x] = c
		}
	}
	if m.target > 0 {
		p.target(l, pal, m, r)
	}
	if m.cursor && framed {
		// A ring along the edge of the square, round at its corners.
		edge := mix(c, pal.cursor, glow)
		half := float64(n) / 2
		thick, bow := float64(max(2, n/8)), float64(n)*0.2
		if p.flat {
			bow = 0
		}
		for y := range n {
			for x := range n {
				u, v := math.Abs(float64(x)+0.5-half)-half+bow, math.Abs(float64(y)+0.5-half)-half+bow
				d := math.Hypot(max(u, 0), max(v, 0)) + min(max(u, v), 0) - bow // to the edge, below 0 inside
				p.cover(x0+x, y0+y, edge, fx.Clamp01(0.5-d)*fx.Clamp01(0.5+d+thick))
			}
		}
	}
}

// target marks a square a piece may go to: a dot in the middle, or corners around a piece.
func (p *painter) target(l Layout, pal *palette, m *marks, r Rect) {
	n, x0, y0 := l.pixels(), cellW*r.X, cellH*r.Y-l.raise()
	mid := float64(n-1) / 2
	switch {
	case l.SqH < 3 && m.capture:
		for y := range n {
			for x := range n {
				p.blend(x0+x, y0+y, pal.target, 0.6*m.target)
			}
		}
	case l.SqH < 3:
		if m.target > 0.5 {
			p.put(r.X+(r.W-1)/2, r.Y+(r.H-1)/2, '•', pal.target)
		}
	case m.capture:
		// All that is outside a circle around the piece.
		rad := float64(n) * (0.72 - 0.17*m.target)
		for y := range n {
			for x := range n {
				d := math.Hypot(float64(x)-mid, float64(y)-mid)
				p.cover(x0+x, y0+y, pal.target, 0.85*fx.Clamp01(d-rad+0.5))
			}
		}
	default:
		rad := float64(n) * 0.17 * m.target
		for y := range n {
			for x := range n {
				d := math.Hypot(float64(x)-mid, float64(y)-mid)
				p.cover(x0+x, y0+y, pal.target, 0.85*fx.Clamp01(rad-d+0.5))
			}
		}
	}
}

// piece draws a piece with the top left pixel of its square at x, y.
func (p *painter) piece(l Layout, pal *palette, q chess.Piece, x, y float64) {
	x0, y0 := round(x), round(y)
	if l.Style != Pixel {
		p.put(floorDiv(x0+1, cellW)+(l.SqW-1)/2, floorDiv(y0+cellH/2, cellH)+(l.SqH-1)/2, symbol(q, l.Style), pal.piece[q.Color()][toneBody])
		return
	}
	pic := pal.picture(q, l.pixels())
	if p.flat {
		// The blocks of the picture stay on the blocks of the cells.
		x0, y0 = round(x/float64(pal.blockW))*pal.blockW, round(y/float64(pal.blockH))*pal.blockH
	}
	for i, f := range pic.cover {
		switch {
		case f == 0:
		case f >= 1:
			p.set(x0+i%pic.n, y0+i/pic.n, pic.ink[i])
		default:
			p.cover(x0+i%pic.n, y0+i/pic.n, pic.ink[i], float64(f))
		}
	}
}

func floorDiv(a, b int) int { return int(math.Floor(float64(a) / float64(b))) }

// symbol is the character of a piece on a coloured board. The filled glyphs serve both sides,
// coloured in: the outlined ones are thin lines that a coloured square swallows.
func symbol(q chess.Piece, style Style) rune {
	if style == Letters {
		return letter(q)
	}
	return glyphs[1][q.Type()]
}

// shadow draws the soft shadow of a piece that is held up by lift. One that stands has a short
// shadow, and it stays on its own square: the row below does not change with the piece.
func (p *painter) shadow(l Layout, pal *palette, q chess.Piece, x, y, lift float64) {
	if l.Style != Pixel || p.flat {
		return
	}
	pic := pal.picture(q, l.pixels())
	n := pic.n
	x0, y0 := round(x), round(y)
	dx, dy := max(1, n/12)+round(lift*0.6*float64(n)), n/24+round(lift*0.12*float64(n))
	deep := 0.34 - 0.1*fx.Clamp01(lift*2)
	if n < 20 {
		deep *= 0.7 // a small piece needs the light next to its edge
	}
	for v := range n {
		if lift == 0 && v+dy >= n {
			break
		}
		for u := range n {
			if f := pic.shadow[v*n+u]; f > 0 && (lift > 0 || u+dx < n) {
				p.blend(x0+u+dx, y0+v+dy, pal.shadow, deep*float64(f))
			}
		}
	}
}

// fallen draws a king that has turned by f of a quarter turn, and lost some of its colour.
func (p *painter) fallen(l Layout, pal *palette, q chess.Piece, x, y, f float64) {
	if l.Style != Pixel || f <= 0 {
		p.piece(l, pal, q, x, y)
		return
	}
	pic := pal.picture(q, l.pixels())
	x0, y0, mid := round(x), round(y), float64(pic.n-1)/2
	sin, cos := math.Sincos(f * math.Pi / 2)
	for dy := range pic.n {
		for dx := range pic.n {
			// Where this pixel of the square was before the turn.
			u, v := float64(dx)-mid, float64(dy)-mid
			if c, a := pic.at(u*cos+v*sin+mid, -u*sin+v*cos+mid, p.flat); a > 0 {
				p.cover(x0+dx, y0+dy, c, a*(1-0.2*f))
			}
		}
	}
}

// at is the colour of a picture between its pixels, and how much of it is there.
func (v *picture) at(x, y float64, flat bool) (col, float64) {
	get := func(x, y int) (col, float64) {
		if x < 0 || y < 0 || x >= v.n || y >= v.n {
			return 0, 0
		}
		return v.ink[y*v.n+x], float64(v.cover[y*v.n+x])
	}
	if flat {
		return get(round(x), round(y))
	}
	x0, y0 := math.Floor(x), math.Floor(y)
	var c col
	sum := 0.0
	for i := range 4 {
		w := [2]float64{1 - (x - x0), x - x0}[i&1] * [2]float64{1 - (y - y0), y - y0}[i>>1]
		q, a := get(int(x0)+i&1, int(y0)+i>>1)
		if a *= w; a > 0 {
			sum += a
			if c == 0 {
				c = q
			} else {
				c = mix(c, q, a/sum)
			}
		}
	}
	return c, sum
}

// morph turns one piece into another: grain by grain in no order, white-hot in the middle.
func (p *painter) morph(l Layout, pal *palette, m morph) {
	x, y := origin(l, float64(m.at.File()), float64(m.at.Rank()))
	if l.Style != Pixel {
		q := m.from
		if m.t >= 0.5 {
			q = m.to
		}
		p.piece(l, pal, q, x, y)
		return
	}
	heat := math.Sin(math.Pi*m.t) * 0.85
	n := l.pixels()
	a, b := pal.picture(m.from, n), pal.picture(m.to, n)
	x0, y0, grain := round(x), round(y), max(1, n/16)
	for i := range a.cover {
		// Each grain changes in its own time, and in truecolor not at once.
		at := fx.HashFrac(uint64(i/n/grain*n+i%n/grain), 91)
		t := fx.Clamp01((m.t*1.3 - at) / 0.3)
		if p.flat {
			t = math.Floor(t + 0.5)
		}
		for _, v := range []struct {
			*picture
			f float64
		}{{a, 1 - t}, {b, t}} {
			if f := v.f * float64(v.cover[i]); f > 0 {
				p.cover(x0+i%n, y0+i/n, mix(v.ink[i], pal.flash, heat), f)
			}
		}
	}
	// A ring of light leaves the square.
	size := float64(n)
	r, thick := size*(0.3+0.6*fx.EaseOut(m.t)), 0.8+size/40
	for dy := -n; dy <= n; dy++ {
		for dx := -n; dx <= n; dx++ {
			d := math.Abs(math.Hypot(float64(dx), float64(dy)) - r)
			if f := fx.Clamp01(thick + 0.5 - d); f > 0 {
				p.blend(round(x+size/2)+dx, round(y+size/2)+dy, pal.won, 0.7*(1-m.t)*f)
			}
		}
	}
}

// chip draws a turned rectangle, half as wide as w and half as high as h, around x, y.
func (p *painter) chip(x, y, w, h, turn float64, c col, alpha float64) {
	if alpha <= 0 {
		return
	}
	sin, cos := math.Sincos(turn)
	reach := math.Hypot(w, h) + 1
	hit := false
	for v := round(y - reach); v <= round(y+reach); v++ {
		for u := round(x - reach); u <= round(x+reach); u++ {
			dx, dy := float64(u)+0.5-x, float64(v)+0.5-y
			f := fx.Clamp01(w-math.Abs(dx*cos+dy*sin)+0.5) * fx.Clamp01(h-math.Abs(dy*cos-dx*sin)+0.5)
			if p.flat {
				if f < 0.5 {
					continue
				}
				f = 1
			}
			if f > 0 {
				hit = true
				p.blend(u, v, c, f*alpha)
			}
		}
	}
	if !hit {
		// Too small for the middle of any pixel.
		p.blend(int(math.Floor(x)), int(math.Floor(y)), c, alpha)
	}
}

func (p *painter) shatter(l Layout, pal *palette, a CaptureAnim, now time.Duration) {
	if a.At >= chess.NoSquare || a.Piece == chess.NoPiece || a.Piece.Type() > chess.King {
		return
	}
	size := float64(l.pixels())
	// The smallest drawing serves a glyph too: it breaks into the piece it stands for.
	pic := pal.picture(a.Piece, max(l.pixels(), spriteSizes[len(spriteSizes)-1]))
	x, y := origin(l, float64(a.At.File()), float64(a.At.Rank()))
	dx, dy := a.blow()
	if l.Flip {
		dx, dy = -dx, -dy
	}
	t := span(now, a.Start, a.Dur)
	across := min(max(l.pixels()/2, 6), 14) // how many shards the square has in a row
	half := size / float64(across) / 2
	for i := range across * across {
		ox := (float64(i%across)+0.5)/float64(across) - 0.5
		oy := (float64(i/across)+0.5)/float64(across) - 0.5
		at := int((oy+0.5)*float64(pic.n))*pic.n + int((ox+0.5)*float64(pic.n))
		if pic.cover[at] < 0.5 {
			continue
		}
		seed := uint64(i)<<8 | uint64(a.At)
		m := shard(seed, ox, oy, dx, dy, t)
		spin := t * 9 * (fx.HashFrac(seed, 5) - 0.5)
		big := half * (1.15 - 0.5*t) * (0.75 + 0.5*fx.HashFrac(seed, 6))
		p.chip(x+size*(m.x+0.5), y+size*(m.y+0.5), big, big*(0.7+0.3*fx.HashFrac(seed, 7)), spin, pic.ink[at], m.alpha)
	}
}

func (p *painter) confetti(l Layout, pal *palette, a OverAnim, now time.Duration) {
	file, rank, headroom := a.place(l.Flip)
	x, y := origin(l, file, rank)
	size := float64(l.pixels())
	for i := range confettiCount {
		m := confetto(i, now-a.Start, headroom)
		if m.alpha <= 0 {
			continue
		}
		c := pal.confetti[i%len(pal.confetti)]
		big := size * (0.035 + 0.02*fx.HashFrac(uint64(i), 11))
		turn := (now-a.Start).Seconds()*(3+5*fx.HashFrac(uint64(i), 12)) + float64(i)
		p.chip(x+size*(m.x+0.5), y+size*(m.y+0.5), big*1.4, big*0.8, turn, c, m.alpha)
	}
}
