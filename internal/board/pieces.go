package board

import (
	"strings"

	"tailchess/internal/chess"
	"tailchess/internal/kit/ui"
)

// glyphs by colour and type. The outlined ones are White's.
var glyphs = [2][7]rune{
	{' ', '♙', '♘', '♗', '♖', '♕', '♔'},
	{' ', '♟', '♞', '♝', '♜', '♛', '♚'},
}

// Glyph is the Unicode character of a piece, one cell wide, a space for chess.NoPiece.
func Glyph(p chess.Piece) string {
	if p.Type() > chess.King {
		return " "
	}
	return string(glyphs[p.Color()][p.Type()])
}

// letter is the FEN letter: upper case for White.
func letter(p chess.Piece) rune {
	l := p.Type().Letter()
	if l == "" {
		return ' '
	}
	if p.Color() == chess.Black {
		return rune(l[0]) + 'a' - 'A'
	}
	return rune(l[0])
}

// Sprite is one piece as rows of 2*rows cells, on a plain square of the theme, for a dialog
// that offers pieces (a promotion). Rows are 8, 6, 5, 4 or 3; another number takes the next
// smaller drawing. With colour off it is the letter of the piece in the middle of the square.
func Sprite(p chess.Piece, rows int, theme Theme, dark bool) []string {
	n := spriteSizes[len(spriteSizes)-1]
	for _, size := range spriteSizes {
		if size <= 2*rows {
			n = size
			break
		}
	}
	if !ui.ColorEnabled() {
		out := make([]string, n/2)
		for y := range out {
			out[y] = strings.Repeat(" ", n)
		}
		mid := (n/2 - 1) / 2
		out[mid] = strings.Repeat(" ", (n-1)/2) + string(letter(p)) + strings.Repeat(" ", n-(n-1)/2-1)
		return out
	}
	q := &shared
	q.mu.Lock()
	defer q.mu.Unlock()
	q.inks.use(ui.Profile())
	q.clear(n, n/2)
	l := Layout{SqW: n, SqH: n / 2, Style: Pixel}
	pal := q.inks.palette(theme, l.look())
	c := pal.square[0]
	if dark {
		c = pal.square[1]
	}
	for i := range q.px {
		q.px[i] = c
	}
	if p.Type() != chess.NoType && p.Type() <= chess.King {
		q.piece(l, pal, p, 0, 0)
	}
	return q.rows()
}

// Captured is the pieces of side c that are gone from the board, the queen first: what to show
// beside the other player. A promoted pawn counts as a pawn that is gone, and a second queen
// never makes up for a rook.
func Captured(squares [64]chess.Piece, c chess.Color) []chess.Piece {
	have := [7]int{}
	for _, p := range squares {
		if p != chess.NoPiece && p.Color() == c && p.Type() <= chess.King {
			have[p.Type()]++
		}
	}
	start := [7]int{chess.Pawn: 8, chess.Knight: 2, chess.Bishop: 2, chess.Rook: 2, chess.Queen: 1, chess.King: 1}
	// Each piece above its starting number was a pawn.
	for t := chess.Knight; t <= chess.Queen; t++ {
		have[chess.Pawn] += max(0, have[t]-start[t])
	}
	var out []chess.Piece
	for t := chess.Queen; t >= chess.Pawn; t-- {
		for range start[t] - have[t] {
			out = append(out, chess.NewPiece(c, t))
		}
	}
	return out
}

// Value is the usual worth of a piece in pawns, 0 for a king.
func Value(p chess.Piece) int {
	switch p.Type() {
	case chess.Pawn:
		return 1
	case chess.Knight, chess.Bishop:
		return 3
	case chess.Rook:
		return 5
	case chess.Queen:
		return 9
	}
	return 0
}
