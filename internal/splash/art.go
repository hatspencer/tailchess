package splash

// The drawings: the wordmark's letters and the knight, one character per pixel. A pixel is
// half a cell high and one cell wide, so it is square on screen.

// word is the name, split where it changes colour: "tail" in the text colour, "chess" in the
// accent.
const (
	word      = "TAILCHESS"
	wordSplit = 4
	letterH   = 7
)

// glyphs is the wordmark face: seven pixels high, strokes two pixels wide, corners cut.
var glyphs = map[rune][letterH]string{
	'T': {"######", "######", "..##..", "..##..", "..##..", "..##..", "..##.."},
	'A': {".####.", "######", "##..##", "##..##", "######", "##..##", "##..##"},
	'I': {"##", "##", "##", "##", "##", "##", "##"},
	'L': {"##....", "##....", "##....", "##....", "##....", "######", "######"},
	'C': {".#####", "######", "##....", "##....", "##....", "######", ".#####"},
	'H': {"##..##", "##..##", "##..##", "######", "######", "##..##", "##..##"},
	'E': {"######", "######", "##....", "#####.", "##....", "######", "######"},
	'S': {".#####", "######", "##....", ".####.", "....##", "######", "#####."},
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

// The mark: the knight, a gap and the word, all standing on a strip of chequered board.
const (
	markGap  = 2
	letterX0 = knightW + markGap
	markPxH  = knightH + 1
)

// letter is one letter of the word at its place in the mark.
type letter struct {
	art    [letterH]string
	x, w   int
	accent bool
}

var letters, markW = func() ([]letter, int) {
	var out []letter
	x := letterX0
	for i, r := range word {
		g := glyphs[r]
		out = append(out, letter{art: g, x: x, w: len(g[0]), accent: i >= wordSplit})
		x += len(g[0]) + 1
	}
	return out, x - 1
}()
