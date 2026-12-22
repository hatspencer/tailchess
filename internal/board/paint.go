package board

import (
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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

	w, h  int   // cells
	px    []col // w by 2h pixels
	over  []rune
	overC []col
	row   []byte // the row that is being written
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
	p.inks.use(ui.Profile())
	p.clear(w, h)
	p.scene(&s, l, p.inks.palette(s.Theme, l.look()))
	return p.rows()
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

func (p *painter) clear(w, h int) {
	if p.w != w || p.h != h {
		p.w, p.h = w, h
		p.px, p.over, p.overC = make([]col, 2*w*h), make([]rune, w*h), make([]col, w*h)
		return
	}
	clear(p.px)
	clear(p.over)
}

func (p *painter) set(x, y int, c col) {
	if x >= 0 && y >= 0 && x < p.w && y < 2*p.h {
		p.px[y*p.w+x] = c
	}
}

// blend lays c over a pixel with strength f.
func (p *painter) blend(x, y int, c col, f float64) {
	if x >= 0 && y >= 0 && x < p.w && y < 2*p.h {
		q := &p.px[y*p.w+x]
		if *q == 0 && f < snapAt {
			return // nothing to blend with: a faint speck off the board would be a bright one
		}
		if *q == 0 {
			*q = c
			return
		}
		*q = mix(*q, c, f)
	}
}

// put lays a character over a cell; the pixels under it stay its background.
func (p *painter) put(x, y int, r rune, c col) {
	if x >= 0 && y >= 0 && x < p.w && y < p.h {
		p.over[y*p.w+x], p.overC[y*p.w+x] = r, c
	}
}

func (p *painter) scene(s *Scene, l Layout, pal *palette) {
	st := &p.stage
	for sq := range chess.NoSquare {
		p.square(s, l, pal, sq)
	}
	if l.Coords {
		for i := range 8 {
			sq := l.squareOf(i, 7-i)
			p.put(l.X-gutterW, l.Y+(7-i)*l.SqH+(l.SqH-1)/2, rune('1'+sq.Rank()), pal.label)
			p.put(l.X+i*l.SqW+(l.SqW-1)/2, l.Y+8*l.SqH, rune('a'+sq.File()), pal.label)
		}
	}
	for sq := range chess.NoSquare {
		if q := st.pieces[sq]; q != chess.NoPiece {
			x, y := origin(l, float64(sq.File()), float64(sq.Rank()))
			if sq == s.Mate {
				p.fallen(l, pal, q, x, y, st.topple)
			} else {
				p.piece(l, pal, q, x, y)
			}
		}
	}
	for _, m := range st.morphs {
		p.morph(l, pal, m)
	}
	// All the shadows first, so that no piece in the air is darkened by another.
	for _, m := range st.moves {
		p.shadow(l, pal, m)
	}
	for _, m := range st.moves {
		x, y := origin(l, m.x, m.y)
		p.piece(l, pal, m.piece, x, y-m.lift*float64(l.SqW))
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
	return float64(l.X) + x*float64(l.SqW), 2 * (float64(l.Y) + (7-y)*float64(l.SqH))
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
	n := r.W
	x0, y0 := r.X, 2*r.Y-l.raise()
	glow := 0.0
	if m.cursor {
		glow = 0.7 + 0.3*s.breath(cursorPeriod)
	}
	framed := n >= 4 && y0 >= 0
	if m.cursor && !framed {
		// No room for a frame: the whole square is the cursor.
		c = mix(c, pal.cursor, glow)
	}
	for y := max(-y0, 0); y < n; y++ {
		row := p.px[(y0+y)*p.w+x0:][:n]
		for x := range row {
			row[x] = c
		}
	}
	if m.target > 0 {
		p.target(l, pal, m, r, c)
	}
	if m.cursor && framed {
		edge := mix(c, pal.cursor, glow)
		t := 1 + n/16
		for y := range n {
			for x := range n {
				if min(x, y, n-1-x, n-1-y) < t {
					p.set(x0+x, y0+y, edge)
				}
			}
		}
	}
}

// target marks a square a piece may go to: a dot in the middle, or corners around a piece.
func (p *painter) target(l Layout, pal *palette, m *marks, r Rect, under col) {
	n, x0, y0 := r.W, r.X, 2*r.Y-l.raise()
	switch {
	case n < 6 && m.capture:
		for y := range n {
			for x := range n {
				p.blend(x0+x, y0+y, pal.target, 0.6*m.target)
			}
		}
	case n < 6:
		if m.target > 0.5 {
			p.put(x0+(n-1)/2, r.Y+(r.H-1)/2, '•', pal.target)
		}
	case m.capture:
		k := float64(n) * 0.32 * m.target
		ink := mix(under, pal.target, 0.85)
		for y := range n {
			for x := range n {
				if float64(min(x, n-1-x)+min(y, n-1-y)) < k {
					p.set(x0+x, y0+y, ink)
				}
			}
		}
	default:
		rad := max(float64(n)*0.17, 1) * m.target
		mid := float64(n-1) / 2
		ink := mix(under, pal.target, 0.8)
		for y := range n {
			for x := range n {
				if math.Hypot(float64(x)-mid, float64(y)-mid) <= rad+0.25 {
					p.set(x0+x, y0+y, ink)
				}
			}
		}
	}
}

// piece draws a piece with the top left pixel of its square at x, y.
func (p *painter) piece(l Layout, pal *palette, q chess.Piece, x, y float64) {
	x0, y0 := round(x), round(y)
	ink := &pal.piece[q.Color()]
	if l.Style != Pixel {
		p.put(x0+(l.SqW-1)/2, (y0+1)/2+(l.SqH-1)/2, symbol(q, l.Style), ink[toneBody])
		return
	}
	sp := sprites[l.SqW][q.Type()]
	for i, t := range sp.px {
		if t != toneNone {
			p.set(x0+i%sp.n, y0+i/sp.n, ink[t])
		}
	}
}

// symbol is the character of a piece on a coloured board. The filled glyphs serve both sides,
// coloured in: the outlined ones are thin lines that a coloured square swallows.
func symbol(q chess.Piece, style Style) rune {
	if style == Letters {
		return letter(q)
	}
	return glyphs[1][q.Type()]
}

func (p *painter) shadow(l Layout, pal *palette, m flight) {
	if l.Style != Pixel || m.lift <= 0 {
		return
	}
	x, y := origin(l, m.x, m.y)
	x0, y0 := round(x+m.lift*float64(l.SqW)*0.3)+1, round(y)+1
	sp := sprites[l.SqW][m.piece.Type()]
	for i, t := range sp.px {
		if t != toneNone {
			p.blend(x0+i%sp.n, y0+i/sp.n, pal.shadow, 0.28)
		}
	}
}

// fallen draws a king that has turned by f of a quarter turn, and lost some of its colour.
func (p *painter) fallen(l Layout, pal *palette, q chess.Piece, x, y, f float64) {
	if l.Style != Pixel || f <= 0 {
		p.piece(l, pal, q, x, y)
		return
	}
	sp := sprites[l.SqW][q.Type()]
	ink := &pal.piece[q.Color()]
	x0, y0, mid := round(x), round(y), float64(sp.n-1)/2
	sin, cos := math.Sincos(f * math.Pi / 2)
	for dy := range sp.n {
		for dx := range sp.n {
			// Where this pixel of the square was before the turn.
			u, v := float64(dx)-mid, float64(dy)-mid
			t := sp.at(round(u*cos+v*sin+mid), round(-u*sin+v*cos+mid))
			if t != toneNone {
				p.blend(x0+dx, y0+dy, ink[t], 1-0.2*f)
			}
		}
	}
}

// morph turns one piece into another: pixel by pixel in no order, white-hot in the middle.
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
	a, b := sprites[l.SqW][m.from.Type()], sprites[l.SqW][m.to.Type()]
	x0, y0, ink := round(x), round(y), &pal.piece[m.to.Color()]
	for i := range a.px {
		t := a.px[i]
		if fx.HashFrac(uint64(i), 91) < m.t*1.05 {
			t = b.px[i]
		}
		if t != toneNone {
			p.set(x0+i%a.n, y0+i/a.n, mix(ink[t], pal.flash, heat))
		}
	}
	// A ring of light leaves the square.
	n := float64(l.SqW)
	r := n * (0.3 + 0.6*fx.EaseOut(m.t))
	for dy := -l.SqW; dy <= l.SqW; dy++ {
		for dx := -l.SqW; dx <= l.SqW; dx++ {
			if d := math.Hypot(float64(dx), float64(dy)) - r; d > -0.8 && d < 0.8 {
				p.blend(round(x+n/2)+dx, round(y+n/2)+dy, pal.won, 0.7*(1-m.t))
			}
		}
	}
}

func (p *painter) shatter(l Layout, pal *palette, a CaptureAnim, now time.Duration) {
	if a.At >= chess.NoSquare {
		return
	}
	n := l.SqW
	if n < 6 {
		n = 6 // the smallest drawing: a glyph breaks into the sprite it stands for
	}
	sp := sprites[n][a.Piece.Type()]
	if sp == nil {
		return
	}
	ink := &pal.piece[a.Piece.Color()]
	x, y := origin(l, float64(a.At.File()), float64(a.At.Rank()))
	size := float64(l.SqW)
	cx, cy := x+(size-1)/2, y+(size-1)/2
	dx, dy := a.blow()
	if l.Flip {
		dx, dy = -dx, -dy
	}
	t := span(now, a.Start, a.Dur)
	for i, tn := range sp.px {
		if tn == toneNone || (l.SqW < 6 && i%3 != 0) {
			continue
		}
		ox := (float64(i%n) - float64(n-1)/2) / float64(n)
		oy := (float64(i/n) - float64(n-1)/2) / float64(n)
		m := shard(uint64(i)<<8|uint64(a.At), ox, oy, dx, dy, t)
		p.blend(round(cx+m.x*size), round(cy+m.y*size), ink[tn], m.alpha)
	}
}

func (p *painter) confetti(l Layout, pal *palette, a OverAnim, now time.Duration) {
	file, rank, headroom := a.place(l.Flip)
	x, y := origin(l, file, rank)
	size := float64(l.SqW)
	for i := range confettiCount {
		m := confetto(i, now-a.Start, headroom)
		if m.alpha <= 0 {
			continue
		}
		c := pal.confetti[i%len(pal.confetti)]
		px, py := round(x+size/2+m.x*size), round(y+size/2+m.y*size)
		p.blend(px, py, c, m.alpha)
		if l.SqW >= 10 {
			p.blend(px+1, py, c, m.alpha)
		}
		if l.SqW >= 16 {
			p.blend(px, py+1, c, m.alpha)
			p.blend(px+1, py+1, c, m.alpha)
		}
	}
}

// rows turns the buffer into text. A cell whose halves have one colour is a space on that
// colour, the cheapest cell for a terminal; of the two half blocks the one is taken that keeps
// more of the colours already set. A row depends on its own cells and nothing else.
func (p *painter) rows() []string {
	out := make([]string, p.h)
	for y := range out {
		line := p.row[:0]
		var fg, bg col // in force; both 0 after a reset
		top, bot := p.px[2*y*p.w:][:p.w], p.px[(2*y+1)*p.w:][:p.w]
		var a, b, a0, b0 col // the halves as shown, and the colours they came from
		for x := range p.w {
			if top[x] != a0 {
				a0 = top[x]
				a = p.inks.nearest(a0)
			}
			if bot[x] != b0 {
				b0 = bot[x]
				b = p.inks.nearest(b0)
			}
			r, nf, nb := ' ', fg, a
			switch over := p.over[y*p.w+x]; {
			case over != 0:
				r, nf, nb = over, p.inks.nearest(p.overC[y*p.w+x]), b
			case a == b:
			case b == 0, b == bg && a != 0, a == fg && a != 0:
				r, nf, nb = '▀', a, b
			default:
				r, nf, nb = '▄', b, a
			}
			if r == ' ' && nb == 0 {
				nf = 0
			}
			if nf == 0 && nb == 0 && (fg != 0 || bg != 0) {
				line = append(line, "\x1b[m"...)
				fg, bg = 0, 0
			} else if nf != fg || nb != bg {
				line = append(line, "\x1b["...)
				if nf != fg {
					line = append(line, p.inks.params(nf, false)...)
					if nb != bg {
						line = append(line, ';')
					}
				}
				if nb != bg {
					line = append(line, p.inks.params(nb, true)...)
				}
				line = append(line, 'm')
				fg, bg = nf, nb
			}
			line = utf8.AppendRune(line, r)
		}
		if fg != 0 || bg != 0 {
			line = append(line, "\x1b[m"...)
		}
		out[y], p.row = string(line), line
	}
	return out
}
