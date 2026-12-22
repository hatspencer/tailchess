package board

import (
	"math"
	"strconv"
	"strings"

	"tailchess/internal/chess"
)

// The pieces, each drawn once. A drawing is a list of parts on a square of 100 by 100 units, y
// down, from the back to the front. The rasteriser (raster.go) gives each part its volume and
// brings the drawing to the size of a square.

// solid is how a part gets its volume.
type solid uint8

const (
	turned solid = iota // round about its vertical axis, as from a lathe
	carved              // flat, with rounded edges: the head of the knight
)

// part is a closed outline.
type part struct {
	solid solid
	// path is M, L, C and Z of an SVG path with absolute coordinates. A path that begins and ends
	// on x=50 without a Z is the left half of a symmetrical part.
	path string
}

// line is a detail on top of the parts: a cut or an engraved line.
type line struct {
	path  string
	width float64
	// from is the smallest square, in pixels, with room for the line.
	from int
	// faint is how much of the body shows through the line, 0 to 1.
	faint float64
}

type drawing struct {
	parts []part
	lines []line
	// small is what takes the place of the parts where a square has fewer than 20 pixels, or
	// fewer than 32 in the flat colours of a palette.
	small []part
}

// ball is a turned part: a sphere, or a flat ring when ry is small.
func ball(x, y, rx, ry float64) part {
	const k = 0.5523
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) + " " }
	return part{path: "M" + f(x) + f(y-ry) +
		"C" + f(x+k*rx) + f(y-ry) + f(x+rx) + f(y-k*ry) + f(x+rx) + f(y) +
		"C" + f(x+rx) + f(y+k*ry) + f(x+k*rx) + f(y+ry) + f(x) + f(y+ry) +
		"C" + f(x-k*rx) + f(y+ry) + f(x-rx) + f(y+k*ry) + f(x-rx) + f(y) +
		"C" + f(x-rx) + f(y-k*ry) + f(x-k*rx) + f(y-ry) + f(x) + f(y-ry) + "Z"}
}

// foot is the base that all the pieces stand on: a rounded step over a wide plinth. half is half
// of its width.
func foot(half float64) []part {
	f := func(v float64) string { return strconv.FormatFloat(50-v, 'f', 2, 64) + " " }
	return []part{
		{path: "M50 74 L" + f(half-8) + "74 C" + f(half-3) + "76 " + f(half-3) + "82 " + f(half-6) + "84 L50 84"},
		{path: "M50 82 L" + f(half-5) + "82 C" + f(half) + "83 " + f(half) + "87 " + f(half) + "92 L50 92"},
	}
}

func withFoot(half float64, parts ...part) []part { return append(foot(half), parts...) }

// withGroove adds the line that is cut around the plinth of a foot.
func withGroove(half float64, lines ...line) []line {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	return append(lines, line{path: "M" + f(50-half+2.5) + " 88 L" + f(50+half-2.5) + " 88", width: 1.3, from: 32, faint: 0.5})
}

var drawings = [7]drawing{
	chess.Pawn: {
		parts: withFoot(28,
			part{path: "M50 44 L43.5 44 C45 58 41 68 30 76 L50 76"},
			ball(50, 49, 16, 4.5),
			ball(50, 34, 15, 15),
		),
		lines: withGroove(28,
			line{path: "M41 62 C46 64 54 64 59 62", width: 1.4, from: 32},
		),
	},
	chess.Knight: {
		parts: withFoot(35,
			part{solid: carved, path: "M27 77 C26 65 38 59 45 49 C40 52 35 54 31 55 C28 60 23 63 18 62 " +
				"C11 60 8 54 11 49 C15 42 21 37 24 29 C26 23 30 19 35 16 L36 5 C42 7 46 10 48 13 " +
				"C67 16 81 33 81 58 C81 67 79 72 77 77 Z"},
		),
		lines: withGroove(35,
			line{path: "M33 29 L37 27.5", width: 5.5},
			line{path: "M16 53 L17 52", width: 3.2, from: 20},
			line{path: "M14 58.5 C19 58 23 56 26 53", width: 1.6, from: 20},
			line{path: "M45 49 C50 45 51 40 50 35", width: 2.4, from: 20},
			line{path: "M49 16 C62 23 69 38 68 58", width: 2.4, from: 20},
			line{path: "M60 20 C66 24 69 28 70 31", width: 1.5, from: 24},
			line{path: "M67 30 C72 34 74 38 75 42", width: 1.5, from: 24},
			line{path: "M69 41 C73 45 76 49 78 53", width: 1.5, from: 24},
			line{path: "M69 52 C73 55 76 59 78 63", width: 1.5, from: 24},
			// The ear, the brow and the muscle of the cheek.
			line{path: "M38 9 L39.5 17", width: 1.3, from: 32, faint: 0.3},
			line{path: "M29 25 C32 22 37 22 40 24", width: 1.3, from: 32},
			line{path: "M31 44 C36 44 40 41 42 36", width: 1.4, from: 32},
			line{path: "M32 70 C44 67 62 67 74 70", width: 1.5, from: 32},
		),
	},
	chess.Bishop: {
		parts: withFoot(31,
			part{path: "M50 58 L42 58 C43 66 39 72 31 77 L50 77"},
			ball(50, 62, 18, 4.5),
			part{path: "M50 14 C41 20 29 31 29 43 C29 51 35 57 42 60 L50 60"},
			ball(50, 11, 6, 6),
		),
		lines: withGroove(31,
			line{path: "M65 24 L52 41", width: 4.5},
			line{path: "M33 50 C41 54.5 59 54.5 67 50", width: 1.5, from: 32},
			line{path: "M40.5 68 C46 70 54 70 59.5 68", width: 1.4, from: 32},
		),
	},
	chess.Rook: {
		parts: withFoot(34,
			part{path: "M50 34 L31 34 C33 52 32 66 26 77 L50 77"},
			part{path: "M50 13 L43 13 L43 22 L33 22 L33 13 L20 13 L20 30 L28 39 L50 39"},
		),
		// The courses of the stone, and the joints from one course to the next.
		lines: withGroove(34,
			line{path: "M24 30 L76 30", width: 1.8, from: 20},
			line{path: "M32.5 48 L67.5 48", width: 1.5, from: 32},
			line{path: "M31.5 61 L68.5 61", width: 1.5, from: 32},
			line{path: "M50 40 L50 47", width: 1.3, from: 32, faint: 0.3},
			line{path: "M41 49 L41 60", width: 1.3, from: 32, faint: 0.3},
			line{path: "M59 49 L59 60", width: 1.3, from: 32, faint: 0.3},
			line{path: "M50 62 L50 73", width: 1.3, from: 32, faint: 0.3},
		),
	},
	chess.Queen: {
		parts: withFoot(35,
			part{path: "M50 58 L37 58 C39 67 34 73 26 77 L50 77"},
			part{path: "M50 18 L46.5 18 L41 42 L34 22 L28 23 L27 44 L15 31 L11 33 C17 43 23 51 26 60 L50 60"},
			ball(50, 61, 25, 5),
			ball(11, 30, 5.5, 5.5), ball(29.5, 20, 5.5, 5.5), ball(50, 15, 5.5, 5.5), ball(70.5, 20, 5.5, 5.5), ball(89, 30, 5.5, 5.5),
		),
		lines: withGroove(35,
			line{path: "M24.5 51 C38 56 62 56 75.5 51", width: 1.5, from: 32},
			line{path: "M36 68 C44 70.5 56 70.5 64 68", width: 1.4, from: 32},
			line{path: "M50 27 L50 46", width: 1.3, from: 32, faint: 0.3},
			line{path: "M34.5 31 L38 47", width: 1.3, from: 32, faint: 0.3},
			line{path: "M65.5 31 L62 47", width: 1.3, from: 32, faint: 0.3},
		),
		// Five points of a crown need more pixels than this: three wide ones stand apart.
		small: withFoot(35,
			part{path: "M50 58 L37 58 C39 67 34 73 26 77 L50 77"},
			part{path: "M50 20 L45 20 L36 44 L21 25 L14 29 C18 42 23 51 26 60 L50 60"},
			ball(50, 61, 25, 5),
			ball(17, 26, 7, 7), ball(50, 17, 7, 7), ball(83, 26, 7, 7),
		),
	},
	chess.King: {
		parts: withFoot(35,
			part{path: "M50 58 L37 58 C39 67 34 73 26 77 L50 77"},
			part{solid: carved, path: "M50 7 L45.5 7 L45.5 13 L37 13 L37 21.5 L45.5 21.5 L45.5 36 L50 36"},
			part{path: "M50 37 C45 28 32 26 23 30 C12 36 17 48 30 60 L50 60"},
			ball(50, 61, 25, 5),
		),
		lines: withGroove(35,
			line{path: "M50 39 L50 55", width: 2.4, from: 20},
			line{path: "M29 53 C21 45 22 38 30 35 C38 33 45 36 50 42", width: 1.5, from: 32},
			line{path: "M71 53 C79 45 78 38 70 35 C62 33 55 36 50 42", width: 1.5, from: 32},
			line{path: "M36 68 C44 70.5 56 70.5 64 68", width: 1.4, from: 32},
		),
	},
}

type pt struct{ x, y float64 }

// flatten turns a path into the corners of a polygon, or of a line of several pieces.
func flatten(path string) []pt {
	var out []pt
	closed := strings.HasSuffix(strings.TrimSpace(path), "Z")
	fields := strings.Fields(strings.NewReplacer("M", " M ", "L", " L ", "C", " C ", "Z", " ").Replace(path))
	op := ""
	var nums []float64
	for _, f := range fields {
		if f == "M" || f == "L" || f == "C" {
			op = f
			continue
		}
		v, err := strconv.ParseFloat(f, 64)
		if err != nil {
			panic("board: a path has the word " + f)
		}
		nums = append(nums, v)
		switch {
		case op != "C" && len(nums) == 2:
			out, nums = append(out, pt{nums[0], nums[1]}), nums[:0]
		case op == "C" && len(nums) == 6:
			a := out[len(out)-1]
			for i := 1; i <= 16; i++ {
				t := float64(i) / 16
				u := 1 - t
				at := func(a, b, c, d float64) float64 {
					return u*u*u*a + 3*u*u*t*b + 3*u*t*t*c + t*t*t*d
				}
				out = append(out, pt{at(a.x, nums[0], nums[2], nums[4]), at(a.y, nums[1], nums[3], nums[5])})
			}
			nums = nums[:0]
		}
	}
	if !closed && out[0].x == 50 && out[len(out)-1].x == 50 && len(out) > 2 {
		for i := len(out) - 2; i > 0; i-- {
			out = append(out, pt{100 - out[i].x, out[i].y})
		}
	}
	return out
}

// distanceTo is how far a point is from a line of several pieces.
func distanceTo(line []pt, x, y float64) float64 {
	best := math.MaxFloat64
	for i := 1; i < len(line); i++ {
		a, b := line[i-1], line[i]
		dx, dy := b.x-a.x, b.y-a.y
		t := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			t = min(max(((x-a.x)*dx+(y-a.y)*dy)/l, 0), 1)
		}
		best = min(best, math.Hypot(x-a.x-t*dx, y-a.y-t*dy))
	}
	return best
}
