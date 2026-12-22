package menu

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

// lineInput is a one-line field: the address on the join screen, and each typed setting.
type lineInput struct {
	r   []rune
	pos int
	max int
}

func newInput(s string, limit int) lineInput {
	r := []rune(s)
	return lineInput{r: r, pos: len(r), max: limit}
}

func (l *lineInput) value() string { return strings.TrimSpace(string(l.r)) }

// insert types s at the cursor. Control characters and what is over the limit are dropped.
// Typed text and a paste both arrive here.
func (l *lineInput) insert(s string) {
	for _, c := range ansi.Strip(s) {
		if c < 0x20 || (c >= 0x7f && c < 0xa0) || (l.max > 0 && len(l.r) >= l.max) {
			continue
		}
		l.r = append(l.r[:l.pos], append([]rune{c}, l.r[l.pos:]...)...)
		l.pos++
	}
}

// key applies an editing key. Ctrl chords go first and by their modifier: a terminal that
// reports keys in full can give ctrl+a a text of its own.
func (l *lineInput) key(k tea.KeyPressMsg) {
	if k.Mod.Contains(tea.ModCtrl) {
		switch k.Code {
		case 'a':
			l.pos = 0
		case 'e':
			l.pos = len(l.r)
		case 'u':
			l.r, l.pos = l.r[l.pos:], 0
		case 'k':
			l.r = l.r[:l.pos]
		case 'w':
			at := l.pos
			for at > 0 && l.r[at-1] == ' ' {
				at--
			}
			for at > 0 && l.r[at-1] != ' ' {
				at--
			}
			l.r, l.pos = append(l.r[:at], l.r[l.pos:]...), at
		}
		return
	}
	if k.Text != "" {
		l.insert(k.Text)
		return
	}
	switch k.Code {
	case tea.KeyBackspace:
		if l.pos > 0 {
			l.r = append(l.r[:l.pos-1], l.r[l.pos:]...)
			l.pos--
		}
	case tea.KeyDelete:
		if l.pos < len(l.r) {
			l.r = append(l.r[:l.pos], l.r[l.pos+1:]...)
		}
	case tea.KeyLeft:
		l.pos = max(l.pos-1, 0)
	case tea.KeyRight:
		l.pos = min(l.pos+1, len(l.r))
	case tea.KeyHome:
		l.pos = 0
	case tea.KeyEnd:
		l.pos = len(l.r)
	}
}

// view draws the text in at most room cells, with the part around the cursor when it is
// longer. A running launcher passes mark and gets cursorMark where the cursor stands. A still
// frame gets the cursor as a reversed cell.
func (l *lineInput) view(mark bool, room int) string {
	room = max(room, 4)
	start, end := 0, len(l.r)
	width := func(a, b int) int { return ansi.StringWidth(string(l.r[a:b])) }
	if width(0, end)+1 > room {
		for start < l.pos && width(start, l.pos) > room-3 {
			start++
		}
		for end > l.pos && width(start, end) > room-3 {
			end--
		}
	}
	left, right := "", ""
	if start > 0 {
		left = "…"
	}
	if end < len(l.r) {
		right = "…"
	}
	before, after := left+string(l.r[start:l.pos]), string(l.r[l.pos:end])
	if mark {
		return before + cursorMark + after + right
	}
	at := " "
	if after != "" {
		r := []rune(after)
		at, after = string(r[0]), string(r[1:])
	}
	return before + ui.StyleSelected.Render(at) + after + right
}

// cursorMark stands where the cursor is in a frame for the terminal. It is an APC string, so
// it has no width. The frame takes it out again and puts the terminal's own cursor there,
// which keeps the user's colour and blink and shows with colour off.
const cursorMark = "\x1b_menu-cursor\x1b\\"
