package board

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/chess"
)

// cells is a row as Bubble Tea reads it.
func cells(row string, w int) uv.Line {
	b := uv.NewScreenBuffer(w, 1)
	uv.NewStyledString(row).Draw(b, b.Bounds())
	return b.Line(0)
}

// toCol is a colour of a terminal cell as the painter knows it.
func toCol(c color.Color) col {
	switch c := c.(type) {
	case nil:
		return 0
	case ansi.BasicColor:
		return isIndex | col(c)
	case ansi.IndexedColor:
		return isIndex | col(c)
	}
	r, g, b, _ := c.RGBA()
	return isRGB | col(r>>8<<16|g>>8<<8|b>>8)
}

// The octants are the characters of Unicode: each has the pixels that its name says, and each of
// the 256 patterns has one character of its own.
func TestOctantsAreTheOnesOfUnicode(t *testing.T) {
	data, err := os.ReadFile("testdata/octants.txt")
	if err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		code, digits, ok := strings.Cut(line, ";BLOCK OCTANT-")
		if !ok {
			continue
		}
		r, err := strconv.ParseInt(code, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		mask := uint8(0)
		for _, d := range digits {
			mask |= 1 << (d - '1')
		}
		if octants[mask] != rune(r) {
			t.Errorf("octant %s is %U, want %U", digits, octants[mask], r)
		}
		named++
	}
	if named != 230 {
		t.Errorf("%d octants in the file, want 230", named)
	}
	seen := map[rune]int{}
	for m, r := range octants {
		if other, ok := seen[r]; ok || r == 0 {
			t.Errorf("the patterns %#x and %#x are both %U", other, m, r)
		}
		seen[r] = m
		if w := ansi.StringWidth(string(r)); w != 1 {
			t.Errorf("%U is %d cells wide", r, w)
		}
	}
}

// How far a cell is from its pixels, in the measure that the encoder uses for them.
func wrong(px *[cellPx]col, c cell) int {
	sum := 0
	for i, q := range px {
		shown := c.paper
		if c.mask>>i&1 == 1 {
			shown = c.ink
		}
		if q != shown {
			sum += apart(q, shown)
		}
	}
	return sum
}

// Each set takes the best of its splits: no other character with its own best colours comes
// closer to the pixels.
func TestFitIsTheBestSplit(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	mean := func(px *[cellPx]col, m uint8) col {
		var s sum
		n := 0
		for i, c := range px {
			if m>>i&1 == 1 {
				s = s.plus(sumOf(c))
				n++
			}
		}
		return s.mean(max(n, 1))
	}
	least, had := 0, 0 // the errors of the octants, for the best split and for the one taken
	for range 3000 {
		var px [cellPx]col
		a, b, f := random.Uint32N(1<<24), random.Uint32N(1<<24), uint8(random.Uint32N(256))
		for i := range px {
			px[i] = isRGB | col(a)
			if f>>i&1 == 1 {
				px[i] = isRGB | col(b)
			}
			px[i] = mix(px[i], isRGB|col(random.Uint32N(1<<24)), 0.25)
		}
		for name, g := range glyphSets {
			got := g.fit(&px, false)
			if got.mask != 0 && g.runes[got.mask] == 0 && g.runes[^got.mask] == 0 {
				t.Fatalf("%s: no character for %#x", name, got.mask)
			}
			best := wrong(&px, got)
			low := best
			for _, m := range g.splits {
				if e := wrong(&px, cell{m, mean(&px, m), mean(&px, ^m)}); e < low {
					low = e
					// The means are whole numbers, so two splits can be as good as each other.
					if name != Octant && e+300 < best {
						t.Fatalf("%s: %x is shown as %#x with an error of %d, and %#x has %d", name, px, got.mask, best, m, e)
					}
				}
			}
			if name == Octant {
				least, had = least+low, had+best
			}
		}
		// Colours of a palette: only those that are there.
		for i := range px {
			px[i] = isIndex | col([]uint32{0, 7, 15}[random.IntN(3)])
		}
		for name, g := range glyphSets {
			got := g.fit(&px, true)
			if !slices.Contains(px[:], got.paper) || got.mask != 0 && !slices.Contains(px[:], got.ink) {
				t.Fatalf("%s: %x is shown in the colours %x and %x", name, px, got.ink, got.paper)
			}
		}
	}
	// The octants have too many splits to try each one. The short search is nearly as good.
	if had > least*105/100 {
		t.Errorf("the octants have an error of %d, and the best splits %d", had, least)
	}
}

// The text of a frame shows what the encoder chose for each cell, with the characters of the set
// and no other ones. A cell of one colour is a space. Each row stands alone, and it is the same
// string when its cells are the same.
func TestRowsShowThePixels(t *testing.T) {
	for _, depth := range []string{"truecolor", "256", "16"} {
		colour(t, depth)
		for _, blocks := range BlockSets() {
			for _, style := range []Style{Pixel, Letters} {
				g := setOf(Blocks(blocks))
				byCells := map[string]string{}
				for ms := 0; ms < 1900; ms += 149 {
					s := busy()
					s.Now, s.Style, s.Blocks = time.Duration(ms)*time.Millisecond, style, Blocks(blocks)
					const w, h = 98, 49
					for y, row := range Render(s, w, h) {
						for _, m := range []uv.WidthMethod{ansi.WcWidth, ansi.GraphemeWidth} {
							if !uv.IndependentLine(m, row, false) {
								t.Fatalf("%s at %d ms: row %d does not stand alone: %q", depth, ms, y, row)
							}
						}
						var show strings.Builder
						for x, c := range cells(row, w) {
							var px [cellPx]col
							for i := range px {
								px[i] = shared.px[(y*cellH+i/cellW)*cellW*w+x*cellW+i%cellW]
							}
							fg, bg := toCol(c.Style.Fg), toCol(c.Style.Bg)
							if c.Content == " " {
								fg = 0 // a space does not show it
							}
							fmt.Fprint(&show, c.Content, fg, bg, " ")
							if r := shared.over[y*w+x]; r != 0 {
								if want := shared.inks.nearest(shared.overC[y*w+x]); c.Content != string(r) || fg != want || bg != shared.inks.nearest(background(&px)) {
									t.Fatalf("%s at %d ms: %q at %d, %d has the colours %x on %x", depth, ms, c.Content, x, y, fg, bg)
								}
								continue
							}
							m, ok := maskOf(c.Content)
							if !ok || g.runes[m] == 0 {
								t.Fatalf("%s %s: %q is not in the set", depth, blocks, c.Content)
							}
							want := g.fit(&px, depth != "truecolor")
							want.ink, want.paper = shared.inks.nearest(want.ink), shared.inks.nearest(want.paper)
							want = whole(want)
							if c.Content != " " && m != want.mask {
								m, fg, bg = ^m, bg, fg
							}
							if m != want.mask || bg != want.paper || want.mask != 0 && fg != want.ink {
								t.Fatalf("%s %s at %d ms: cell %d, %d shows %#x in %x on %x, want %+v", depth, blocks, ms, x, y, m, fg, bg, want)
							}
						}
						if was, ok := byCells[show.String()]; ok && was != row {
							t.Fatalf("%s at %d ms: row %d has two spellings:\n%q\n%q", depth, ms, y, was, row)
						}
						byCells[show.String()] = row
					}
				}
			}
		}
	}
}

// A row depends on its own cells: a change on one square leaves the rows of the others alone.
func TestARowDependsOnItsOwnCells(t *testing.T) {
	for _, depth := range []string{"truecolor", "256", "16", "none"} {
		colour(t, depth)
		s := NewScene(fen(startFEN))
		a := Render(s, 98, 49)
		s.Squares[sq("e2")], s.Squares[sq("e4")] = chess.NoPiece, chess.NewPiece(chess.White, chess.Pawn)
		l := s.Layout(98, 49)
		from, to := l.Rect(sq("e2")), l.Rect(sq("e4"))
		n := 0
		for y, r := range Render(s, 98, 49) {
			in := y >= from.Y && y < from.Y+from.H || y >= to.Y && y < to.Y+to.H
			if r != a[y] {
				if n++; !in {
					t.Errorf("%s: row %d changed with a move from e2 to e4", depth, y)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: the move does not show", depth)
		}
	}
}
