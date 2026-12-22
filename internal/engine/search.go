package engine

import (
	"context"
	"math"
	"time"

	"tailchess/internal/chess"
)

const (
	maxPly    = 96
	infinity  = 32500
	mateScore = 32000 // minus the plies to the mate
	mateBound = mateScore - 1000
	ttBits    = 20
	pollMask  = 1023 // nodes between two looks at the limits
)

const (
	boundUpper = 1 + iota // the true score is this or less
	boundLower
	boundExact
)

// ttEntry is one remembered position, 16 bytes.
type ttEntry struct {
	key   uint64
	move  uint16
	score int16
	gen   uint16 // entries of an earlier call count as empty
	depth int8
	bound uint8
}

// Engine is the memory of a search, about 17 MB, worth keeping between moves. It carries no
// knowledge from one call to the next, so the same call always gives the same answer. It is
// not safe for concurrent use.
type Engine struct {
	tt  []ttEntry
	gen uint16

	// Per ply, 0 being the position asked about.
	pos     [maxPly + 1]chess.Position
	inCheck [maxPly + 1]bool
	run     [maxPly + 1]int // plies played without a null move before this one
	moves   [maxPly + 1][256]chess.Move
	scores  [maxPly + 1][256]int32
	quiets  [maxPly + 1][64]chess.Move
	killers [maxPly + 1][2]chess.Move
	pv      [maxPly + 1][maxPly + 1]chess.Move
	pvLen   [maxPly + 1]int

	keys    []uint64 // hashes of the game so far that can still repeat, then of the path
	base    int      // the index in keys of ply 0
	history [16][64]int32

	accepted  []rootMove
	rootDepth int
	nodes     int
	maxNodes  int
	start     time.Time
	limit     time.Duration
	ctx       context.Context
	stopped   bool
}

// New is an engine with its memory allocated.
func New() *Engine { return &Engine{tt: make([]ttEntry, 1<<ttBits)} }

func (e *Engine) prepare(ctx context.Context, g *chess.Game, start time.Time, limit time.Duration, maxNodes int) {
	e.gen++
	if e.gen == 0 {
		clear(e.tt)
		e.gen = 1
	}
	e.ctx, e.start, e.limit, e.maxNodes = ctx, start, limit, maxNodes
	e.nodes, e.stopped = 0, false
	e.accepted = e.accepted[:0]
	e.history = [16][64]int32{}
	e.killers = [maxPly + 1][2]chess.Move{}

	e.pos[0] = g.Position()
	e.inCheck[0] = e.pos[0].InCheck()
	e.base = min(e.pos[0].Halfmove, g.Ply())
	e.run[0] = e.base
	e.keys = e.keys[:0]
	for i := g.Ply() - e.base; i <= g.Ply(); i++ {
		e.keys = append(e.keys, g.PositionAt(i).Hash())
	}
	e.keys = append(e.keys, make([]uint64, maxPly)...)
}

// play makes m, legal at ply, and sets up the next ply.
func (e *Engine) play(ply int, m chess.Move) {
	e.pos[ply+1] = e.pos[ply].Make(m)
	next := &e.pos[ply+1]
	e.keys[e.base+ply+1] = next.Hash()
	e.inCheck[ply+1] = next.InCheck()
	e.run[ply+1] = e.run[ply] + 1
}

func (e *Engine) poll() {
	limit, maxNodes := e.limit, e.maxNodes
	if e.rootDepth <= 1 {
		// The first round gives every move a score, without which there is nothing to choose
		// by, so it gets more room. It normally takes well under a millisecond.
		limit, maxNodes = limit*2+100*time.Millisecond, maxNodes*4+20000
	}
	e.stopped = e.maxNodes > 0 && e.nodes >= maxNodes ||
		e.limit > 0 && time.Since(e.start) >= limit ||
		e.ctx.Err() != nil
}

// drawn reports a draw by repetition, the fifty moves or dead material. A position that came
// up since the root counts as drawn the second time already: what was possible once is
// possible again. For those of the game itself the real count matters.
func (e *Engine) drawn(ply int) bool {
	p := &e.pos[ply]
	if p.Halfmove == 0 {
		return p.DeadPosition()
	}
	if p.Halfmove >= 100 && (!e.inCheck[ply] || p.HasLegalMoves()) {
		return true
	}
	at := e.base + ply
	key := e.keys[at]
	seen := 0
	for i := 4; i <= min(p.Halfmove, e.run[ply]); i += 2 {
		if e.keys[at-i] == key {
			seen++
			if i < ply || seen == 2 {
				return true
			}
		}
	}
	return false
}

func packMove(m chess.Move) uint16 { return uint16(m.From) | uint16(m.To)<<6 | uint16(m.Promo)<<12 }

// Mate scores count from the root in the search and from the position in the table, where one
// entry serves every path to it.
func toTable(score, ply int) int16 {
	if score > mateBound {
		score += ply
	} else if score < -mateBound {
		score -= ply
	}
	return int16(score)
}

func fromTable(s int16, ply int) int {
	score := int(s)
	if score > mateBound {
		score -= ply
	} else if score < -mateBound {
		score += ply
	}
	return score
}

// reductions is how much less deep a late quiet move is searched, by depth and move number.
var reductions = func() (t [64][64]int) {
	for d := 1; d < 64; d++ {
		for n := 1; n < 64; n++ {
			t[d][n] = int(0.6 + math.Log(float64(d))*math.Log(float64(n))/2.3)
		}
	}
	return t
}()

// search is the score of the position at ply for its side to move: principal variation
// search, fail-soft. The caller has filled the ply with play.
func (e *Engine) search(alpha, beta, depth, ply int, nullAllowed bool) int {
	e.pvLen[ply] = ply
	if e.drawn(ply) {
		return 0
	}
	check := e.inCheck[ply]
	if check && ply < 2*e.rootDepth+2 {
		depth++
	}
	if depth <= 0 {
		return e.quiesce(alpha, beta, ply)
	}
	e.nodes++
	if e.nodes&pollMask == 0 {
		e.poll()
	}
	if e.stopped {
		return 0
	}
	p := &e.pos[ply]
	if ply >= maxPly-1 {
		return evaluate(p)
	}
	// Nothing below can beat a mate already found that is shorter.
	alpha, beta = max(alpha, -mateScore+ply), min(beta, mateScore-ply-1)
	if alpha >= beta {
		return alpha
	}

	pvNode := beta-alpha > 1
	key := e.keys[e.base+ply]
	entry := &e.tt[key>>(64-ttBits)]
	var ttMove uint16
	if entry.gen == e.gen && entry.key == key {
		ttMove = entry.move
		// The table does not know how near the fifty moves are, so not close to them.
		if !pvNode && int(entry.depth) >= depth && p.Halfmove < 85 {
			score := fromTable(entry.score, ply)
			switch {
			case entry.bound == boundExact,
				entry.bound == boundLower && score >= beta,
				entry.bound == boundUpper && score <= alpha:
				return score
			}
		}
	}

	static := 0
	if !check {
		static = evaluate(p)
		if !pvNode && beta > -mateBound && beta < mateBound {
			// So far ahead that a shallow search will not bring it back.
			if depth <= 4 && static-90*depth >= beta {
				return static
			}
			// If passing the turn is good enough, a real move is too. Not with only pawns
			// left, where having to move can be the whole problem.
			if nullAllowed && depth >= 3 && static >= beta && hasPieces(p) {
				e.pos[ply+1] = p.MakeNull()
				e.keys[e.base+ply+1] = e.pos[ply+1].Hash()
				e.inCheck[ply+1] = false
				e.run[ply+1] = 0
				score := -e.search(-beta, -beta+1, depth-3-depth/4, ply+1, false)
				if e.stopped {
					return 0
				}
				if score >= beta {
					return min(score, mateBound)
				}
			}
		}
	}

	moves := p.AppendLegalMoves(e.moves[ply][:0])
	if len(moves) == 0 {
		if check {
			return -mateScore + ply
		}
		return 0
	}
	e.order(ply, moves, ttMove)
	best, bestMove, bound := -infinity, chess.Move{}, uint8(boundUpper)
	quiets := e.quiets[ply][:0]
	for i := range moves {
		m := e.pick(ply, moves, i)
		quiet := m.Promo == chess.NoType && !p.IsCapture(m)
		e.play(ply, m)
		gives := e.inCheck[ply+1]
		if quiet && !gives && !check && !pvNode && best > -mateBound && depth <= 4 {
			// Near the leaves, quiet moves late in the order or too far behind to matter.
			if hope := static + 120*depth + 60; hope <= alpha {
				best = max(best, hope)
				continue
			}
			if i > 4+2*depth*depth {
				continue
			}
		}
		var score int
		if i == 0 {
			score = -e.search(-beta, -alpha, depth-1, ply+1, true)
		} else {
			reduced := depth - 1
			if quiet && !gives && !check && depth >= 3 && i >= 3 {
				r := reductions[min(depth, 63)][min(i, 63)]
				if pvNode {
					r--
				}
				reduced = max(min(reduced, reduced-r), 1)
			}
			score = -e.search(-alpha-1, -alpha, reduced, ply+1, true)
			if score > alpha && reduced < depth-1 {
				score = -e.search(-alpha-1, -alpha, depth-1, ply+1, true)
			}
			if score > alpha && score < beta {
				score = -e.search(-beta, -alpha, depth-1, ply+1, true)
			}
		}
		if e.stopped {
			return 0
		}
		if score > best {
			best, bestMove = score, m
		}
		if score > alpha {
			alpha, bound = score, boundExact
			e.pv[ply][ply] = m
			n := copy(e.pv[ply][ply+1:], e.pv[ply+1][ply+1:max(e.pvLen[ply+1], ply+1)])
			e.pvLen[ply] = ply + 1 + n
			if score >= beta {
				bound = boundLower
				if quiet {
					e.reward(ply, m, quiets, depth)
				}
				break
			}
		}
		if quiet && len(quiets) < cap(quiets) {
			quiets = append(quiets, m)
		}
	}
	*entry = ttEntry{key: key, move: packMove(bestMove), score: toTable(best, ply), gen: e.gen,
		depth: int8(min(depth, 127)), bound: bound}
	return best
}

// reward remembers a quiet move that refuted the opponent's, against those that did not.
func (e *Engine) reward(ply int, m chess.Move, others []chess.Move, depth int) {
	if k := &e.killers[ply]; k[0] != m {
		k[1], k[0] = k[0], m
	}
	p := &e.pos[ply]
	bonus := int32(min(depth*depth, 400))
	add := func(m chess.Move, by int32) {
		h := &e.history[p.Board[m.From]&15][m.To&63]
		*h += by - *h*bonus/16384 // stays within ±16384
	}
	add(m, bonus)
	for _, o := range others {
		add(o, -bonus)
	}
}

// quiesce plays out the captures, so that no position is judged in the middle of an exchange.
// In check it looks at every way out.
func (e *Engine) quiesce(alpha, beta, ply int) int {
	e.pvLen[ply] = ply
	e.nodes++
	if e.nodes&pollMask == 0 {
		e.poll()
	}
	if e.stopped {
		return 0
	}
	p := &e.pos[ply]
	if ply >= maxPly-1 {
		return evaluate(p)
	}
	check := e.inCheck[ply]
	var moves []chess.Move
	best, static := -mateScore+ply, 0
	if check {
		moves = p.AppendLegalMoves(e.moves[ply][:0])
	} else {
		static = evaluate(p)
		best = static
		if best >= beta {
			return best
		}
		alpha = max(alpha, best)
		moves = p.AppendCaptures(e.moves[ply][:0])
	}
	e.order(ply, moves, 0)
	for i := range moves {
		m := e.pick(ply, moves, i)
		if !check {
			victim, attacker := exchange[p.Board[m.To].Type()], exchange[p.Board[m.From].Type()]
			if m.Promo != chess.NoType {
				victim += exchange[chess.Queen]
			} else if victim == 0 {
				victim = exchange[chess.Pawn] // en passant
			}
			if hope := static + victim + 180; hope <= alpha {
				best = max(best, hope) // even for nothing, it is not enough
				continue
			}
			if attacker > victim+50 && pawnGuards(p, m.To, p.Turn^1) {
				continue
			}
		}
		e.play(ply, m)
		score := -e.quiesce(-beta, -alpha, ply+1)
		if e.stopped {
			return 0
		}
		if score > best {
			best = score
		}
		if score > alpha {
			alpha = score
			if score >= beta {
				break
			}
		}
	}
	return best
}

// pawnGuards reports whether a pawn of c attacks s.
func pawnGuards(p *chess.Position, s chess.Square, c chess.Color) bool {
	rank := s.Rank() - 1 + 2*int(c)
	if rank < 0 || rank > 7 {
		return false
	}
	pawn := chess.NewPiece(c, chess.Pawn)
	f := s.File()
	return f > 0 && p.Board[chess.Sq(f-1, rank)] == pawn ||
		f < 7 && p.Board[chess.Sq(f+1, rank)] == pawn
}

func hasPieces(p *chess.Position) bool {
	for t := chess.Knight; t <= chess.Queen; t++ {
		if p.Count(p.Turn, t) > 0 {
			return true
		}
	}
	return false
}

// exchange is the rough worth of the pieces in a trade.
var exchange = [8]int{chess.Pawn: 100, chess.Knight: 320, chess.Bishop: 330, chess.Rook: 500,
	chess.Queen: 950, chess.King: 2000}

// order scores the moves for pick: the table's move, captures of much by little, killers,
// then quiet moves by their history.
func (e *Engine) order(ply int, moves []chess.Move, ttMove uint16) {
	p := &e.pos[ply]
	scores := &e.scores[ply]
	for i, m := range moves {
		pc := p.Board[m.From]
		var s int32
		switch victim := p.Board[m.To]; {
		case packMove(m) == ttMove && ttMove != 0:
			s = 1 << 30
		case victim != chess.NoPiece || m.Promo == chess.Queen:
			s = 1<<20 + int32(exchange[victim.Type()]*16-exchange[pc.Type()])
			if m.Promo == chess.Queen {
				s += 16 * 900
			}
		case m == e.killers[ply][0]:
			s = 1 << 19
		case m == e.killers[ply][1]:
			s = 1<<19 - 1
		case m.Promo != chess.NoType:
			s = -1 << 19
		default:
			s = e.history[pc&15][m.To&63]
		}
		scores[i] = s
	}
}

// pick moves the best of moves[i:] to i and returns it. Most nodes are done after a few, so
// this beats sorting them all.
func (e *Engine) pick(ply int, moves []chess.Move, i int) chess.Move {
	scores := &e.scores[ply]
	best := i
	for j := i + 1; j < len(moves); j++ {
		if scores[j] > scores[best] {
			best = j
		}
	}
	moves[i], moves[best] = moves[best], moves[i]
	scores[i], scores[best] = scores[best], scores[i]
	return moves[i]
}
