package tourney

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"testing"

	"tailchess/internal/chess"
)

func reload(t *testing.T, tr *Tournament) *Tournament {
	t.Helper()
	b, err := json.Marshal(tr.State())
	if err != nil {
		t.Fatal(err)
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	got, err := Restore(s)
	if err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	if !reflect.DeepEqual(got, tr) {
		t.Fatalf("the round trip changed the tournament\n%s", b)
	}
	return got
}

// Random tournaments of every format, with draws and withdrawals, saved and restored after
// every step: each state that the rules reach must be accepted.
func TestStateRoundTrip(t *testing.T) {
	for _, f := range []Format{RoundRobin, Knockout, Swiss} {
		lo, hi := Limits(f)
		for n := lo; n <= hi; n++ {
			for run := range 12 {
				rng := rand.New(rand.NewPCG(uint64(n), uint64(run)))
				tr := start(t, Config{Format: f, Double: run%3 == 0, RandSeed: rng.Uint64()}, n)
				result := randomResult(rng)
				leave := func() {
					if run%2 == 1 && rng.IntN(6) == 0 {
						tr.Withdraw(tr.players[rng.IntN(n)].ID)
						tr = reload(t, tr)
					}
				}
				for !tr.Over() {
					if tr.RoundDone() {
						next(t, tr)
					}
					tr = reload(t, tr)
					for _, p := range tr.Pairings(tr.Round()) {
						if open(p) && tr.Report(p.Round, p.Board, result(p)) == nil {
							tr = reload(t, tr)
						}
						leave()
					}
				}
				if w, ok := tr.Winner(); !ok || tr.withdrawn[tr.index[w]] {
					t.Errorf("%s n=%d run %d: winner %q %v", f, n, run, w, ok)
				}
			}
		}
	}
}

func TestStateIsACopy(t *testing.T) {
	tr := start(t, Config{Format: Knockout}, 4)
	next(t, tr)
	s := tr.State()
	s.Rounds[0][0].White, s.Players[0].ID = "mallory", "mallory"
	r, err := Restore(tr.State())
	if err != nil {
		t.Fatal(err)
	}
	report(t, r, 1, chess.WhiteWins)
	if p := tr.Pairings(1)[0]; p.White != "p1" || !open(p) {
		t.Error("a state shares memory with its tournament")
	}
}

func TestRestoreRefuses(t *testing.T) {
	knockout := func() State { // round 2 of 3, with one replay in round 1
		tr := start(t, Config{Format: Knockout}, 8)
		next(t, tr)
		report(t, tr, 1, chess.Draw)
		finish(t, tr, whiteWins)
		next(t, tr)
		return tr.State()
	}
	for name, spoil := range map[string]func(*State){
		"version":            func(s *State) { s.Version = 2 },
		"no players":         func(s *State) { s.Players = nil },
		"unknown withdrawal": func(s *State) { s.Withdrawn = []string{"x"} },
		"double withdrawal":  func(s *State) { s.Withdrawn = []string{"p8", "p8"} },
		"withdrawn at board": func(s *State) { s.Withdrawn = []string{s.Rounds[1][0].White} },
		"open early round":   func(s *State) { s.Rounds[0][1].Result = chess.InProgress },
		"changed result":     func(s *State) { s.Rounds[0][1].Result = chess.BlackWins },
		"bad result":         func(s *State) { s.Rounds[0][1].Result = 77 },
		"wrong round":        func(s *State) { s.Rounds[1][0].Round = 1 },
		"wrong board":        func(s *State) { s.Rounds[1][0].Board = 2 },
		"unknown player":     func(s *State) { s.Rounds[1][0].White = "x" },
		"self play":          func(s *State) { s.Rounds[1][0].White = s.Rounds[1][0].Black },
		"unearned bye": func(s *State) {
			s.Rounds[1][0].Black, s.Rounds[1][0].Bye, s.Rounds[1][0].Result = "", true, chess.WhiteWins
		},
		"empty round":    func(s *State) { s.Rounds[1] = nil },
		"missing tie":    func(s *State) { s.Rounds[1] = s.Rounds[1][:1] },
		"missing replay": func(s *State) { s.Rounds[0] = s.Rounds[0][:4] },
		"second replay":  func(s *State) { s.Rounds[0] = append(s.Rounds[0], s.Rounds[0][4]) },
		"replay of a win": func(s *State) {
			s.Rounds[0][4].TieOf = 2
		},
		"too many rounds": func(s *State) { s.Rounds = append(s.Rounds, s.Rounds...) },
	} {
		s := knockout()
		if _, err := Restore(s); err != nil {
			t.Fatal(err)
		}
		spoil(&s)
		if _, err := Restore(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func FuzzRestore(f *testing.F) {
	for i, format := range []Format{RoundRobin, Knockout, Swiss} {
		tr, err := New(Config{Format: format}, field(5+i))
		if err != nil {
			f.Fatal(err)
		}
		for range 2 {
			ps, _ := tr.NextRound()
			for _, p := range ps {
				_ = tr.Report(p.Round, p.Board, chess.Draw)
			}
			for _, p := range tr.Pairings(tr.Round()) {
				_ = tr.Report(p.Round, p.Board, chess.WhiteWins)
			}
		}
		b, _ := json.Marshal(tr.State())
		f.Add(b)
		tr.Withdraw("p2")
		b, _ = json.Marshal(tr.State())
		f.Add(b)
	}
	f.Add([]byte(`{"version":1}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		var s State
		if json.Unmarshal(b, &s) != nil {
			return
		}
		tr, err := Restore(s)
		if err != nil {
			return
		}
		// What is accepted can be played to the end.
		tr.Standings()
		for !tr.Over() {
			if tr.RoundDone() {
				next(t, tr)
			}
			finish(t, tr, func(p Pairing) chess.Result { return chess.Result(1 + (p.Board+p.Round)%3) })
		}
		if _, ok := tr.Winner(); !ok {
			t.Error("over without a winner")
		}
	})
}
