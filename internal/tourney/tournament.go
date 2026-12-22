// Package tourney runs a tournament: who plays whom, what the results are worth and who
// stands where.
//
// Tournament is a deterministic state machine. It reads no clock, starts no goroutine and
// does no I/O, and it is not safe for concurrent use: its owner serialises the calls. The
// normal cycle is NextRound, one Report for each game, NextRound again, until Over.
package tourney

import (
	"cmp"
	"errors"
	"fmt"
	"math/bits"
	"slices"

	"tailchess/internal/chess"
)

// Format is the kind of tournament. Its text is what the `format` setting holds.
type Format string

// The formats.
const (
	RoundRobin Format = "roundrobin" // everybody plays everybody
	Knockout   Format = "knockout"   // the loser is out
	Swiss      Format = "swiss"      // equal scores meet, nobody is out
)

// ByePoints2 is what a bye or a walkover scores, in half points.
const ByePoints2 = 2

// maxText bounds an ID and a name, so that a restored state cannot be arbitrarily large.
const maxText = 256

// Limits is the smallest and the largest field of a format; 0, 0 for an unknown one.
func Limits(f Format) (minPlayers, maxPlayers int) {
	switch f {
	case RoundRobin:
		return 3, 10
	case Swiss:
		return 4, 16
	case Knockout:
		return 3, 16
	}
	return 0, 0
}

// Player is one entrant.
type Player struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Bot      bool   `json:"bot,omitempty"`
	BotLevel int    `json:"bot_level,omitempty"`
	// Seed orders the field, 1 is the strongest. New renumbers the seeds to 1..n: it sorts
	// by the given seed, players with seed 0 come last, and equal seeds keep their order.
	Seed int `json:"seed"`
}

// Config is what the host chose.
type Config struct {
	Format Format `json:"format"`
	// Rounds counts for Swiss only: 0 is ceil(log2 n), more than n-1 becomes n-1. For the
	// other formats New derives it.
	Rounds int `json:"rounds"`
	// Double plays a round robin twice, the second time with colours reversed.
	Double bool `json:"double,omitempty"`
	// RandSeed decides the one coin flip: the colour of the top seed in round 1 of a Swiss.
	RandSeed uint64 `json:"rand_seed,omitempty"`
}

// RoundsFor is the number of rounds a tournament of n players takes under cfg.
func RoundsFor(cfg Config, n int) int {
	if n < 2 {
		return 0
	}
	log2 := bits.Len(uint(n - 1))
	switch cfg.Format {
	case RoundRobin:
		r := n - 1 + n%2
		if cfg.Double {
			r *= 2
		}
		return r
	case Knockout:
		return log2
	case Swiss:
		if cfg.Rounds > 0 {
			return min(cfg.Rounds, n-1)
		}
		return log2
	}
	return 0
}

// Pairing is one game of a round, or a bye.
type Pairing struct {
	Round int `json:"round"`
	// Board identifies the pairing within its round and counts from 1. The numbers are
	// contiguous except in a knockout, where they are bracket positions: a tie whose two
	// sides have both withdrawn leaves a gap.
	Board int    `json:"board"`
	White string `json:"white"`
	Black string `json:"black"` // "" for a bye
	// Result is chess.InProgress until it is reported. A bye is born as WhiteWins.
	Result chess.Result `json:"result"`
	// Bye is set when White has no opponent: an odd field, a free place in the bracket, or
	// an opponent who withdrew before the round.
	Bye bool `json:"bye,omitempty"`
	// Replay is 1 for the second game of a drawn knockout tie and 0 for every other game.
	Replay int `json:"replay,omitempty"`
	// TieOf is the board of the drawn game that a replay belongs to, 0 for other games.
	TieOf int `json:"tie_of,omitempty"`
}

// Has says whether the player sits at this board.
func (p Pairing) Has(playerID string) bool {
	return playerID != "" && (p.White == playerID || p.Black == playerID)
}

// Errors of the state machine, for errors.Is.
var (
	ErrOver     = errors.New("the tournament is over")
	ErrRoundOn  = errors.New("the round still has unfinished games")
	ErrNoGame   = errors.New("no such game")
	ErrReported = errors.New("the game already has a result")
	ErrBye      = errors.New("a bye has no game to report")
	ErrResult   = errors.New("not a final result")
)

// Tournament is the state machine. Make one with New or Restore.
type Tournament struct {
	cfg       Config
	players   []Player       // in seed order: players[i].Seed == i+1
	index     map[string]int // ID to position in players
	withdrawn []bool         // by position
	rounds    [][]Pairing    // finished rounds and the current one
}

// New checks the field and returns a tournament before its first round.
func New(cfg Config, players []Player) (*Tournament, error) {
	lo, hi := Limits(cfg.Format)
	if hi == 0 {
		return nil, fmt.Errorf("unknown tournament format %.40q", string(cfg.Format))
	}
	if len(players) < lo || len(players) > hi {
		return nil, fmt.Errorf("a %s tournament needs %d to %d players, not %d", cfg.Format, lo, hi, len(players))
	}
	if cfg.Rounds < 0 {
		return nil, fmt.Errorf("the number of rounds cannot be negative (%d)", cfg.Rounds)
	}
	cfg.Rounds = RoundsFor(cfg, len(players))
	cfg.Double = cfg.Double && cfg.Format == RoundRobin

	t := &Tournament{
		cfg:       cfg,
		players:   slices.Clone(players),
		index:     make(map[string]int, len(players)),
		withdrawn: make([]bool, len(players)),
	}
	slices.SortStableFunc(t.players, func(a, b Player) int {
		return cmp.Or(cmp.Compare(btoi(a.Seed == 0), btoi(b.Seed == 0)), cmp.Compare(a.Seed, b.Seed))
	})
	for i := range t.players {
		p := &t.players[i]
		if p.ID == "" || len(p.ID) > maxText || len(p.Name) > maxText {
			return nil, fmt.Errorf("player %d has an empty ID, or an ID or name over %d bytes", i+1, maxText)
		}
		if p.Seed < 0 {
			return nil, fmt.Errorf("player %.40q has a negative seed", p.ID)
		}
		if _, dup := t.index[p.ID]; dup {
			return nil, fmt.Errorf("player %.40q is entered twice", p.ID)
		}
		t.index[p.ID] = i
		p.Seed = i + 1
	}
	return t, nil
}

// Config is the configuration with Rounds resolved.
func (t *Tournament) Config() Config { return t.cfg }

// Players is the field in seed order.
func (t *Tournament) Players() []Player { return slices.Clone(t.players) }

// Player finds an entrant.
func (t *Tournament) Player(id string) (Player, bool) {
	i, ok := t.index[id]
	if !ok {
		return Player{}, false
	}
	return t.players[i], true
}

// Round is the current round, 0 before the first.
func (t *Tournament) Round() int { return len(t.rounds) }

// Rounds is how many rounds are planned. Withdrawals can end a tournament sooner.
func (t *Tournament) Rounds() int { return t.cfg.Rounds }

// RoundDone says whether no game of the current round is unfinished; true before round 1.
func (t *Tournament) RoundDone() bool {
	return len(t.rounds) == 0 || !slices.ContainsFunc(t.rounds[len(t.rounds)-1], open)
}

func open(p Pairing) bool { return p.Result == chess.InProgress }

// Over says whether the tournament has ended: the last round is finished, or at most one
// player is left to play on.
func (t *Tournament) Over() bool {
	return (t.Round() == t.Rounds() && t.RoundDone()) || t.left() <= 1
}

// left counts the players who can still be paired.
func (t *Tournament) left() int {
	n := 0
	var lost []bool
	if t.cfg.Format == Knockout {
		_, lost = t.ties()
	}
	for i := range t.players {
		if !t.withdrawn[i] && (lost == nil || !lost[i]) {
			n++
		}
	}
	return n
}

// Pairings is a copy of the pairings of a round, nil when the round does not exist (yet).
func (t *Tournament) Pairings(round int) []Pairing {
	if round < 1 || round > len(t.rounds) {
		return nil
	}
	return slices.Clone(t.rounds[round-1])
}

// NextRound pairs the next round and returns its pairings. All of them can be byes when
// many players withdrew; the round is then done at once.
func (t *Tournament) NextRound() ([]Pairing, error) {
	if t.Over() {
		return nil, ErrOver
	}
	if !t.RoundDone() {
		return nil, ErrRoundOn
	}
	round := len(t.rounds) + 1
	var ps []Pairing
	if t.cfg.Format == Swiss {
		ps = t.pairSwiss()
	} else {
		ps = t.fill(t.slots(round))
	}
	for i := range ps {
		ps[i].Round = round
	}
	t.rounds = append(t.rounds, ps)
	return slices.Clone(ps), nil
}

// Report enters the result of a game; a forfeit is a win for the other side. A draw in a
// knockout adds the replay to the round, with colours swapped: read Pairings again.
func (t *Tournament) Report(round, board int, r chess.Result) error {
	if r != chess.WhiteWins && r != chess.BlackWins && r != chess.Draw {
		return ErrResult
	}
	if round < 1 || round > len(t.rounds) {
		return fmt.Errorf("round %d: %w", round, ErrNoGame)
	}
	ps := t.rounds[round-1]
	i := slices.IndexFunc(ps, func(p Pairing) bool { return p.Board == board })
	if i < 0 {
		return fmt.Errorf("round %d board %d: %w", round, board, ErrNoGame)
	}
	switch {
	case ps[i].Bye:
		return fmt.Errorf("round %d board %d: %w", round, board, ErrBye)
	case !open(ps[i]):
		return fmt.Errorf("round %d board %d: %w", round, board, ErrReported)
	}
	ps[i].Result = r
	if t.cfg.Format == Knockout && r == chess.Draw && ps[i].Replay == 0 {
		// Replays are numbered after the bracket positions, so a board number stays unique.
		next := t.bracketSize()>>round + 1
		for _, p := range ps {
			next = max(next, p.Board+1)
		}
		t.rounds[round-1] = append(ps, Pairing{
			Round: round, Board: next, White: ps[i].Black, Black: ps[i].White, Replay: 1, TieOf: board,
		})
	}
	return nil
}

// Withdraw takes a player out. Their unfinished game is lost at once, so report a game that
// has a result before the withdrawal. In later rounds the opponent gets a walkover, which
// is a bye. An unknown or withdrawn player, or a tournament that is over, changes nothing.
func (t *Tournament) Withdraw(playerID string) {
	i, ok := t.index[playerID]
	if !ok || t.withdrawn[i] || t.Over() {
		return
	}
	t.withdrawn[i] = true
	if len(t.rounds) == 0 {
		return
	}
	ps := t.rounds[len(t.rounds)-1]
	for j := range ps {
		if open(ps[j]) && ps[j].Has(playerID) {
			ps[j].Result = chess.Win(chess.White)
			if ps[j].White == playerID {
				ps[j].Result = chess.Win(chess.Black)
			}
		}
	}
}

// out says whether a side of a slot is empty: a free place, or a player who withdrew.
func (t *Tournament) out(id string) bool { return id == "" || t.withdrawn[t.index[id]] }
