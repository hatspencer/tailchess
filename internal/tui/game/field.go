package game

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

// lineInput is the field of the chat.
type lineInput struct {
	r   []rune
	pos int
}

func (l *lineInput) value() string { return strings.TrimSpace(string(l.r)) }

// insert types s at the cursor, without control characters. A line of a paste ends in a space.
func (l *lineInput) insert(s string) {
	for _, c := range ansi.Strip(s) {
		if c == '\n' || c == '\t' {
			c = ' '
		}
		if c < 0x20 || c >= 0x7f && c < 0xa0 || len(l.r) >= chatLimit {
			continue
		}
		l.r = append(l.r[:l.pos], append([]rune{c}, l.r[l.pos:]...)...)
		l.pos++
	}
}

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

// view is the text in at most room cells, the part around the cursor when it is longer, and
// the column of the cursor. A still frame has the cursor drawn as a cell.
func (l *lineInput) view(room int, still bool) (string, int) {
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
	at := ansi.StringWidth(before)
	if !still {
		return before + after + right, at
	}
	cell := " "
	if after != "" {
		r := []rune(after)
		cell, after = string(r[0]), string(r[1:])
	}
	return before + ui.StyleSelected.Render(cell) + after + right, at
}
