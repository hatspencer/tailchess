package fx

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

const (
	// tickerHold is how long a scrolling ticker rests at its start before moving, so the
	// first words can be read.
	tickerHold = 1500 * time.Millisecond
	// tickerSpeed is cells per second: a comfortable reading pace for a single line.
	tickerSpeed = 7.0
	// tickerSep separates the end of the text from its next pass.
	tickerSep = "   ·   "
)

// Ticker scrolls s inside width cells when it is longer, holds it still otherwise. Pass plain
// text: a line that fits is returned as is, styles included, but a scrolling one is stripped to
// plain text so it can be cut anywhere; style the result.
func Ticker(s string, width int, elapsed time.Duration) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= width {
		return Fit(s, width)
	}
	plain := ansi.Strip(s)
	if !ui.AnimEnabled() {
		return Fit(ansi.Truncate(plain, width, "…"), width)
	}
	cells := toCells(plain + tickerSep)
	loop := len(cells)
	scroll := time.Duration(float64(loop) / tickerSpeed * float64(time.Second))
	within := elapsed % (tickerHold + scroll)
	off := 0
	if within > tickerHold {
		off = int((within - tickerHold).Seconds() * tickerSpeed)
		if off >= loop {
			off = 0
		}
	}
	var b strings.Builder
	for i := 0; i < width; i++ {
		c := cells[(off+i)%loop]
		switch {
		case c == "" && i == 0:
			c = " "
		case c != "" && i == width-1 && ansi.StringWidth(c) == 2:
			c = " "
		}
		b.WriteString(c)
	}
	return Fit(b.String(), width)
}

// toCells splits plain text into one string per terminal cell. A wide rune becomes its glyph
// followed by an empty continuation cell, and a zero-width rune joins the cell before it, so a
// window of n cells is n columns wide wherever it is cut.
func toCells(s string) []string {
	var out []string
	for _, r := range s {
		g := string(r)
		switch w := ansi.StringWidth(g); {
		case w == 0 && len(out) > 0:
			out[len(out)-1] += g
		case w == 0:
		case w >= 2:
			out = append(out, g, "")
		default:
			out = append(out, g)
		}
	}
	return out
}
