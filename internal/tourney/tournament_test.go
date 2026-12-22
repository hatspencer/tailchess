package tourney

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"tailchess/internal/chess"
)

func field(n int) []Player {
	ps := make([]Player, n)
	for i := range ps {
		ps[i] = Player{ID: fmt.Sprintf("p%d", i+1), Name: fmt.Sprintf("Player %d", i+1)}
	}
	return ps
}

func start(t *testing.T, cfg Config, n int) *Tournament {
	t.Helper()
	tr, err := New(cfg, field(n))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func next(t *testing.T, tr *Tournament) []Pairing {
	t.Helper()
	ps, err := tr.NextRound()
	if err != nil {
		t.Fatalf("round %d: %v", tr.Round()+1, err)
	}
	return ps
}

func report(t *testing.T, tr *Tournament, board int, r chess.Result) {
	t.Helper()
	if err := tr.Report(tr.Round(), board, r); err != nil {
		t.Fatal(err)
	}
}

// finish reports every open game of the round, replays too.
func finish(t *testing.T, tr *Tournament, result func(Pairing) chess.Result) {
	t.Helper()
	for !tr.RoundDone() {
		for _, p := range tr.Pairings(tr.Round()) {
			if open(p) {
				report(t, tr, p.Board, result(p))
			}
		}
	}
}

func whiteWins(Pairing) chess.Result { return chess.WhiteWins }

func randomResult(rng *rand.Rand) func(Pairing) chess.Result {
	return func(Pairing) chess.Result { return chess.Result(1 + rng.IntN(3)) }
}

// favourite lets the better seed win; fields are seeded p1, p2, ...
func favourite(tr *Tournament) func(Pairing) chess.Result {
	return func(p Pairing) chess.Result {
		if tr.index[p.White] < tr.index[p.Black] {
			return chess.WhiteWins
		}
		return chess.BlackWins
	}
}

func row(t *testing.T, tr *Tournament, id string) Standing {
	t.Helper()
	for _, s := range tr.Standings() {
		if s.PlayerID == id {
			return s
		}
	}
	t.Fatalf("no row for %s", id)
	return Standing{}
}

func TestNewValidates(t *testing.T) {
	for _, f := range []Format{RoundRobin, Knockout, Swiss} {
		lo, hi := Limits(f)
		for n := 0; n <= hi+1; n++ {
			_, err := New(Config{Format: f}, field(n))
			if want := n >= lo && n <= hi; (err == nil) != want {
				t.Errorf("%s with %d players: %v", f, n, err)
			}
		}
	}
	bad := map[string]func(*Config, []Player){
		"format":        func(c *Config, _ []Player) { c.Format = "ladder" },
		"rounds":        func(c *Config, _ []Player) { c.Rounds = -1 },
		"duplicate":     func(_ *Config, p []Player) { p[1].ID = p[0].ID },
		"empty ID":      func(_ *Config, p []Player) { p[1].ID = "" },
		"negative seed": func(_ *Config, p []Player) { p[1].Seed = -1 },
	}
	for name, spoil := range bad {
		cfg, ps := Config{Format: Swiss}, field(4)
		spoil(&cfg, ps)
		if _, err := New(cfg, ps); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSeedsAreRenumbered(t *testing.T) {
	ps := field(5)
	ps[1].Seed, ps[3].Seed, ps[4].Seed = 7, 2, 7
	tr, err := New(Config{Format: Swiss}, ps)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i, p := range tr.Players() {
		got = append(got, p.ID)
		if p.Seed != i+1 {
			t.Errorf("%s has seed %d at place %d", p.ID, p.Seed, i+1)
		}
	}
	if want := []string{"p4", "p2", "p5", "p1", "p3"}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

func TestRounds(t *testing.T) {
	for _, c := range []struct {
		cfg     Config
		n, want int
	}{
		{Config{Format: RoundRobin}, 3, 3},
		{Config{Format: RoundRobin}, 6, 5},
		{Config{Format: RoundRobin, Double: true, Rounds: 1}, 6, 10},
		{Config{Format: Knockout}, 3, 2},
		{Config{Format: Knockout}, 8, 3},
		{Config{Format: Knockout}, 9, 4},
		{Config{Format: Swiss}, 4, 2},
		{Config{Format: Swiss}, 5, 3},
		{Config{Format: Swiss}, 16, 4},
		{Config{Format: Swiss, Rounds: 5}, 16, 5},
		{Config{Format: Swiss, Rounds: 99}, 6, 5},
	} {
		if got := start(t, c.cfg, c.n).Rounds(); got != c.want {
			t.Errorf("%+v with %d players: %d rounds, want %d", c.cfg, c.n, got, c.want)
		}
	}
}

func TestReportErrors(t *testing.T) {
	tr := start(t, Config{Format: Knockout}, 3) // p1 has a bye on board 1
	if err := tr.Report(1, 1, chess.Draw); !errors.Is(err, ErrNoGame) {
		t.Errorf("before the first round: %v", err)
	}
	next(t, tr)
	for _, c := range []struct {
		round, board int
		r            chess.Result
		want         error
	}{
		{0, 2, chess.Draw, ErrNoGame},
		{2, 2, chess.Draw, ErrNoGame},
		{1, 0, chess.Draw, ErrNoGame},
		{1, 3, chess.Draw, ErrNoGame},
		{1, 1, chess.Draw, ErrBye},
		{1, 2, chess.InProgress, ErrResult},
		{1, 2, chess.Result(9), ErrResult},
		{1, 2, chess.WhiteWins, nil},
		{1, 2, chess.WhiteWins, ErrReported},
	} {
		if err := tr.Report(c.round, c.board, c.r); !errors.Is(err, c.want) {
			t.Errorf("Report(%d, %d, %v) = %v, want %v", c.round, c.board, c.r, err, c.want)
		}
	}
}

func TestNextRoundErrorsAndCopies(t *testing.T) {
	tr := start(t, Config{Format: RoundRobin}, 3)
	if _, ok := tr.Winner(); ok || tr.Round() != 0 || tr.Over() {
		t.Error("a new tournament is not at round 0")
	}
	ps := next(t, tr)
	if _, err := tr.NextRound(); !errors.Is(err, ErrRoundOn) {
		t.Errorf("with open games: %v", err)
	}
	ps[0].White = "mallory"
	tr.Pairings(1)[0].White = "mallory"
	if tr.Pairings(1)[0].White == "mallory" {
		t.Error("callers can change the pairings")
	}
	for !tr.Over() {
		finish(t, tr, whiteWins)
		if !tr.Over() {
			next(t, tr)
		}
	}
	if _, err := tr.NextRound(); !errors.Is(err, ErrOver) {
		t.Errorf("after the end: %v", err)
	}
	if tr.Pairings(0) != nil || tr.Pairings(4) != nil {
		t.Error("pairings of rounds that do not exist")
	}
}

func TestWithdrawRoundRobin(t *testing.T) {
	tr := start(t, Config{Format: RoundRobin}, 4) // round 1: p1-p4, p2-p3
	next(t, tr)
	tr.Withdraw("nobody")
	tr.Withdraw("p4")
	tr.Withdraw("p4")
	if p := tr.Pairings(1)[0]; p.White != "p1" || p.Result != chess.WhiteWins {
		t.Fatalf("the open game was not forfeited: %+v", p)
	}
	report(t, tr, 2, chess.BlackWins) // p3
	for round := 2; round <= 3; round++ {
		ps := next(t, tr)
		if len(ps) != 2 || ps[0].Bye || !ps[1].Bye || slices.ContainsFunc(ps, func(p Pairing) bool { return p.Has("p4") }) {
			t.Fatalf("round %d: %+v", round, ps)
		}
		finish(t, tr, favourite(tr))
	}
	// p1 beats p4, p2, p3; p2 loses to p3 and p1; both p2 and p3 have a walkover.
	st := tr.Standings()
	if st[0].PlayerID != "p1" || st[0].Score2 != 6 || st[1].PlayerID != "p3" || st[1].Score2 != 4 {
		t.Errorf("standings %+v", st)
	}
	if last := st[3]; last.PlayerID != "p4" || !last.Withdrawn || last.Losses != 1 {
		t.Errorf("last row %+v", last)
	}
}

func TestWithdrawnRankLastAndLastPlayerWins(t *testing.T) {
	for _, f := range []Format{RoundRobin, Swiss, Knockout} {
		tr := start(t, Config{Format: f}, 4)
		next(t, tr)
		finish(t, tr, favourite(tr))
		for _, id := range []string{"p1", "p2", "p3"} {
			tr.Withdraw(id)
		}
		want := "p4"
		if f == Knockout {
			want = "p2" // p3 and p4 are out: the withdrawal of p1 already decides it
		}
		if w, ok := tr.Winner(); !ok || w != want {
			t.Errorf("%s: winner %q %v, want %s", f, w, ok, want)
		}
	}
}

func TestWithdrawSwiss(t *testing.T) {
	tr := start(t, Config{Format: Swiss, Rounds: 4}, 8)
	next(t, tr)
	tr.Withdraw("p8")
	finish(t, tr, favourite(tr))
	for !tr.Over() {
		ps := next(t, tr)
		if len(ps) != 4 || !ps[3].Bye {
			t.Fatalf("7 players left: %+v", ps)
		}
		if slices.ContainsFunc(ps, func(p Pairing) bool { return p.Has("p8") }) {
			t.Fatal("a withdrawn player was paired")
		}
		finish(t, tr, favourite(tr))
	}
}
