package tourney

import (
	"cmp"
	"math"
	"math/bits"
	"math/rand/v2"
	"slices"

	"tailchess/internal/chess"
)

// slot is a place in a round robin table or a bracket: two players who meet if both are
// still there. An empty side is "".
type slot struct {
	board        int
	white, black string
}

// slots is the plan of a round for the formats where the plan is fixed.
func (t *Tournament) slots(round int) []slot {
	if t.cfg.Format == Knockout {
		return t.bracketSlots(round)
	}
	return t.bergerSlots(round)
}

// fill turns the plan into pairings: a side that is out gives the other side a bye, and a
// slot with nobody in it disappears.
func (t *Tournament) fill(slots []slot) []Pairing {
	var ps []Pairing
	for _, s := range slots {
		w, b := t.out(s.white), t.out(s.black)
		switch {
		case !w && !b:
			ps = append(ps, Pairing{Board: s.board, White: s.white, Black: s.black})
		case !w:
			ps = append(ps, bye(s.board, s.white))
		case !b:
			ps = append(ps, bye(s.board, s.black))
		}
	}
	if t.cfg.Format == RoundRobin {
		slices.SortStableFunc(ps, func(a, b Pairing) int { return cmp.Compare(btoi(a.Bye), btoi(b.Bye)) })
		for i := range ps {
			ps[i].Board = i + 1
		}
	}
	return ps
}

func bye(board int, id string) Pairing {
	return Pairing{Board: board, White: id, Bye: true, Result: chess.WhiteWins}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// bergerSlots is a round of the FIDE Berger table. The last number stays in place and the
// others turn around it: in each round the numbers at equal distance from the pivot meet,
// and the one ahead of the pivot has White. That gives every player as many Whites as
// Blacks, plus one game against the fixed number, whose colour alternates by round. With an
// odd field the fixed number is the bye, and the balance is exact.
func (t *Tournament) bergerSlots(round int) []slot {
	n := len(t.players)
	n += n % 2
	m := n - 1
	r := (round - 1) % m
	reversed := round > m
	id := func(i int) string {
		if i < len(t.players) {
			return t.players[i].ID
		}
		return ""
	}
	var out []slot
	add := func(w, b int) {
		if reversed {
			w, b = b, w
		}
		out = append(out, slot{white: id(w), black: id(b)})
	}
	pivot := r * (n / 2) % m
	if r%2 == 0 {
		add(pivot, m)
	} else {
		add(m, pivot)
	}
	for k := 1; k < n/2; k++ {
		add((pivot+k)%m, (pivot-k+m)%m)
	}
	return out
}

// bracketSize is the field rounded up to a power of two.
func (t *Tournament) bracketSize() int { return 1 << bits.Len(uint(len(t.players)-1)) }

// bracketSlots is a round of the bracket. Neighbours meet: the winners of boards 1 and 2
// play on board 1 of the next round. The higher seed has White in odd rounds and Black in
// even ones.
func (t *Tournament) bracketSlots(round int) []slot {
	var entrants []string
	if round == 1 {
		for _, seed := range bracketOrder(t.bracketSize()) {
			id := ""
			if seed <= len(t.players) {
				id = t.players[seed-1].ID
			}
			entrants = append(entrants, id)
		}
	} else {
		for board := 1; board <= t.bracketSize()>>(round-1); board++ {
			id, _ := t.TieWinner(round-1, board)
			entrants = append(entrants, id)
		}
	}
	out := make([]slot, 0, len(entrants)/2)
	for i := 0; i+1 < len(entrants); i += 2 {
		hi, lo := entrants[i], entrants[i+1]
		if hi != "" && lo != "" && t.index[hi] > t.index[lo] {
			hi, lo = lo, hi
		}
		if round%2 == 0 {
			hi, lo = lo, hi
		}
		out = append(out, slot{board: i/2 + 1, white: hi, black: lo})
	}
	return out
}

// bracketOrder lists the seeds from the top of the bracket to the bottom, such that seeds 1
// and 2 can meet only in the final, 1 to 4 only from the semi-finals, and so on.
func bracketOrder(size int) []int {
	order := []int{1}
	for len(order) < size {
		sum := 2*len(order) + 1
		next := make([]int, 0, 2*len(order))
		for _, s := range order {
			next = append(next, s, sum-s)
		}
		order = next
	}
	return order
}

// TieWinner is who goes through from a knockout tie, given the board of its first game. A
// tie that is drawn twice goes to the player who had Black in the replay. ok is false while
// the tie is undecided, and for a board that is not a tie.
func (t *Tournament) TieWinner(round, board int) (playerID string, ok bool) {
	w, _ := t.tie(round, board)
	return w, w != ""
}

// tie is the winner and the loser of a tie; the loser of a bye is "".
func (t *Tournament) tie(round, board int) (winner, loser string) {
	if t.cfg.Format != Knockout || round < 1 || round > len(t.rounds) {
		return "", ""
	}
	drawn := false
	for _, p := range t.rounds[round-1] { // a replay always comes after its first game
		if first := p.Replay == 0 && p.Board == board; !first && (!drawn || p.TieOf != board) {
			continue
		}
		switch p.Result {
		case chess.WhiteWins:
			return p.White, p.Black
		case chess.BlackWins:
			return p.Black, p.White
		case chess.Draw:
			if p.Replay > 0 {
				return p.Black, p.White
			}
			drawn = true
		}
	}
	return "", ""
}

// ties counts the ties each player won, byes included, and marks who lost one.
func (t *Tournament) ties() (won []int, lost []bool) {
	won, lost = make([]int, len(t.players)), make([]bool, len(t.players))
	for r, ps := range t.rounds {
		for _, p := range ps {
			if p.Replay > 0 {
				continue
			}
			w, l := t.tie(r+1, p.Board)
			if w != "" {
				won[t.index[w]]++
			}
			if l != "" {
				lost[t.index[l]] = true
			}
		}
	}
	return won, lost
}

// --- Swiss ----------------------------------------------------------------------------------

// history is what the pairing of a Swiss round needs to know about a player.
type history struct {
	pos    int    // position in Tournament.players: the seed order
	score2 int    // half points
	met    uint32 // positions already played, as a bit set
	byes   int
	diff   int    // games with White minus games with Black
	last   [2]int // colours of the last two games, latest first: +1 White, -1 Black, 0 none
}

// strain is how far a game with this colour (+1 White, -1 Black) breaks the colour rules: a
// third equal colour in a row, or three games more with one colour than with the other.
func (h *history) strain(colour int) int {
	row := h.last[0] == colour && h.last[1] == colour
	d := h.diff + colour
	return btoi(row) + btoi(d > 2 || d < -2)
}

// due is the colour a player should get next, and how much it matters.
func (h *history) due() (colour, weight int) {
	switch {
	case h.diff > 0:
		return -1, 2
	case h.diff < 0:
		return 1, 2
	default:
		return -h.last[0], h.last[0] * h.last[0]
	}
}

func (t *Tournament) histories() []history {
	hs := make([]history, len(t.players))
	for i := range hs {
		hs[i].pos = i
	}
	play := func(me, opp, colour int) {
		h := &hs[me]
		h.met |= 1 << opp
		h.diff += colour
		h.last = [2]int{colour, h.last[0]}
	}
	for _, ps := range t.rounds {
		for _, p := range ps {
			w := t.index[p.White]
			ws, bs := points2(p)
			hs[w].score2 += ws
			if p.Bye {
				hs[w].byes++
				continue
			}
			b := t.index[p.Black]
			hs[b].score2 += bs
			play(w, b, 1)
			play(b, w, -1)
		}
	}
	return hs
}

// The price of what is wrong with a pairing. Each level outweighs any sum of the levels
// below it in a round of eight games, so the cheapest round breaks the fewest important
// rules first.
const (
	costRematch  = int64(1e13)
	costColour   = int64(1e10) // times strain
	costFloat    = int64(1e5)  // times the square of the score difference
	costUndue    = int64(1000) // both players are due the same colour
	costDistance = int64(1)    // from the ideal opponent of the score group
)

// pairSwiss pairs a round. Players are ranked by score, then seed. With an odd field the
// bye goes to the lowest-ranked player without one, or to the next one up when the others
// then cannot be paired by the rules.
func (t *Tournament) pairSwiss() []Pairing {
	var field []history
	for i, h := range t.histories() {
		if !t.withdrawn[i] {
			field = append(field, h)
		}
	}
	slices.SortFunc(field, func(a, b history) int {
		return cmp.Or(cmp.Compare(b.score2, a.score2), cmp.Compare(a.pos, b.pos))
	})

	if len(field)%2 == 0 {
		mates, _ := matchUp(field)
		return t.seatSwiss(field, mates)
	}

	fewest := math.MaxInt
	for _, h := range field {
		fewest = min(fewest, h.byes)
	}
	var (
		best      []Pairing
		bestLevel = math.MaxInt
	)
	for i := len(field) - 1; i >= 0 && bestLevel > 0; i-- {
		if field[i].byes != fewest {
			continue
		}
		rest := slices.Delete(slices.Clone(field), i, i+1)
		mates, cost := matchUp(rest)
		level := btoi(cost >= costColour) + btoi(cost >= costRematch)
		if level < bestLevel {
			bestLevel = level
			best = append(t.seatSwiss(rest, mates), bye(len(rest)/2+1, t.players[field[i].pos].ID))
		}
	}
	return best
}

// seatSwiss gives boards and colours to the pairs, the highest-ranked player on board 1.
func (t *Tournament) seatSwiss(field []history, mates []int) []Pairing {
	heads := rand.New(rand.NewPCG(t.cfg.RandSeed, 0)).Uint64()&1 == 0
	var ps []Pairing
	for i, j := range mates {
		if j < i {
			continue
		}
		c, _ := colours(&field[i], &field[j])
		if c == 0 { // nobody has a colour history: alternate down the boards
			c = 1
			if (len(ps)%2 == 0) != heads {
				c = -1
			}
		}
		w, b := field[i].pos, field[j].pos
		if c < 0 {
			w, b = b, w
		}
		ps = append(ps, Pairing{Board: len(ps) + 1, White: t.players[w].ID, Black: t.players[b].ID})
	}
	return ps
}

// colours is the colour of a, the higher-ranked of the two, and the strain of the game. The
// colour is 0 when neither has played yet.
func colours(a, b *history) (colour, strain int) {
	white, black := a.strain(1)+b.strain(-1), a.strain(-1)+b.strain(1)
	switch {
	case white != black:
		colour = 1
		if black < white {
			colour = -1
		}
	case a.diff != b.diff:
		colour = 1
		if a.diff > b.diff {
			colour = -1
		}
	case a.last[0] != 0:
		colour = -a.last[0]
	default:
		colour = b.last[0]
	}
	return colour, min(white, black)
}

// matchUp finds the cheapest set of pairs for an even field of at most 16 ranked players:
// mates[i] is the opponent of i. The search is exhaustive with the results for each set of
// unpaired players remembered, so a round without a rematch is found whenever one exists.
func matchUp(field []history) (mates []int, cost int64) {
	n := len(field)
	price := make([]int64, n*n)
	for i := range field {
		for j := i + 1; j < n; j++ {
			price[i*n+j] = pairCost(field, i, j)
		}
	}
	memo := make([]int64, 1<<n) // cost+1 of pairing the players in the set; 0 is unknown
	pick := make([]int8, 1<<n)
	var solve func(set uint) int64
	solve = func(set uint) int64 {
		if set == 0 {
			return 0
		}
		if memo[set] != 0 {
			return memo[set] - 1
		}
		i := bits.TrailingZeros(set)
		best := int64(math.MaxInt64)
		for rest := set &^ (1 << i); rest != 0; rest &= rest - 1 {
			j := bits.TrailingZeros(rest)
			if c := price[i*n+j] + solve(set&^(1<<i)&^(1<<j)); c < best {
				best, pick[set] = c, int8(j)
			}
		}
		memo[set] = best + 1
		return best
	}
	full := uint(1)<<n - 1
	cost = solve(full)
	mates = make([]int, n)
	for set := full; set != 0; {
		i, j := bits.TrailingZeros(set), int(pick[set])
		mates[i], mates[j] = j, i
		set &^= 1<<i | 1<<j
	}
	return mates, cost
}

// pairCost prices one pair, i ranked above j. Inside a score group the ideal opponent is
// half a group away (top half against bottom half); across groups it is the nearest player,
// so the lowest of the upper group floats down to the top of the lower one.
func pairCost(field []history, i, j int) int64 {
	a, b := &field[i], &field[j]
	var c int64
	if a.met&(1<<b.pos) != 0 {
		c += costRematch
	}
	_, strain := colours(a, b)
	c += costColour * int64(strain)
	gap := int64(a.score2 - b.score2)
	c += costFloat * gap * gap
	ac, aw := a.due()
	if bc, bw := b.due(); ac == bc {
		c += costUndue * int64(min(aw, bw))
	}
	away := j - i
	if gap == 0 {
		group := 0
		for k := range field {
			group += btoi(field[k].score2 == a.score2)
		}
		away -= group / 2
	}
	return c + costDistance*int64(max(away, -away))
}
