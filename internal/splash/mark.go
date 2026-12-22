package splash

import (
	"math"
	"time"

	"tailchess/internal/app"
)

// The size of the mark that MarkRows draws, in cells.
const MarkHeight = markPxH / 2

// MarkWidth is the width of each row of MarkRows.
func MarkWidth() int { return markW }

// The mark needs its own width with a margin, and a screen high enough that a header of six
// rows leaves the menu the most of it.
const markMinHeight = 28

// MarkFits reports whether a launcher of w by h cells has room for the big mark as its header.
func MarkFits(w, h int) bool { return w >= markW+2*minMargin && h >= markMinHeight }

// MarkRows is the still mark, as the splash leaves it: MarkHeight rows of MarkWidth cells,
// for the caller to indent. Nil when MarkFits says no; SmallMark is for then.
func MarkRows(w, h int) []string { return MarkRowsAt(w, h, 0) }

// The idle life of the mark: once in each idleCycle a wave of light runs through the word,
// and between two waves the knight blinks and nods.
const (
	idleCycle = 9 * time.Second
	idleSweep = 6.0 // seconds into the cycle
	idleFor   = 1.3
	blinkFor  = 0.14
	nodFor    = 0.25
	// sweepTick is the time between two frames of the wave.
	sweepTick = 120 * time.Millisecond
)

// blinks are the seconds into the cycle at which the knight blinks.
var blinks = [2]float64{2.5, 2.8}

// MarkNext is how long the mark keeps the picture that it has after the elapsed time. A caller
// draws it again then, and not before.
func MarkNext(elapsed time.Duration) time.Duration {
	at := max(elapsed, 0) % idleCycle
	sec := func(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
	for _, edge := range []time.Duration{sec(blinks[0]), sec(blinks[0] + blinkFor), sec(blinks[1]), sec(blinks[1] + blinkFor),
		sec(idleSweep - nodFor), sec(idleSweep)} {
		if at < edge {
			return edge - at
		}
	}
	if end := sec(idleSweep + idleFor); at < end {
		return min(sweepTick, end-at)
	}
	return idleCycle - at + sec(blinks[0])
}

// MarkRowsAt is the mark after it stood for the elapsed time. Elapsed 0 is the still mark,
// and so are most other moments: nothing here pulls the eye from the menu.
func MarkRowsAt(w, h int, elapsed time.Duration) []string {
	if !MarkFits(w, h) {
		return nil
	}
	t := math.Mod(max(elapsed, 0).Seconds(), idleCycle.Seconds())
	p := newPalette()
	g := newGrid(markW, markPxH)
	defer g.free()
	base := markPxH - 1
	for x := range markW {
		// The board seen from the side: the first rank of the splash's board.
		c := p.dark
		if int(math.Floor((float64(x)+0.5-float64(markW)/2)/squareW))&1 == 0 {
			c = p.light
		} else if p.flat {
			continue
		}
		g.set(x, base, pixel{c, false})
	}
	f := (t - idleSweep) / idleFor
	for _, l := range letters {
		l.draw(g, 0, base-letterH, func(x, y int) pixel {
			return pixel{mix(p.letter(l, y), p.hot, 0.6*sweepAt(x, y, f)), true}
		})
	}
	how := pose{
		blink: within(t, blinks[0], blinkFor) || within(t, blinks[1], blinkFor),
		nod:   within(t, idleSweep-nodFor, nodFor),
	}
	p.drawKnight(g, 0, 0, how, func(x, y int) float64 { return 0.6 * sweepAt(x, y, f) })
	return g.rows()
}

func within(t, from, length float64) bool { return t >= from && t < from+length }

// smallSplit is the column of app.WordmarkArt where "chess" starts.
const smallSplit = 31

// SmallMark is the mark for a terminal that MarkFits refuses: app.WordmarkArt in the colours
// of the big one. The rows have equal width.
func SmallMark() []string {
	p := newPalette()
	text, accent := ink(p.text, ""), ink(p.accent, "")
	out := make([]string, len(app.WordmarkArt))
	for i, row := range app.WordmarkArt {
		cells := []rune(row)
		at := min(smallSplit, len(cells))
		out[i] = text.Paint(string(cells[:at])) + accent.Paint(string(cells[at:]))
	}
	return out
}
