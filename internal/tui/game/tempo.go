package game

import (
	"time"

	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/match"
)

// The tempo is how long the animations of the board take in this game. A fast game has short
// animations, and a low clock makes them shorter again. The tempo changes the picture only: a
// move, a clock and a key never wait for an animation.

// tempoMoves is the number of moves for which a game counts its increment, as the usual rule
// for the pace of a time control does.
const tempoMoves = 40

// paceTempos are the tempos by the time of one side for a game: the initial time and
// tempoMoves increments. A game with less time than under gets tempo. The presets of bullet,
// blitz and rapid fall into the first, second and third row.
var paceTempos = []struct {
	under time.Duration
	tempo board.Tempo
}{
	{3 * time.Minute, 0.45},
	{8 * time.Minute, 0.6},
	{25 * time.Minute, 0.8},
}

// clockTempos are the tempos by the time that is left on the clock.
var clockTempos = []struct {
	under time.Duration
	tempo board.Tempo
}{
	{urgentBelow, 0.25},
	{30 * time.Second, 0.45},
	{time.Minute, 0.6},
}

// paceTempo is the tempo of a time control. It reads the times and not the name of the mode,
// and thus a custom time gets the tempo of its pace.
func paceTempo(tc match.TimeControl) board.Tempo {
	if !tc.Timed() {
		return 1
	}
	side := tc.Initial + tempoMoves*tc.Increment
	for _, p := range paceTempos {
		if side < p.under {
			return p.tempo
		}
	}
	return 1
}

// tempo is the tempo of the game on the screen at this moment. A player gets the tempo of the
// clock of that player. A spectator gets the tempo of the lower clock.
func (m *Model) tempo() board.Tempo {
	s := m.snap
	if s == nil {
		return 1
	}
	t := paceTempo(s.TC)
	if !s.TC.Timed() || s.Phase != match.PhasePlaying {
		return t
	}
	left := min(s.Remaining(chess.White, m.now), s.Remaining(chess.Black, m.now))
	if c, ok := m.side(); ok {
		left = s.Remaining(c, m.now)
	}
	for _, c := range clockTempos {
		if left < c.under {
			return min(t, c.tempo)
		}
	}
	return t
}

// animStart is the start of an animation that begins with this update. The frame of this
// update is one frame into the animation and shows the piece on its way already. An animation
// that is shorter than one frame shows only its end.
func (m *Model) animStart() time.Duration { return m.elapsed() - m.pace.interval() }
