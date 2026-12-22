package game

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
)

// View implements tea.Model.
func (m *Model) View() tea.View {
	start := time.Now()
	content, cursor := m.render(false)
	if m.paced {
		m.pace.drawn(time.Since(start))
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.Cursor = cursor
	v.MouseMode = tea.MouseModeCellMotion
	// The board does not breathe while the user is in another window.
	v.ReportFocus = true
	return v
}

// Frame is the screen as text: exactly h rows of exactly w cells.
func (m *Model) Frame() string {
	s, _ := m.render(true)
	return s
}

// rect is an area of the screen, in cells.
type rect struct{ X, Y, W, H int }

func (r rect) has(x, y int) bool { return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H }

// plan is where the parts of a game are.
type plan struct {
	small bool
	board rect
	// panel is beside the board. Without room for it, bars says that the players have a row
	// above and below the board, and under is what is left below them, for moves and chat.
	panel rect
	bars  bool
	under rect
	// head, status and hints are the rows of these lines, -1 for none.
	head, status, hints int
	chat                bool // the chat has room of its own
}

const (
	panelMax  = 46
	panelMin  = 22
	panelTiny = 19 // beside the smallest board
)

// planFor finds the largest board that leaves room for the players and the moves, beside the
// board or below it. A terminal without room for these gets the board alone.
func planFor(w, h int, style board.Style) plan {
	p := plan{head: -1, status: -1, hints: -1}
	if w < board.MinWidth || h < board.MinHeight {
		p.small = true
		return p
	}
	top, bottom := 0, h
	if h >= 10 {
		bottom--
		p.hints = bottom
	}
	if h > board.MinHeight {
		bottom--
		p.status = bottom
	}
	if h >= 12 {
		p.head, top = 0, 1
	}
	room := bottom - top
	for n := 8; n >= 1; n-- {
		bw, bh := max(16*n, board.MinWidth), 8*n
		if bw > w || bh > room {
			continue
		}
		if cw, ch := board.MinSize(n, true); cw <= w && ch <= room {
			bw, bh = cw, ch
		}
		if l := board.Fit(bw, bh, style, true); l.TooSmall || l.SqH != n {
			continue
		}
		gap, least := 3, panelMin
		if n == 1 {
			gap, least = 2, panelTiny
		}
		// The frame of the board takes only room that nothing else needs.
		if fw, fh := board.FrameSize(n); fw+gap+panelMin <= w && fh <= room && board.Fit(fw, fh, style, true).Frame {
			bw, bh = fw, fh
		}
		side := min(w-bw-gap, panelMax)
		if side == w-bw-gap && side > least {
			side-- // a column of air at the edge
		}
		if side >= least {
			if h >= 24 && room > bh {
				top, room = top+1, room-1
			}
			x := (w - bw - gap - side) / 2
			p.board = rect{x, top, bw, room}
			p.panel = rect{x + bw + gap, top, side, room}
			p.chat = columnFor(room).chat > 0
			return p
		}
		if left := room - bh - 2; left >= 4 {
			p.bars = true
			p.board = rect{0, top + 1, w, bh}
			p.under = rect{0, top + bh + 2, w, left}
			p.chat = true
			return p
		}
	}
	// The board alone, with the players above and below it where they fit.
	p.board = rect{0, top, w, room}
	if l := board.Fit(w, room, style, true); !l.TooSmall {
		if with := board.Fit(w, room-2, style, true); !with.TooSmall && with.SqH == l.SqH {
			p.bars = true
			p.board.Y, p.board.H = top+1, room-2
			p.under = rect{0, bottom - 1, w, 0}
		}
	}
	return p
}

// margin is the space at the left and the right of a line of text.
func margin(w int) string {
	if w < 60 {
		return " "
	}
	return "  "
}

// render draws the screen. A still frame draws the cursor of an open field itself. For the
// terminal, render says where it goes.
func (m *Model) render(still bool) (string, *tea.Cursor) {
	w, h := max(m.w, 1), max(m.h, 1)
	p := planFor(w, h, m.style())
	var rows []string
	status := p.status
	switch {
	case p.small, m.inLobby && (w < lobbyMinW || h < lobbyMinH):
		return strings.Join(tooSmall(w, h, m.inLobby), "\n"), nil
	case m.inLobby:
		rows, _ = m.lobbyRows(w, h)
		status = h - 2
	case m.snap == nil:
		rows = make([]string, h)
		text := "waiting for the game…"
		if m.info != "" {
			text = m.info
		}
		if m.ended != nil {
			text = "not connected: " + errText(m.ended)
		}
		rows[h/2] = margin(w) + ui.StyleDim.Render(text)
		if h > 2 {
			rows[h-1] = margin(w) + ui.StyleDim.Render("q leave")
		}
	default:
		rows = m.gameRows(p, w, h)
	}

	var cursor *tea.Cursor
	if m.chatting {
		label := "say  "
		if m.inLobby {
			label = "to all  "
		}
		at := status
		if at < 0 {
			at = h - 1
		}
		start := margin(w) + label
		text, x := m.input.view(w-len(start)-1, still)
		rows[at] = margin(w) + ui.StyleAccent.Render(label) + text
		if x += len(start); !still && x < w {
			cursor = tea.NewCursor(x, at)
			cursor.Shape = tea.CursorBar
		}
	}
	if m.dialog == showHelp {
		rows, cursor = m.helpRows(w, h), nil
	}
	for i := range rows {
		// To measure a row of the board costs more than to draw it, and its width is known.
		if !m.exact(p, i) {
			rows[i] = fit(rows[i], w)
		}
	}
	if box, x, y := m.dialogBox(w, h); box != nil {
		rows, cursor = overlay(rows, box, x, y, w), nil
	}
	return strings.Join(rows, "\n"), cursor
}

// exact says that gameRows made row y as wide as the screen. Without a status line, other text
// can take the last row of the board.
func (m *Model) exact(p plan, y int) bool {
	if p.status < 0 && y == m.h-1 {
		return false
	}
	return !m.inLobby && m.snap != nil && m.dialog != showHelp && y >= p.board.Y && y < p.board.Y+p.board.H
}

func tooSmall(w, h int, lobby bool) []string {
	need := fmt.Sprintf("%d×%d", board.MinWidth, board.MinHeight)
	if lobby {
		need = fmt.Sprintf("%d×%d", lobbyMinW, lobbyMinH)
	}
	rows := make([]string, h)
	text := "too small, need " + need
	if w < ansi.StringWidth(text) {
		text = "need " + need
	}
	rows[h/2] = ui.StyleYellow.Render(text)
	for i := range rows {
		rows[i] = fit(rows[i], w)
	}
	return rows
}

func (m *Model) gameRows(p plan, w, h int) []string {
	rows := make([]string, h)
	if p.head >= 0 {
		rows[p.head] = m.header(w)
	}
	squares := board.Render(m.scene(), p.board.W, p.board.H)
	var side []string
	if p.panel.W > 0 {
		side = m.panel(p.panel.W, p.panel.H)
	}
	left := strings.Repeat(" ", p.board.X)
	between, right := "", strings.Repeat(" ", w-p.board.X-p.board.W)
	if p.panel.W > 0 {
		between = strings.Repeat(" ", p.panel.X-p.board.X-p.board.W)
		right = strings.Repeat(" ", w-p.panel.X-p.panel.W)
	}
	for i, r := range squares {
		text := ""
		if p.panel.W > 0 {
			if i < len(side) {
				text = side[i]
			}
			text = fit(text, p.panel.W)
		}
		rows[p.board.Y+i] = left + r + between + text + right
	}
	if p.bars {
		c := m.bottom()
		inner := w - 2*len(margin(w))
		rows[p.board.Y-1] = margin(w) + m.bar(c.Other(), inner)
		rows[p.board.Y+p.board.H] = margin(w) + m.bar(c, inner)
		for i, l := range m.under(inner, p.under.H) {
			rows[p.under.Y+i] = margin(w) + l
		}
	}
	if p.status >= 0 {
		rows[p.status] = margin(w) + m.status(p, w-2*len(margin(w)))
	} else if text, ok := m.urgent(); ok {
		rows[h-1] = " " + text
	}
	if p.hints >= 0 {
		rows[p.hints] = margin(w) + ui.StyleDim.Render(hintLine(m.hints(), w-2*len(margin(w))))
	}
	return rows
}

// bottom is the colour at the lower side of the board.
func (m *Model) bottom() chess.Color {
	if m.flipped() {
		return chess.Black
	}
	return chess.White
}

func (m *Model) header(w int) string {
	s := m.snap
	what := s.TC.String()
	name := func(c chess.Color) string {
		if s.Seats[c].Empty() {
			return "nobody yet"
		}
		return s.Seats[c].Name
	}
	who := name(chess.White) + " vs " + name(chess.Black)
	if score := s.ScoreLine(); score != "" && s.GameNo > 1 {
		who = score
	}
	left := ui.StyleBrand.Render(app.DisplayName) + ui.StyleDim.Render("  "+who+" · "+what)
	if l := m.lobby; l != nil {
		left += ui.StyleDim.Render(fmt.Sprintf(" · round %d of %d", l.Round, max(l.Rounds, l.Round)))
	}
	if n := len(s.Spectators); n > 0 {
		left += ui.StyleDim.Render(fmt.Sprintf(" · %d watching", n))
	}
	return margin(w) + spread(left, ui.StyleDim.Render(m.o.Title), w-2*len(margin(w)))
}

// spread puts left and right at the ends of w cells. The right one goes when both do not fit.
func spread(left, right string, w int) string {
	a, b := ansi.StringWidth(left), ansi.StringWidth(right)
	if b == 0 || a+b+2 > w {
		return fit(left, w)
	}
	return left + strings.Repeat(" ", w-a-b) + right
}

// column is how the rows of a panel are shared out, apart from the two rows of each player and
// the two of the state.
type column struct {
	airy        bool // empty rows and a title above the moves
	moves, chat int
}

// columnFor shares out a panel of h rows. The state always has its place, and the moves always
// have two rows or more.
func columnFor(h int) column {
	c := column{moves: h - 6}
	if c.airy = h >= 14; c.airy {
		c.moves -= 4
	}
	if h >= 17 {
		c.chat = max((h-12)*2/5, 2)
		c.moves -= c.chat + 2
	}
	return c
}

// panel is the column beside the board: the opponent, the state of the game, the moves, the
// chat, and the user.
func (m *Model) panel(w, h int) []string {
	c, col := m.bottom(), columnFor(h)
	out := m.card(c.Other(), w)
	if col.airy {
		out = append(out, "")
	}
	state := m.statusRows(w, col.airy)
	out = append(out, state...)
	if col.airy {
		if len(state) == 2 {
			out = append(out, "")
		}
		out = append(out, rule("moves", w))
	}
	out = append(out, m.moveList(w, col.moves)...)
	if col.chat > 0 {
		out = append(out, "", rule("chat", w))
		out = append(out, chatLines(m.snap.Chat, w, col.chat)...)
	}
	if col.airy {
		out = append(out, "")
	}
	return append(out, m.card(c, w)...)
}

func rule(name string, w int) string {
	return ui.StyleBold.Render(name) + " " + ui.StyleDim.Render(strings.Repeat("─", max(w-len(name)-1, 0)))
}

// card is a player in two rows: the name and the clock, and what the player has taken.
func (m *Model) card(c chess.Color, w int) []string {
	clock := m.clockView(c)
	return []string{
		spread2(m.who(c, w-ansi.StringWidth(clock)-1), clock, w),
		fit(ui.StyleDim.Render(c.String()+" ")+m.taken(c, w-6), w),
	}
}

// bar is a player in one row.
func (m *Model) bar(c chess.Color, w int) string {
	clock := m.clockView(c)
	left := m.who(c, w-ansi.StringWidth(clock)-1)
	if room := w - ansi.StringWidth(left) - 16; room > 6 {
		left += "  " + m.taken(c, room)
	}
	return spread2(left, clock, w)
}

// spread2 is spread for a right part that must stay: the left one is cut.
func spread2(left, right string, w int) string {
	b := ansi.StringWidth(right)
	return fit(fit(left, max(w-b-1, 0))+" "+right, w)
}

// who is the state and the name of a player. The level of a computer takes the longest form that
// w cells have room for.
func (m *Model) who(c chess.Color, w int) string {
	s := m.snap.Seats[c]
	if s.Empty() {
		return ui.StyleDim.Render("○ waiting for a player")
	}
	mark := ui.StyleGreen.Render("● ")
	if !s.Connected {
		mark = ui.StyleYellow.Render("○ ")
	}
	name := s.Name
	if mine, ok := m.side(); ok && mine == c {
		name = ui.StyleBold.Render(name)
	}
	switch {
	case s.IsBot:
		for _, form := range []string{" level %d", " L%d"} {
			level := fmt.Sprintf(form, s.BotLevel)
			if ansi.StringWidth(mark+name+level) <= w {
				name += ui.StyleDim.Render(level)
				break
			}
		}
	case !s.Connected:
		name += ui.StyleYellow.Render(" away")
	}
	return mark + name
}

// taken is the material lead of c and the pieces it has taken.
func (m *Model) taken(c chess.Color, w int) string {
	pos := m.position()
	out := ""
	if d := pos.Material(c) - pos.Material(c.Other()); d > 0 {
		out = ui.StyleGreen.Render(fmt.Sprintf("+%d ", d))
	}
	var glyphs strings.Builder
	for _, p := range board.Captured(pos.Board, c.Other()) {
		if m.style() == board.Letters {
			glyphs.WriteString(p.Type().Letter())
		} else {
			glyphs.WriteString(board.Glyph(p))
		}
	}
	return cut(out+glyphs.String(), w)
}

// clockView is the clock of c, with the mark before it.
func (m *Model) clockView(c chess.Color) string {
	mark, clock := m.clockParts(c)
	return mark + clock
}

// clockParts is the clock of c. The mark says whose move it is, for an eye without colours.
func (m *Model) clockParts(c chess.Color) (mark, clock string) {
	s := m.snap
	turn := s.Phase == match.PhasePlaying && s.TurnColor() == c
	mark = "  "
	if turn {
		mark = ui.StyleAccent.Render("▸ ")
	}
	if !s.TC.Timed() {
		if turn {
			return mark, ui.StyleAccent.Render("to move")
		}
		return "", ""
	}
	left := s.Remaining(c, m.now)
	text := " " + clockText(left) + " "
	switch {
	case left < urgentBelow && s.Phase != match.PhaseWaiting:
		style := ui.StyleFail
		// It beats twice a second while it runs.
		if turn && s.ClockRunning && m.o.Animations && left%(500*time.Millisecond) < 250*time.Millisecond {
			style = style.Reverse(ui.ColorEnabled())
		}
		return mark, style.Render(text)
	case turn && left < tenthsBelow:
		return mark, ui.StyleWarn.Render(text)
	case turn:
		return mark, ui.StyleBadge.Render(text)
	}
	return mark, ui.StyleDim.Render(text)
}

// clockText is a time as a clock shows it, with tenths when it is short.
func clockText(d time.Duration) string {
	d = max(d, 0)
	h, mins, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	switch {
	case h > 0:
		return fmt.Sprintf("%d:%02d:%02d", h, mins, s)
	case d < tenthsBelow:
		return fmt.Sprintf("0:%02d.%d", s, int(d/(100*time.Millisecond))%10)
	}
	return fmt.Sprintf("%d:%02d", mins, s)
}

// numbered is the moves by move number: for each, the ply of White and of Black, -1 for none.
type numbered struct{ no, white, black int }

func (m *Model) numbers() []numbered {
	start := m.game.PositionAt(0)
	var out []numbered
	no, black := start.Fullmove, start.Turn == chess.Black
	for ply := 1; ply <= m.game.Ply(); ply++ {
		if black {
			if len(out) == 0 {
				out = append(out, numbered{no, -1, ply})
			} else {
				out[len(out)-1].black = ply
			}
			no++
		} else {
			out = append(out, numbered{no, ply, -1})
		}
		black = !black
	}
	return out
}

// moveCell is one move of the list. The one on the board stands out without colour too.
func (m *Model) moveCell(sans []string, ply int) string {
	switch {
	case ply < 0:
		return " … "
	case ply != m.shownPly():
		return " " + sans[ply-1] + " "
	case !ui.ColorEnabled():
		return "[" + sans[ply-1] + "]"
	}
	return ui.StyleSelected.Render(" " + sans[ply-1] + " ")
}

// moveList is the moves in n rows, those around the position on the board.
func (m *Model) moveList(w, n int) []string {
	n = max(n, 0)
	out := make([]string, n)
	list, sans := m.numbers(), m.game.SANs()
	if n > 0 && len(list) == 0 {
		out[0] = ui.StyleDim.Render("no moves yet")
	}
	at := 0
	for i, r := range list {
		if s := m.shownPly(); r.white == s || r.black == s {
			at = i
		}
	}
	first := min(max(at-n/2, 0), max(len(list)-n, 0))
	cell := min((w-5)/2, 11)
	for i := range out {
		if first+i >= len(list) {
			break
		}
		r := list[first+i]
		out[i] = ui.StyleDim.Render(fmt.Sprintf("%3d.", r.no)) + fit(m.moveCell(sans, r.white), cell)
		if r.black > 0 {
			out[i] += m.moveCell(sans, r.black)
		}
	}
	for i := range out {
		out[i] = fit(out[i], w)
	}
	return out
}

// under is the moves and the chat below the board: the moves in running text.
func (m *Model) under(w, h int) []string {
	if h < 1 {
		return nil
	}
	list, sans := m.numbers(), m.game.SANs()
	// Lines that end with the position on the board. A number stays with its move.
	var lines []string
	cur, width, at := "", 0, 0
	for _, r := range list {
		for _, ply := range []int{r.white, r.black} {
			if ply < 0 {
				continue
			}
			word := m.moveCell(sans, ply)
			if ply == r.white || r.white < 0 {
				dots := "."
				if r.white < 0 {
					dots = "…"
				}
				word = ui.StyleDim.Render(fmt.Sprintf("%d%s", r.no, dots)) + word
			}
			n := ansi.StringWidth(word)
			if width+n > w && width > 0 {
				lines = append(lines, cur)
				cur, width = "", 0
			}
			cur, width = cur+word, width+n
			if ply == m.shownPly() {
				at = len(lines)
			}
		}
	}
	lines = append(lines, cur)
	if len(list) == 0 {
		lines[0] = ui.StyleDim.Render("no moves yet")
	}
	n := max(min(h/3, 6), 1)
	first := min(max(at-n+1, 0), max(len(lines)-n, 0))
	out := append([]string{}, lines[first:min(first+n, len(lines))]...)
	for len(out) < n {
		out = append(out, "")
	}
	out = append(out, rule("chat", w))
	return append(out, chatLines(m.snap.Chat, w, h-n-1)...)
}

// chatLines is the end of a chat in n rows of w cells, the newest line last.
func chatLines(chat []match.ChatLine, w, n int) []string {
	var lines []string
	for i := len(chat) - 1; i >= 0 && len(lines) < n; i-- {
		l := chat[i]
		text := l.Text
		if !l.System {
			text = l.From + ": " + l.Text
		}
		var block []string
		for j, part := range ui.WrapWords(text, max(w-2, 8)) {
			switch {
			case l.System && j == 0:
				part = ui.StyleDim.Render("· " + part)
			case l.System:
				part = "  " + ui.StyleDim.Render(part)
			case j == 0 && strings.HasPrefix(part, l.From+":"):
				part = ui.StyleCyan.Render(l.From+":") + part[len(l.From)+1:]
			case j > 0:
				part = "  " + part
			}
			block = append(block, fit(part, w))
		}
		lines = append(block, lines...)
	}
	if n <= 0 {
		return nil
	}
	if len(lines) == 0 {
		lines = []string{ui.StyleDim.Render("tab writes a line")}
	}
	lines = lines[max(len(lines)-n, 0):]
	for len(lines) < n {
		lines = append(lines, "")
	}
	for i := range lines {
		lines[i] = fit(lines[i], w)
	}
	return lines
}

// urgent is what goes before all else in the status line: a move that is being typed, an
// error, the state of the connection.
func (m *Model) urgent() (string, bool) {
	toast := m.toast != "" && m.now.Before(m.toastEnd)
	switch {
	case toast && m.toastBad: // also over a typed move: it is what is wrong with it
		return ui.StyleRed.Render("✘ " + m.toast), true
	case m.typed != "":
		hint := "  enter plays it · esc clears"
		if m.typed == "d" {
			hint = "  go on, like d4 · enter offers a draw"
			if m.offer() == match.OpAcceptDraw {
				hint = "  go on, like d4 · enter accepts the draw"
			} else if ok, why := m.game.CanClaimDraw(); ok {
				hint = "  go on, like d4 · enter claims a draw: " + why.String()
			}
		}
		return ui.StyleAccent.Render("move  ") + ui.StyleBold.Render(m.typed+"▏") + ui.StyleDim.Render(hint), true
	case toast:
		return ui.StyleGreen.Render(m.toast), true
	case m.ended != nil && (m.snap == nil || m.snap.Phase != match.PhaseOver):
		return ui.StyleRed.Render("✘ "+errText(m.ended)) + ui.StyleDim.Render(" · q leaves"), true
	case m.info != "":
		return ui.StyleYellow.Render(m.info), true
	}
	return "", false
}

// status is the line below the board: what the panel does not say. Without a panel it says the
// state of the game too, and where no player shows, it has the clocks.
func (m *Model) status(p plan, w int) string {
	text, ok := m.urgent()
	if ok {
		return cut(text, w)
	}
	text = m.state(p, w)
	if p.panel.W == 0 && !p.bars && m.snap.TC.Timed() && m.snap.Phase == match.PhasePlaying && m.offer() == "" {
		st := m.standing()
		switch {
		case st.over:
		case m.ply == live && m.position().InCheck():
			text = m.checkAndClock(st, w)
		default:
			text = m.clocks(w)
		}
	}
	return cut(text, w)
}

// checkAndClock is a check in the one row of a small screen, with the clock that runs.
func (m *Model) checkAndClock(st standing, w int) string {
	mark, clock := m.clockParts(m.snap.TurnColor())
	head, gap := m.headline(st, w)
	room := w - ansi.StringWidth(head+mark+clock) - 2
	if room < 0 {
		return head
	}
	if p, ok := st.phrase(room - ansi.StringWidth(gap)); ok {
		head += gap + p.render()
	}
	return spread(head, mark+clock, w)
}

// clocks is the two players in one row, the lower one of the board first. Without room for the
// names, it has the clocks alone.
func (m *Model) clocks(w int) string {
	c := m.bottom()
	mark, clock := [2]string{}, [2]string{}
	room := w - 2 // the space between the players
	for i, side := range []chess.Color{c, c.Other()} {
		mark[i], clock[i] = m.clockParts(side)
		room -= ansi.StringWidth(mark[i]+clock[i]) + 1
	}
	a, b := m.snap.Seats[c].Name, m.snap.Seats[c.Other()].Name
	na, nb := ansi.StringWidth(a), ansi.StringWidth(b)
	if na+nb > room {
		// The shorter name keeps its cells, as far as half of the room.
		if na <= nb {
			na = min(na, room/2)
			nb = room - na
		} else {
			nb = min(nb, room/2)
			na = room - nb
		}
	}
	if na < min(3, ansi.StringWidth(a)) || nb < min(3, ansi.StringWidth(b)) {
		for i := range mark {
			if mark[i] = ""; m.snap.TurnColor() == []chess.Color{c, c.Other()}[i] {
				mark[i] = ui.StyleAccent.Render("▸")
			}
		}
		return spread(mark[0]+clock[0], mark[1]+clock[1], w)
	}
	return spread(mark[0]+cut(a, na)+" "+clock[0], mark[1]+cut(b, nb)+" "+clock[1], w)
}

// state is what the user can do about the state of the game. Where the panel does not show the
// state, it comes first.
func (m *Model) state(p plan, w int) string {
	s := m.snap
	mine, player := m.side()
	st, panel := m.standing(), p.panel.W > 0
	var notes []string
	if m.ply != live {
		text := "at the start"
		if m.ply > 0 {
			before := m.game.PositionAt(m.ply - 1)
			dots := "."
			if before.Turn == chess.Black {
				dots = "…"
			}
			text = fmt.Sprintf("after %d%s %s", before.Fullmove, dots, m.game.SANs()[m.ply-1])
		}
		text = ui.StyleYellow.Render(text) + ui.StyleDim.Render(fmt.Sprintf(" · %d of %d", m.ply, m.game.Ply()))
		if !panel && m.position().InCheck() {
			text += ui.StyleDim.Render(" · " + st.says[0].text())
		}
		return text + ui.StyleDim.Render(" · [ ] step · \\ goes back to the game")
	}
	if op := m.offer(); op != "" {
		them := s.Seats[mine.Other()].Name
		text := map[match.Op]string{
			match.OpAcceptDraw:     them + " offers a draw",
			match.OpAcceptTakeback: them + " asks to take a move back",
			match.OpAcceptRematch:  them + " wants a rematch",
		}[op]
		text = ui.StyleAccentBold.Render(text) + "  y accept · x decline"
		if head, gap := m.headline(st, w); !panel && ansi.StringWidth(head+gap+text) <= w {
			text = head + gap + text
		}
		return text
	}
	switch s.Phase {
	case match.PhaseWaiting:
		if m.seatFree() && m.o.Join != "" {
			text := ui.StyleDim.Render("a friend types  ") + ui.StyleCyan.Render(m.o.Join) + ui.StyleDim.Render("  y copies it")
			if !panel {
				head, gap := m.headline(st, w)
				text = head + gap + text
			}
			return text
		}
	case match.PhaseOver:
		switch {
		case m.ended != nil:
			notes = append(notes, ui.StyleDim.Render(errText(m.ended)))
		case player && s.Offers.Rematch != "":
			notes = append(notes, ui.StyleDim.Render("you asked for a rematch"))
		case player && !s.Tournament && p.hints < 0: // else the line of the keys has it
			notes = append(notes, ui.StyleDim.Render("n rematch"))
		}
	default:
		switch {
		case !player || st.over:
		case s.Offers.Draw != "":
			notes = append(notes, ui.StyleDim.Render("you offer a draw"))
		case s.Offers.Takeback != "":
			notes = append(notes, ui.StyleDim.Render("you asked to take a move back"))
		default:
			if ok, why := m.game.CanClaimDraw(); ok {
				notes = append(notes, ui.StyleYellow.Render("d claims a draw: "+why.String()))
			}
		}
	}
	if m.tourney() && (!player || s.Phase == match.PhaseOver) {
		notes = append(notes, ui.StyleDim.Render("esc goes to the lobby"))
	}
	switch {
	case !panel:
		head, gap := m.headline(st, w)
		said, _ := st.phrase(w - ansi.StringWidth(head+gap))
		notes = append([]string{head + gap + said.render()}, notes...)
	case st.over && !m.told(p):
		notes = append([]string{ui.StyleBold.Render(st.says[0].text())}, notes...)
	}
	return strings.Join(notes, ui.StyleDim.Render(" · "))
}

// flash is a and b in turns for a moment after at, and then b.
func (m *Model) flash(a, b styler, at time.Duration) styler {
	if d := m.elapsed() - at; d >= 0 && d < flashTime && d%(300*time.Millisecond) < 150*time.Millisecond {
		return a
	}
	return b
}

// hints are the keys that work now, the most useful first. The last two always stay.
func (m *Model) hints() []string {
	_, player := m.side()
	switch {
	case m.dialog == askPromotion:
		return []string{"q r b n pick", "esc cancel"}
	case m.dialog != noDialog:
		return m.dialogKeys()
	case m.chatting:
		return []string{"enter send", "esc back to the game"}
	case m.ended != nil:
		return []string{"[ ] step", "c copy PGN", "f turn", "? keys", "q leave"}
	case player && m.snap.Phase == match.PhaseOver:
		first := []string{"n rematch"}
		if m.tourney() {
			first = []string{"esc lobby"}
		}
		return append(first, "[ ] step", "c copy PGN", "tab chat", "f turn", "? keys", "q leave")
	case !player && m.tourney():
		return []string{"esc lobby", "[ ] step", "tab chat", "f turn", "c copy PGN", "? keys", "q leave"}
	case !player:
		return []string{"[ ] step", "tab chat", "f turn", "c copy PGN", "? keys", "q leave"}
	case m.ply != live:
		return []string{"[ ] step", "\\ back to the game", "tab chat", "f turn", "c copy PGN", "? keys", "q leave"}
	case m.snap.Phase == match.PhaseWaiting:
		return []string{"tab chat", "f turn", "? keys", "q leave"}
	case m.selected != chess.NoSquare:
		return []string{"enter drop", "esc put back", "? keys", "q leave"}
	case m.snap.Tournament:
		return []string{"enter pick up", "or type e4", "d draw", "R resign", "tab chat", "[ ] step", "f turn", "? keys", "q leave"}
	}
	return []string{"enter pick up", "or type e4", "d draw", "u takeback", "R resign", "tab chat", "[ ] step", "f turn", "? keys", "q leave"}
}

func hintLine(keys []string, w int) string {
	for len(keys) > 2 && ansi.StringWidth(strings.Join(keys, " · ")) > w {
		keys = append(keys[:len(keys)-3:len(keys)-3], keys[len(keys)-2:]...)
	}
	return cut(strings.Join(keys, " · "), w)
}

// cut is s in at most w cells.
func cut(s string, w int) string {
	if ansi.StringWidth(s) > w {
		return ansi.Truncate(s, max(w, 0), "…")
	}
	return s
}

// fit is s in exactly w cells.
func fit(s string, w int) string {
	n := ansi.StringWidth(s)
	if n > w {
		s = ansi.Truncate(s, max(w, 0), "…")
		n = ansi.StringWidth(s)
	}
	return s + strings.Repeat(" ", max(w-n, 0))
}
