package shell

import (
	"sort"
	"strings"
	"unicode"

	"tailchess/internal/kit/ui"
)

// Tab completion, from the command list only: the first word completes from the command names,
// their aliases and the shell's own words, every later word from the command's Complete (which
// FromTable derives from the registry: subcommands, positional values, flags). Candidates are
// asked for on Tab, never per keystroke, because a command's candidates may read a file or a
// directory.
//
// One candidate is applied with a space after it. Several extend the word to what they share
// and open the menu under the transcript; Tab again walks the menu, putting each candidate in
// the line in turn, shift+tab walks back, and any other key closes it where it stands.

// menu is the candidate menu, open while cands is not empty.
type menu struct {
	cands []string
	// sel is the candidate in the line, -1 before Tab has walked to one.
	sel int
	// from is where the word being completed starts, in runes; line is the line as the menu
	// left it, so a key that changed it closes the menu.
	from int
	line string
}

func (u menu) open() bool { return len(u.cands) > 1 }

// wordAt splits the text before the cursor into the finished words and the one being typed,
// and says where that one starts. ok is false inside an unterminated quote.
func wordAt(before string) (words []string, partial string, from int, ok bool) {
	words, partial, _, err := scanWords(before)
	if err != nil {
		return nil, "", 0, false
	}
	rs := []rune(before)
	from = len(rs)
	for from > 0 && !unicode.IsSpace(rs[from-1]) {
		from--
	}
	return words, partial, from, true
}

// candidates is what may replace the word being typed, filtered by it and sorted for the
// first word; a command's own candidates keep the order the command gave.
func (m *model) candidates(words []string, partial string) []string {
	if len(words) > 0 && words[0] == m.name {
		words = words[1:]
	}
	var all []string
	if len(words) == 0 {
		all = m.words()
		sort.Strings(all)
	} else {
		switch words[0] {
		case "help":
			if len(words) == 1 {
				all = m.commandNames()
			}
		case "close":
			if len(words) == 1 {
				for _, t := range m.tabs[2:] {
					all = append(all, t.name)
				}
			}
		case "mouse":
			if len(words) == 1 {
				all = []string{"on", "off"}
			}
		case "history":
			if len(words) == 1 {
				all = []string{"clear"}
			}
		default:
			if c, ok := m.command(words[0]); ok && c.Complete != nil {
				all = c.Complete(words[1:], partial)
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range all {
		if c != "" && !seen[c] && strings.HasPrefix(c, partial) {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// complete is the Tab key on a line that has something on it.
func (m *model) complete(back bool) {
	if m.menu.open() && m.ed.Text() == m.menu.line {
		n := len(m.menu.cands)
		switch {
		case back && m.menu.sel <= 0:
			m.menu.sel = n - 1
		case back:
			m.menu.sel--
		default:
			m.menu.sel = (m.menu.sel + 1) % n
		}
		m.ed.Splice(m.menu.from, m.ed.Cursor(), quoteWord(m.menu.cands[m.menu.sel]))
		m.menu.line = m.ed.Text()
		return
	}
	m.menu = menu{}
	words, partial, from, ok := wordAt(m.ed.Before())
	if !ok {
		return
	}
	cands := m.candidates(words, partial)
	switch len(cands) {
	case 0:
		m.say("nothing completes "+orDash(partial), ui.StyleDim)
	case 1:
		add := quoteWord(cands[0])
		if !strings.HasSuffix(add, "/") && !strings.HasSuffix(add, "=") {
			add += " "
		}
		m.ed.Splice(from, m.ed.Cursor(), add)
	default:
		if p := commonPrefix(cands); len(p) > len(partial) {
			m.ed.Splice(from, m.ed.Cursor(), p)
		}
		m.menu = menu{cands: cands, sel: -1, from: from, line: m.ed.Text()}
	}
}

func orDash(s string) string {
	if s == "" {
		return "here"
	}
	return "“" + s + "”"
}

// commonPrefix is the longest prefix every word shares, cut on a rune boundary.
func commonPrefix(words []string) string {
	if len(words) == 0 {
		return ""
	}
	p := []rune(words[0])
	for _, w := range words[1:] {
		rs := []rune(w)
		n := 0
		for n < len(p) && n < len(rs) && p[n] == rs[n] {
			n++
		}
		p = p[:n]
	}
	return string(p)
}
