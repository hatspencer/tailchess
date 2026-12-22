package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// Sparkline: a history drawn as a row of cells, for a panel that has to show a shape
// rather than a number.
//
// A count says how many items sit at a stage now. It cannot say whether that number has
// been climbing for a minute or arrived a second ago, and that is the finding when a batch
// is slow: ten items piling up at one stage over sixty seconds is a backlog, ten items
// passing through it is not. The sparkline is the count with a memory.
//
// It obeys the fourth rule in anim.go, never changing a visible width: the output is
// always exactly width cells. Samples that do not exist yet are drawn as spaces at the
// left, so the line fills in from the right as time passes rather than growing.

// sparkLevels are the eight block heights, lowest first. One cell wide in every font,
// which is why they are used rather than braille: a braille sparkline packs two samples
// per cell and some fonts draw the dots at a different width from the blocks beside them.
var sparkLevels = []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}

// Sparkline draws samples into exactly width cells.
//
// When there are more samples than cells, each cell holds the maximum of its share of the
// samples, oldest on the left. Maximum rather than mean because the question the line
// answers is "did it pile up", and a mean of six samples hides a spike that lasted one.
// When there are fewer, the cells without a sample are left blank at the left.
//
// A zero sample is the lowest block rather than a blank, so "measured, and nothing was
// there" reads differently from "not measured yet". Every non-zero sample is at least the
// second level, so one item at a stage is visibly more than none.
func Sparkline(width int, samples []int) string {
	return sparklineStyled(width, samples, StyleAccent, StyleDim)
}

// sparklineStyled is Sparkline with the two styles named, so a test can assert the
// arithmetic without the colour profile in force deciding the bytes.
func sparklineStyled(width int, samples []int, hot, cold lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	cells := bucket(width, samples)

	peak := 0
	for _, v := range cells {
		if v > peak {
			peak = v
		}
	}

	var b strings.Builder
	for _, v := range cells {
		switch {
		case v < 0:
			b.WriteString(" ")
		case v == 0:
			b.WriteString(cold.Render(sparkLevels[0]))
		default:
			// Levels one to seven for the values above zero, scaled to the peak, so the
			// tallest cell is always a full block and one item is never the floor.
			level := 1 + (v*(len(sparkLevels)-2)+peak-1)/peak
			if level >= len(sparkLevels) {
				level = len(sparkLevels) - 1
			}
			b.WriteString(hot.Render(sparkLevels[level]))
		}
	}
	return b.String()
}

// bucket folds samples into width cells. A cell with no sample is -1, and a cell with
// several is their maximum.
func bucket(width int, samples []int) []int {
	cells := make([]int, width)
	for i := range cells {
		cells[i] = -1
	}
	n := len(samples)
	if n == 0 {
		return cells
	}
	if n <= width {
		copy(cells[width-n:], samples)
		return cells
	}
	// per is the number of samples a cell holds, rounded up, so the whole history fits.
	per := (n + width - 1) / width
	used := (n + per - 1) / per
	for c := 0; c < used; c++ {
		lo := n - (used-c)*per
		hi := lo + per
		if lo < 0 {
			lo = 0
		}
		peak := 0
		for _, v := range samples[lo:hi] {
			if v > peak {
				peak = v
			}
		}
		cells[width-used+c] = peak
	}
	return cells
}
