package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Link renders label as a terminal hyperlink to url.
//
// OSC 8 is what makes a label clickable: the terminal shows the label and opens the url,
// and every terminal in use here — iTerm2, kitty, WezTerm, GNOME Terminal, VS Code —
// honours it. A terminal that does not shows the label as plain text, which is the
// graceful failure the sequence was designed to have.
//
// When escapes are off the link cannot exist, so the url is printed after the label:
// output going to a file or a pipe is exactly the output someone will want to follow
// later, and a label with nothing behind it would be a dead end there. That fallback is
// why this exists beside Lip Gloss v2's Style.Hyperlink, which renders the label alone
// when colour is off; Lip Gloss's width functions skip OSC sequences, so a Link can be
// measured and padded like any other styled string.
func Link(url, label string) string {
	if !colorEnabled.Load() {
		return label + "  " + url
	}
	return ansi.SetHyperlink(url) + StyleLink.Render(label) + ansi.ResetHyperlink()
}

// LinkLabel strips a Link back to its visible text — for tests and for anything that
// needs to measure a line containing one. Both OSC terminators (BEL and ST) are understood.
func LinkLabel(s string) string {
	for {
		start := strings.Index(s, "\x1b]8;")
		if start < 0 {
			return s
		}
		n, ok := oscEnd(s[start:])
		if !ok {
			return s
		}
		s = s[:start] + s[start+n:]
	}
}
