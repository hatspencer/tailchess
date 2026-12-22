package board

import (
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/kit/fx"
)

// Target is a square the selected piece may go to.
type Target struct {
	Square chess.Square
	// Capture draws corners around the piece that would be taken, not a dot.
	Capture bool
}

// Scene is all that a frame shows. Make one with NewScene: the zero value of a chess.Square is
// a1, so a literal Scene has a cursor there.
type Scene struct {
	Squares [64]chess.Piece
	// Flip puts Black at the bottom.
	Flip bool

	// Cursor, Selected, Check and Mate are chess.NoSquare when there is none. Check is the
	// king that is attacked, Mate the king that lost: it lies on its side.
	Cursor, Selected, Check, Mate chess.Square
	// Targets are the destinations of the selected piece. They pop in from SelectedAt on.
	Targets    []Target
	SelectedAt time.Duration
	// LastMove tints its two squares.
	LastMove *chess.Move
	// Won puts a gold square under the king of Winner. Leave it false for a draw.
	Won    bool
	Winner chess.Color

	Anims []Anim
	// Now is the clock of the scene, on which every animation has its start. Any origin does.
	Now time.Duration
	// Still draws the scene with every animation finished and nothing breathing.
	Still bool
	// Tempo scales the time in which the targets pop in.
	Tempo Tempo

	Theme       Theme
	Style       Style
	Blocks      Blocks
	Coordinates bool
}

// NewScene is a still board with nothing marked, coordinates on.
func NewScene(squares [64]chess.Piece) Scene {
	return Scene{
		Squares: squares,
		Cursor:  chess.NoSquare, Selected: chess.NoSquare, Check: chess.NoSquare, Mate: chess.NoSquare,
		Theme: Classic, Style: Auto, Blocks: Quadrant, Coordinates: true,
	}
}

const (
	cursorPeriod = 1800 * time.Millisecond
	checkPeriod  = 1100 * time.Millisecond
	popTime      = 80 * time.Millisecond
	// popStagger is how much later a target further from the piece appears.
	popStagger = 6 * time.Millisecond
	// breathSteps is how many shades a breathing square has. Between two of them the frame
	// does not change, so a board that only breathes costs a few rows a few times a second.
	breathSteps = 10
)

// Moving reports whether something in the scene is on its way to an end: draw at the full rate
// while it is.
func (s Scene) Moving() bool {
	if s.Still {
		return false
	}
	return Active(s.Anims, s.Now) ||
		len(s.Targets) > 0 && s.Now < s.SelectedAt+s.Tempo.of(popTime+7*popStagger)
}

// Breathing reports whether the scene never comes to rest, for a cursor or a check that
// pulses. Ten frames a second are enough for it.
func (s Scene) Breathing() bool {
	return !s.Still && (s.Cursor < chess.NoSquare || s.Check < chess.NoSquare)
}

func (s *Scene) breath(period time.Duration) float64 {
	if s.Still {
		return 0.6
	}
	return float64(int(fx.Breath(s.Now, period, 0)*breathSteps+0.5)) / breathSteps
}

// pop is how large the mark of a target is by now, 0 to 1.
func (s *Scene) pop(sq chess.Square) float64 {
	if s.Still {
		return 1
	}
	at := s.SelectedAt
	if s.Selected < chess.NoSquare {
		at += s.Tempo.of(time.Duration(distance(s.Selected, sq)) * popStagger)
	}
	return fx.EaseOut(span(s.Now, at, s.Tempo.of(popTime)))
}

// marks is what the highlights of one square add up to.
type marks struct {
	last            float64 // strength of the last-move tint
	selected, check bool
	mate, won       float64
	flash           float64
	cursor          bool
	target          float64 // size of the mark
	capture         bool
	// stands is set by the painter once the piece on the square is painted.
	stands bool
}

// stage is a scene worked out for one instant: what each square shows and which pieces stand
// on it. Both painters, pixels and characters, draw from it, so they cannot disagree.
type stage struct {
	marks  [64]marks
	pieces [64]chess.Piece // standing pieces, without the ones in the air
	topple float64         // how far the king on Mate has fallen
	moves  []flight
	morphs []morph
}

type flight struct {
	piece chess.Piece
	// x, y is the position in squares, a1 at 0, 0; lift how high the piece is held, 0 to 1.
	x, y, lift float64
}

type morph struct {
	from, to chess.Piece
	at       chess.Square
	t        float64
}

// set works the scene out. The stage is reused between frames.
func (st *stage) set(s *Scene) {
	st.marks = [64]marks{}
	st.pieces = s.Squares
	st.moves, st.morphs = st.moves[:0], st.morphs[:0]
	st.topple = 1

	arrive := 1.0
	if !s.Still {
		for _, a := range s.Anims {
			switch a := a.(type) {
			case MoveAnim:
				if s.Now >= a.End() || a.From >= chess.NoSquare || a.To >= chess.NoSquare {
					continue
				}
				st.pieces[a.To] = chess.NoPiece
				st.moves = append(st.moves, a.flight(s.Now))
				if s.LastMove != nil && a.To == s.LastMove.To {
					arrive = float64(int(span(s.Now, a.Start, a.Dur)*8)) / 8
				}
			case PromoteAnim:
				if s.Now >= a.End() || a.At >= chess.NoSquare {
					continue
				}
				st.pieces[a.At] = chess.NoPiece
				if s.Now >= a.Start {
					st.morphs = append(st.morphs, morph{a.From, a.To, a.At, span(s.Now, a.Start, a.Dur)})
				}
			case OverAnim:
				st.topple = topple(s.Now - a.Start)
			}
		}
		// After the moves: what is about to be captured still stands where a piece will land.
		for _, a := range s.Anims {
			if c, ok := a.(CaptureAnim); ok && c.At < chess.NoSquare {
				if s.Now < c.Start {
					st.pieces[c.At] = c.Piece
				} else {
					st.marks[c.At].flash = 0.7 * (1 - span(s.Now, c.Start, time.Duration(flashPart*float64(c.Dur))))
				}
			}
		}
	}

	var nowhere marks
	at := func(sq chess.Square) *marks {
		if sq >= chess.NoSquare {
			return &nowhere
		}
		return &st.marks[sq]
	}
	if s.LastMove != nil {
		at(s.LastMove.From).last = 1
		at(s.LastMove.To).last = arrive
	}
	at(s.Selected).selected = true
	at(s.Cursor).cursor = true
	at(s.Check).check = true
	at(s.Mate).mate = min(1, st.topple*1.5)
	if s.Won {
		for sq, p := range s.Squares {
			if p == chess.NewPiece(s.Winner, chess.King) {
				st.marks[sq].won = min(1, st.topple*1.5)
			}
		}
	}
	for _, t := range s.Targets {
		m := at(t.Square)
		m.target, m.capture = s.pop(t.Square), t.Capture
	}
}
