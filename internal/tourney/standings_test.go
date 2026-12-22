package tourney

import (
	"testing"

	"tailchess/internal/chess"
)

// play runs a tournament from a table of results, keyed "white black".
func play(t *testing.T, tr *Tournament, results map[string]chess.Result) {
	t.Helper()
	for !tr.Over() {
		next(t, tr)
		finish(t, tr, func(p Pairing) chess.Result {
			r, ok := results[p.White+" "+p.Black]
			if !ok {
				t.Fatalf("no result for %s against %s in round %d", p.White, p.Black, p.Round)
			}
			return r
		})
	}
}

type wantRow struct {
	id                   string
	rank, score2         int
	sb, buchholz, direct float64
}

func checkTable(t *testing.T, tr *Tournament, want []wantRow) {
	t.Helper()
	for i, s := range tr.Standings() {
		got := wantRow{s.PlayerID, s.Rank, s.Score2, s.SonnebornBerger, s.Buchholz, s.Direct}
		if got != want[i] {
			t.Errorf("row %d: got %+v, want %+v", i+1, got, want[i])
		}
	}
}

func TestRoundRobinTiebreaks(t *testing.T) {
	// Berger, four players: 1-4 2-3 / 4-3 1-2 / 2-4 3-1.
	// p1: beats p4, draws p2, loses to p3 = 1.5. p2: draws p1, beats p3, draws p4 = 2.
	// p3: loses to p2, beats p4 and p1 = 2.      p4: draws p2 = 0.5.
	tr := start(t, Config{Format: RoundRobin}, 4)
	play(t, tr, map[string]chess.Result{
		"p1 p4": chess.WhiteWins, "p2 p3": chess.WhiteWins,
		"p4 p3": chess.BlackWins, "p1 p2": chess.Draw,
		"p2 p4": chess.Draw, "p3 p1": chess.WhiteWins,
	})
	checkTable(t, tr, []wantRow{
		{"p2", 1, 4, 1.5/2 + 2 + 0.5/2, 4, 0}, // SB 3
		{"p3", 2, 4, 0.5 + 1.5, 4, 0},         // SB 2
		{"p1", 3, 3, 0.5 + 2.0/2, 4.5, 0},
		{"p4", 4, 1, 2.0 / 2, 5.5, 0},
	})
}

func TestRoundRobinSharedRanks(t *testing.T) {
	// p1 beats p3 and p4: 2, SB 1+1 = 2.    p2 beats p1, draws p3 and p4: 2, SB 2+0.5+0.5 = 3.
	// p3 draws p2 and p4: 1, SB 1+0.5.      p4 draws p2 and p3: 1, SB 1.5: level, drew direct.
	tr := start(t, Config{Format: RoundRobin}, 4)
	play(t, tr, map[string]chess.Result{
		"p1 p4": chess.WhiteWins, "p2 p3": chess.Draw,
		"p4 p3": chess.Draw, "p1 p2": chess.BlackWins,
		"p2 p4": chess.Draw, "p3 p1": chess.BlackWins,
	})
	checkTable(t, tr, []wantRow{
		{"p2", 1, 4, 3, 4, 0},
		{"p1", 2, 4, 2, 4, 0},
		{"p3", 3, 2, 1.5, 5, 0.5},
		{"p4", 3, 2, 1.5, 5, 0.5}, // level on everything but the seed
	})

	// Three players in a circle with byes: 2-3 / 3-1 / 1-2 are the games of the table.
	tr = start(t, Config{Format: RoundRobin}, 3)
	play(t, tr, map[string]chess.Result{
		"p2 p3": chess.WhiteWins, "p3 p1": chess.WhiteWins, "p1 p2": chess.WhiteWins,
	})
	checkTable(t, tr, []wantRow{
		{"p1", 1, 4, 2, 4, 1}, {"p2", 1, 4, 2, 4, 1}, {"p3", 1, 4, 2, 4, 1},
	})
	if w, ok := tr.Winner(); !ok || w != "p1" {
		t.Errorf("a shared first place goes to the better seed, not %q", w)
	}
}

// The direct encounter outranks the seed. The games are made by hand such that p4 and p2 are
// level on score and Sonneborn–Berger while p4 won their game.
func TestDirectEncounterDecides(t *testing.T) {
	tr := start(t, Config{Format: RoundRobin}, 5)
	game := func(w, b string, r chess.Result) []Pairing {
		return []Pairing{{White: w, Black: b, Result: r}}
	}
	tr.rounds = [][]Pairing{
		game("p4", "p2", chess.WhiteWins), // p4 1
		game("p2", "p1", chess.WhiteWins), // p2 1
		game("p2", "p3", chess.WhiteWins), // p2 2
		game("p4", "p5", chess.WhiteWins), // p4 2
		game("p1", "p3", chess.WhiteWins), // p1 1
		game("p3", "p5", chess.WhiteWins), // p3 1
	}
	// SB p2 = p1 + p3 = 2, SB p4 = p2 + p5 = 2.
	st := tr.Standings()
	if st[0].PlayerID != "p4" || st[1].PlayerID != "p2" || st[1].Rank != 2 ||
		st[0].SonnebornBerger != 2 || st[1].SonnebornBerger != 2 || st[0].Direct != 1 {
		t.Errorf("standings %+v", st)
	}
}

func TestSwissTiebreaks(t *testing.T) {
	// Round 1: 1-3, 2-4 and p5 has the bye. The favourites win throughout.
	// Round 2: p1 p2 p5 have 1, p3 p4 have 0; p4 has the bye.
	tr := start(t, Config{Format: Swiss, Rounds: 2}, 5)
	next(t, tr)
	finish(t, tr, favourite(tr))
	ps := next(t, tr)
	if p := ps[2]; !p.Bye || p.White != "p4" {
		t.Fatalf("round 2: %+v", ps)
	}
	if !ps[0].Has("p1") || !ps[0].Has("p2") || !ps[1].Has("p5") || !ps[1].Has("p3") {
		t.Fatalf("round 2: %+v", ps)
	}
	finish(t, tr, favourite(tr))
	// p1 2 (beat p3 1, p2 1). p2 1 (lost to p1 2, beat p4 1). p3 1 (lost to p1 2, beat p5 1).
	// p4 1 (lost to p2 1, bye). p5 1 (bye, lost to p3 1).
	checkTable(t, tr, []wantRow{
		{"p1", 1, 4, 2, 2, 0},
		{"p2", 2, 2, 1, 3, 0},
		{"p3", 2, 2, 1, 3, 0},
		{"p4", 4, 2, 0, 1, 0},
		{"p5", 4, 2, 0, 1, 0},
	})
}
