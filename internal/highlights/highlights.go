// Package highlights picks the best moments of a saved game. It judges each move with the
// engine and with the exchanges on the board. It is pure: no terminal, no files, no network.
package highlights

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/engine"
	"tailchess/internal/match"
)

// Kind is the main reason why a move is a moment.
type Kind string

// The kinds. The last three are ordinary moves: they only fill the list of a quiet game.
const (
	Mate      Kind = "mate"      // checkmate, or the move that makes it certain
	Sacrifice Kind = "sacrifice" // gives material away and is sound
	Comeback  Kind = "comeback"  // from a bad position to an equal or a better one
	Tactic    Kind = "tactic"    // wins material
	Promotion Kind = "promotion" // a pawn becomes a piece
	Punish    Kind = "punish"    // answers a blunder correctly
	OnlyMove  Kind = "only move" // each other move is much worse
	Capture   Kind = "capture"
	Check     Kind = "check"
	Quiet     Kind = "quiet"
)

func (k Kind) filler() bool { return k == Capture || k == Check || k == Quiet }

// Moment is one move worth showing.
type Moment struct {
	Ply    int         // the index of the move in the game, 0 is the first move
	SAN    string      // "Qxd7+", without the move number
	Number string      // "12." for White, "12..." for Black
	By     chess.Color // the side that moves
	Kind   Kind
	Score  float64 // the rank weight: higher is better
	Note   string  // a short caption: "Queen sacrifice", "Mate in 2", "Wins the rook"
	// Lead is how many plies before Ply a reel starts, 0 to 3, thus at the position after
	// Ply-Lead moves. The span of a moment never contains the move of another moment.
	Lead int
}

// Options says how much to return and how long to think. The zero value is the default.
type Options struct {
	Top    int           // the maximum number of moments; 0 means DefaultTop
	Budget time.Duration // the thinking time for the whole game; 0 means DefaultBudget
	// Nodes limits the search of each position instead of the time, and Budget has no effect.
	// The same game and the same Nodes give the same moments on every machine.
	Nodes int
}

// The defaults of Options.
const (
	DefaultTop    = 5
	DefaultBudget = 2 * time.Second
)

const (
	fillTo   = 3                     // ordinary moves fill the list up to this number only
	minSlice = 2 * time.Millisecond  // the least time that makes a search of a position useful
	maxSlice = 50 * time.Millisecond // more changes little, and a short game is done sooner
	seed     = 1                     // fixed, so that the engine repeats its choices
	sound    = 0.06                  // the loss in winning chance that a good move can have
	blunder  = 0.15                  // the loss in winning chance that makes a blunder
)

// Find returns the best moments of the game in state, the best one first. A state needs only
// StartFEN and Moves. A game without moves has no moments. When ctx ends, Find returns its error.
func Find(ctx context.Context, state match.State, o Options) ([]Moment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g, err := state.Game()
	if err != nil {
		return nil, fmt.Errorf("saved game: %w", err)
	}
	if g.Ply() == 0 {
		return nil, nil
	}
	if o.Top <= 0 {
		o.Top = DefaultTop
	}
	if o.Budget <= 0 {
		o.Budget = DefaultBudget
	}
	f := &finder{ctx: ctx, game: g, o: o, start: time.Now(), plies: make([]ply, g.Ply()), evals: make([]eval, g.Ply()+1)}
	moves := g.Moves()
	for i := range moves {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f.plies[i] = look(g, moves, i)
	}
	if err := f.judge(); err != nil {
		return nil, err
	}
	all := make([]Moment, len(f.plies))
	for i := range f.plies {
		all[i] = f.moment(i)
	}
	if err := f.onlyMoves(all); err != nil {
		return nil, err
	}
	rank(all)
	return pick(all, o.Top), nil
}

// InGameOrder is a copy of the moments in the order of the game, as a reel plays them.
func InGameOrder(moments []Moment) []Moment {
	out := slices.Clone(moments)
	slices.SortStableFunc(out, func(a, b Moment) int { return cmp.Compare(a.Ply, b.Ply) })
	return out
}

func rank(all []Moment) {
	slices.SortFunc(all, func(a, b Moment) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Ply, b.Ply))
	})
}

// pick takes the first moments of a ranked list. Where two are close, the later one gets a
// shorter lead. An ordinary move that is close to a better moment drops.
func pick(ranked []Moment, top int) []Moment {
	var out []Moment
	for _, m := range ranked {
		if len(out) == top || m.Score <= 0 {
			break
		}
		if m.Kind == Quiet && len(out) > 0 && !out[0].Kind.filler() {
			continue // a quiet move is for a game that has nothing better
		}
		if m.Kind.filler() && (len(out) >= fillTo || slices.ContainsFunc(out, func(o Moment) bool {
			return m.Ply < o.Ply && m.Ply >= o.Ply-o.Lead || m.Ply > o.Ply && o.Ply >= m.Ply-m.Lead
		})) {
			continue
		}
		out = append(out, m)
	}
	for i := range out {
		for _, o := range out {
			if o.Ply < out[i].Ply {
				out[i].Lead = min(out[i].Lead, out[i].Ply-o.Ply-1)
			}
		}
	}
	return out
}

// ply is what the board alone tells about a move.
type ply struct {
	move      chess.Move
	san       string
	number    string
	by        chess.Color
	taken     chess.PieceType // the piece that the move captures
	recapture bool            // it takes back on the square of a recent capture
	gain      int             // the captured piece and the promotion, in pawns
	net       int             // the gain minus what the opponent can take back
	given     chess.PieceType // the most valuable piece that the opponent can take for less
	giving    int             // what the mover gives away with it, in pawns
	check     bool
	mate      bool
	castle    bool
	forced    bool // there was no other legal move
}

func look(g *chess.Game, moves []chess.Move, i int) ply {
	m := moves[i]
	before, after := g.PositionAt(i), g.PositionAt(i+1)
	p := ply{move: m, san: before.SAN(m), number: fmt.Sprintf("%d.", before.Fullmove), by: before.Turn,
		check: after.InCheck(), mate: after.IsCheckmate(), castle: before.IsCastle(m), forced: len(before.LegalMoves()) == 1}
	if p.by == chess.Black {
		p.number += ".."
	}
	lost := 0 // what the opponent took one move before: to take as much back wins nothing
	if s := before.CapturedSquare(m); s != chess.NoSquare {
		p.taken = before.Board[s].Type()
		if i > 0 {
			lost = g.PositionAt(i-1).Material(p.by) - before.Material(p.by)
			// Another move can come between the two halves of a trade.
			p.recapture = lost > 0 && moves[i-1].To == s ||
				i > 2 && moves[i-3].To == s && g.PositionAt(i-3).IsCapture(moves[i-3])
		}
	}
	p.gain = moveGain(&before, m)

	most := 0
	for _, c := range after.AppendCaptures(nil) {
		next := after.Make(c)
		won := moveGain(&after, c) - bestExchange(&next, chess.NoSquare)
		most = max(most, won)
		// The list can hold promotions that capture nothing.
		if s := after.CapturedSquare(c); s != chess.NoSquare && won-p.gain > p.giving {
			p.giving, p.given = won-p.gain, after.Board[s].Type()
		}
	}
	p.net = p.gain - most - lost
	return p
}

// moveGain is the material that m wins at once, in pawns.
func moveGain(p *chess.Position, m chess.Move) int {
	n := 0
	if s := p.CapturedSquare(m); s != chess.NoSquare {
		n = p.Board[s].Type().Value()
	}
	if m.Promo != chess.NoType {
		n += m.Promo.Value() - 1
	}
	return n
}

// bestExchange is the most material that the side to move wins with one capture and the
// recaptures on its square, 0 when no capture wins. With on, only captures on that square count.
func bestExchange(p *chess.Position, on chess.Square) int {
	// On one square, the least valuable piece captures first, as in any static exchange.
	least := 0
	var cheapest *chess.Move
	most := 0
	for _, m := range p.AppendCaptures(nil) {
		if on == chess.NoSquare {
			next := p.Make(m)
			most = max(most, moveGain(p, m)-bestExchange(&next, m.To))
			continue
		}
		if m.To != on || p.CapturedSquare(m) == chess.NoSquare {
			continue
		}
		v := p.Board[m.From].Type().Value()
		if p.Board[m.From].Type() == chess.King {
			v = 100
		}
		if v -= m.Promo.Value(); cheapest == nil || v < least {
			least, cheapest = v, &m
		}
	}
	if cheapest != nil {
		next := p.Make(*cheapest)
		most = max(most, moveGain(p, *cheapest)-bestExchange(&next, on))
	}
	return most
}

// eval is the judgement of a position for its side to move.
type eval struct {
	known  bool
	book   bool    // the opening table knows the position
	chance float64 // the winning chance, 0 to 1
	mateIn int     // the moves to a forced mate, negative when the side to move gets mated
	best   chess.Move
}

// chance turns centipawns into a winning chance. A pawn thus means less in a decided game.
func chance(score int) float64 { return 1 / (1 + math.Pow(10, -float64(score)/400)) }

func newEval(m chess.Move, info engine.Info) eval {
	e := eval{known: true, book: info.Depth == 0 && info.Nodes == 0, chance: chance(info.Score), best: m}
	e.mateIn, _ = info.MateIn()
	return e
}

type finder struct {
	ctx   context.Context
	game  *chess.Game
	o     Options
	start time.Time
	plies []ply
	evals []eval // evals[i] is the position before plies[i]
}

// options is the search limit of the next position, when left positions share the time up to
// the part of the budget.
func (f *finder) options(part float64, left int) engine.Options {
	o := engine.Options{Level: engine.MaxLevel, Seed: seed, MaxNodes: f.o.Nodes}
	if o.MaxNodes <= 0 {
		until := time.Duration(part * float64(f.o.Budget))
		o.MaxTime = min(max((until-time.Since(f.start))/time.Duration(max(left, 1)), minSlice/2), maxSlice)
	}
	return o
}

// judge searches the positions around the moves. When the time is too short for all of them, it
// searches those with the strongest signals on the board, and the others keep an unknown eval.
func (f *finder) judge() error {
	const part = 0.75 // the rest is for onlyMoves
	order := make([]int, len(f.plies))
	static := make([]float64, len(f.plies))
	for i := range order {
		order[i], static[i] = i, f.moment(i).Score+4*float64(f.plies[i].giving)
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(static[b], static[a]) })
	most := len(f.evals)
	if f.o.Nodes <= 0 {
		most = max(int(part*float64(f.o.Budget)/float64(minSlice)), 2)
	}
	wanted := make([]bool, len(f.evals))
	left := 0
	for _, i := range order {
		for _, at := range []int{i, i + 1} {
			if !wanted[at] && left < most {
				wanted[at] = true
				left++
			}
		}
	}
	// From the end, because Pop is cheap and a copy for each position is not.
	g := f.game.Clone()
	for i := len(f.evals) - 1; i >= 0; i-- {
		if wanted[i] {
			if r, why := g.Outcome(); r == chess.Draw {
				f.evals[i] = eval{known: true, chance: 0.5}
			} else if why == chess.Checkmate {
				f.evals[i] = eval{known: true, chance: 0}
			} else {
				m, info, err := engine.Best(f.ctx, g, f.options(part, left))
				if err := cmp.Or(f.ctx.Err(), err); err != nil {
					return err
				}
				f.evals[i] = newEval(m, info)
			}
			left--
		}
		g.Pop()
	}
	return nil
}

// loss is the winning chance that the mover of ply i gave away.
func (f *finder) loss(i int) float64 {
	if i < 0 || !f.evals[i].known || !f.evals[i+1].known || f.plies[i].move == f.evals[i].best {
		return 0
	}
	return max(f.evals[i].chance-(1-f.evals[i+1].chance), 0)
}

// moment gives ply i its reasons. The strongest reason sets the kind and the caption. The
// others add a fifth of their weight.
func (f *finder) moment(i int) Moment {
	p, before, after := &f.plies[i], f.evals[i], f.evals[i+1]
	m := Moment{Ply: i, SAN: p.san, Number: p.number, By: p.by}
	var best, sum float64
	add := func(k Kind, weight float64, lead int, note string) {
		sum += weight
		if weight > best {
			best, m.Kind, m.Note, m.Lead = weight, k, note, min(lead, i)
		}
	}
	loss, own := f.loss(i), 1-after.chance // own is the mover's chance after the move
	judged := before.known && after.known
	// earlier is the mover's chance one move before, ahead of the opponent's last move. When it
	// is not known it is NaN, and each comparison with it is false.
	earlier := math.NaN()
	mating := false // the mate was already certain then
	if i > 0 && f.evals[i-1].known {
		earlier = 1 - f.evals[i-1].chance
		mating = f.evals[i-1].mateIn < 0
	}

	if p.mate {
		add(Mate, 100, 2, "Checkmate")
	} else if judged && loss > blunder {
		return m // a blunder is no highlight, also when it captures something
	}
	mateNote := ""
	if n := -after.mateIn; judged && n > 0 && !mating {
		mateNote = fmt.Sprintf("Mate in %d", n+1)
		add(Mate, 75+3*float64(min(n, 5)), 2, mateNote)
	}
	if judged && p.giving >= 2 && loss <= sound && own >= 0.45 {
		note := capital(pieceName(p.given)) + " sacrifice"
		if p.given == chess.Rook && p.giving == 2 {
			note = "Exchange sacrifice"
		}
		if mateNote != "" {
			note += ", " + strings.ToLower(mateNote[:1]) + mateNote[1:]
		}
		add(Sacrifice, 60+4*float64(p.giving), 2, note)
	}
	if !p.mate && !p.forced && judged && loss <= sound && own >= 0.35 {
		if earlier <= 0.3 && own >= 0.5 {
			add(Comeback, 45+40*(own-earlier), 3, "Turns the game around")
		}
		if d := f.loss(i - 1); d >= blunder {
			add(Punish, 25+35*d, 1, "Punishes a blunder")
		}
	}

	// A material gain counts for less in a game that is already won.
	// To take the bait of a winning sacrifice, or to have no choice, is no merit.
	merit := !p.forced && (!judged || own >= 0.35)
	fresh := 1.0
	if earlier > 0.97 {
		fresh = 0.6
	}
	switch {
	case merit && p.move.Promo != chess.NoType && p.net >= 2:
		add(Promotion, fresh*(30+3*float64(p.net)), 1, "Promotes to a "+pieceName(p.move.Promo))
		if p.move.Promo != chess.Queen {
			add(Promotion, 60, 1, "Underpromotes to a "+pieceName(p.move.Promo))
		}
	case merit && p.taken != chess.NoType && p.net >= 2 && !p.recapture:
		note := "Wins the " + pieceName(p.taken)
		if p.taken == chess.Rook && p.net == 2 {
			note = "Wins the exchange"
		}
		add(Tactic, fresh*(35+4*float64(p.net)), 1, note)
	}

	if p.taken != chess.NoType {
		if p.recapture {
			add(Capture, 3, 1, "Takes back the "+pieceName(p.taken))
		} else {
			add(Capture, 4+2*float64(p.taken.Value()), 1, "Takes the "+pieceName(p.taken))
		}
	}
	if p.check {
		add(Check, 8, 1, "Check")
	}
	switch {
	case p.castle:
		add(Quiet, 0.5, 1, "Castles")
	case before.book:
		add(Quiet, 1, 1, "Opening move")
	case judged && p.move == before.best && !p.forced:
		add(Quiet, 5, 1, "The best move")
	default:
		add(Quiet, 2, 1, "Quiet move")
	}
	m.Score = best + (sum-best)/5
	if m.Kind.filler() {
		m.Score *= 1 - loss/blunder
	}
	return m
}

// onlyMoves searches the strongest candidates once more without the move played. A move that
// all others fall far behind gets more weight. The list comes back in the same order.
func (f *finder) onlyMoves(all []Moment) error {
	ranked := slices.Clone(all)
	rank(ranked)
	var plies []int
	for _, m := range ranked {
		i := m.Ply
		p, before, after := &f.plies[i], f.evals[i], f.evals[i+1]
		if len(plies) == 2*f.o.Top+6 {
			break
		}
		// An obvious move is not a find: a recapture, the last legal move, a book move.
		if !before.known || !after.known || before.book || p.recapture || p.forced || p.castle || p.mate ||
			f.loss(i) > sound || 1-after.chance < 0.35 {
			continue
		}
		plies = append(plies, i)
	}
	slices.Sort(plies)
	g := f.game.Clone()
	for n, i := range slices.Backward(plies) {
		for g.Ply() > i {
			g.Pop()
		}
		_, info, err := engine.BestWithout(f.ctx, g, f.plies[i].move, f.options(1, n+1))
		if ctxErr := f.ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, engine.ErrNoMove) {
			continue
		}
		if err != nil {
			return err
		}
		gap := 1 - f.evals[i+1].chance - chance(info.Score)
		if gap < 0.2 {
			continue
		}
		m, weight := &all[i], 30+40*gap
		if m.Kind.filler() {
			m.Kind, m.Note, m.Lead = OnlyMove, "The only good move", min(2, i)
			m.Score = weight + m.Score/5
		} else {
			m.Score += weight / 5
		}
	}
	return nil
}

func pieceName(t chess.PieceType) string {
	return [...]string{"", "pawn", "knight", "bishop", "rook", "queen", "king"}[t]
}

func capital(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
