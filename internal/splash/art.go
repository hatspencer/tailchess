package splash

// The drawings: the pieces that spell the name and the knight, one character per pixel. A
// pixel is half a cell high and one cell wide, so it is square on screen.
//
// The mark is a position on one rank of a chessboard. Each letter is a piece on its own
// square, and the squares change between light and dark as on a board. "tail" is the white
// side and has the text colour. "chess" is the other side and has the accent.

const (
	word      = "TAILCHESS"
	wordSplit = 4
	letterW   = 5
	letterH   = 6
)

// A square of the board: one cell narrower than it is high, because a letter needs a margin
// of one pixel on each side.
const (
	tileW = letterW + 2
	tileH = letterH + 2
)

// glyphs is the wordmark face. Each letter is a piece: its stems are two pixels wide, and a
// bar at its foot is a base of two rows. T has the battlements of a rook. A has the point of
// a bishop. I is a pawn: a head, a collar and a foot. L is the move of a knight.
var glyphs = map[rune][letterH]string{
	'T': {"#.#.#", "#####", ".###.", ".###.", ".###.", ".###."},
	'A': {"..#..", ".###.", "##.##", "#####", "##.##", "##.##"},
	'I': {".###.", ".###.", "..#..", ".###.", "#####", "#####"},
	'L': {"##...", "##...", "##...", "##...", "#####", "#####"},
	'C': {".####", "##...", "##...", "##...", "#####", ".####"},
	'H': {"##.##", "##.##", "#####", "#####", "##.##", "##.##"},
	'E': {"#####", "##...", "####.", "##...", "#####", "#####"},
	'S': {".####", "##...", ".###.", "...##", "#####", "####."},
}

// The knight, facing right: '#' body, '+' its shaded side, 'm' mane, 'o' eye, 'b' plinth.
const (
	knightW = 12
	knightH = 11
)

var knight = [knightH]string{
	"....m.#.....",
	"...mm###....",
	"..mm#####...",
	".mmm#o#####.",
	".mm#########",
	"mmm####+####",
	"mm####..+##.",
	".mm####.....",
	".mm#####....",
	"..bbbbbbbb..",
	".bbbbbbbbbb.",
}

// knightNeck is the row of the neck that a nod folds away: the rows above it come down by
// one pixel and the plinth stays where it is.
const knightNeck = 7

// The mark: the knight, a gap and the rank with the word. The knight and the rank stand on
// the bottom row of the mark, and the rank starts on an even row: a square is whole cells.
const (
	markGap  = 1
	rankX0   = knightW + markGap
	markPxH  = knightH + 1
	knightY0 = markPxH - knightH
	rankY0   = markPxH - tileH
	letterY0 = rankY0 + 1
	rankW    = len(word) * tileW
	markW    = rankX0 + rankW
)

// letter is one letter of the word at its place in the mark.
type letter struct {
	art [letterH]string
	// x is the left column of the letter in the mark. Its square starts one column before.
	x, w   int
	accent bool
}

var letters = func() []letter {
	var out []letter
	for i, r := range word {
		out = append(out, letter{art: glyphs[r], x: rankX0 + i*tileW + 1, w: letterW, accent: i >= wordSplit})
	}
	return out
}()

// lightSquare reports whether the square at a file and a rank of the board is light. File 0
// of rank 0 is the square of the first letter.
func lightSquare(file, rank int) bool { return (file+rank)&1 == 0 }
