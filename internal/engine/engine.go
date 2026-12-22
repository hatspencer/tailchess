// Package engine is the computer opponent: an alpha-beta search over internal/chess with a
// hand-written evaluation, in eight levels. The lower levels look less far ahead and choose
// more loosely among the moves they like; none of them ever plays an illegal move.
package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"tailchess/internal/chess"
)

// The levels a player can choose from, weakest to strongest.
const (
	MinLevel = 1
	MaxLevel = 8
)

// Options is how to look for one move. Level is moved to its nearest valid value.
type Options struct {
	Level int
	// Seed makes the choice among near-equal moves repeatable; 0 takes it from the time.
	Seed uint64
	// MaxTime replaces the time the level takes at most; 0 keeps the level's own.
	MaxTime time.Duration
	// MaxNodes ends the search after about so many positions; 0 means no such limit. With it
	// and no MaxTime the clock is not looked at, so the same seed gives the same move on
	// every machine.
	MaxNodes int
}

// Info is what the search found out about the move it returns.
type Info struct {
	Depth int          // full plies searched, 0 for a move from the opening table
	Score int          // centipawns for the side to move; see MateIn for a forced mate
	Nodes int          // positions visited
	PV    []chess.Move // the expected line, the returned move first
	Time  time.Duration
}

// MateIn is the number of moves to the mate that Score announces, negative when the side to
// move gets mated; ok is false for an ordinary score.
func (i Info) MateIn() (moves int, ok bool) {
	switch {
	case i.Score > mateBound:
		return (mateScore - i.Score + 1) / 2, true
	case i.Score < -mateBound:
		return -(mateScore + i.Score + 1) / 2, true
	}
	return 0, false
}

// ErrNoMove is returned when the side to move has no legal move: the game is over.
var ErrNoMove = errors.New("no legal move")

type level struct {
	name  string
	depth int
	time  time.Duration
	// margin is how many centipawns below the best a move may be and still get played.
	margin int
	// Now and then, with this chance, the margin is a much wider one: an oversight.
	slip       float64
	slipMargin int
	book       bool
}

var levels = [MaxLevel + 1]level{
	1: {"beginner", 1, 150 * time.Millisecond, 120, 0.30, 400, false},
	2: {"novice", 2, 200 * time.Millisecond, 80, 0.18, 300, true},
	3: {"casual player", 3, 300 * time.Millisecond, 50, 0.08, 200, true},
	4: {"regular player", 4, 500 * time.Millisecond, 35, 0.03, 120, true},
	5: {"keen player", 5, 700 * time.Millisecond, 22, 0, 0, true},
	6: {"club player", 7, time.Second, 12, 0, 0, true},
	7: {"good club player", 10, 1500 * time.Millisecond, 5, 0, 0, true},
	8: {"strong club player", maxPly / 2, 2 * time.Second, 0, 0, 0, true},
}

func clampLevel(n int) int { return min(max(n, MinLevel), MaxLevel) }

// LevelName is the level as a menu shows it: "1 · beginner".
func LevelName(n int) string {
	n = clampLevel(n)
	return fmt.Sprintf("%d · %s", n, levels[n].name)
}

// In the first plies of a normal game even the top level varies among moves that are as good
// as equal, or every game against it would be the same.
const (
	varietyPlies  = 8
	varietyMargin = 8
)

var engines = sync.Pool{New: func() any { return New() }}

// Best finds a move for the side to move in g, which it does not change. When ctx ends it
// returns the best move so far; it fails only when there is no legal move, or ctx ended
// before any move was judged. It never sleeps: a pause that looks human is the caller's.
func Best(ctx context.Context, g *chess.Game, o Options) (chess.Move, Info, error) {
	e := engines.Get().(*Engine)
	defer engines.Put(e)
	return e.Best(ctx, g, o)
}

// BestWithout is Best as if the move skip was not legal: what else the side to move has. It
// does not use the opening table. It returns ErrNoMove when skip is the only legal move.
func BestWithout(ctx context.Context, g *chess.Game, skip chess.Move, o Options) (chess.Move, Info, error) {
	e := engines.Get().(*Engine)
	defer engines.Put(e)
	return e.best(ctx, g, &skip, o)
}

type rootMove struct {
	move  chess.Move
	score int // -infinity when the search only showed that the move is outside the margin
	pv    []chess.Move
}

// Best is the package's Best on this engine's memory. One call at a time.
func (e *Engine) Best(ctx context.Context, g *chess.Game, o Options) (chess.Move, Info, error) {
	return e.best(ctx, g, nil, o)
}

// best is Best, without the move skip unless that is nil.
func (e *Engine) best(ctx context.Context, g *chess.Game, skip *chess.Move, o Options) (chess.Move, Info, error) {
	start := time.Now()
	n := clampLevel(o.Level)
	lv := levels[n]
	pos := g.Position()
	legal := pos.LegalMoves()
	if skip != nil {
		legal = slices.DeleteFunc(legal, func(m chess.Move) bool { return m == *skip })
	}
	if len(legal) == 0 {
		return chess.Move{}, Info{}, ErrNoMove
	}
	if err := ctx.Err(); err != nil {
		return chess.Move{}, Info{}, err
	}
	if o.Seed == 0 {
		o.Seed = uint64(start.UnixNano())
	}
	// The position is part of the seed, or a fixed seed would make every move of a game draw
	// the same lot.
	rng := rand.New(rand.NewPCG(o.Seed, pos.Hash()))

	if lv.book && skip == nil {
		if m, ok := bookMove(&pos, rng); ok {
			return m, Info{PV: []chess.Move{m}, Time: time.Since(start)}, nil
		}
	}

	margin := lv.margin
	if g.Ply() < varietyPlies && g.PositionAt(0) == chess.Start() {
		margin = max(margin, varietyMargin)
	}
	if rng.Float64() < lv.slip {
		margin = lv.slipMargin
	}
	depth := lv.depth
	if len(legal) == 1 {
		depth = min(depth, 4) // nothing to choose; only the score is of interest
	}

	limit := o.MaxTime
	if limit <= 0 && o.MaxNodes <= 0 {
		limit = lv.time
	}
	e.prepare(ctx, g, start, limit, o.MaxNodes)
	moves := make([]rootMove, len(legal))
	e.order(0, legal, 0)
	for i := range moves {
		moves[i] = rootMove{move: e.pick(0, legal, i), score: -infinity}
	}

	done := 0
	for d := 1; d <= depth; d++ {
		searched := e.searchRoot(moves, d, margin)
		if searched < len(moves) {
			// An unfinished round still counts when only the best move matters: it began with
			// the best of the round before, so whatever beat that is better.
			if d == 1 {
				if searched == 0 {
					if err := ctx.Err(); err != nil {
						return chess.Move{}, Info{}, err
					}
				}
				moves = moves[:max(searched, 1)]
				if searched == 0 { // no time at all: the likeliest move, by its captures
					moves[0].score = evaluate(&pos)
					moves[0].pv = []chess.Move{moves[0].move}
				}
			} else if margin > 0 || searched == 0 {
				break
			}
			sortRoot(moves[:max(searched, 1)])
			e.accept(moves)
			break
		}
		sortRoot(moves)
		e.accept(moves)
		done = d
		best := moves[0].score
		if best > mateBound && mateScore-best <= d || best < -mateBound && mateScore+best <= d {
			break // a mate this short cannot be improved on
		}
		// The next round takes longer than all before it, so it would not finish.
		if limit > 0 && time.Since(start) > limit*6/10 {
			break
		}
	}

	chosen := choose(e.accepted, margin, rng)
	return chosen.move, Info{Depth: done, Score: chosen.score, Nodes: e.nodes,
		PV: chosen.pv, Time: time.Since(start)}, nil
}

// accept keeps the result of a round that counts, as the next one may be cut off.
func (e *Engine) accept(moves []rootMove) { e.accepted = append(e.accepted[:0], moves...) }

func sortRoot(moves []rootMove) {
	slices.SortStableFunc(moves, func(a, b rootMove) int { return cmp.Compare(b.score, a.score) })
}

// choose picks among the moves within margin of the first, which is the best. The closer to
// the best, the likelier.
func choose(moves []rootMove, margin int, rng *rand.Rand) rootMove {
	best := moves[0]
	if margin == 0 || best.score > mateBound || best.score < -mateBound {
		return best
	}
	pick, top := best, -1.0
	for _, m := range moves {
		if m.score <= best.score-margin {
			break
		}
		if v := float64(m.score-best.score+margin) * rng.Float64(); v > top {
			pick, top = m, v
		}
	}
	return pick
}

// searchRoot scores the moves to a depth and reports how many it got through before a limit
// was reached. Scores within margin of the best are exact.
func (e *Engine) searchRoot(moves []rootMove, depth, margin int) int {
	e.rootDepth = depth
	best := -infinity
	for i := range moves {
		m := &moves[i]
		e.play(0, m.move)
		alpha := max(best-margin, -infinity)
		score := alpha + 1
		if i > 0 {
			score = -e.search(-alpha-1, -alpha, depth-1, 1, true)
		}
		if score > alpha && !e.stopped {
			score = -e.search(-infinity, -alpha, depth-1, 1, true)
		}
		if e.stopped {
			return i
		}
		if score <= alpha {
			m.score = -infinity
			continue
		}
		m.score = score
		best = max(best, score)
		m.pv = append([]chess.Move{m.move}, e.pv[1][1:e.pvLen[1]]...)
	}
	return len(moves)
}
