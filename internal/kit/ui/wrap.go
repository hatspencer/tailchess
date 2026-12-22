package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// WrapWords breaks plain text into lines of at most width cells, at spaces.
//
// Measured in cells, so a line with a double-width rune does not overrun, and a single word
// longer than the width is left whole rather than cut, because a hostname broken in two is
// harder to read than one that runs past the edge. Meant for prose that carries no escape
// sequences: style the lines afterwards.
func WrapWords(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	var lines []string
	var cur string
	for _, word := range strings.Fields(s) {
		switch {
		case cur == "":
			cur = word
		case ansi.StringWidth(cur)+1+ansi.StringWidth(word) > width:
			lines = append(lines, cur)
			cur = word
		default:
			cur += " " + word
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
