package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The one property every caller relies on: the line is exactly width cells, whatever the
// history holds. A panel column is sized once and a sparkline that grew as samples arrived
// would push the count beside it back and forth on every tick.
func TestSparklineIsAlwaysWidthCells(t *testing.T) {
	plain := lipgloss.NewStyle()
	for _, samples := range [][]int{
		nil,
		{},
		{0},
		{3},
		{0, 1, 2, 3},
		{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13},
		make([]int, 200),
	} {
		for _, width := range []int{1, 4, 10, 60} {
			got := sparklineStyled(width, samples, plain, plain)
			if w := ansi.StringWidth(got); w != width {
				t.Errorf("Sparkline(%d, %v) is %d cells: %q", width, samples, w, got)
			}
		}
	}
	if got := Sparkline(0, []int{1, 2}); got != "" {
		t.Errorf("a zero width should draw nothing, got %q", got)
	}
}

// Fewer samples than cells fill in from the right, so the line grows towards the
// present rather than sliding.
func TestSparklineFillsFromTheRight(t *testing.T) {
	plain := lipgloss.NewStyle()
	got := sparklineStyled(6, []int{2, 4}, plain, plain)
	if !strings.HasPrefix(got, "    ") {
		t.Errorf("unsampled cells should be blank at the left: %q", got)
	}
	cells := []rune(got)
	if cells[4] == ' ' || cells[5] == ' ' {
		t.Errorf("the two samples should occupy the last two cells: %q", got)
	}
	// The peak is a full block, and the smaller sample is lower than it.
	if string(cells[5]) != "█" {
		t.Errorf("the peak should be the tallest block, got %q", string(cells[5]))
	}
	if cells[4] >= cells[5] {
		t.Errorf("half the peak should draw lower than the peak: %q", got)
	}
}

// A zero is the floor block, not a blank: "measured, nothing there" and "not measured" are
// different facts and the line has to keep them apart.
func TestSparklineZeroIsNotBlank(t *testing.T) {
	plain := lipgloss.NewStyle()
	got := sparklineStyled(3, []int{0, 0, 0}, plain, plain)
	if got != "▁▁▁" {
		t.Errorf("zeros should draw as the lowest block, got %q", got)
	}
	// And any non-zero sample sits above the floor, so one item is never invisible.
	got = sparklineStyled(2, []int{0, 1}, plain, plain)
	if cells := []rune(got); cells[1] <= cells[0] {
		t.Errorf("a one should be taller than a zero: %q", got)
	}
}

// More samples than cells fold by maximum, oldest on the left. A spike one second long
// must survive the fold, because a spike is exactly the thing the line exists to show.
func TestSparklineFoldsByMaximum(t *testing.T) {
	samples := make([]int, 60)
	samples[7] = 9 // one spike early on
	cells := bucket(10, samples)
	if len(cells) != 10 {
		t.Fatalf("bucket returned %d cells", len(cells))
	}
	if cells[1] != 9 {
		t.Errorf("the spike in samples[7] should land in cell 1 as its maximum, got %v", cells)
	}
	for i, v := range cells {
		if i != 1 && v != 0 {
			t.Errorf("cell %d should be 0, got %d", i, v)
		}
	}
	// An uneven fold still covers every sample: 13 samples into 4 cells is 4 per cell,
	// so the oldest cell holds one sample and nothing is dropped.
	cells = bucket(4, []int{5, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	if cells[0] != 5 {
		t.Errorf("the oldest sample should survive an uneven fold, got %v", cells)
	}
}
