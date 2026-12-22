package board

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/chess"
	"tailchess/internal/kit/ui"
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

// Each half of each cell shows the colour of its pixel, with the space and both half blocks.
// Each row stands alone, and it is the same string when its cells are the same.
func TestRowsShowThePixels(t *testing.T) {
	for _, depth := range []string{"truecolor", "256", "16"} {
		colour(t, depth)
		for _, style := range []Style{Pixel, Letters} {
			byCells := map[string]string{}
			for ms := 0; ms < 2600; ms += 99 {
				s := busy()
				s.Now, s.Style = time.Duration(ms)*time.Millisecond, style
				const w, h = 98, 49
				rows := Render(s, w, h)
				var show strings.Builder
				for y, row := range rows {
					for _, m := range []uv.WidthMethod{ansi.WcWidth, ansi.GraphemeWidth} {
						if !uv.IndependentLine(m, row, false) {
							t.Fatalf("%s at %d ms: row %d does not stand alone: %q", depth, ms, y, row)
						}
					}
					show.Reset()
					for x, c := range cells(row, w) {
						top, bot := shared.inks.nearest(shared.px[2*y*w+x]), shared.inks.nearest(shared.px[(2*y+1)*w+x])
						fg, bg := toCol(c.Style.Fg), toCol(c.Style.Bg)
						if c.Content == " " {
							fg = 0 // a space does not show it
						}
						fmt.Fprint(&show, c.Content, fg, bg, " ")
						a, b := bg, bg
						switch c.Content {
						case "▀":
							a = fg
						case "▄":
							b = fg
						case " ":
						default:
							if want := shared.inks.nearest(shared.overC[y*w+x]); fg != want || bg != bot {
								t.Fatalf("%s at %d ms: %q at %d, %d has the colours %x on %x, want %x on %x", depth, ms, c.Content, x, y, fg, bg, want, bot)
							}
							continue
						}
						if a != top || b != bot {
							t.Fatalf("%s at %d ms: cell %d, %d shows %x over %x, want %x over %x", depth, ms, x, y, a, b, top, bot)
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
	if ui.Profile() != colorprofile.ANSI {
		t.Error("the last depth is not 16 colours")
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
