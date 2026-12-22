package chess

import (
	"fmt"
	"slices"
)

// Result is who won. Its text form, also in JSON, is the PGN one.
type Result uint8

const (
	InProgress Result = iota
	WhiteWins
	BlackWins
	Draw
)

var resultNames = [...]string{"*", "1-0", "0-1", "1/2-1/2"}

// String is "1-0", "0-1", "1/2-1/2", or "*" for a game in progress.
func (r Result) String() string {
	if int(r) >= len(resultNames) {
		return "*"
	}
	return resultNames[r]
}

// ParseResult reads the PGN form of a result.
func ParseResult(s string) (Result, bool) {
	i := slices.Index(resultNames[:], s)
	return Result(max(i, 0)), i >= 0
}

// MarshalText implements encoding.TextMarshaler.
func (r Result) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (r *Result) UnmarshalText(b []byte) error {
	v, ok := ParseResult(string(b))
	if !ok {
		return fmt.Errorf("unknown result %s", quote(string(b)))
	}
	*r = v
	return nil
}

// Win is the result of a win for c.
func Win(c Color) Result {
	if c == White {
		return WhiteWins
	}
	return BlackWins
}

// Winner is the side that won; ok is false for a draw and a game in progress.
func (r Result) Winner() (c Color, ok bool) {
	return Color(b2u(r == BlackWins)), r == WhiteWins || r == BlackWins
}

func b2u(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

// Reason is how a game ended. This package finds the endings of the board; the last four
// belong to the players and the clock, and are named here so one type covers every ending.
type Reason uint8

const (
	NoReason Reason = iota
	Checkmate
	Stalemate
	InsufficientMaterial
	FivefoldRepetition
	SeventyFiveMoves
	ThreefoldRepetition // claimed
	FiftyMoves          // claimed
	Resignation
	Timeout
	Agreement
	Abandoned
)

var reasonNames = [...]string{"", "checkmate", "stalemate", "insufficient material",
	"fivefold repetition", "75-move rule", "threefold repetition", "50-move rule",
	"resignation", "timeout", "agreement", "abandoned"}

// String is the reason in words, "checkmate", and "" for NoReason. It is the JSON form too.
func (r Reason) String() string {
	if int(r) >= len(reasonNames) {
		return ""
	}
	return reasonNames[r]
}

// MarshalText implements encoding.TextMarshaler.
func (r Reason) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (r *Reason) UnmarshalText(b []byte) error {
	i := slices.Index(reasonNames[:], string(b))
	if i < 0 {
		return fmt.Errorf("unknown reason %s", quote(string(b)))
	}
	*r = Reason(i)
	return nil
}

// Game is a start position and the moves played from it. It is not safe for concurrent use
// while it changes; any number of readers is fine.
type Game struct {
	positions []Position // positions[0] is the start, positions[i+1] follows moves[i]
	moves     []Move
	sans      []string
}

// NewGame is a game from the standard starting position.
func NewGame() *Game { return newGameAt(Start()) }

// NewGameFEN is a game from another position.
func NewGameFEN(fen string) (*Game, error) {
	p, err := ParseFEN(fen)
	if err != nil {
		return nil, err
	}
	return newGameAt(p), nil
}

func newGameAt(p Position) *Game { return &Game{positions: []Position{p}} }

// Clone is an independent copy.
func (g *Game) Clone() *Game {
	return &Game{slices.Clone(g.positions), slices.Clone(g.moves), slices.Clone(g.sans)}
}

// Push plays m. It refuses an illegal move (ErrIllegalMove) and any move after the game ended
// on the board (ErrGameOver).
func (g *Game) Push(m Move) error {
	if r, _ := g.Outcome(); r != InProgress {
		return ErrGameOver
	}
	return g.push(m)
}

// push plays on after an automatic draw, for old game records in which the players did.
func (g *Game) push(m Move) error {
	p := g.Position()
	if !p.IsLegal(m) {
		return fmt.Errorf("%s: %w", m.UCI(), ErrIllegalMove)
	}
	g.sans = append(g.sans, p.SAN(m))
	g.moves = append(g.moves, m)
	g.positions = append(g.positions, p.Make(m))
	return nil
}

// PushSAN plays a move as a person types it, see Position.ParseSAN.
func (g *Game) PushSAN(s string) error {
	m, err := g.Position().ParseSAN(s)
	if err != nil {
		return err
	}
	return g.Push(m)
}

// Pop takes the last move back. It reports false when there is none.
func (g *Game) Pop() bool {
	n := len(g.moves)
	if n == 0 {
		return false
	}
	g.moves, g.sans, g.positions = g.moves[:n-1], g.sans[:n-1], g.positions[:n]
	return true
}

// Position is the current position.
func (g *Game) Position() Position { return g.positions[len(g.positions)-1] }

// PositionAt is the position after ply moves, from 0, the start, to Ply(). A ply outside
// that range is moved to its nearest end.
func (g *Game) PositionAt(ply int) Position {
	return g.positions[min(max(ply, 0), len(g.moves))]
}

// Ply is how many moves have been played, counting each side's.
func (g *Game) Ply() int { return len(g.moves) }

// Moves is a copy of the moves played.
func (g *Game) Moves() []Move { return slices.Clone(g.moves) }

// SANs is the moves played, in SAN.
func (g *Game) SANs() []string { return slices.Clone(g.sans) }

// LastMove is the move just played; ok is false at the start.
func (g *Game) LastMove() (m Move, ok bool) {
	if len(g.moves) == 0 {
		return Move{}, false
	}
	return g.moves[len(g.moves)-1], true
}

// Repetitions is how often the current position has occurred, this time included.
func (g *Game) Repetitions() int {
	last := len(g.positions) - 1
	p := &g.positions[last]
	hash, n := p.Hash(), 1
	// The same side is to move every second ply, and nothing before the last capture or pawn
	// move can come again.
	for i := last - 2; i >= 0 && i >= last-p.Halfmove; i -= 2 {
		if q := &g.positions[i]; q.Hash() == hash && q.Board == p.Board {
			n++
		}
	}
	return n
}

// Outcome is how the game ended on the board, or InProgress. Draws that a player must claim
// are not here (CanClaimDraw), nor is what players and clock decide.
func (g *Game) Outcome() (Result, Reason) {
	p := g.Position()
	if !p.HasLegalMoves() {
		if p.InCheck() {
			return Win(p.Turn.Other()), Checkmate
		}
		return Draw, Stalemate
	}
	switch {
	case p.DeadPosition():
		return Draw, InsufficientMaterial
	case g.Repetitions() >= 5:
		return Draw, FivefoldRepetition
	case p.Halfmove >= 150:
		return Draw, SeventyFiveMoves
	}
	return InProgress, NoReason
}

// CanClaimDraw reports whether a player may claim a draw now, and by which rule:
// ThreefoldRepetition or FiftyMoves.
func (g *Game) CanClaimDraw() (bool, Reason) {
	if r, _ := g.Outcome(); r != InProgress {
		return false, NoReason
	}
	if g.Repetitions() >= 3 {
		return true, ThreefoldRepetition
	}
	if g.Position().Halfmove >= 100 {
		return true, FiftyMoves
	}
	return false, NoReason
}

// InsufficientMaterial reports whether c can no longer mate, see Position.InsufficientMaterial.
func (g *Game) InsufficientMaterial(c Color) bool { return g.Position().InsufficientMaterial(c) }

// Captured is the pieces that the side by has captured, in the order it took them.
func (g *Game) Captured(by Color) []PieceType {
	var out []PieceType
	for i, m := range g.moves {
		p := &g.positions[i]
		if p.Turn != by {
			continue
		}
		if s := p.CapturedSquare(m); s != NoSquare {
			out = append(out, p.Board[s].Type())
		}
	}
	return out
}
