package tourney

import (
	"cmp"
	"slices"

	"tailchess/internal/chess"
)

// Standing is one row of the table.
type Standing struct {
	// Rank counts from 1. Players who are equal on everything but the seed share a rank,
	// and the next rank skips: 1, 2, 3, 3, 5.
	Rank     int    `json:"rank"`
	PlayerID string `json:"player_id"`
	Name     string `json:"name"`
	Seed     int    `json:"seed"`
	Score2   int    `json:"score2"` // points times two, byes included
	Played   int    `json:"played"` // finished games; a bye is not a game
	Wins     int    `json:"wins"`
	Draws    int    `json:"draws"`
	Losses   int    `json:"losses"`
	Byes     int    `json:"byes"`
	// The tiebreaks of round robin and Swiss, in points. A bye adds nothing to them.
	SonnebornBerger float64 `json:"sonneborn_berger"` // scores of the beaten, half those of the drawn
	Buchholz        float64 `json:"buchholz"`         // scores of all opponents
	Direct          float64 `json:"direct"`           // round robin: points among those level so far
	// TiesWon is how many knockout rounds the player got through, byes included.
	TiesWon    int  `json:"ties_won"`
	Eliminated bool `json:"eliminated"` // knockout only: lost a tie or withdrew
	Withdrawn  bool `json:"withdrawn"`
}

// points2 is what a pairing gives its two sides, in half points.
func points2(p Pairing) (white, black int) {
	switch {
	case p.Bye:
		return ByePoints2, 0
	case p.Result == chess.WhiteWins:
		return 2, 0
	case p.Result == chess.BlackWins:
		return 0, 2
	case p.Result == chess.Draw:
		return 1, 1
	}
	return 0, 0
}

// Standings is the table with the games finished so far, best first.
//
// Round robin: score, Sonneborn–Berger, direct encounter, wins. Swiss: score, Buchholz,
// Sonneborn–Berger, wins. In both, those who withdrew come after everybody who did not.
// Knockout: the round reached, then those still in before those who are out. The seed
// orders the players who share a rank.
func (t *Tournament) Standings() []Standing {
	rows := make([]Standing, len(t.players))
	for i, p := range t.players {
		rows[i] = Standing{PlayerID: p.ID, Name: p.Name, Seed: p.Seed, Withdrawn: t.withdrawn[i]}
	}
	t.score(rows)

	var order []func(a, b *Standing) int
	desc := func(v func(*Standing) float64) func(a, b *Standing) int {
		return func(a, b *Standing) int { return cmp.Compare(v(b), v(a)) }
	}
	wins := desc(func(s *Standing) float64 { return float64(s.Wins) })
	score := desc(func(s *Standing) float64 { return float64(s.Score2) })
	sb := desc(func(s *Standing) float64 { return s.SonnebornBerger })
	present := func(a, b *Standing) int { return cmp.Compare(btoi(a.Withdrawn), btoi(b.Withdrawn)) }
	switch t.cfg.Format {
	case Knockout:
		won, lost := t.ties()
		for i := range rows {
			rows[i].TiesWon = won[i]
			rows[i].Eliminated = lost[i] || t.withdrawn[i]
		}
		order = []func(a, b *Standing) int{
			desc(func(s *Standing) float64 { return float64(s.TiesWon) }),
			func(a, b *Standing) int { return cmp.Compare(btoi(a.Eliminated), btoi(b.Eliminated)) },
		}
	case RoundRobin:
		order = []func(a, b *Standing) int{present, score, sb}
		t.direct(rows, order)
		order = append(order, desc(func(s *Standing) float64 { return s.Direct }), wins)
	default:
		order = []func(a, b *Standing) int{
			present, score, desc(func(s *Standing) float64 { return s.Buchholz }), sb, wins,
		}
	}

	slices.SortStableFunc(rows, func(a, b Standing) int { return compare(order, &a, &b) })
	for i := range rows {
		rows[i].Rank = i + 1
		if i > 0 && compare(order, &rows[i-1], &rows[i]) == 0 {
			rows[i].Rank = rows[i-1].Rank
		}
	}
	return rows
}

func compare(order []func(a, b *Standing) int, a, b *Standing) int {
	for _, f := range order {
		if c := f(a, b); c != 0 {
			return c
		}
	}
	return 0
}

// score fills in the counts, and then the tiebreaks that need everybody's score. Rows are
// still in seed order here and in direct.
func (t *Tournament) score(rows []Standing) {
	for _, ps := range t.rounds {
		for _, p := range ps {
			w := &rows[t.index[p.White]]
			ws, bs := points2(p)
			w.Score2 += ws
			switch {
			case p.Bye:
				w.Byes++
			case !open(p):
				b := &rows[t.index[p.Black]]
				b.Score2 += bs
				w.count(ws)
				b.count(bs)
			}
		}
	}
	for _, ps := range t.rounds {
		for _, p := range ps {
			if p.Bye || open(p) {
				continue
			}
			w, b := &rows[t.index[p.White]], &rows[t.index[p.Black]]
			ws, bs := points2(p)
			// Multiples of a quarter: exact in a float64, so equal means equal.
			w.Buchholz += float64(b.Score2) / 2
			b.Buchholz += float64(w.Score2) / 2
			w.SonnebornBerger += float64(ws*b.Score2) / 4
			b.SonnebornBerger += float64(bs*w.Score2) / 4
		}
	}
}

func (s *Standing) count(points2 int) {
	s.Played++
	switch points2 {
	case 2:
		s.Wins++
	case 1:
		s.Draws++
	default:
		s.Losses++
	}
}

// direct adds up the points from the games between players who are level on order.
func (t *Tournament) direct(rows []Standing, order []func(a, b *Standing) int) {
	for _, ps := range t.rounds {
		for _, p := range ps {
			if p.Bye {
				continue
			}
			w, b := &rows[t.index[p.White]], &rows[t.index[p.Black]]
			if compare(order, w, b) != 0 {
				continue
			}
			ws, bs := points2(p)
			w.Direct += float64(ws) / 2
			b.Direct += float64(bs) / 2
		}
	}
}

// Winner is who won, once the tournament is over. When the first place is shared on every
// tiebreak, the better seed has it.
func (t *Tournament) Winner() (playerID string, ok bool) {
	if !t.Over() {
		return "", false
	}
	return t.Standings()[0].PlayerID, true
}
