package game

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/kit/ui"
	"tailchess/internal/tui/menu"
)

type styler = lipgloss.Style

// overlay puts a box on rows of w cells, at x, y.
func overlay(rows, box []string, x, y, w int) []string {
	rows = slices.Clone(rows)
	reset := ""
	if ui.ColorEnabled() {
		reset = "\x1b[m"
	}
	for i, b := range box {
		if y+i < 0 || y+i >= len(rows) {
			continue
		}
		n := ansi.StringWidth(b)
		row := rows[y+i]
		rows[y+i] = fit(ansi.Truncate(row, x, ""), x) + reset + b + reset + fit(ansi.TruncateLeft(row, x+n, ""), w-x-n)
	}
	return rows
}

// question is the text of the open question and the keys that answer it. The title is empty when
// no question is open. The box and the key line of the screen show the same keys.
func (m *Model) question() (title string, body, keys []string) {
	switch m.dialog {
	case askResign:
		c, _ := m.side()
		title, keys = "Resign?", []string{"y resign", "esc play on"}
		body = []string{m.snap.Seats[c.Other()].Name + " wins the game then."}
		if m.canAbort() {
			body = append(body, "The game has hardly begun: a ends it without a result.")
			keys = []string{"y resign", "a abort", "esc play on"}
		}
	case askLeave:
		title, keys = "Leave the game?", []string{"y leave", "esc stay"}
		c, player := m.side()
		switch {
		case m.entrant():
			title, keys = "Leave the tournament?", []string{"y leave", "w withdraw", "esc stay"}
			body = []string{"Your place stays yours, but the clock of your games runs.", "Withdraw to give up the rest of your games."}
		case player && m.snap != nil && m.snap.Seats[c.Other()].IsBot:
			body = []string{"It is not over yet."}
		case player && m.snap != nil && m.snap.TC.Timed():
			body = []string{"It is not over yet. Your seat stays yours, but your clock may run."}
		default:
			body = []string{"It is not over yet. Your seat stays yours."}
		}
	}
	return title, body, keys
}

// dialogKeys are the keys of the open dialog, for the key line of the screen.
func (m *Model) dialogKeys() []string {
	if _, _, keys := m.question(); keys != nil {
		return keys
	}
	return []string{"esc back"}
}

// squaresMin is the width of the smallest board that a dialog goes over. On a smaller one the
// dialog has the whole screen.
const squaresMin = 32

// dialogArea is what a dialog is centred on: the squares of the board, or the screen.
func (m *Model) dialogArea(w, h int) rect {
	screen := rect{0, 0, w, h}
	if m.inLobby || m.snap == nil {
		return screen
	}
	p := planFor(w, h, m.style())
	if p.small {
		return screen
	}
	l := board.Fit(p.board.W, p.board.H, m.style(), true)
	if l.TooSmall || 8*l.SqW < squaresMin {
		return screen
	}
	return rect{p.board.X + l.X, p.board.Y + l.Y, 8 * l.SqW, 8 * l.SqH}
}

// wrapKeys is keys in lines of at most w cells. A key stays with its text.
func wrapKeys(keys []string, w int) []string {
	var lines []string
	for _, k := range keys {
		if n := len(lines); n > 0 && ansi.StringWidth(lines[n-1]+" · "+k) <= w {
			lines[n-1] += " · " + k
			continue
		}
		lines = append(lines, cut(k, w))
	}
	return lines
}

// dialogBox is the open question and where it goes, nil when there is none.
func (m *Model) dialogBox(w, h int) (box []string, x, y int) {
	if w < 12 || h < 3 {
		return nil, 0, 0
	}
	if m.dialog == askPromotion {
		return m.promotionBox(w, h)
	}
	title, body, keys := m.question()
	if title == "" {
		return nil, 0, 0
	}
	area := m.dialogArea(w, h)
	inner := min(46, area.W-4)
	if area.W < w {
		inner = min(46, area.W-6) // a column of the board stays at each side
	}
	var lines []string
	for _, b := range body {
		lines = append(lines, ui.WrapWords(b, inner)...)
	}
	foot := wrapKeys(keys, inner)
	if room := h - 3 - len(foot); len(lines) > room {
		lines = lines[:max(room, 0)]
	}
	text := []string{cut(ui.StyleBold.Render(title), inner)}
	text = append(text, lines...)
	for _, k := range foot {
		text = append(text, ui.StyleAccent.Render(k))
	}
	return place(frame(text), area, h)
}

// frame draws a border around lines.
func frame(lines []string) []string {
	n := 0
	for _, l := range lines {
		n = max(n, ansi.StringWidth(l))
	}
	side := ui.StyleAccent.Render("│")
	out := []string{ui.StyleAccent.Render("╭" + strings.Repeat("─", n+2) + "╮")}
	for _, l := range lines {
		out = append(out, side+" "+fit(l, n)+" "+side)
	}
	return append(out, ui.StyleAccent.Render("╰"+strings.Repeat("─", n+2)+"╯"))
}

// place is a box in the middle of an area, less the rows that do not fit on a screen of h rows.
func place(box []string, area rect, h int) ([]string, int, int) {
	if len(box) > h {
		box = append(box[:h-1:h-1], box[len(box)-1])
	}
	return box, max(area.X+(area.W-ansi.StringWidth(box[0]))/2, 0), min(max(area.Y+(area.H-len(box))/2, 0), h-len(box))
}

// promotionCell is the size of one piece in the picker, w 0 for a list of letters.
func promotionCell(w, h int) (cw, ch int) {
	for _, n := range []int{5, 4, 3} {
		if w >= 4*(2*n+2)+6 && h >= n+5 && (n == 3 || h >= 5*n) {
			return 2 * n, n
		}
	}
	return 0, 0
}

// promotionArea is where the picker goes and the size of its pieces: over the board when one of
// the sizes fits there, else over the screen.
func (m *Model) promotionArea(w, h int) (area rect, cw, ch int) {
	area = m.dialogArea(w, h)
	if cw, ch = promotionCell(area.W-2, area.H); cw > 0 {
		return area, cw, ch
	}
	cw, ch = promotionCell(w, h)
	return rect{0, 0, w, h}, cw, ch
}

func (m *Model) promotionBox(w, h int) ([]string, int, int) {
	area, cw, ch := m.promotionArea(w, h)
	c := m.game.Position().Turn
	text := []string{ui.StyleBold.Render("Promote to")}
	if cw == 0 {
		line := ""
		for i := range promotions {
			line += m.picked(i, " "+string("qrbn"[i])+" ")
		}
		return place(frame(append(text, line)), area, h)
	}
	rows := make([]string, ch+1)
	for i, t := range promotions {
		art := board.Sprite(chess.NewPiece(c, t), ch, board.Theme(m.cfg.BoardTheme()), board.Blocks(m.cfg.Blocks()), i%2 == 0)
		for y := range ch {
			row := ""
			if y < len(art) {
				row = art[y]
			}
			rows[y] += " " + fit(row, cw) + " "
		}
		name := string("qrbn"[i])
		if cw >= 8 {
			name = []string{"q queen", "r rook", "b bishop", "n knight"}[i]
		}
		rows[ch] += m.picked(i, center(name, cw+2))
	}
	return place(frame(append(text, rows...)), area, h)
}

func (m *Model) picked(i int, s string) string {
	switch {
	case i != m.promoPick:
		return s
	case ui.ColorEnabled():
		return ui.StyleSelected.Render(s)
	}
	// The label is centred, so both ends are free.
	return "[" + s[1:len(s)-1] + "]"
}

func center(s string, w int) string {
	left := max((w-ansi.StringWidth(s))/2, 0)
	return fit(strings.Repeat(" ", left)+s, w)
}

// promotionAt is the piece of the picker under a cell of the screen, -1 for none.
func (m *Model) promotionAt(x, y int) int {
	box, bx, by := m.promotionBox(m.w, m.h)
	_, cw, _ := m.promotionArea(m.w, m.h)
	if cw == 0 {
		cw = 1
	}
	x, y = x-bx-2, y-by-2
	if x < 0 || x >= 4*(cw+2) || y < 0 || y >= len(box)-3 {
		return -1
	}
	return x / (cw + 2)
}

// moreKeys are what the screen knows besides the keys of the contract in the launcher.
var moreKeys = []menu.KeyRow{
	{Group: "answers", Keys: "y x", Does: "accept, or decline, what your opponent asks"},
	{Group: "answers", Keys: "d", Does: "then enter, since d4 begins with a d too"},
}

func (m *Model) helpKeys() []menu.KeyRow {
	if m.inLobby {
		return append(slices.Clone(menu.LobbyKeys), menu.KeyRow{Group: "lobby", Keys: "[ ]", Does: "look at another round"})
	}
	keys := slices.Concat(menu.GameKeys, moreKeys)
	if m.tourney() {
		keys = append(keys, menu.LobbyKeys...)
	}
	return keys
}

// helpRows is the help, over the whole screen.
func (m *Model) helpRows(w, h int) []string {
	keys := m.helpKeys()
	group, name, does := 0, 0, 0
	for _, k := range keys {
		group, name = max(group, ansi.StringWidth(k.Group)), max(name, ansi.StringWidth(k.Keys))
		does = max(does, ansi.StringWidth(k.Does))
	}
	// The groups show only where no text wraps because of them.
	text := w - len(margin(w)) - name - 3 // a column of air at the edge
	groups := text-group-2 >= does
	if groups {
		text -= group + 2
	}
	var list []string
	last := ""
	for _, k := range keys {
		g := ""
		if k.Group != last {
			g, last = k.Group, k.Group
		}
		line := margin(w)
		if groups {
			line += ui.StyleDim.Render(fit(g, group)) + "  "
		}
		line += ui.StyleCyan.Render(fit(k.Keys, name)) + "  "
		for _, part := range ui.WrapWords(k.Does, text) {
			list = append(list, line+part)
			line = strings.Repeat(" ", ansi.StringWidth(line))
		}
	}
	rows := make([]string, h)
	rows[0] = margin(w) + ui.StyleBold.Render("Keys") + ui.StyleDim.Render("  any other key closes")
	top, room := 1, h-1
	if h >= len(list)+3 {
		top, room = 2, h-2
	}
	if len(list) > room {
		room-- // the last row says how far
		m.helpScroll = min(m.helpScroll, len(list)-room)
		rows[h-1] = margin(w) + ui.StyleDim.Render(fmt.Sprintf("↑↓ scroll · lines %d–%d of %d", m.helpScroll+1, m.helpScroll+room, len(list)))
	} else {
		m.helpScroll = 0
	}
	for i := range min(room, len(list)) {
		rows[top+i] = list[m.helpScroll+i]
	}
	return rows
}

// entrant says that the user plays in the tournament, and has not withdrawn.
func (m *Model) entrant() bool {
	if p := m.me(); p != nil && p.Withdrawn {
		return false
	}
	return m.tourney() && m.enrolled
}
