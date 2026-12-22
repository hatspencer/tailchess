package fx

import (
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// Canvas is a grid of one-cell glyphs, each with an ink and a brightness. Effects draw into it
// in any order; the brighter write wins a cell, and rows come out run-length painted, exactly
// w cells each.
type Canvas struct {
	w, h  int
	cells []cell
}

type cell struct {
	r  rune
	k  *Ink
	lv float64
}

// NewCanvas is a blank canvas of w by h cells.
func NewCanvas(w, h int) *Canvas {
	w, h = max(w, 0), max(h, 0)
	c := &Canvas{w: w, h: h, cells: make([]cell, w*h)}
	for i := range c.cells {
		c.cells[i] = cell{r: ' ', lv: -1}
	}
	return c
}

// Put draws r at x,y if it is at least as bright as what is there. Off-canvas is ignored, so
// a particle may wander out and back without the caller clipping it.
func (c *Canvas) Put(x, y int, r rune, k *Ink, lv float64) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	cl := &c.cells[y*c.w+x]
	if lv < cl.lv {
		return
	}
	*cl = cell{r: r, k: k, lv: lv}
}

// PutF is Put at a fractional position, rounded to the nearest cell.
func (c *Canvas) PutF(x, y float64, r rune, k *Ink, lv float64) {
	c.Put(int(math.Floor(x+0.5)), int(math.Floor(y+0.5)), r, k, lv)
}

// Text writes plain s from x,y in one ink, over anything.
func (c *Canvas) Text(x, y int, s string, k *Ink) {
	for _, r := range s {
		c.Put(x, y, r, k, math.MaxFloat64)
		x++
	}
}

// ClearBelow blanks every cell in the rectangle x0..x1, y0..y1 (inclusive) dimmer than lv, so a
// piece of text can keep a clear halo in a busy field.
func (c *Canvas) ClearBelow(x0, y0, x1, y1 int, lv float64) {
	for y := max(y0, 0); y <= min(y1, c.h-1); y++ {
		for x := max(x0, 0); x <= min(x1, c.w-1); x++ {
			if cl := &c.cells[y*c.w+x]; cl.lv < lv {
				*cl = cell{r: ' ', lv: -1}
			}
		}
	}
}

// Lines renders every row. Spaces join whichever run they fall in, because a foreground colour
// on a space paints nothing and a shorter string is the only effect of including it.
func (c *Canvas) Lines() []string {
	out := make([]string, c.h)
	var b, run strings.Builder
	for y := 0; y < c.h; y++ {
		b.Reset()
		var cur *Ink
		open := false
		flush := func() {
			if run.Len() == 0 {
				return
			}
			if open {
				b.WriteString(cur.Paint(run.String()))
			} else {
				b.WriteString(run.String())
			}
			run.Reset()
		}
		for x := 0; x < c.w; x++ {
			cl := c.cells[y*c.w+x]
			if cl.r == ' ' || cl.k == nil {
				if open && cl.r == ' ' {
					run.WriteRune(' ')
					continue
				}
				if open {
					flush()
					open, cur = false, nil
				}
				run.WriteRune(cl.r)
				continue
			}
			if !open || cl.k != cur {
				flush()
				open, cur = true, cl.k
			}
			run.WriteRune(cl.r)
		}
		flush()
		out[y] = b.String()
	}
	return out
}

// Fit pads or cuts s to exactly width visible cells, without an ellipsis. Escape sequences are
// kept intact; a cut line is closed with a reset so its colour cannot leak into what follows.
func Fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if strings.ContainsAny(s, "\n\r\t") {
		// A line break inside a line would add a row, a tab would add columns the width
		// count cannot see; both become one space.
		s = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(s)
	}
	w := ansi.StringWidth(s)
	if w > width {
		s = ansi.Truncate(s, width, "")
		if strings.IndexByte(s, 0x1b) >= 0 {
			s += "\x1b[0m"
		}
		w = ansi.StringWidth(s)
	}
	if w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

// BlankLines is n lines of width spaces.
func BlankLines(width, n int) []string {
	out := make([]string, max(n, 0))
	row := strings.Repeat(" ", max(width, 0))
	for i := range out {
		out[i] = row
	}
	return out
}

// Hash64 is splitmix64's finalising mix: well scattered, stateless, so every frame and every
// row agree on what "random" was.
func Hash64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// HashFrac is a hash of (a, b) as a fraction in [0, 1).
func HashFrac(a, b uint64) float64 {
	return float64(Hash64(a*0x2545f4914f6cdd1d^Hash64(b))>>11) / float64(uint64(1)<<53)
}

// Clamp01 clamps v to 0..1, NaN to 0.
func Clamp01(v float64) float64 {
	switch {
	case v != v || v < 0:
		return 0
	case v > 1:
		return 1
	}
	return v
}

// Phase is how far through a period elapsed is, 0..1, shifted by off.
func Phase(elapsed, period time.Duration, off float64) float64 {
	if period <= 0 {
		return 0
	}
	f := float64(elapsed%period)/float64(period) + off
	return f - math.Floor(f)
}

// Breath is a smooth 0..1..0 wave over one period.
func Breath(elapsed, period time.Duration, off float64) float64 {
	return 0.5 - 0.5*math.Cos(2*math.Pi*Phase(elapsed, period, off))
}

// EaseInOut is the cubic ease in and out of t, 0..1.
func EaseInOut(t float64) float64 {
	t = Clamp01(t)
	if t < 0.5 {
		return 4 * t * t * t
	}
	u := -2*t + 2
	return 1 - u*u*u/2
}

// EaseOut is the cubic ease out of t, 0..1.
func EaseOut(t float64) float64 {
	u := 1 - Clamp01(t)
	return 1 - u*u*u
}
