package splash

// The drawings: the pieces that spell the name and the knight, as outlines. raster.go turns
// them into pixels.
//
// The mark is a position on one rank of a chessboard. Each letter is a piece on its own
// square, and the squares change between light and dark as on a board. "tail" is the white
// side and has the text colour. "chess" is the other side and has the accent.
//
// The unit of all sizes and outlines here is one cell in width and half a cell in height,
// which is a square on screen. A cell shows two colours in quarters of its area, so an edge is
// sharp on a multiple of 0.5 across and of 1 down. Everywhere else it is a blend.

const (
	word      = "TAILCHESS"
	wordSplit = 4
)

// A square of the board: one cell narrower than it is high. A letter keeps half a cell from
// each side of its square, and one unit from its top and its bottom.
const (
	tileW = 7
	tileH = 8
)

// material is what a shape is made of. The palette has its colour.
type material uint8

const (
	body   material = iota // the colour of the side
	accent                 // the accent of the theme
	eye                    // the eye of the knight, which a blink closes
)

// shape is one part of a piece. A piece is a list of shapes, the first one at the back.
type shape struct {
	// path is the outline in the commands M, L, C and Z of SVG with absolute coordinates, and
	// O x y rx ry for an ellipse. A second outline inside the first one is a hole.
	path string
	of   material
	// tone makes the shape lighter (to 1) or darker (to -1) than its material.
	tone float64
	// bevel is how far the light goes in from an edge. The light comes from the upper left.
	bevel float64
}

// letterBevel is the rounded edge of each letter.
const letterBevel = 1.1

// glyphs is the wordmark face, each letter on its square of tileW by tileH.
var glyphs = map[rune][]shape{
	// A rook: three battlements, a shaft that becomes wider, and a foot.
	'T': {
		{path: "M 2 2.6 L 5 2.6 L 5 5 L 5.5 6 L 5.5 7 L 1.5 7 L 1.5 6 L 2 5 Z", bevel: letterBevel},
		{path: "M .5 1 L 2 1 L 2 2 L 3 2 L 3 1 L 4 1 L 4 2 L 5 2 L 5 1 L 6.5 1 L 6.5 3 L 5.5 3.4 L 1.5 3.4 L .5 3 Z", bevel: letterBevel},
	},
	// A bishop: the pointed hat with a ball on it.
	'A': {
		{path: "M 3.5 1 C 4.8 1.8 6.4 3.6 6.5 7 L 4.5 7 L 4.5 5 L 2.5 5 L 2.5 7 L .5 7 C .6 3.6 2.2 1.8 3.5 1 Z" +
			" M 3.5 2.7 C 3.9 3 4.2 3.5 4.3 4 L 2.7 4 C 2.8 3.5 3.1 3 3.5 2.7 Z", bevel: letterBevel},
		{path: "O 3.5 1 .7 .8", bevel: .7},
	},
	// A pawn: a round head, a collar, a body and a foot.
	'I': {
		{path: "M 2.6 3 L 4.4 3 C 4.4 4.4 4.9 5.2 5.6 6 L 1.4 6 C 2.1 5.2 2.6 4.4 2.6 3 Z", bevel: letterBevel},
		{path: "M 1 6 L 6 6 L 6 7 L 1 7 Z", bevel: .8},
		{path: "O 3.5 2.1 1.5 1.3", bevel: letterBevel},
	},
	// L and E stand on a foot with a step.
	'L': {
		{path: "M 1 1 L 3 1 L 3 5 L 5.5 5 L 5.5 6 L 1 6 Z", bevel: letterBevel},
		{path: "M .5 6 L 6 6 L 6 7 L .5 7 Z", bevel: .8},
	},
	'C': {
		{path: "M 6.2 1 L 3.8 1 C 1.6 1 .5 2.2 .5 4 C .5 5.8 1.6 7 3.8 7 L 6.2 7 L 6.2 5 L 4 5 C 3 5 2.5 4.6 2.5 3.6" +
			" C 2.5 2.6 3 2.1 4 2.1 L 6.2 2.1 Z", bevel: letterBevel},
	},
	'H': {
		{path: "M .5 1 L 2.5 1 L 2.5 3 L 4.5 3 L 4.5 1 L 6.5 1 L 6.5 7 L 4.5 7 L 4.5 5 L 2.5 5 L 2.5 7 L .5 7 Z", bevel: letterBevel},
	},
	'E': {
		{path: "M 1 1 L 6 1 L 6 2.2 L 3 2.2 L 3 3 L 5.5 3 L 5.5 4 L 3 4 L 3 5 L 6 5 L 6 6 L 1 6 Z", bevel: letterBevel},
		{path: "M .5 6 L 6.5 6 L 6.5 7 L .5 7 Z", bevel: .8},
	},
	'S': {
		{path: "M 6.2 1 L 2.8 1 C 1.2 1 .5 1.6 .5 2.5 C .5 3.5 1.2 4 2.6 4 L 3.9 4 C 4.4 4 4.5 4.2 4.5 4.5" +
			" C 4.5 4.9 4.4 5 3.9 5 L .8 5 L .8 7 L 4 7 C 5.7 7 6.5 6.2 6.5 4.9 C 6.5 3.6 5.8 3 4.4 3" +
			" L 3.1 3 C 2.6 3 2.5 2.8 2.5 2.5 C 2.5 2.2 2.6 2.1 3.1 2.1 L 6.2 2.1 Z", bevel: letterBevel},
	},
}

// The size of the knight.
const (
	knightW = 12
	knightH = 12
)

// knight is the knight of a chess set, facing right.
var knight = []shape{
	// The mane: four locks of hair, from the neck up to the ear.
	{path: "M 3.6 6.5 C 2.2 7 1 8.4 .9 10.2 L 4 10.2 Z", of: accent, tone: -.25, bevel: 1},
	{path: "M 4.4 4.4 C 2.4 4.8 .8 6.2 .3 8.6 C 1.6 8 2.8 7.9 4.2 7.8 Z", of: accent, tone: -.12, bevel: 1},
	{path: "M 5 2.4 C 3 2.8 1.2 4 .7 6 C 2 5.7 3.2 5.6 4.6 5.6 Z", of: accent, bevel: 1},
	{path: "M 5.8 .6 C 4 .9 2.6 1.8 1.8 3.7 C 3 3.4 4.2 3.5 5.4 3.6 Z", of: accent, tone: .05, bevel: 1},
	// The ear.
	{path: "M 5 2.6 L 5.4 0 L 6.2 0 L 7.4 2.4 Z", bevel: .8},
	// The head, the neck and the chest.
	{path: "M 6.2 1.4 C 7 1.6 7.6 2 8.4 2.4 C 9.6 3 10.8 4 11.6 5 C 12.1 5.8 12.1 6.4 11.8 7 C 11.5 7.8 10.6 8.1 9.8 7.9" +
		" C 9.3 7.7 8.9 7.1 8.5 7.1 C 8 7.2 7.9 7.6 7.9 8 C 8 8.4 8.6 8.8 8.9 9.2 C 9.1 9.5 9.2 9.8 9.2 10.2 L 2.8 10.2" +
		" C 2.6 8.8 3.4 7.6 3.8 6.2 C 4.1 4.8 4.4 3.2 5.2 1.8 Z", bevel: 1.3},
	// The shadow of the head on the neck.
	{path: "M 5.6 7 C 7 7.4 7.6 7.2 8.5 7.1 C 8 7.2 7.9 7.6 7.9 8 C 8 8.4 8.6 8.8 8.9 9.2 L 7.8 9.4 C 7 8.6 6.4 8 5.6 7 Z", tone: -.35},
	{path: "M 7 3 L 8 3 L 8 4 L 7 4 Z", of: eye},
	// The nostril, and the chin below the mouth.
	{path: "M 10.5 5 L 11 5 L 11 6 L 10.5 6 Z", tone: -.5},
	{path: "M 12 7 L 9.5 7 L 9.8 7.9 L 11 8 Z", tone: -.3},
	// The foot.
	{path: "M 2 10 L 10 10 L 10 11 L 2 11 Z", of: accent, bevel: .8},
	{path: "M 1 11 L 11 11 L 11 12 L 1 12 Z", of: accent, tone: -.15, bevel: .8},
}

// The mark: the knight, a gap and the rank with the word, which stand on the same line. The
// rank starts on an even row: a square is whole cells.
const (
	markGap = 1
	rankX0  = knightW + markGap
	markH   = knightH
	rankY0  = markH - tileH
	rankW   = len(word) * tileW
	markW   = rankX0 + rankW
)

// letter is one letter of the word at its place in the mark.
type letter struct {
	r rune
	// x is the left edge of the letter's square in the mark.
	x      int
	accent bool
}

var letters = func() []letter {
	var out []letter
	for i, r := range word {
		out = append(out, letter{r: r, x: rankX0 + i*tileW, accent: i >= wordSplit})
	}
	return out
}()

// lightSquare reports whether the square at a file and a rank of the board is light. File 0
// of rank 0 is the square of the first letter.
func lightSquare(file, rank int) bool { return (file+rank)&1 == 0 }
