// Package game is the full screen of a game of chess: the board, the clocks, the moves and the
// chat. In a tournament it is also the lobby, with the standings and the pairings.
//
// It knows only a match.Conn. A game against the computer, a hosted game, a game on another
// machine and a tournament are thus the same to it. The host decides every move: the screen
// shows a move of its own at once, and puts it back when the host refuses it.
package game

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/chess"
	"tailchess/internal/config"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/tui"
	"tailchess/internal/match"
	"tailchess/internal/plain"
)

// Options are one run of the screen.
type Options struct {
	// Ctx closes the screen when it is done. Nil means context.Background().
	Ctx context.Context
	// Cfg gives board_theme, pieces and sound. Nil loads it.
	Cfg *config.Config
	// Conn is the game. Run closes it.
	Conn match.Conn
	// Title is a short text at the right of the header: where the game is.
	Title string
	// Join is the command that a friend types to join. It shows while a seat is empty or a
	// tournament gathers its players, and y copies it.
	Join string
	// Animations lets the screen move. A caller passes ui.SurfaceMotion().
	Animations bool
	// FPS is how many frames a second the pieces move with, at most 60. With 0, the size of the
	// screen and the time that a frame takes decide.
	FPS int
	// At is the moment that Frame draws, counted from the last move or from the end.
	At time.Duration
}

// End is how a run of the screen ended.
type End int

const (
	// Left is a game that is not over, or that never started.
	Left End = iota
	// Finished is a game that is over.
	Finished
	// Lost is a connection that ended before the game did. Outcome.Err says why.
	Lost
	// LeftTournament is a tournament, over or not.
	LeftTournament
)

// Outcome is why the screen closed.
type Outcome struct {
	End End
	// Notice is one plain line for the launcher, "" when there is nothing to say. Bad says that
	// it is an error.
	Notice string
	Bad    bool
	// Err is why the connection ended, also when the game was over by then.
	Err error
	// Quit says that the user pressed ctrl+c: the tool should end, not go back to a menu.
	Quit bool
	// Snap is the last game that was on the screen, and Lobby the last lobby. Each can be nil.
	Snap  *match.Snapshot
	Lobby *match.LobbySnapshot
}

// Run shows the game until the user leaves, and then closes the connection. A done context or
// a signal gives an error that prompt.Cancelled knows, with the outcome so far.
func Run(o Options) (Outcome, error) {
	s := tui.Default()
	s.Ctx = o.Ctx
	return run(o, s)
}

func run(o Options, s tui.Session) (Outcome, error) {
	if o.Conn == nil {
		return Outcome{}, errors.New("no game to show")
	}
	m := New(o)
	// The close also ends the command that waits for the next update.
	defer o.Conn.Close()
	final, err := s.Run(m)
	if fm, ok := final.(*Model); ok {
		m = fm
	}
	if errors.Is(err, tea.ErrInterrupted) {
		err = prompt.ErrInterrupted
	}
	return m.Outcome(), err
}

// Outcome is what Run returns, as it is now.
func (m *Model) Outcome() Outcome {
	o := Outcome{Err: m.ended, Quit: m.quit, Snap: m.last, Lobby: m.lobby}
	over := m.last != nil && m.last.Phase == match.PhaseOver
	switch {
	case m.tourney() || m.last != nil && m.last.Tournament:
		o.End = LeftTournament
		o.Notice = m.tournamentNotice()
		if m.ended != nil && (m.lobby == nil || m.lobby.Phase != match.LobbyOver) {
			o.End, o.Bad, o.Notice = Lost, true, "the connection to the tournament ended: "+errText(m.ended)
		}
	case over:
		o.End, o.Notice = Finished, resultNotice(m.last, m.you)
	case m.ended != nil:
		o.End, o.Bad, o.Notice = Lost, true, "the connection to the game ended: "+errText(m.ended)
	case m.last == nil:
	case m.last.Seats[0].Empty() || m.last.Seats[1].Empty():
		o.Notice = "you left before an opponent came"
	default:
		o.Notice = "you left the game of " + m.last.Seats[0].Name + " and " + m.last.Seats[1].Name
		if c, ok := m.you.Side(); ok {
			o.Notice = "you left the game against " + m.last.Seats[c.Other()].Name + "; it is not over"
		}
	}
	o.Notice = plain.Line(o.Notice)
	return o
}

func (m *Model) tournamentNotice() string {
	l := m.lobby
	switch {
	case l == nil:
		return "you left the tournament"
	case l.Phase == match.LobbyOver && l.Winner == "":
		return "the tournament is over"
	case l.Phase == match.LobbyOver && l.Winner == m.you.Name:
		return "you won the tournament"
	case l.Phase == match.LobbyOver:
		return l.Winner + " won the tournament"
	case m.withdrawn:
		return "you withdrew from the tournament"
	case l.Round == 0:
		return "you left the tournament before it started"
	}
	return fmt.Sprintf("you left the tournament in round %d", l.Round)
}

// resultNotice is the end of a game, as the user sees it.
func resultNotice(s *match.Snapshot, you match.You) string {
	c, playing := you.Side()
	w, won := s.Result.Winner()
	text := s.Outcome
	if playing {
		by, them := "by "+s.Reason.String(), s.Seats[c.Other()].Name
		if s.Reason == chess.Timeout {
			by = "on time"
		}
		switch {
		case won && w == c:
			text = "you won against " + them + " " + by
		case won:
			text = "you lost to " + them + " " + by
		case s.Result == chess.Draw && s.Reason != chess.Timeout:
			text = "you drew with " + them + " " + by
		}
	}
	if s.GameNo > 1 {
		if score := s.ScoreLine(); score != "" {
			text += " · " + score
		}
	}
	return text
}

// PGN is the game of a snapshot as PGN text.
func PGN(s *match.Snapshot) (string, error) {
	g, err := s.Game()
	if err != nil {
		return "", err
	}
	tags := chess.Tags{
		{Name: "Event", Value: "tailchess, " + s.TC.String()},
		{Name: "Round", Value: fmt.Sprint(s.GameNo)},
		{Name: "White", Value: s.Seats[chess.White].Name},
		{Name: "Black", Value: s.Seats[chess.Black].Name},
		{Name: "Result", Value: s.Result.String()},
	}
	if s.Tournament {
		tags.Set("Round", "?")
	}
	if !s.StartedAt.IsZero() {
		tags.Set("Date", s.StartedAt.Format("2006.01.02"))
	}
	control := "-"
	if s.TC.Timed() {
		control = fmt.Sprintf("%d+%d", int(s.TC.Initial.Seconds()), int(s.TC.Increment.Seconds()))
	}
	tags.Set("TimeControl", control)
	if s.Phase == match.PhaseOver && s.Reason != chess.NoReason {
		tags.Set("Termination", s.Reason.String())
	}
	return g.PGN(tags), nil
}

// errText is an error as one plain line.
func errText(err error) string {
	return strings.TrimRight(plain.Line(err.Error()), ".")
}
