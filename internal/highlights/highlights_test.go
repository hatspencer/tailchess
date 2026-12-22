package highlights

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/match"
)

const (
	opera = "e4 e5 Nf3 d6 d4 Bg4 dxe5 Bxf3 Qxf3 dxe5 Bc4 Nf6 Qb3 Qe7 Nc3 c6 Bg5 b5 Nxb5 cxb5 " +
		"Bxb5+ Nbd7 O-O-O Rd8 Rxd7 Rxd7 Rd1 Qe6 Bxd7+ Nxd7 Qb8+ Nxb8 Rd8#"
	legal = "e4 e5 Nf3 d6 Bc4 Bg4 Nc3 g6 Nxe5 Bxd1 Bxf7+ Ke7 Nd5#"
	quiet = "e4 e5 Nf3 Nc6 Bb5 a6 Ba4 Nf6 O-O Be7 Re1 b5 Bb3 d6 c3 O-O h3 Na5 Bc2 c5 d4 Qc7"
	// A longer positional game.
	long = "d4 e6 Nf3 f5 c4 Nf6 Bg5 Be7 Nc3 O-O e3 b6 Bd3 Bb7 O-O Qe8 Qe2 Ne4 Bxe7 Nxc3 bxc3 Qxe7 " +
		"a4 Bxf3 Qxf3 Nc6 Rfb1 Rae8 Qh3 Rf6 f4 Na5 Qf3 d6 Re1 Qd7 e4 fxe4 Qxe4 g6 g3 Kf8 Kg2 Rf7 h4 d5"
)

// nodes keeps the tests independent of the speed of the machine.
var nodes = Options{Nodes: 4000}

func state(t testing.TB, fen, sans string) match.State {
	t.Helper()
	g := chess.NewGame()
	if fen != "" {
		var err error
		if g, err = chess.NewGameFEN(fen); err != nil {
			t.Fatal(err)
		}
	}
	s := match.State{StartFEN: fen}
	for _, san := range strings.Fields(sans) {
		if err := g.PushSAN(san); err != nil {
			t.Fatalf("%s: %v", san, err)
		}
		m, _ := g.LastMove()
		s.Moves = append(s.Moves, m.UCI())
	}
	return s
}

func find(t testing.TB, s match.State, o Options) []Moment {
	t.Helper()
	got, err := Find(context.Background(), s, o)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range got {
		t.Logf("%-6s %-7s %-10s %6.1f lead %d  %s", m.Number, m.SAN, m.Kind, m.Score, m.Lead, m.Note)
	}
	check(t, got, len(s.Moves))
	return got
}

// check examines what is true of each result.
func check(t testing.TB, got []Moment, plies int) {
	t.Helper()
	if !slices.IsSortedFunc(got, func(a, b Moment) int { return cmp.Compare(b.Score, a.Score) }) {
		t.Error("the moments are not ranked")
	}
	last := -1
	for _, m := range InGameOrder(got) {
		if m.Ply <= last || m.Ply >= plies || m.Lead < 0 || m.Lead > 3 || m.Ply-m.Lead <= last {
			t.Errorf("%s: ply %d with lead %d, after ply %d of %d", m.SAN, m.Ply, m.Lead, last, plies)
		}
		if m.Kind == "" || m.Note == "" || m.SAN == "" || m.Number == "" {
			t.Errorf("an empty field: %+v", m)
		}
		last = m.Ply
	}
}

func at(got []Moment, ply int) Moment {
	for _, m := range got {
		if m.Ply == ply {
			return m
		}
	}
	return Moment{}
}

func TestFamousGames(t *testing.T) {
	for _, c := range []struct {
		name, moves string
		want        []Moment
	}{
		{"opera", opera, []Moment{
			{Ply: 30, SAN: "Qb8+", Number: "16.", Kind: Sacrifice, Note: "Queen sacrifice, mate in 2"},
			{Ply: 32, SAN: "Rd8#", Number: "17.", Kind: Mate, Note: "Checkmate"},
		}},
		{"legal", legal, []Moment{
			{Ply: 8, SAN: "Nxe5", Number: "5.", Kind: Sacrifice, Note: "Queen sacrifice"},
			{Ply: 12, SAN: "Nd5#", Number: "7.", Kind: Mate, Note: "Checkmate"},
		}},
		{"fool", "f3 e5 g4 Qh4#", []Moment{
			{Ply: 3, SAN: "Qh4#", Number: "2...", By: chess.Black, Kind: Mate, Note: "Checkmate"},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := find(t, state(t, "", c.moves), nodes)
			for _, w := range c.want {
				m := at(got, w.Ply)
				m.Score, m.Lead = 0, 0
				if m != w {
					t.Errorf("got %+v, want %+v", m, w)
				}
			}
		})
	}
}

func TestKinds(t *testing.T) {
	for _, c := range []struct {
		name, fen, moves string
		ply              int
		kind             Kind
		note             string
	}{
		{"hanging queen", "4k3/8/8/3q4/8/4N3/3P4/4K3 w - - 0 1", "Nxd5", 0, Tactic, "Wins the queen"},
		{"promotion", "8/P6k/8/8/8/8/8/K7 w - - 0 1", "a8=Q", 0, Promotion, "Promotes to a queen"},
		{"underpromotion", "8/2q1P1k1/8/8/8/8/7P/K7 w - - 0 1", "e8=N+", 0, Promotion, "Underpromotes to a knight"},
		{"en passant is a pawn", "4k3/8/8/8/2p5/8/3P4/4K3 w - - 0 1", "d4 cxd3", 1, Capture, "Takes the pawn"},
		{"black to move", "k7/8/8/3Q4/8/2n5/8/4K3 b - - 0 1", "Nxd5", 0, Tactic, "Wins the queen"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if m := at(find(t, state(t, c.fen, c.moves), nodes), c.ply); m.Kind != c.kind || m.Note != c.note {
				t.Errorf("got %+v, want %s, %s", m, c.kind, c.note)
			}
		})
	}
}

// The answer to a queen sacrifice that mates wins the queen, but it is no highlight.
func TestBaitIsNoTactic(t *testing.T) {
	for _, o := range []Options{nodes, {Budget: 1}} {
		if m := at(find(t, state(t, "", opera), o), 31); m.Kind != "" {
			t.Errorf("got %+v", m)
		}
	}
}

// An equal trade wins nothing and gives nothing away.
func TestTradeIsNoTactic(t *testing.T) {
	for _, m := range find(t, state(t, "", "e4 d5 exd5 Qxd5 Nc3 Qa5 d4 Nf6 Nf3 Bf5 Bc4 e6"), nodes) {
		if !m.Kind.filler() && m.Kind != OnlyMove {
			t.Errorf("%s is a %s", m.SAN, m.Kind)
		}
	}
}

func TestQuietGame(t *testing.T) {
	for _, moves := range []string{quiet, "e4", "e4 e5"} {
		got := find(t, state(t, "", moves), nodes)
		if len(got) == 0 || len(got) > DefaultTop {
			t.Errorf("%d moments", len(got))
		}
		for _, m := range got {
			if m.Kind == Mate || m.Kind == Sacrifice || strings.HasPrefix(m.SAN, "O-O") {
				t.Errorf("%s is a %s", m.SAN, m.Kind)
			}
		}
	}
}

func TestTop(t *testing.T) {
	s := state(t, "", opera)
	all := find(t, s, nodes)
	one := find(t, s, Options{Top: 1, Nodes: nodes.Nodes})
	if len(one) != 1 || one[0].Ply != all[0].Ply {
		t.Errorf("top 1 is %+v, the best of all is %+v", one, all[0])
	}
}

func TestEmptyAndBadGames(t *testing.T) {
	if got, err := Find(context.Background(), match.State{}, nodes); err != nil || len(got) != 0 {
		t.Errorf("no moves: %v %v", got, err)
	}
	if _, err := Find(context.Background(), match.State{Moves: []string{"e2e5"}}, nodes); !errors.Is(err, chess.ErrIllegalMove) {
		t.Errorf("an illegal move: %v", err)
	}
}

func TestCancel(t *testing.T) {
	s := state(t, "", opera)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	// So many nodes take minutes, thus only the cancel can end this.
	if got, err := Find(ctx, s, Options{Nodes: 100_000_000}); !errors.Is(err, context.Canceled) || got != nil {
		t.Errorf("cancelled on the way: %v %v", got, err)
	}
	if _, err := Find(ctx, s, nodes); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled before the start: %v", err)
	}
}

func TestDeterministic(t *testing.T) {
	s := state(t, "", opera)
	first := find(t, s, nodes)
	find(t, state(t, "", long), nodes) // other work in between has no effect
	if again := find(t, s, nodes); !reflect.DeepEqual(first, again) {
		t.Errorf("first %+v, then %+v", first, again)
	}
}

// A budget far too small for the game still gives moments, from the board alone if necessary.
func TestTinyBudget(t *testing.T) {
	if got := find(t, state(t, "", opera), Options{Budget: 1}); len(got) == 0 || at(got, 32).Kind != Mate {
		t.Errorf("got %+v", got)
	}
}

// The time of a long game with the default budget.
func BenchmarkFind(b *testing.B) {
	s := state(b, "", long)
	for len(s.Moves) < 120 { // to 60 moves, with the kings and rooks that go back and forth
		n := len(s.Moves)
		g, err := s.Game()
		if err != nil {
			b.Fatal(err)
		}
		p := g.Position()
		s.Moves = append(s.Moves, p.LegalMoves()[n*7%len(p.LegalMoves())].UCI())
	}
	for b.Loop() {
		if _, err := Find(context.Background(), s, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}
