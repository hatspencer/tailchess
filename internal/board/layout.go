package board

import (
	"tailchess/internal/chess"
	"tailchess/internal/kit/ui"
)

// Style is how the pieces are drawn.
type Style string

// The styles. Auto and Pixel draw sprites where a square has room for one and glyphs below
// that; without colour both draw letters, because a sprite is nothing but colour.
const (
	Auto    Style = "auto"
	Pixel   Style = "pixel"
	Glyphs  Style = "glyph"
	Letters Style = "letter"
)

// Styles are the names a setting may offer, the default first.
func Styles() []string {
	return []string{string(Auto), string(Pixel), string(Glyphs), string(Letters)}
}

// The smallest area Render draws a board in. Below it Render shows a notice. The odd column
// is the left bracket of a cursor on the a-file, for a board without colour.
const (
	MinWidth  = 8*2 + 1
	MinHeight = 8
)

// Room for the coordinates: "8 " left of the board and one row of letters below it.
const (
	gutterW = 2
	gutterH = 1
)

// Room for the frame, on each side of the board: the coordinates lie on it.
const (
	frameW = gutterW
	frameH = gutterH
)

// Layout is where the board lies in an area of W by H cells.
type Layout struct {
	W, H int
	// SqW and SqH are the size of one square in cells. SqW is always twice SqH.
	SqW, SqH int
	// X and Y are the top left cell of the squares, inside the coordinates.
	X, Y int
	// Coords is whether the coordinates fit and are drawn.
	Coords bool
	// Frame is whether there is room for a frame around the squares. The coordinates are then a
	// part of it.
	Frame bool
	// Flip is Black at the bottom.
	Flip bool
	// Style is what is drawn: Pixel, Glyphs or Letters, never Auto.
	Style Style
	// TooSmall means there is no board, only a notice. Nothing else is set then but W and H.
	TooSmall bool
}

// Fit is the largest board of a style in an area of w by h cells. The size of the squares goes
// first: coordinates are drawn only when they fit around the largest board that does.
//
// The answer depends on whether colour is on, as Render does.
func Fit(w, h int, style Style, coords bool) Layout {
	l := Layout{W: w, H: h}
	switch {
	case !ui.ColorEnabled() && style != Glyphs:
		style = Letters
	case style != Glyphs && style != Letters:
		style = Pixel
	}
	rows := []int{8, 6, 5, 4, 3, 2, 1}
	if style != Pixel {
		// One character in a larger square is lost in it.
		rows = rows[4:]
	}
	for _, n := range rows {
		if 8*2*n > w || 8*n > h || w < MinWidth {
			continue
		}
		l.SqW, l.SqH, l.Style = 2*n, n, style
		if style == Pixel && n < 3 {
			l.Style = Glyphs
		}
		freeW, freeH := w-8*l.SqW, h-8*l.SqH
		l.X, l.Y = (freeW+1)/2, freeH/2
		if coords && freeW >= gutterW && freeH >= gutterH {
			l.Coords = true
			l.X, l.Y = max(l.X, gutterW), (freeH-gutterH)/2
		}
		if l.Style == Pixel && freeW >= 2*frameW && freeH >= 2*frameH {
			l.Frame = true
			l.Y = max(l.Y, frameH)
		}
		return l
	}
	l.TooSmall = true
	return l
}

// pixels is how many pixels a square has across and down.
func (l Layout) pixels() int { return cellW * l.SqW }

// raise is how many pixels the coloured squares are above their cells. A character fills one row,
// so in a square of two rows it is at the top. Half a row up, and the square has half a row above
// the character and half a row below it. In the first row of the area, the top squares lose those
// pixels.
func (l Layout) raise() int {
	if l.SqH == 2 {
		return cellH / 2
	}
	return 0
}

// FrameSize is the smallest area in which squares of rows cells in height fit with the
// coordinates and a frame around them. It is wider than MinSize, and a screen that has the room
// can give it to the board.
func FrameSize(rows int) (w, h int) { return 16*rows + 2*frameW, 8*rows + 2*frameH }

// Layout is where Render draws the scene in an area of w by h cells: what a mouse click is
// tested against.
func (s Scene) Layout(w, h int) Layout {
	l := Fit(w, h, s.Style, s.Coordinates)
	l.Flip = s.Flip
	return l
}

// Rect is an area in cells.
type Rect struct{ X, Y, W, H int }

// Rect is the area of a square, empty for chess.NoSquare or without a board.
func (l Layout) Rect(sq chess.Square) Rect {
	if l.TooSmall || sq >= chess.NoSquare {
		return Rect{}
	}
	c, r := l.colRow(sq)
	return Rect{l.X + c*l.SqW, l.Y + r*l.SqH, l.SqW, l.SqH}
}

// SquareAt is the square under the cell x, y of the area, and whether there is one.
func (l Layout) SquareAt(x, y int) (chess.Square, bool) {
	x, y = x-l.X, y-l.Y
	if l.TooSmall || x < 0 || y < 0 || x >= 8*l.SqW || y >= 8*l.SqH {
		return chess.NoSquare, false
	}
	return l.squareOf(x/l.SqW, y/l.SqH), true
}

// Bounds is the area of the board with its coordinates and its frame.
func (l Layout) Bounds() Rect {
	if l.TooSmall {
		return Rect{}
	}
	r := Rect{l.X, l.Y, 8 * l.SqW, 8 * l.SqH}
	if l.Frame {
		return Rect{r.X - frameW, r.Y - frameH, r.W + 2*frameW, r.H + 2*frameH}
	}
	if l.Coords {
		r.X, r.W, r.H = r.X-gutterW, r.W+gutterW, r.H+gutterH
	}
	return r
}

// colRow is the column and the row of a square as it is seen, from the top left.
func (l Layout) colRow(sq chess.Square) (c, r int) {
	if l.Flip {
		return 7 - sq.File(), sq.Rank()
	}
	return sq.File(), 7 - sq.Rank()
}

func (l Layout) squareOf(c, r int) chess.Square {
	if l.Flip {
		return chess.Sq(7-c, r)
	}
	return chess.Sq(c, 7-r)
}

// isDark is whether a square is a dark one: a1 is.
func isDark(sq chess.Square) bool { return (sq.File()+sq.Rank())&1 == 0 }

// MinSize is the smallest area in which squares of rows cells in height fit, with or without
// the coordinates. Rows are 8, 6, 5, 4 and 3 for sprites, 2 and 1 for characters.
func MinSize(rows int, coords bool) (w, h int) {
	w, h = 16*rows, 8*rows
	if coords {
		w, h = w+gutterW, h+gutterH
	}
	return max(w, MinWidth), max(h, MinHeight)
}
