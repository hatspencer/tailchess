package board

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var pictures = flag.String("pictures", "", "a directory for the PNG files of TestPictures")

// maskOf is the pixels of a cell that a block character fills, and false for another character.
func maskOf(content string) (uint8, bool) {
	r := []rune(content)
	if len(r) != 1 {
		return 0, false
	}
	for _, g := range glyphSets {
		for m, q := range g.runes {
			if q == r[0] {
				return uint8(m), true
			}
		}
	}
	return 0, false
}

// TestPictures writes frames as PNG files, each block character as the exact blocks it stands for:
//
//	./build.sh test ./internal/board -run TestPictures -args -pictures /tmp/x
//
// It shows also what the terminal at hand cannot: octants, and a palette of 16 colours.
func TestPictures(t *testing.T) {
	if *pictures == "" {
		t.Skip("only with -pictures")
	}
	marked := NewScene(fen("r1bqk2r/pppp1ppp/2n2n2/4p1N1/1bB1P3/2N5/PPPP1PPP/R1BQK2R"))
	last := mv("f3g5")
	marked.LastMove, marked.Selected, marked.Cursor, marked.Check = &last, sq("g5"), sq("f7"), sq("e8")
	marked.Targets = []Target{{sq("f7"), true}, {sq("h7"), true}, {sq("f3"), false}, {sq("h3"), false}, {sq("e6"), false}}
	at := func(s Scene, ms int) Scene { s.Now = time.Duration(ms) * time.Millisecond; return s }
	marked = at(marked, 2000)
	type shot struct {
		name, depth string
		s           Scene
		rows        int
	}
	var shots []shot
	for _, theme := range Themes() {
		s := marked
		s.Theme = Theme(theme)
		shots = append(shots, shot{theme, "truecolor", s, 6})
	}
	for _, n := range []int{8, 5, 4, 3} {
		shots = append(shots, shot{fmt.Sprint("size", n), "truecolor", marked, n})
	}
	for _, theme := range Themes() {
		s := marked
		s.Theme = Theme(theme)
		shots = append(shots, shot{theme + "-256", "256", s, 4}, shot{theme + "-16", "16", s, 6})
	}
	oct := marked
	oct.Blocks = Octant
	shots = append(shots, shot{"octant4", "truecolor", oct, 4}, shot{"octant8", "truecolor", oct, 8}, shot{"octant-16", "16", oct, 4},
		shot{"big-256", "256", marked, 8}, shot{"small-16", "16", marked, 3}, shot{"glyphs", "truecolor", marked, 2})
	for _, ms := range []int{50, 150, 250, 900} {
		shots = append(shots, shot{fmt.Sprint("busy", ms), "truecolor", at(busy(), ms), 6}, shot{fmt.Sprint("busy-16-", ms), "16", at(busy(), ms), 5})
	}
	for _, c := range shots {
		colour(t, c.depth)
		w, h := 16*c.rows+4, 8*c.rows+2
		f, err := os.Create(filepath.Join(*pictures, c.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, drawPicture(Render(c.s, w, h), w)); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func drawPicture(rows []string, w int) image.Image {
	const px = 5
	img := image.NewRGBA(image.Rect(0, 0, w*cellW*px, len(rows)*cellH*px))
	for y, row := range rows {
		for x, c := range cells(row, w) {
			ink, paper := shown(c.Style.Fg, color.RGBA{220, 220, 220, 255}), shown(c.Style.Bg, color.RGBA{23, 23, 23, 255})
			m, block := maskOf(c.Content)
			for j := range cellH * px {
				for i := range cellW * px {
					q := paper
					if m>>(j/px*cellW+i/px)&1 == 1 || !block && i > 2 && i < 7 && j > 5 && j < 15 {
						q = ink
					}
					img.Set(x*cellW*px+i, y*cellH*px+j, q)
				}
			}
		}
	}
	return img
}

// shown is a colour of a cell in the palette of a usual terminal.
func shown(c color.Color, none color.RGBA) color.Color {
	q := toCol(c)
	if q == 0 {
		return none
	}
	if q&isIndex != 0 {
		v := hexCol([]string{"#1a1a1a", "#cd3131", "#0dbc79", "#b5a010", "#2472c8", "#bc3fbc", "#11a8cd", "#d5d5d5",
			"#666666", "#f14c4c", "#23d18b", "#f5f543", "#3b8eea", "#d670d6", "#29b8db", "#ffffff"}[q&15])
		r, g, b := uint32(v>>16&255)<<8, uint32(v>>8&255)<<8, uint32(v&255)<<8
		if n := int(q & 255); n >= 232 {
			r = uint32(8+10*(n-232)) << 8
			g, b = r, r
		} else if n >= 16 {
			at := func(i int) uint32 {
				if i == 0 {
					return 0
				}
				return uint32(55+40*i) << 8
			}
			r, g, b = at((n-16)/36), at((n-16)/6%6), at((n-16)%6)
		}
		return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
	}
	return color.RGBA{uint8(q >> 16), uint8(q >> 8), uint8(q), 255}
}
