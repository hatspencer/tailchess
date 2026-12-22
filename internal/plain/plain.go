// Package plain makes text from elsewhere safe to print: what a peer, a host or a tool wrote
// reaches the terminal as one line of text and never as a sequence that drives it.
package plain

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

const (
	// MaxName is how many runes of a player's name are kept.
	MaxName = 24
	// MaxChat is how many runes of a chat line are kept.
	MaxChat = 200
	// Anon is the name of a player whose own name leaves nothing to show.
	Anon = "anon"
)

// Line strips escape sequences and control characters from s and collapses runs of
// whitespace, so it fits one table cell and cannot write the clipboard, retitle the window,
// move the cursor or start a row of its own.
func Line(s string) string {
	s = ansi.Strip(s)
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return ' '
		case reorders(r):
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// reorders reports whether r is an invisible character that changes the direction of the text
// around it, or takes no cell at all. The first kind lets a name rewrite the line it stands
// in; the second makes two names that look the same. The joiners (U+200C, U+200D) stay,
// because emoji and several scripts need them.
func reorders(r rune) bool {
	switch {
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, // embeddings, overrides, isolates
		r == 0x200e, r == 0x200f, r == 0x061c, // direction marks
		r == 0x200b, r == 0x2060, r == 0xfeff: // zero-width space, word joiner, BOM
		return true
	}
	return false
}

// Name is s as a player's name: one plain line of at most MaxName runes, or Anon when nothing
// that can be seen is left.
func Name(s string) string {
	s = capped(Line(s), MaxName)
	if ansi.StringWidth(s) == 0 {
		return Anon
	}
	return s
}

// Chat is s as a chat line: one plain line of at most MaxChat runes. It is "" when nothing is
// left to say.
func Chat(s string) string { return capped(Line(s), MaxChat) }

// capped cuts s to n runes. A cut can end in a space or in half of a joined emoji, so both
// are trimmed.
func capped(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimRight(string(r[:n]), " \u200c\u200d")
}
