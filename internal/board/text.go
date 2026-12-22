package board

import (
	"math"

	"tailchess/internal/chess"
)

// The board without colour. Everything the pixels say is said with characters: a dark square is
// dotted, [ ] is the cursor, ( ) the selected piece, and a mark at the piece says the rest.
const (
	shadeDark  = '·'
	markLast   = ':'
	markCheck  = '!'
	markMate   = '#'
	markTarget = 'o'
	markTake   = 'x'
)

type textGrid struct {
	w, h  int
	cells []rune
}

func (g *textGrid) put(x, y int, r rune) {
	if x >= 0 && y >= 0 && x < g.w && y < g.h {
		g.cells[y*g.w+x] = r
	}
}

func renderText(s *Scene, l Layout, st *stage) []string {
	g := &textGrid{w: l.W, h: l.H, cells: make([]rune, l.W*l.H)}
	for i := range g.cells {
		g.cells[i] = ' '
	}
	if l.Coords {
		for i := range 8 {
			sq := l.squareOf(i, 7-i)
			g.put(l.X-gutterW, l.Y+(7-i)*l.SqH+(l.SqH-1)/2, rune('1'+sq.Rank()))
			g.put(l.X+i*l.SqW+(l.SqW-1)/2, l.Y+8*l.SqH, rune('a'+sq.File()))
		}
	}
	// The square and what stands on it first, the brackets last: on the smallest board the left
	// one takes a cell of the square beside it.
	for sq := range chess.NoSquare {
		g.square(l, st, sq)
	}
	for _, m := range st.morphs {
		q := m.from
		if m.t >= 0.5 {
			q = m.to
		}
		r := l.Rect(m.at)
		g.put(r.X+(r.W-1)/2, r.Y+(r.H-1)/2, l.symbol(q))
	}
	for _, m := range st.moves {
		x, y := origin(l, m.x, m.y)
		g.put(round(x/cellW)+(l.SqW-1)/2, round(y/cellH)+(l.SqH-1)/2, l.symbol(m.piece))
	}
	for sq := range chess.NoSquare {
		m := &st.marks[sq]
		if m.selected && !m.cursor {
			g.brackets(l, sq, '(', ')')
		}
	}
	if s.Cursor < chess.NoSquare {
		g.brackets(l, s.Cursor, '[', ']')
	}
	if !s.Still {
		g.particles(s, l)
	}
	rows := make([]string, l.H)
	for y := range rows {
		rows[y] = string(g.cells[y*l.W : (y+1)*l.W])
	}
	return rows
}

func (g *textGrid) square(l Layout, st *stage, sq chess.Square) {
	r := l.Rect(sq)
	m := &st.marks[sq]
	if isDark(sq) {
		for y := range r.H {
			for x := range r.W {
				g.put(r.X+x, r.Y+y, shadeDark)
			}
		}
	}
	x, y := r.X+(r.W-1)/2, r.Y+(r.H-1)/2
	if q := st.pieces[sq]; q != chess.NoPiece {
		g.put(x, y, l.symbol(q))
	} else if m.target > 0 && !m.capture {
		g.put(x, y, markTarget)
	}
	mark := rune(0)
	switch {
	case m.mate > 0:
		mark = markMate
	case m.check:
		mark = markCheck
	case m.target > 0 && m.capture:
		mark = markTake
	case m.last > 0:
		mark = markLast
	}
	if mark == 0 {
		return
	}
	if r.H == 1 {
		g.put(x+1, y, mark)
		return
	}
	g.put(x, r.Y+r.H-1, mark)
	g.put(x+1, r.Y+r.H-1, mark)
}

func (g *textGrid) brackets(l Layout, sq chess.Square, left, right rune) {
	r := l.Rect(sq)
	x0 := r.X
	if r.W < 3 {
		x0--
	}
	for y := range r.H {
		g.put(x0, r.Y+y, left)
		g.put(r.X+r.W-1, r.Y+y, right)
	}
}

// particles are a few characters, where the pixels have hundreds.
func (g *textGrid) particles(s *Scene, l Layout) {
	size, tall := float64(l.SqW), float64(l.SqH)
	at := func(file, rank float64, m mote, r rune) {
		x, y := origin(l, file, rank)
		if m.alpha > 0.3 {
			g.put(int(math.Floor(x/cellW+(0.5+m.x)*size)), int(math.Floor(y/cellH+(0.5+m.y)*tall)), r)
		}
	}
	for _, a := range s.Anims {
		if s.Now >= a.End() {
			continue
		}
		switch a := a.(type) {
		case CaptureAnim:
			if s.Now < a.Start || a.At >= chess.NoSquare {
				continue
			}
			dx, dy := a.blow()
			if l.Flip {
				dx, dy = -dx, -dy
			}
			for i := range 6 {
				ang := float64(i) / 6 * 2 * math.Pi
				at(float64(a.At.File()), float64(a.At.Rank()), shard(uint64(i)<<8|uint64(a.At), 0.35*math.Cos(ang), 0.35*math.Sin(ang), dx, dy,
					span(s.Now, a.Start, a.Dur)), '*')
			}
		case OverAnim:
			file, rank, headroom := a.place(l.Flip)
			for i := range confettiCount / 4 {
				at(file, rank, confetto(i, s.Now-a.Start, headroom), []rune("*+'")[i%3])
			}
		}
	}
}

// symbol is the character of a piece without colour: here the outlined glyphs are what tells
// White from Black.
func (l Layout) symbol(q chess.Piece) rune {
	if l.Style == Glyphs {
		return glyphs[q.Color()][q.Type()]
	}
	return letter(q)
}
