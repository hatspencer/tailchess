package board

import (
	"strings"

	"tailchess/internal/chess"
)

// tone is what one pixel of a sprite is made of. A sprite is one drawing for both sides; the
// theme decides what each tone looks like for White and for Black.
type tone uint8

const (
	toneNone    tone = iota
	toneOutline      // the rim: dark on both sides, so a white piece holds on a light square
	toneBody
	toneLight  // the edge towards the light, upper left
	toneShade  // the edge away from it
	toneDetail // a line inside the body (an eye, the cut of the mitre): dark on White, light on Black
)

// sprite is a square bitmap of tones, n by n pixels, row by row.
type sprite struct {
	n    int
	px   []tone
	lit  int // how many pixels are not empty
	body int
}

func (s *sprite) at(x, y int) tone {
	if x < 0 || y < 0 || x >= s.n || y >= s.n {
		return toneNone
	}
	return s.px[y*s.n+x]
}

// The drawings. '.' is empty, 'o' the outline, '#' the body, 'x' a detail line, '-' a body
// pixel that is always in the shade. A row of half the width is mirrored, which is all of them
// for the symmetrical pieces; the bishop and the knight are written out. Light and shade on
// the body are added by newSprite, from the upper left for every piece.
var art = map[int]map[chess.PieceType]string{
	16: {
		chess.Pawn: `
			........
			........
			......oo
			.....o##
			....o###
			....o###
			.....o##
			....oo##
			....oxxx
			.....o##
			.....o##
			....o###
			...o####
			..o#####
			..oooooo
			........`,
		chess.Knight: `
			................
			.......o.oo.....
			......o#o##o....
			.....o#####xo...
			....o#######xo..
			...o##x#####xo..
			..o##########xo.
			.o###########xo.
			.o#x###o#####xo.
			.oo##oo.o####xo.
			..ooo..o#####xo.
			......o######xo.
			.....o#######xo.
			....o#########o.
			....ooooooooooo.
			................`,
		chess.Bishop: `
			.......oo.......
			......o##o......
			......oooo......
			.....o####o.....
			....o####xxo....
			....o###xx#o....
			....o###x##o....
			....o######o....
			.....o####o.....
			....oxxxxxxo....
			.....o####o.....
			.....o####o.....
			....o######o....
			..oo########oo..
			..oooooooooooo..
			................`,
		chess.Rook: `
			........
			..ooo.oo
			..o#o.o#
			..o#ooo#
			..o#####
			..oxxxxx
			...o####
			....o###
			....o###
			....o###
			....o###
			...o####
			...oxxxx
			..o#####
			..oooooo
			........`,
		chess.Queen: `
			.......o
			....o.o#
			...o#oo#
			.o.o#oo#
			o#oo#oo#
			o#o#####
			.o######
			.o######
			..o#####
			..oxxxxx
			...o####
			...o####
			..oxxxxx
			.o######
			.ooooooo
			........`,
		chess.King: `
			......oo
			....ooo#
			....o###
			....ooo#
			......o#
			..ooooo#
			.o####x#
			.o#####x
			.o######
			..o#####
			..oxxxxx
			...o####
			..oxxxxx
			.o######
			.ooooooo
			........`,
	},
	12: {
		chess.Pawn: `
			......
			....oo
			...o##
			...o##
			....o#
			...oxx
			....o#
			....o#
			...o##
			..o###
			..oooo
			......`,
		chess.Knight: `
			.....o.o....
			....o#o#oo..
			...o######o.
			..o#x#####xo
			.o########xo
			.o#x#oo###xo
			.ooo.o####xo
			....o#####xo
			...o######xo
			..o########o
			..oooooooooo
			............`,
		chess.Bishop: `
			.....oo.....
			....o##o....
			...o###xo...
			...o##x#o...
			...o####o...
			....o##o....
			...oxxxxo...
			....o##o....
			...o####o...
			.oo######oo.
			.oooooooooo.
			............`,
		chess.Rook: `
			......
			.oo.oo
			.o#oo#
			.o####
			.oxxxx
			..o###
			..o###
			..o###
			..oxxx
			.o####
			.ooooo
			......`,
		chess.Queen: `
			.....o
			...o.#
			o.o#o#
			#oo#o#
			o#####
			o#####
			.o####
			.oxxxx
			..o###
			.o####
			.ooooo
			......`,
		chess.King: `
			....o#
			...o##
			....o#
			..ooo#
			.o##x#
			.o###x
			.o####
			..oxxx
			..o###
			.o####
			.ooooo
			......`,
	},
	10: {
		chess.Pawn: `
			.....
			...oo
			..o##
			..o##
			...o#
			...o#
			..o##
			.o###
			.oooo
			.....`,
		chess.Knight: `
			....o.o...
			...o#o#o..
			..o#####o.
			.o#x####xo
			o#######xo
			o#x#o###xo
			.oo.o###xo
			..o######o
			..oooooooo
			..........`,
		chess.Bishop: `
			....oo....
			...o##o...
			..o##x#o..
			..o#x##o..
			..o####o..
			...o##o...
			..oxxxxo..
			.o######o.
			.oooooooo.
			..........`,
		chess.Rook: `
			.....
			.oo.o
			.o#o#
			.o###
			..oxx
			..o##
			..o##
			.o###
			.oooo
			.....`,
		chess.Queen: `
			....o
			o.o.#
			#o#o#
			o####
			o####
			.o###
			.oxxx
			.o###
			.oooo
			.....`,
		chess.King: `
			...o#
			..o##
			...o#
			.ooo#
			o##x#
			o###x
			.o###
			.oxxx
			.oooo
			.....`,
	},
	// Below ten pixels an outline would leave nothing of the body, so these are silhouettes, on
	// squares of their own (see palette).
	8: {
		chess.Pawn: `
			....
			...#
			..##
			..##
			...#
			..##
			.###
			....`,
		chess.Knight: `
			....#...
			...###..
			..#x###.
			.######.
			.##.###.
			...####.
			..#####.
			........`,
		chess.Bishop: `
			...##...
			..##x#..
			..#x##..
			..####..
			...##...
			..####..
			.######.
			........`,
		chess.Rook: `
			....
			.#.#
			.###
			..##
			..##
			..##
			.###
			....`,
		chess.Queen: `
			...#
			#..#
			##.#
			####
			.###
			..##
			.###
			....`,
		chess.King: `
			...#
			..##
			...#
			##.#
			####
			.###
			.###
			....`,
	},
	6: {
		chess.Pawn: `
			...
			..#
			.##
			..#
			.##
			...`,
		chess.Knight: `
			..##..
			.#x##.
			#####.
			#.###.
			.####.
			......`,
		chess.Bishop: `
			..##..
			.##x#.
			.#x##.
			..##..
			.####.
			......`,
		chess.Rook: `
			.#.
			.##
			.##
			.##
			###
			...`,
		chess.Queen: `
			#.#
			#.#
			###
			.##
			.##
			...`,
		chess.King: `
			..#
			.##
			..#
			###
			.##
			...`,
	},
}

// spriteSizes are the pixel sizes with a drawing, largest first.
var spriteSizes = []int{16, 12, 10, 8, 6}

// outlineFrom is the smallest size whose drawings have an outline.
const outlineFrom = 10

// sprites holds every drawing, parsed once.
var sprites = func() map[int]*[7]*sprite {
	out := make(map[int]*[7]*sprite, len(art))
	for n, set := range art {
		var s [7]*sprite
		for t, src := range set {
			s[t] = newSprite(n, src)
		}
		out[n] = &s
	}
	return out
}()

// newSprite parses a drawing, mirrors its half rows and lights the body: a body pixel with the
// outline on its left faces the light, one with the outline on its right is in the shade. A
// body too narrow to have a middle keeps one tone, because at that size the shading would eat
// the shape.
func newSprite(n int, src string) *sprite {
	rows := strings.Fields(src)
	if len(rows) != n {
		panic("board: a sprite has the wrong height")
	}
	s := &sprite{n: n, px: make([]tone, n*n)}
	for y, row := range rows {
		if len(row) == n/2 {
			b := []byte(row)
			for i := len(row) - 1; i >= 0; i-- {
				b = append(b, row[i])
			}
			row = string(b)
		}
		if len(row) != n {
			panic("board: a sprite has the wrong width")
		}
		for x := range n {
			t := toneNone
			switch row[x] {
			case 'o':
				t = toneOutline
			case '#':
				t = toneBody
			case 'x':
				t = toneDetail
			case '-':
				t = toneShade
			}
			s.px[y*n+x] = t
			if t != toneNone {
				s.lit++
			}
			if t == toneBody {
				s.body++
			}
		}
		s.shadeRow(y)
	}
	return s
}

func (s *sprite) shadeRow(y int) {
	row := s.px[y*s.n : (y+1)*s.n]
	for x := 0; x < s.n; {
		if row[x] != toneBody {
			x++
			continue
		}
		end := x
		for end < s.n && row[end] == toneBody {
			end++
		}
		if end-x >= 3 {
			row[end-1] = toneShade
			if s.n >= outlineFrom {
				row[x] = toneLight
			}
			if s.n >= 16 && end-x >= 7 {
				row[end-2] = toneShade
			}
		}
		x = end
	}
}
