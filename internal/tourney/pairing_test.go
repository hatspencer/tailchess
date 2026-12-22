package tourney

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"tailchess/internal/chess"
)

func TestBergerTables(t *testing.T) {
	for n := 3; n <= 10; n++ {
		for _, double := range []bool{false, true} {
			tr := start(t, Config{Format: RoundRobin, Double: double}, n)
			met, diff, byes := map[[2]string]int{}, map[string]int{}, map[string]int{}
			for !tr.Over() {
				ps := next(t, tr)
				if len(ps) != (n+1)/2 {
					t.Fatalf("n=%d: %d boards", n, len(ps))
				}
				seen := map[string]bool{"": true}
				for i, p := range ps {
					if p.Board != i+1 || p.Round != tr.Round() || p.Bye != (n%2 == 1 && i == len(ps)-1) {
						t.Fatalf("n=%d: %+v at place %d", n, p, i)
					}
					if seen[p.White] || (!p.Bye && seen[p.Black]) {
						t.Fatalf("n=%d round %d: a player is paired twice", n, p.Round)
					}
					seen[p.White], seen[p.Black] = true, true
					if p.Bye {
						byes[p.White]++
						continue
					}
					met[[2]string{p.White, p.Black}]++
					diff[p.White]++
					diff[p.Black]--
				}
				finish(t, tr, whiteWins)
			}
			for i, a := range tr.Players() {
				if d := diff[a.ID]; d > 1 || d < -1 || ((double || n%2 == 1) && d != 0) {
					t.Errorf("n=%d double=%v: %s has colour balance %d", n, double, a.ID, d)
				}
				if byes[a.ID] != n%2*(1+btoi(double)) {
					t.Errorf("n=%d: %s has %d byes", n, a.ID, byes[a.ID])
				}
				for _, b := range tr.Players()[i+1:] {
					ab, ba := met[[2]string{a.ID, b.ID}], met[[2]string{b.ID, a.ID}]
					if ab+ba != 1+btoi(double) || (double && ab != ba) {
						t.Errorf("n=%d double=%v: %s-%s %d and %d times", n, double, a.ID, b.ID, ab, ba)
					}
				}
			}
		}
	}
}

// The published table for 5 or 6 players.
func TestBergerPublishedTable(t *testing.T) {
	want := [][]string{
		{"1-6", "2-5", "3-4"}, {"6-4", "5-3", "1-2"}, {"2-6", "3-1", "4-5"}, {"6-5", "1-4", "2-3"}, {"3-6", "4-2", "5-1"},
	}
	tr := start(t, Config{Format: RoundRobin}, 6)
	for _, w := range want {
		var got []string
		for _, p := range next(t, tr) {
			got = append(got, fmt.Sprintf("%s-%s", p.White[1:], p.Black[1:]))
		}
		if !slices.Equal(got, w) {
			t.Errorf("round %d: %v, want %v", tr.Round(), got, w)
		}
		finish(t, tr, whiteWins)
	}
}

func TestSwissFirstRound(t *testing.T) {
	flipped := map[bool]bool{}
	for seed := range uint64(20) {
		tr := start(t, Config{Format: Swiss, RandSeed: seed}, 9)
		ps := next(t, tr)
		for i, p := range ps[:4] {
			hi, lo := fmt.Sprintf("p%d", i+1), fmt.Sprintf("p%d", i+5)
			if !p.Has(hi) || !p.Has(lo) {
				t.Fatalf("board %d: %+v", i+1, p)
			}
			if (p.White == hi) != ((ps[0].White == "p1") == (i%2 == 0)) {
				t.Errorf("colours do not alternate down the boards: %+v", ps)
			}
		}
		if !ps[4].Bye || ps[4].White != "p9" {
			t.Errorf("bye: %+v", ps[4])
		}
		flipped[ps[0].White == "p1"] = true
	}
	if len(flipped) != 2 {
		t.Error("RandSeed never changes the colour of the top seed")
	}
}

// pairable says whether the players can be paired without a rematch and, with strict, within
// the colour rules. It is written without the cost model, to check it.
func pairable(hs []history, strict bool) bool {
	if len(hs) == 0 {
		return true
	}
	a := hs[0]
	for j := 1; j < len(hs); j++ {
		b := hs[j]
		if a.met&(1<<b.pos) != 0 {
			continue
		}
		if strict && a.strain(1)+b.strain(-1) > 0 && a.strain(-1)+b.strain(1) > 0 {
			continue
		}
		if pairable(slices.Delete(slices.Clone(hs[1:]), j-1, j), strict) {
			return true
		}
	}
	return false
}

// possible is pairable for a field with a bye to give to somebody without one.
func possible(hs []history, strict bool) bool {
	if len(hs)%2 == 0 {
		return pairable(hs, strict)
	}
	for i, h := range hs {
		if h.byes == 0 && pairable(slices.Delete(slices.Clone(hs), i, i+1), strict) {
			return true
		}
	}
	return false
}

func TestSwissSimulations(t *testing.T) {
	runs := 60
	if testing.Short() {
		runs = 10
	}
	for n := 4; n <= 16; n++ {
		for run := range runs {
			rng := rand.New(rand.NewPCG(uint64(n), uint64(run)))
			cfg := Config{Format: Swiss, RandSeed: uint64(run)}
			if run%2 == 1 {
				cfg.Rounds = 1 + rng.IntN(n-1)
			}
			tr := start(t, cfg, n)
			auto := cfg.Rounds == 0
			for !tr.Over() {
				before := tr.histories()
				ps := next(t, tr)
				seen := map[string]bool{}
				rematch, strained := false, false
				for i, p := range ps {
					if p.Board != i+1 || seen[p.White] || (!p.Bye && seen[p.Black]) {
						t.Fatalf("n=%d: %+v", n, ps)
					}
					seen[p.White] = true
					w := before[tr.index[p.White]]
					if p.Bye {
						if w.byes > 0 {
							t.Fatalf("n=%d round %d: a second bye for %s", n, p.Round, p.White)
						}
						continue
					}
					seen[p.Black] = true
					b := before[tr.index[p.Black]]
					rematch = rematch || w.met&(1<<b.pos) != 0
					strained = strained || w.strain(1)+b.strain(-1) > 0
				}
				if len(seen) != n {
					t.Fatalf("n=%d: %d players paired", n, len(seen))
				}
				if rematch && (auto || possible(before, false)) {
					t.Errorf("n=%d run %d round %d: avoidable rematch", n, run, tr.Round())
				}
				if strained && (auto || (!rematch && possible(before, true))) {
					t.Errorf("n=%d run %d round %d: avoidable colour fault", n, run, tr.Round())
				}
				finish(t, tr, randomResult(rng))
			}
			if tr.Round() != tr.Rounds() {
				t.Errorf("n=%d: ended after round %d of %d", n, tr.Round(), tr.Rounds())
			}
		}
	}
}

func TestSwissPairsScoreGroups(t *testing.T) {
	tr := start(t, Config{Format: Swiss}, 8)
	next(t, tr)
	finish(t, tr, favourite(tr))
	for _, p := range next(t, tr) { // four winners, four losers
		if (tr.index[p.White] < 4) != (tr.index[p.Black] < 4) {
			t.Errorf("a winner meets a loser: %+v", p)
		}
	}
	finish(t, tr, favourite(tr))
	leaders := tr.Standings()[:2]
	if leaders[1].Score2 != 4 {
		t.Fatalf("two players should have two wins: %+v", leaders)
	}
	if p := next(t, tr)[0]; !p.Has(leaders[0].PlayerID) || !p.Has(leaders[1].PlayerID) {
		t.Errorf("the two leaders do not meet: %+v", p)
	}
}

func TestSwissDeterministic(t *testing.T) {
	play := func() State {
		tr := start(t, Config{Format: Swiss, RandSeed: 7, Rounds: 6}, 11)
		for !tr.Over() {
			next(t, tr)
			finish(t, tr, favourite(tr))
		}
		return tr.State()
	}
	if !reflect.DeepEqual(play(), play()) {
		t.Error("the same tournament was paired in two ways")
	}
}

func TestKnockoutBrackets(t *testing.T) {
	for n := 3; n <= 16; n++ {
		tr := start(t, Config{Format: Knockout}, n)
		size := tr.bracketSize()
		for !tr.Over() {
			ps := next(t, tr)
			in := size >> (tr.Round() - 1) // places in this round; favourites fill the top ones
			if len(ps) != in/2 {
				t.Fatalf("n=%d round %d: %d ties", n, tr.Round(), len(ps))
			}
			for i, p := range ps {
				w := tr.index[p.White] + 1
				if p.Board != i+1 {
					t.Errorf("n=%d: board %d at place %d", n, p.Board, i)
				}
				if p.Bye {
					if tr.Round() != 1 || w > size-n {
						t.Errorf("n=%d round %d: bye for seed %d", n, tr.Round(), w)
					}
					continue
				}
				b := tr.index[p.Black] + 1
				if w+b != in+1 {
					t.Errorf("n=%d round %d: seed %d meets %d", n, tr.Round(), w, b)
				}
				if (w < b) != (tr.Round()%2 == 1) {
					t.Errorf("n=%d round %d: seed %d has White against %d", n, tr.Round(), w, b)
				}
			}
			finish(t, tr, favourite(tr))
		}
		if w, ok := tr.Winner(); !ok || w != "p1" || tr.Round() != tr.Rounds() {
			t.Errorf("n=%d: winner %q %v after round %d", n, w, ok, tr.Round())
		}
		st := tr.Standings()
		if st[1].PlayerID != "p2" || st[1].Rank != 2 || st[2].Rank != 3 || (n > 3 && st[3].Rank != 3) || (n > 4 && st[4].Rank != 5) {
			t.Errorf("n=%d: standings %+v", n, st)
		}
	}
}

func TestKnockoutReplays(t *testing.T) {
	tr := start(t, Config{Format: Knockout}, 4) // p1-p4, p2-p3
	next(t, tr)
	report(t, tr, 1, chess.Draw)
	report(t, tr, 2, chess.Draw)
	ps := tr.Pairings(1)
	want := []Pairing{
		{Round: 1, Board: 3, White: "p4", Black: "p1", Replay: 1, TieOf: 1},
		{Round: 1, Board: 4, White: "p3", Black: "p2", Replay: 1, TieOf: 2},
	}
	if !slices.Equal(ps[2:], want) {
		t.Fatalf("replays %+v", ps)
	}
	if _, err := tr.NextRound(); err == nil {
		t.Error("the next round started with undecided ties")
	}
	if _, ok := tr.TieWinner(1, 1); ok {
		t.Error("an undecided tie has a winner")
	}
	report(t, tr, 3, chess.WhiteWins) // p4 wins the replay
	report(t, tr, 4, chess.Draw)      // p2 had Black in the replay
	if a, _ := tr.TieWinner(1, 1); a != "p4" {
		t.Errorf("tie 1 went to %q", a)
	}
	if b, _ := tr.TieWinner(1, 2); b != "p2" {
		t.Errorf("tie 2 went to %q", b)
	}
	if len(tr.Pairings(1)) != 4 {
		t.Error("a drawn replay made another replay")
	}
	ps = next(t, tr)
	if len(ps) != 1 || ps[0].White != "p4" || ps[0].Black != "p2" {
		t.Errorf("final %+v", ps)
	}
	if s := row(t, tr, "p4"); s.Played != 2 || s.Score2 != 3 || s.TiesWon != 1 || s.Eliminated {
		t.Errorf("p4: %+v", s)
	}
}

func TestKnockoutWithdrawals(t *testing.T) {
	// Before round 1: the opponent has a walkover; a tie without players leaves a gap.
	tr := start(t, Config{Format: Knockout}, 8) // 1-8 4-5 2-7 3-6
	for _, id := range []string{"p8", "p4", "p5"} {
		tr.Withdraw(id)
	}
	ps := next(t, tr)
	if len(ps) != 3 || !ps[0].Bye || ps[0].White != "p1" || ps[1].Board != 3 || ps[2].Board != 4 {
		t.Fatalf("round 1: %+v", ps)
	}
	finish(t, tr, favourite(tr))
	ps = next(t, tr) // p1 against the empty tie, p2-p3
	if len(ps) != 2 || !ps[0].Bye || ps[0].White != "p1" || !ps[1].Has("p2") || !ps[1].Has("p3") {
		t.Fatalf("round 2: %+v", ps)
	}
	// During a replay.
	report(t, tr, 2, chess.Draw)
	tr.Withdraw("p2")
	if w, _ := tr.TieWinner(2, 2); w != "p3" {
		t.Errorf("the tie went to %q", w)
	}
	next(t, tr)
	tr.Withdraw("p1")
	if w, ok := tr.Winner(); !ok || w != "p3" {
		t.Errorf("winner %q %v", w, ok)
	}
	if st := tr.Standings(); st[1].PlayerID != "p1" || st[1].Rank != 2 || !st[1].Eliminated {
		t.Errorf("standings %+v", st)
	}
}
