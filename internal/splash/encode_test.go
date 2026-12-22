package splash

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
)

// shown is the colour of each quarter of a cell on screen, nil for the terminal's background.
func shown(t *testing.T, c uv.Cell) (out [4]any) {
	t.Helper()
	m := slices.Index(quadrants[:], c.Content)
	if m < 0 {
		t.Fatalf("the cell %q is no block", c.Content)
	}
	for i := range out {
		col := c.Style.Bg
		if m>>i&1 == 1 {
			col = c.Style.Fg
		}
		if col != nil {
			r, g, b, _ := col.RGBA()
			out[i] = rgb{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
		}
	}
	return out
}

// cells is what a terminal shows for the rows.
func cells(rows []string) (out [][]uv.Cell) {
	for _, row := range rows {
		b := uv.NewScreenBuffer(ansi.StringWidth(row), 1)
		uv.NewStyledString(row).Draw(b, b.Bounds())
		out = append(out, slices.Clone(b.Line(0)))
	}
	return out
}

// A cell of one or two colours shows each quarter in its own colour, and so does a cell of one
// colour and the background.
func TestRowsShowThePixels(t *testing.T) {
	colour(t, "truecolor", true)
	pairs := [][2]pixel{
		{{c: rgb{16, 32, 48}, on: true}, {c: rgb{224, 160, 64}, on: true}},
		{{c: rgb{255, 255, 255}, on: true}, {}},
		{{}, {c: rgb{90, 200, 10}, on: true}},
		{{c: rgb{90, 200, 10}, on: true}, {c: rgb{255, 255, 255}, on: true}},
	}
	g := newGrid(newPalette(), 16, len(pairs))
	defer g.free()
	want := func(x, y, i int) pixel { return pairs[y][x>>i&1] }
	for y := range len(pairs) {
		for x := range 16 {
			for i := range 4 {
				*g.at(2*x+i%2, 2*y+i/2) = want(x, y, i)
			}
		}
	}
	for y, row := range cells(g.rows()) {
		for x, c := range row {
			for i, got := range shown(t, c) {
				w := want(x, y, i)
				if (got == nil) == w.on || w.on && got != w.c {
					t.Errorf("cell %d, %d %q shows %v in quarter %d, want %v", x, y, c.Content, got, i, w)
				}
			}
			if (x == 0 || x == 15) && c.Content != " " {
				t.Errorf("cell %d, %d of one colour is %q, not a space", x, y, c.Content)
			}
		}
	}
}

// A cell of more colours shows the division of it with the least error, and each colour is the
// average of its quarters.
func TestCellIsTheNearestPicture(t *testing.T) {
	colour(t, "truecolor", true)
	g := newGrid(newPalette(), 1, 1)
	defer g.free()
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		var q [4]pixel
		for i := range q {
			q[i] = pixel{c: rgb{uint8(rnd.IntN(256)), uint8(rnd.IntN(256)), uint8(rnd.IntN(256))}, on: true}
		}
		copy(g.px, q[:])
		off := 0
		for i, got := range shown(t, cells(g.rows())[0][0]) {
			off += q[i].c.far(got.(rgb))
		}
		for m := range 16 {
			_, e := g.blend(&q, m)
			_, f := g.blend(&q, 15&^m)
			if e+f < off {
				t.Fatalf("%v has the error %d, and %q has %d", q, off, quadrants[m], e+f)
			}
		}
	}
}

// With sixteen colours there is no blend: a cell has only colours of its own pixels.
func TestSixteenColoursHaveNoBlend(t *testing.T) {
	colour(t, "16", true)
	p := newPalette()
	own := map[rgb]bool{p.bg: true, p.text: true, p.accent: true, p.light: true}
	g := newGrid(p, markW, MarkHeight)
	defer g.free()
	p.drawRank(g, 0, 0)
	for _, l := range letters {
		p.drawLetter(g, l, 0, rankY0, 1, nil)
	}
	p.drawKnight(g, 0, 0, pose{}, func(float64, float64) float64 { return 0 })
	for i := range g.px {
		if px := g.px[i]; px.on && !own[px.c] {
			t.Fatalf("pixel %d has the colour %v", i, px.c)
		}
	}
	for y := 0; y < g.h; y += 2 {
		for x := 0; x < g.w; x += 2 {
			k, _ := g.cell(&[4]pixel{*g.at(x, y), *g.at(x+1, y), *g.at(x, y+1), *g.at(x+1, y+1)})
			if k.hasFg && !own[k.fg] || k.hasBg && !own[k.bg] {
				t.Fatalf("the cell at %d, %d has the colours %v", x/2, y/2, k)
			}
		}
	}
}

// A blend of the accent and a grey lands on another hue of the 256 colours, so a cell has the
// accent itself or no accent.
func TestTheAccentKeepsItsHueIn256Colours(t *testing.T) {
	colour(t, "256", true)
	p := newPalette()
	g := newGrid(p, 1, 1)
	defer g.free()
	for m := range 16 {
		for i := range g.px {
			g.px[i] = pixel{c: p.light, on: true}
			if m>>i&1 == 1 {
				g.px[i].c = p.accent
			}
		}
		g.px[3].c = p.white
		k, _ := g.cell((*[4]pixel)(g.px))
		for _, c := range []rgb{k.fg, k.bg} {
			if c.vivid() && c != p.accent {
				t.Errorf("division %d: the colour %v is no colour of the picture", m, c)
			}
		}
	}
}

// The picture has only the blocks that nearly every font has, and the shade of a square
// without colour.
func TestTheRunesOfThePicture(t *testing.T) {
	for _, p := range profiles {
		colour(t, p, true)
		allowed := strings.Join(quadrants[:], "")
		if p == "none" {
			allowed += "░"
		}
		for _, at := range moments() {
			rows := slices.Concat(Frame(100, 34, at), MarkRowsAt(100, 34, 4*at), SmallMark())
			for _, r := range ansi.Strip(strings.ReplaceAll(strings.Join(rows, ""), app.Tagline, "")) {
				if !strings.ContainsRune(allowed, r) {
					t.Fatalf("%s at %v: the rune %q", p, at, r)
				}
			}
		}
	}
}

// Between two moments of MarkNext the mark is one picture, so a launcher needs no tick there.
func TestMarkNext(t *testing.T) {
	colour(t, "truecolor", true)
	ticks, changes := 0, 0
	last := MarkRows(100, 40)
	for at := time.Duration(0); at < 2*idleCycle; ticks++ {
		next := MarkNext(at)
		if next <= 0 {
			t.Fatalf("no next moment at %v", at)
		}
		now := MarkRowsAt(100, 40, at)
		if !slices.Equal(now, last) {
			changes++
		}
		last = now
		if next > sweepTick {
			for _, d := range []time.Duration{next / 3, next - 2*time.Millisecond} {
				if !slices.Equal(now, MarkRowsAt(100, 40, at+d)) {
					t.Errorf("the mark changes at %v, before %v", at+d, at+next)
				}
			}
		}
		at += next + 50*time.Microsecond // a timer is a little late
	}
	if changes < 20 || ticks > 50 {
		t.Errorf("%d ticks and %d pictures in two cycles", ticks, changes)
	}
}

func TestTickFor(t *testing.T) {
	small, big, huge := TickFor(80, 24), TickFor(500, 150), TickFor(700, 200)
	if small != Tick || big <= small || huge <= big {
		t.Errorf("ticks of %v, %v and %v", small, big, huge)
	}
}
