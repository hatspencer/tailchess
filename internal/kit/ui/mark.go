package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The wordmark font is a three-row box-drawing face after the figlet Calvin S alphabet: a word
// fits in three rows and about three cells a letter, where a six-row block font would need
// twice the width and push the facts off a header. The letters are written down one by one and
// composed by measurement, so a row can never drift out of column. Letters, digits and the
// punctuation a binary name can carry (- _ .) all have a glyph, so any tool name spells.

const markRows = 3

var markGlyphs = map[rune][markRows]string{
	'A': {"╔═╗", "╠═╣", "╩ ╩"},
	'B': {"╔╗ ", "╠╩╗", "╚═╝"},
	'C': {"╔═╗", "║  ", "╚═╝"},
	'D': {"╔╦╗", " ║║", "═╩╝"},
	'E': {"╔═╗", "║╣ ", "╚═╝"},
	'F': {"╔═╗", "╠╣ ", "╚  "},
	'G': {"╔═╗", "║ ╦", "╚═╝"},
	'H': {"╦ ╦", "╠═╣", "╩ ╩"},
	'I': {"╦", "║", "╩"},
	'J': {" ╦", " ║", "╚╝"},
	'K': {"╦╔═", "╠╩╗", "╩ ╩"},
	'L': {"╦  ", "║  ", "╩═╝"},
	'M': {"╔╦╗", "║║║", "╩ ╩"},
	'N': {"╔╗╔", "║║║", "╝╚╝"},
	'O': {"╔═╗", "║ ║", "╚═╝"},
	'P': {"╔═╗", "╠═╝", "╩  "},
	'Q': {"╔═╗", "║╚╬", "╚═╝"},
	'R': {"╦═╗", "╠╦╝", "╩╚═"},
	'S': {"╔═╗", "╚═╗", "╚═╝"},
	'T': {"╔╦╗", " ║ ", " ╩ "},
	'U': {"╦ ╦", "║ ║", "╚═╝"},
	'V': {"╦  ╦", "╚╗╔╝", " ╚╝ "},
	'W': {"╦ ╦", "║║║", "╚╩╝"},
	'X': {"═╗ ╦", "╔╩╦╝", "╩ ╚═"},
	'Y': {"╦ ╦", "╚╦╝", " ╩ "},
	'Z': {"╔═╗", "╔═╝", "╚═╝"},
	'0': {"╔═╗", "║╱║", "╚═╝"},
	'1': {"╔╗", " ║", " ╩"},
	'2': {"╔═╗", "╔═╝", "╚══"},
	'3': {"╔═╗", " ═╣", "╚═╝"},
	'4': {"╦ ╦", "╚═╣", "  ╩"},
	'5': {"╔══", "╚═╗", "╚═╝"},
	'6': {"╔═╗", "╠═╗", "╚═╝"},
	'7': {"╔═╗", "  ║", "  ╩"},
	'8': {"╔═╗", "╠═╣", "╚═╝"},
	'9': {"╔═╗", "╚═╣", "╚═╝"},
	'-': {"  ", "══", "  "},
	'_': {"  ", "  ", "══"},
	'.': {" ", " ", "╹"},
	' ': {"  ", "  ", "  "},
}

// Mark spells word in the header font: three rows of equal display width, unstyled. A rune
// with no glyph is a blank letter rather than a panic, and Spells says whether there was one.
func Mark(word string) []string {
	var rows [markRows]strings.Builder
	for _, r := range strings.ToUpper(word) {
		g, ok := markGlyphs[r]
		if !ok {
			g = [markRows]string{"   ", "   ", "   "}
		}
		w := 0
		for _, row := range g {
			w = max(w, ansi.StringWidth(row))
		}
		for i, row := range g {
			rows[i].WriteString(row + strings.Repeat(" ", w-ansi.StringWidth(row)))
		}
	}
	out := make([]string, markRows)
	for i := range rows {
		out[i] = rows[i].String()
	}
	return out
}

// Spells reports whether every letter of word has a glyph, for a tool's test of its own mark.
func Spells(word string) bool {
	for _, r := range strings.ToUpper(word) {
		if _, ok := markGlyphs[r]; !ok {
			return false
		}
	}
	return true
}

// BoxBrand is the simplest full banner: word in the box font for the full wordmark, short for
// the narrow one, the tagline under it, no strip and no slogan. One face for every surface
// that draws the mark (the banner, a shell header, a home screen), so they cannot drift apart.
// An empty short is ShortMark(word).
func BoxBrand(word, short, tagline string) Brand {
	if short == "" {
		short = ShortMark(word)
	}
	return Brand{Wordmark: indented(Mark(word)), WordmarkSmall: indented(Mark(short)), Tagline: tagline}
}

func indented(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = "  " + r
	}
	return out
}

// ShortMark is the narrow wordmark derived from a full one: its first two letters, which is
// what a tool that never chose a short form gets on a narrow terminal.
func ShortMark(word string) string {
	r := []rune(word)
	if len(r) > 2 {
		r = r[:2]
	}
	return string(r)
}
