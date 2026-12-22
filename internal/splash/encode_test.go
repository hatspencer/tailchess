package splash

import (
	"slices"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

// Each half of each cell shows the colour of its pixel, also where a cell of one colour is a
// space.
func TestRowsShowThePixels(t *testing.T) {
	colour(t, "truecolor", true)
	g := newGrid(16, 8)
	defer g.free()
	shades := []string{"", "#102030", "#e0a040", "#ffffff"}
	for i := range g.px {
		g.px[i] = pixel{hex: shades[(i*i/3+i)%len(shades)], lit: true}
	}
	hex := func(c any) string {
		if c, ok := c.(interface{ RGBA() (r, g, b, a uint32) }); ok && c != nil {
			r, gr, b, _ := c.RGBA()
			const d = "0123456789abcdef"
			out := []byte{'#'}
			for _, v := range []uint32{r >> 8, gr >> 8, b >> 8} {
				out = append(out, d[v>>4], d[v&15])
			}
			return string(out)
		}
		return ""
	}
	for y, row := range g.rows() {
		b := uv.NewScreenBuffer(g.w, 1)
		uv.NewStyledString(row).Draw(b, b.Bounds())
		for x, c := range b.Line(0) {
			top, bot := hex(c.Style.Bg), hex(c.Style.Bg)
			switch c.Content {
			case "▀":
				top = hex(c.Style.Fg)
			case "▄":
				bot = hex(c.Style.Fg)
			}
			if a, b := g.px[2*y*g.w+x].hex, g.px[(2*y+1)*g.w+x].hex; top != a || bot != b {
				t.Fatalf("cell %d, %d %q shows %q over %q, want %q over %q", x, y, c.Content, top, bot, a, b)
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
