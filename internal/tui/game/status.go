package game

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/chess"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
)

// tone is how loud the headline of the state is.
type tone int

const (
	quiet  tone = iota // a turn, a wait, an old position
	mine               // the user is to move
	danger             // a check, and a game that the user lost
	won
	ended // for a spectator, and for a draw
	broken
)

// phrase is the line below the headline: a part that stands out and a part that explains.
type phrase struct{ strong, more string }

func (p phrase) text() string { return p.strong + p.more }

// standing is the state of the game in words. The panel shows it as a banner and a line, and a
// screen without a panel shows it in the status line.
type standing struct {
	head string // names the colours, so it says the same to each player and to a spectator
	long string // head with more in it, for a panel that has the room
	// says is the second line, the longest form first. The last one can be cut.
	says []phrase
	tone tone
	at   time.Duration // when it became true, for a headline that flashes, or never
	over bool
}

// standing works out the state of what is on the board.
func (m *Model) standing() standing {
	s, pos := m.snap, m.position()
	turn := pos.Turn
	color := strings.ToUpper(turn.String())
	was := phrase{more: turn.String() + " was to move"}
	if pos.InCheck() {
		was = phrase{more: turn.String() + " was in check"}
	}
	switch {
	case m.ply != live:
		return standing{head: "PAST POSITION", says: []phrase{was}, at: never}
	case s.Phase == match.PhaseOver:
		return m.verdict(s.Result, s.Reason, s.Outcome, m.overAt)
	case m.ended != nil:
		return standing{head: "DISCONNECTED", says: []phrase{was}, tone: broken, at: never}
	case s.Phase == match.PhaseWaiting:
		st := standing{head: "WAITING", says: []phrase{{more: "for both players to be here"}, {more: "for both players"}}, at: never}
		switch {
		case s.Tournament:
			st.says = []phrase{{more: "the round starts in a moment"}, {more: "the round starts"}}
		case m.seatFree():
			st.says = []phrase{{more: "for an opponent"}}
		}
		return st
	}

	moves := len(pos.LegalMoves())
	if moves == 0 {
		// A move of ours that the host has not confirmed. The board has decided already.
		if pos.InCheck() {
			return m.verdict(chess.Win(turn.Other()), chess.Checkmate, s.Seats[turn.Other()].Name+" wins by checkmate", m.checkAt)
		}
		return m.verdict(chess.Draw, chess.Stalemate, "draw by stalemate", never)
	}
	c, player := m.side()
	name := s.Seats[turn].Name
	st := standing{head: color + " TO MOVE", says: []phrase{{more: name + " is to move"}}, at: never}
	yours := player && turn == c
	if yours {
		st.tone, st.says = mine, []phrase{{strong: "your move"}}
	}
	if pos.InCheck() {
		// The number says that there is a way out: a check is not a mate.
		legal, short := fmt.Sprintf("%d legal moves", moves), fmt.Sprintf("%d moves", moves)
		if moves == 1 {
			legal, short = "1 legal move", "1 move"
		}
		st.head, st.tone, st.at = color+" IS IN CHECK", danger, m.checkAt
		if yours {
			st.says = []phrase{{"your move", " · " + legal}, {strong: "you have " + short}}
		} else {
			st.says = []phrase{{more: name + " is to move · " + legal}, {more: name + " has " + short}, {more: legal}}
		}
	}
	return st
}

// verdict is the standing of a game that has ended. Text is the ending in words.
func (m *Model) verdict(r chess.Result, why chess.Reason, text string, at time.Duration) standing {
	st := standing{head: "GAME OVER", says: []phrase{{strong: text}}, tone: ended, at: at, over: true}
	w, decided := r.Winner()
	switch {
	case why == chess.Checkmate && decided:
		st.head = "CHECKMATE"
		st.long = "CHECKMATE · " + strings.ToUpper(w.String()) + " WINS"
		st.says = append(st.says, phrase{strong: m.snap.Seats[w].Name + " wins"})
	case why == chess.Stalemate:
		st.head, st.long = "STALEMATE", "STALEMATE · DRAW"
		st.says = []phrase{{text, " · " + m.position().Turn.String() + " has no legal move"}, {strong: text}}
	case decided:
		st.head = strings.ToUpper(w.String()) + " WINS"
	case r == chess.Draw:
		st.head = "DRAW"
	case why == chess.Abandoned:
		st.head = "GAME ABORTED"
	case text == "":
		st.head, st.says = "UNFINISHED GAME", []phrase{{more: "no result"}}
	}
	if c, player := m.side(); player && decided {
		if st.tone = danger; w == c {
			st.tone = won
		}
	}
	return st
}

// banner is the style of the headline as a block. Without colours it is plain text: the capitals
// make it the headline.
func (m *Model) banner(st standing) styler {
	on := ui.ColorEnabled()
	switch st.tone {
	case mine:
		return ui.StyleBadge
	case danger:
		return m.beat(st, ui.StyleFail, ui.StyleFail.Reverse(on))
	case won:
		return m.beat(st, ui.StylePass, ui.StylePass.Reverse(on))
	case ended:
		return m.beat(st, ui.StyleBold, ui.StyleBold.Reverse(on))
	case broken:
		return ui.StyleWarn.Reverse(on)
	}
	return ui.StyleSurfaceBold
}

// beat flashes a new headline between off and on, and leaves it on.
func (m *Model) beat(st standing, off, on styler) styler {
	if !m.o.Animations {
		return on
	}
	return m.flash(off, on, st.at)
}

// inset is the space before the text of a block. A headline without colours has no block.
func inset() string {
	if ui.ColorEnabled() {
		return " "
	}
	return ""
}

// statusRows is the state of the game as the panel shows it, in two rows. An ending that is
// longer than one row goes on in a third one when spare is true.
func (m *Model) statusRows(w int, spare bool) []string {
	st, pad := m.standing(), inset()
	room := w - 2*len(pad)
	head := st.head
	if st.long != "" && ansi.StringWidth(st.long) <= room {
		head = st.long
	}
	out := []string{m.banner(st).Render(fit(pad+head, w))}
	p, whole := st.phrase(room)
	if whole || !spare {
		return append(out, fit(pad+cut(p.render(), room), w))
	}
	for i, l := range ui.WrapWords(p.text(), room) {
		if i == 2 {
			break
		}
		out = append(out, fit(pad+ui.StyleBold.Render(l), w))
	}
	return out
}

// phrase is the longest form of the second line that w cells have room for. Whole is false when
// also the shortest one is too long.
func (st standing) phrase(w int) (p phrase, whole bool) {
	for _, p = range st.says {
		if ansi.StringWidth(p.text()) <= w {
			return p, true
		}
	}
	return p, false
}

func (p phrase) render() string {
	out := ""
	if p.strong != "" {
		out = ui.StyleBold.Render(p.strong)
	}
	if p.more != "" {
		out += ui.StyleDim.Render(p.more)
	}
	return out
}

// headline is the state of the game at the start of a line of w cells, and the space after it.
func (m *Model) headline(st standing, w int) (head, gap string) {
	head = st.head
	if ansi.StringWidth(head) > w {
		head = strings.Replace(head, " IS IN ", " IN ", 1)
	}
	if !ui.ColorEnabled() {
		return head, " · "
	}
	if ansi.StringWidth(head)+2 <= w {
		head = " " + head + " "
	}
	return m.banner(st).Render(head), "  "
}

// told says that the panel of p shows the whole second line of the state.
func (m *Model) told(p plan) bool {
	if p.panel.W == 0 {
		return false
	}
	room := p.panel.W - 2*len(inset())
	last, whole := m.standing().phrase(room)
	return whole || columnFor(p.panel.H).airy && len(ui.WrapWords(last.text(), room)) <= 2
}
