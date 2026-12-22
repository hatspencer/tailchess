package game

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/match"
)

// chordMods are the modifiers that make a key a chord and not a letter.
const chordMods = tea.ModCtrl | tea.ModAlt | tea.ModMeta | tea.ModHyper | tea.ModSuper

// keyName is the key as the screen matches it, as in the launcher: enter is enter with any
// modifier, and a chord never reads as its letter.
func keyName(k tea.KeyPressMsg) string {
	if k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter {
		return "enter"
	}
	if k.Mod&chordMods != 0 {
		return k.Keystroke()
	}
	return k.String()
}

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	name := keyName(k)
	switch name {
	case "ctrl+z":
		return tea.Suspend
	case "ctrl+c":
		m.quit = true
		if m.dialog == askLeave || !m.asksToLeave() {
			return tea.Quit
		}
		m.chatting, m.dialog = false, askLeave
		return nil
	}
	if m.dialog != noDialog {
		return m.dialogKey(name)
	}
	if m.chatting {
		return m.chatKey(k)
	}
	switch name {
	case "tab":
		if m.ended == nil && (m.snap != nil || m.inLobby) {
			m.letGo()
			m.chatting, m.input = true, lineInput{}
		}
		return nil
	case "?":
		m.dialog, m.helpScroll = showHelp, 0
		return nil
	}
	switch {
	case name == "q" && m.typed == "":
		return m.leave()
	case m.inLobby:
		return m.lobbyKey(name)
	case m.snap == nil:
		return nil
	}
	return m.gameKey(name)
}

// asksToLeave says that leaving now gives something up.
func (m *Model) asksToLeave() bool {
	return m.ended == nil && (m.playing() || m.entrant() && (m.lobby == nil || m.lobby.Phase != match.LobbyOver))
}

func (m *Model) leave() tea.Cmd {
	m.quit = false // of a ctrl+c whose question went away when the game ended
	if m.asksToLeave() {
		m.letGo()
		m.dialog = askLeave
		return nil
	}
	return tea.Quit
}

func (m *Model) chatKey(k tea.KeyPressMsg) tea.Cmd {
	switch keyName(k) {
	case "esc", "tab":
		m.chatting = false
	case "enter":
		text := m.input.value()
		if text == "" {
			m.chatting = false
			return nil
		}
		m.input = lineInput{}
		if m.inLobby {
			return m.do(match.LobbySay(text))
		}
		return m.do(match.Say(text))
	default:
		m.input.key(k)
	}
	return nil
}

func (m *Model) dialogKey(name string) tea.Cmd {
	switch m.dialog {
	case showHelp:
		switch name {
		case "up", "k":
			m.helpScroll--
		case "down", "j":
			m.helpScroll++
		case "pgup":
			m.helpScroll -= 10
		case "pgdown", "space":
			m.helpScroll += 10
		default:
			m.dialog = noDialog
		}
		m.helpScroll = max(m.helpScroll, 0)
		return nil
	case askPromotion:
		switch name {
		case "q", "r", "b", "n", "Q", "R", "B", "N":
			m.promoPick = strings.Index("qrbn", strings.ToLower(name))
			return m.promote()
		case "left", "h", "shift+tab":
			m.promoPick = (m.promoPick + 3) % 4
		case "right", "l", "tab":
			m.promoPick = (m.promoPick + 1) % 4
		case "enter", "space":
			return m.promote()
		case "esc":
			m.letGo()
		}
		return nil
	case askResign:
		switch {
		case name == "y" || name == "enter":
			m.dialog = noDialog
			return m.do(match.Do(match.OpResign))
		case name == "a" && m.canAbort():
			m.dialog = noDialog
			return m.do(match.Do(match.OpAbort))
		case m.canType() && len(name) == 1 && strings.Contains("abcdefgh12345678x", name):
			// The R was a rook.
			m.dialog = noDialog
			m.typed, m.typedAt = "R"+name, m.now
		case name == "n" || name == "esc" || name == "q":
			m.dialog = noDialog
		}
		return nil
	}
	switch name {
	case "y", "enter":
		return tea.Quit
	case "w":
		if m.entrant() {
			return m.do(match.Do(match.OpLobbyWithdraw))
		}
	case "n", "esc", "q":
		m.dialog, m.quit = noDialog, false
	}
	return nil
}

// canAbort says that the game can end without a result: one side has not moved yet.
func (m *Model) canAbort() bool {
	return m.snap != nil && !m.snap.Tournament && len(m.snap.Moves) < 2
}

// canResign is also true in a continued game whose opponent never came back.
func (m *Model) canResign() bool {
	if _, ok := m.side(); !ok || m.ended != nil || m.snap.Phase == match.PhaseOver {
		return false
	}
	return !m.snap.Seats[0].Empty() && !m.snap.Seats[1].Empty()
}

const (
	// moveStarts are the letters that begin a typed move and are no key of their own. An n is
	// one: a rematch is for a game that is over. R opens its question first.
	moveStarts = "abegnrNBKQOo0"
	// keyStarts are keys that are also the first letter of a pawn move. They wait for the rest.
	keyStarts = "cdf"
	moveRunes = "abcdefghABCDEFGH12345678nrqkNRQKxX=+#-oO0"
)

// typing is a key while a move can be typed. It reports whether it took the key.
func (m *Model) typing(name string) (tea.Cmd, bool) {
	if m.typed == "" {
		h := m.beforeH
		m.beforeH = nil
		switch {
		case !m.canType() || len(name) != 1:
			return nil, false
		case strings.Contains(moveStarts, name) || strings.Contains(keyStarts, name):
			m.selected, m.typed, m.typedAt = chess.NoSquare, name, m.now
			return nil, true
		case h != nil && strings.Contains("12345678x", name):
			m.cursor = *h
			m.selected, m.typed, m.typedAt = chess.NoSquare, "h"+name, m.now
			return nil, true
		}
		return nil, false
	}
	if m.toastBad && name != "enter" {
		m.toast = "" // the move changes, and the word on the old one goes
	}
	switch {
	case name == "enter", name == m.typed && strings.Contains(keyStarts, name):
		if strings.Contains(keyStarts, m.typed) {
			return m.letterKey(), true
		}
		return m.playTyped(), true
	case name == "esc":
		m.typed = ""
	case name == "backspace":
		m.typed = m.typed[:len(m.typed)-1]
	case len(name) == 1 && strings.Contains(moveRunes, name):
		if len(m.typed) < 8 {
			m.typed += name
		}
	case len(name) == 1:
	default:
		m.typed = ""
		return nil, false
	}
	return nil, true
}

// letterKey is what the single letter that was typed does as a key.
func (m *Model) letterKey() tea.Cmd {
	name := m.typed
	m.typed = ""
	return m.actionKey(name)
}

// typedTimeout ends the wait for the rest of a move. A d does not get there by itself: a slow
// "d4" would accept a draw.
func (m *Model) typedTimeout() tea.Cmd {
	if (m.typed == "f" || m.typed == "c") && m.now.Sub(m.typedAt) >= typeWait {
		return m.letterKey()
	}
	return nil
}

func (m *Model) playTyped() tea.Cmd {
	if !m.myTurn() {
		m.say(true, "it is not your turn")
		return nil
	}
	mv, err := m.game.Position().ParseSAN(m.typed)
	switch {
	case err == nil:
		return m.play(mv, false)
	case errors.Is(err, chess.ErrNeedsPromotion):
		// With the piece added, the move says where from and to.
		if mv, err := m.game.Position().ParseSAN(m.typed + "q"); err == nil {
			m.typed = ""
			m.askPromotion(mv)
			return nil
		}
		m.say(true, "add the piece: "+m.typed+"=Q")
	case errors.Is(err, chess.ErrAmbiguousMove):
		m.say(true, "two pieces can do "+m.typed+"; add the file or the rank, like Nbd2")
	case errors.Is(err, chess.ErrIllegalMove):
		why := m.typed + " is not a legal move here"
		if m.game.Position().InCheck() {
			why = m.typed + " is not legal: your king is in check"
		}
		m.say(true, why)
	default:
		m.say(true, m.typed+" is not a move; type one like e4, Nf3 or O-O")
	}
	return nil
}

func (m *Model) gameKey(name string) tea.Cmd {
	if cmd, took := m.typing(name); took {
		return cmd
	}
	switch name {
	case "up", "k":
		m.moveCursor(0, 1)
	case "down", "j":
		m.moveCursor(0, -1)
	case "left":
		m.moveCursor(-1, 0)
	case "h":
		at := m.cursor
		m.moveCursor(-1, 0)
		m.beforeH = &at
	case "right", "l":
		m.moveCursor(1, 0)
	case "enter", "space":
		if m.ply != live {
			m.stepTo(live)
			return nil
		}
		if !m.playing() {
			return nil
		}
		m.keyboard = true
		return m.pick(m.cursor, false)
	case "esc":
		switch _, player := m.side(); {
		case m.selected != chess.NoSquare:
			m.letGo()
		case m.ply != live:
			m.stepTo(live)
		case m.tourney() && (!player || m.snap.Phase == match.PhaseOver):
			return m.do(match.Do(match.OpLobbyBack))
		}
	default:
		return m.actionKey(name)
	}
	return nil
}

// actionKey is a key that is no part of moving a piece.
func (m *Model) actionKey(name string) tea.Cmd {
	_, player := m.side()
	over := m.snap.Phase == match.PhaseOver
	switch name {
	case "f":
		m.turned = !m.turned
	case "[":
		m.stepTo(max(m.shownPly()-1, 0)) // -1 is live
	case "]":
		m.stepTo(m.shownPly() + 1)
	case "\\":
		m.stepTo(live)
	case "c":
		text, err := PGN(m.snap)
		if err != nil {
			m.say(true, errText(err))
			return nil
		}
		m.say(false, "the game is on the clipboard as PGN")
		return copyText(text)
	case "y":
		if m.o.Join != "" && m.seatFree() {
			m.say(false, "copied: "+m.o.Join)
			return copyText(m.o.Join)
		}
		return m.answer(true)
	case "x":
		return m.answer(false)
	case "d", "u", "R", "n":
		if !player {
			m.say(true, "you watch this game")
			return nil
		}
		switch name {
		case "d":
			if ok, _ := m.game.CanClaimDraw(); ok && !over && m.offer() != match.OpAcceptDraw {
				return m.do(match.Do(match.OpClaimDraw))
			}
			return m.do(match.Do(match.OpOfferDraw))
		case "u":
			return m.do(match.Do(match.OpRequestTakeback))
		case "n":
			if over {
				return m.do(match.Do(match.OpOfferRematch))
			}
		case "R":
			if m.canResign() {
				m.letGo()
				m.dialog = askResign
			}
		}
	}
	return nil
}

func (m *Model) seatFree() bool {
	return m.snap != nil && (m.snap.Seats[0].Empty() || m.snap.Seats[1].Empty())
}

// offer is the command that accepts what the opponent asks for, "" when nothing is asked.
func (m *Model) offer() match.Op {
	c, ok := m.side()
	if !ok || m.snap == nil || m.ended != nil {
		return ""
	}
	them := c.Other().String()
	switch o := m.snap.Offers; them {
	case o.Draw:
		return match.OpAcceptDraw
	case o.Takeback:
		return match.OpAcceptTakeback
	case o.Rematch:
		return match.OpAcceptRematch
	}
	return ""
}

func (m *Model) answer(yes bool) tea.Cmd {
	op := m.offer()
	if op == "" {
		return nil
	}
	if !yes {
		op = map[match.Op]match.Op{
			match.OpAcceptDraw: match.OpDeclineDraw, match.OpAcceptTakeback: match.OpDeclineTakeback,
			match.OpAcceptRematch: match.OpDeclineRematch,
		}[op]
	}
	return m.do(match.Do(op))
}

func copyText(s string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(s), func() tea.Msg {
		clipboardTool(s)
		return nil
	})
}

// moveCursor moves the cursor as the board is seen.
func (m *Model) moveCursor(dx, dy int) {
	if !m.canType() {
		return
	}
	m.keyboard = true
	if m.cursor >= chess.NoSquare {
		m.cursor = chess.Sq(4, 3)
	}
	if m.flipped() {
		dx, dy = -dx, -dy
	}
	m.cursor = chess.Sq(min(max(m.cursor.File()+dx, 0), 7), min(max(m.cursor.Rank()+dy, 0), 7))
}

// stepTo shows the position after ply moves. One step glides like a move.
func (m *Model) stepTo(ply int) {
	n := m.game.Ply()
	from := m.shownPly()
	if ply == live {
		ply = n
	}
	ply = min(max(ply, 0), n)
	if ply == from {
		if ply == n {
			m.ply = live
		}
		return
	}
	m.letGo()
	now, moves := m.elapsed(), m.game.Moves()
	a, b := m.position().Board, m.game.PositionAt(ply).Board
	switch ply - from {
	case 1:
		m.anims = board.Then(m.anims, board.Animate(a, b, moves[from], m.animStart(), m.tempo()), now)
	case -1:
		m.anims = board.Then(nil, board.AnimateBack(a, b, moves[ply], m.animStart(), m.tempo()), now)
	default:
		m.anims = nil
	}
	if m.ply = ply; ply == n {
		m.ply = live
	}
}

// pick is enter or a click on a square: it picks a piece up, or drops the picked one.
func (m *Model) pick(sq chess.Square, dragged bool) tea.Cmd {
	c, _ := m.side()
	p := m.position().Board[sq]
	own := p != chess.NoPiece && p.Color() == c
	switch {
	case !m.myTurn():
		if own && m.pending == nil {
			m.say(true, "it is not your turn")
		}
	case sq == m.selected:
		m.letGo()
	case own:
		m.selected, m.selectedAt = sq, m.elapsed()
		if len(m.targets()) == 0 {
			m.selected = chess.NoSquare
			m.say(true, m.whyStuck(p))
		}
	case m.selected != chess.NoSquare:
		for _, mv := range m.targets() {
			if mv.To != sq {
				continue
			}
			if mv.Promo != chess.NoType {
				m.askPromotion(mv)
				return nil
			}
			return m.play(mv, dragged)
		}
		why := "that piece cannot go to " + sq.String()
		if m.game.Position().InCheck() {
			why = "that does not stop the check"
		}
		m.say(true, why)
	}
	return nil
}

// whyStuck says why the piece p of the user cannot move, and in a check also what helps.
func (m *Model) whyStuck(p chess.Piece) string {
	pos := m.game.Position()
	switch {
	case !pos.InCheck():
		return "that piece has no legal move"
	case p.Type() != chess.King:
		return "that piece cannot stop the check"
	}
	// Each legal move of another piece blocks the check or takes the attacker.
	block, take := false, false
	for _, mv := range pos.LegalMoves() {
		if pos.IsCapture(mv) {
			take = true
		} else {
			block = true
		}
	}
	what := "block or take the attacker"
	switch {
	case !take:
		what = "block the check"
	case !block:
		what = "take the attacker"
	}
	return "the king has no safe square: " + what
}

func (m *Model) askPromotion(mv chess.Move) {
	m.dialog, m.promoting, m.promoPick = askPromotion, mv, 0
}

// promotions are the pieces to pick from, the letters q, r, b and n.
var promotions = [4]chess.PieceType{chess.Queen, chess.Rook, chess.Bishop, chess.Knight}

func (m *Model) promote() tea.Cmd {
	mv := m.promoting
	mv.Promo = promotions[m.promoPick]
	m.dialog = noDialog
	if !m.myTurn() {
		return nil
	}
	return m.play(mv, false)
}

// play shows a legal move at once and sends it.
func (m *Model) play(mv chess.Move, dragged bool) tea.Cmd {
	if m.ended != nil {
		m.say(true, "the connection is closed")
		return nil
	}
	pos, now := m.game.Position(), m.elapsed()
	next := pos.Make(mv)
	anims := board.Animate(pos.Board, next.Board, mv, m.animStart(), m.tempo())
	if dragged && len(anims) > 0 {
		// The hand has carried the piece there already.
		glide := anims[0].End() - m.animStart()
		anims = board.Animate(pos.Board, next.Board, mv, now-glide, m.tempo())
	}
	m.anims = board.Then(m.anims, anims, now)
	m.letGo()
	m.pending = &mv
	m.cursor = mv.To
	m.toast = ""
	if next.InCheck() {
		m.checkAt = now
	}
	return m.do(match.Move(mv.UCI()))
}

// squareAt is the square under a cell of the screen.
func (m *Model) squareAt(x, y int) (chess.Square, bool) {
	p := planFor(m.w, m.h, m.style())
	if p.small || m.snap == nil {
		return chess.NoSquare, false
	}
	b := p.board
	return m.scene().Layout(b.W, b.H).SquareAt(x-b.X, y-b.Y)
}

func (m *Model) press(x, y int) tea.Cmd {
	switch m.dialog {
	case noDialog:
	case showHelp:
		m.dialog = noDialog
		return nil
	case askPromotion:
		if i := m.promotionAt(x, y); i >= 0 {
			m.promoPick = i
			return m.promote()
		}
		return nil
	default:
		return nil
	}
	if m.inLobby {
		return m.lobbyClick(x, y)
	}
	sq, ok := m.squareAt(x, y)
	if !ok || !m.canType() {
		return nil
	}
	m.keyboard, m.typed, m.beforeH = false, "", nil
	m.cursor = sq
	if m.myTurn() && sq == m.selected {
		m.drag, m.wasPicked = sq, true
		return nil
	}
	cmd := m.pick(sq, false)
	if m.selected == sq {
		m.drag, m.wasPicked = sq, false
	}
	return cmd
}

func (m *Model) motion(x, y int) {
	if m.drag == chess.NoSquare {
		return
	}
	if sq, ok := m.squareAt(x, y); ok {
		m.cursor = sq
	}
}

func (m *Model) release(x, y int) tea.Cmd {
	from := m.drag
	m.drag = chess.NoSquare
	if from == chess.NoSquare || m.selected != from || m.dialog != noDialog {
		return nil
	}
	sq, ok := m.squareAt(x, y)
	switch {
	case !ok:
	case sq == from:
		if m.wasPicked {
			m.letGo()
		}
	default:
		for _, mv := range m.targets() {
			if mv.To == sq {
				return m.pick(sq, true)
			}
		}
	}
	return nil
}
