package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"tailchess/internal/chess"
)

func game(t testing.TB, fen string) *chess.Game {
	t.Helper()
	g, err := chess.NewGameFEN(fen)
	if err != nil {
		t.Fatalf("%s: %v", fen, err)
	}
	return g
}

func best(t testing.TB, e *Engine, g *chess.Game, o Options) (chess.Move, Info) {
	t.Helper()
	m, info, err := e.Best(context.Background(), g, o)
	if err != nil {
		t.Fatalf("%s: %v", g.Position().FEN(), err)
	}
	if !g.Position().IsLegal(m) {
		t.Fatalf("%s: illegal move %s", g.Position().FEN(), m.UCI())
	}
	p := g.Position()
	if len(info.PV) == 0 || info.PV[0] != m {
		t.Fatalf("%s: PV %v does not begin with %s", p.FEN(), info.PV, m.UCI())
	}
	for _, v := range info.PV {
		if !p.IsLegal(v) {
			t.Fatalf("%s: illegal %s in PV %v", g.Position().FEN(), v.UCI(), info.PV)
		}
		p = p.Make(v)
	}
	return m, info
}

func TestMates(t *testing.T) {
	e := New()
	for _, c := range []struct {
		in  int
		fen string
	}{
		{1, "6k1/5ppp/8/8/8/8/5PPP/3R2K1 w - - 0 1"},
		{1, "r1bqkb1r/pppp1ppp/2n2n2/4p2Q/2B1P3/8/PPPP1PPP/RNB1K1NR w KQkq - 4 4"},
		{1, "rnbqkbnr/pppp1ppp/8/4p3/6P1/5P2/PPPPP2P/RNBQKBNR b KQkq - 0 2"},
		{1, "6k1/4Pppp/8/8/8/8/5PPP/6K1 w - - 0 1"},
		{1, "6rk/6pp/8/6N1/8/8/8/6K1 w - - 0 1"},
		{1, "3rkr2/5p2/8/3pP3/8/7B/8/4R1K1 w - d6 0 1"}, // en passant
		{1, "6br/5Ppk/7p/8/8/8/8/6K1 w - - 0 1"},        // promotion to a knight
		{2, "kbK5/pp6/1P6/8/8/8/8/R7 w - - 0 1"},
		{2, "7k/8/8/8/8/8/R7/1R4K1 w - - 0 1"},
		{3, "r1b1kb1r/pppp1ppp/5q2/4n3/3KP3/2N3PN/PPP4P/R1BQ1B1R b kq - 0 1"},
		{3, "r5rk/5p1p/5R2/4B3/8/8/7P/7K w - - 0 1"},
	} {
		g := game(t, c.fen)
		for left := c.in; left > 0; left-- {
			_, info := best(t, e, g, Options{Level: 8, Seed: 1, MaxNodes: 300_000})
			if n, ok := info.MateIn(); !ok || n != left {
				t.Fatalf("%s: score %d, want mate in %d", g.Position().FEN(), info.Score, left)
			}
			for range 2 { // our move, then the best defence
				if g.Position().IsCheckmate() {
					break
				}
				m, _ := best(t, e, g, Options{Level: 8, Seed: 1, MaxNodes: 100_000})
				if err := g.Push(m); err != nil {
					t.Fatal(err)
				}
			}
		}
		if !g.Position().IsCheckmate() {
			t.Errorf("%s: no mate after %d moves: %v", c.fen, c.in, g.SANs())
		}
		if c.in == 1 {
			for level := 3; level < MaxLevel; level++ {
				for seed := range uint64(20) {
					g := game(t, c.fen)
					m, _ := best(t, e, g, Options{Level: level, Seed: seed + 1, MaxNodes: 5000})
					if !g.Position().Make(m).IsCheckmate() {
						t.Errorf("%s: level %d misses the mate, plays %s", c.fen, level, m.UCI())
					}
				}
			}
		}
	}
}

func TestTactics(t *testing.T) {
	e := New()
	for _, c := range []struct{ name, fen, want string }{
		{"hanging queen", "4k3/8/8/3q4/8/4N3/8/4K3 w - - 0 1", "Nxd5"},
		{"knight fork", "r3k3/8/8/3N4/8/8/8/4K3 w - - 0 1", "Nc7+"},
		{"royal fork", "6k1/5ppp/8/3q4/8/2N5/5PPP/3R2K1 w - - 0 1", "Nxd5"},
		{"en passant wins", "8/8/8/8/k1pP4/8/8/K1R5 b - d3 0 1", "cxd3 Kb3"},
		{"promotes", "8/P6k/8/8/8/8/8/K7 w - - 0 1", "a8=Q a8=R"},
		{"underpromotion", "8/5P1k/8/8/8/7q/8/K7 w - - 0 1", "f8=N+ f8=Q"},
		{"win at chess 3", "5rk1/1ppb3p/p1pb4/6q1/3P1p1r/2P1R2P/PP1BQ1P1/5RKN w - - 0 1", "Rg3"},
		{"win at chess 1", "2rr3k/pp3pp1/1nnqbN1p/3pN3/2pP4/2P3Q1/PPB4P/R4RK1 w - - 0 1", "Qg6"},
	} {
		g := game(t, c.fen)
		m, info := best(t, e, g, Options{Level: 8, Seed: 1, MaxNodes: 1_000_000})
		if san := g.Position().SAN(m); !slices.Contains(strings.Fields(c.want), san) {
			t.Errorf("%s: %s: got %s (%+v), want %s", c.name, c.fen, san, info, c.want)
		}
	}
}

// play finishes a game between two levels and checks each move on the way.
func play(t *testing.T, e *Engine, g *chess.Game, white, black Options) chess.Result {
	t.Helper()
	for ply := 0; ; ply++ {
		if r, _ := g.Outcome(); r != chess.InProgress {
			return r
		}
		if ply > 1000 {
			t.Fatalf("no end after %d plies", ply)
		}
		o := white
		if g.Position().Turn == chess.Black {
			o = black
		}
		before := g.Position()
		m, _ := best(t, e, g, o)
		if g.Position() != before {
			t.Fatal("Best changed the game")
		}
		if err := g.Push(m); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSelfPlay(t *testing.T) {
	e := New()
	for level := MinLevel; level <= MaxLevel; level++ {
		if testing.Short() && level%3 != 1 {
			continue
		}
		g := chess.NewGame()
		o := Options{Level: level, Seed: uint64(level), MaxNodes: 3000}
		r := play(t, e, g, o, o)
		_, why := g.Outcome()
		t.Logf("level %d: %s by %s in %d plies", level, r, why, g.Ply())
	}
}

func TestStrongerLevelWins(t *testing.T) {
	e := New()
	games := 6
	if testing.Short() {
		games = 2
	}
	for _, pair := range [][2]int{{8, 2}, {5, 2}} {
		points := 0.0
		for i := range games {
			strong := Options{Level: pair[0], Seed: uint64(i + 1), MaxNodes: 10_000}
			weak := Options{Level: pair[1], Seed: uint64(i + 100), MaxNodes: 10_000}
			us, white, black := chess.White, strong, weak
			if i%2 == 1 {
				us, white, black = chess.Black, weak, strong
			}
			switch play(t, e, chess.NewGame(), white, black) {
			case chess.Win(us):
				points++
			case chess.Draw:
				points += 0.5
			}
		}
		t.Logf("level %d scored %.1f of %d against level %d", pair[0], points, games, pair[1])
		if points < 0.75*float64(games) {
			t.Errorf("level %d scored only %.1f of %d against level %d", pair[0], points, games, pair[1])
		}
	}
}

func TestEndgamesAreWon(t *testing.T) {
	e := New()
	for _, fen := range []string{
		"8/8/8/3k4/8/8/8/Q3K3 w - - 0 1",
		"8/8/8/4k3/8/8/8/R3K3 w - - 0 1",
		"r3k3/8/8/8/3K4/8/8/8 b - - 0 1",
		"8/8/8/3k4/8/8/8/2B1KB2 w - - 0 1",
		"4k3/8/8/8/8/8/4P3/4K1R1 w - - 0 1",
	} {
		g := game(t, fen)
		us := g.Position().Turn
		o := Options{Level: 8, Seed: 1, MaxNodes: 60_000}
		for g.Position().Halfmove < 100 {
			if r, _ := g.Outcome(); r != chess.InProgress {
				break
			}
			m, _ := best(t, e, g, o)
			if err := g.Push(m); err != nil {
				t.Fatal(err)
			}
		}
		if r, why := g.Outcome(); r != chess.Win(us) {
			t.Errorf("%s: %s %s after %d plies: %v", fen, r, why, g.Ply(), g.SANs())
		} else {
			t.Logf("%s: mate in %d plies", fen, g.Ply())
		}
	}
}

// The side that is ahead must not repeat, the side that is behind should.
func TestRepetition(t *testing.T) {
	e := New()
	g := game(t, "6k1/5ppp/8/8/8/8/5PPP/Q5K1 w - - 0 1")
	for _, uci := range []string{"a1b1", "g8f8", "b1a1", "f8g8", "a1b1", "g8f8", "b1a1", "f8g8"} {
		m, err := chess.ParseUCI(uci)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.Push(m); err != nil {
			t.Fatal(err)
		}
	}
	m, info := best(t, e, g, Options{Level: 8, Seed: 1, MaxNodes: 50_000})
	if m.UCI() == "a1b1" || info.Score < 500 {
		t.Errorf("a queen up plays %s, score %d", m.UCI(), info.Score)
	}

	// Black is lost but for the perpetual check on e1 and h4.
	g = game(t, "7k/RR6/8/8/7q/8/6P1/6K1 b - - 0 1")
	_, info = best(t, e, g, Options{Level: 8, Seed: 1, MaxNodes: 200_000})
	if info.Score != 0 {
		t.Errorf("score with a perpetual check in hand: %d", info.Score)
	}
}

func TestFiftyMoves(t *testing.T) {
	e := New()
	// One ply from the draw: only the pawn move keeps the win.
	g := game(t, "8/6k1/8/8/8/8/P7/K6R w - - 99 80")
	m, _ := best(t, e, g, Options{Level: 8, Seed: 1, MaxNodes: 20_000})
	if g.Position().Board[m.From].Type() != chess.Pawn {
		t.Errorf("plays %s and lets the win go", m.UCI())
	}
}

func TestCancel(t *testing.T) {
	g := game(t, "r3k2r/p1ppqpb1/bn2pnp1/3PN3/1p2P3/2N2Q1p/PPPBBPPP/R3K2R w KQkq - 0 1")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	m, _, err := Best(ctx, g, Options{Level: 8, MaxTime: time.Minute})
	if err != nil || !g.Position().IsLegal(m) {
		t.Fatalf("%v %v", m, err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("returned %v after the start, cancelled at 50ms", d)
	}
	if _, _, err := Best(ctx, g, Options{Level: 8}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled before the start: %v", err)
	}
	start = time.Now()
	if _, _, err := Best(context.Background(), g, Options{Level: 8, MaxTime: 100 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v of 100ms", d)
	}
	m, _, err = Best(context.Background(), g, Options{Level: 8, MaxTime: 1})
	if err != nil || !g.Position().IsLegal(m) {
		t.Errorf("no time: %v %v", m, err)
	}
}

func TestBestWithout(t *testing.T) {
	o := Options{Level: 8, Seed: 1, MaxNodes: 20_000}
	g := game(t, "4k3/8/8/3q4/8/4N3/8/4K3 w - - 0 1")
	m, with := best(t, New(), g, o)
	other, without, err := BestWithout(context.Background(), g, m, o)
	if err != nil || other == m || !g.Position().IsLegal(other) || without.Score > with.Score-500 {
		t.Errorf("without %s: %s %+v %v, with it %+v", m.UCI(), other.UCI(), without, err, with)
	}
	g = game(t, "7k/8/8/8/8/8/6q1/7K w - - 0 1")
	if _, _, err := BestWithout(context.Background(), g, g.Position().LegalMoves()[0], o); !errors.Is(err, ErrNoMove) {
		t.Errorf("without the only move: %v", err)
	}
}

func TestOddPositions(t *testing.T) {
	e := New()
	for _, fen := range []string{
		"7k/8/8/8/8/8/6q1/7K w - - 0 1",                                 // one move
		"4k3/8/8/8/8/8/4q3/4K3 w - - 0 1",                               // in check, one move
		"4k3/8/8/8/1b6/8/3n4/r3K2R w K - 0 1",                           // in check
		"1n1n4/P1P1P3/8/8/k7/8/8/K7 w - - 0 1",                          // promotions
		"6k1/5ppp/8/8/8/8/QQQQQQQQ/KQQQQQQQ w - - 0 1",                  // too many queens
		"kqqqqqqq/nnnnnnnn/8/8/8/8/NNNNNNNN/KQQQQQQQ w - - 0 1",         // exchanges without end
		"rnb1kbnr/pppp1ppp/8/4p3/6Pq/5P2/PPPPP2P/RNBQKBNR w KQkq - 1 3", // mated
		"7k/5Q2/8/8/8/8/8/K7 b - - 0 1",                                 // stalemate
		"8/8/8/2k5/2pP4/8/B7/4K3 b - d3 0 3",                            // en passant out of check
		"1r1r3k/8/8/3pP3/2K5/7r/8/6b1 w - d6 0 1",                       // en passant or mate
		"7k/8/4p3/3pP3/8/1q6/8/K7 w - d6 0 1",                           // en passant or stalemate
		"2kr1b1r/p4ppp/1pn5/1bp5/4nP2/3PBN2/2P1B1PP/q2K3R w - - 0 1",    // one move, looks like mate
		"r3k2r/8/8/8/8/8/8/R3K2R b KQkq - 149 120",                      // a ply from move 75
	} {
		g := game(t, fen)
		for level := MinLevel - 1; level <= MaxLevel+1; level++ {
			o := Options{Level: level, Seed: 7, MaxNodes: 3000}
			if len(g.Position().LegalMoves()) == 0 {
				if _, _, err := e.Best(context.Background(), g, o); !errors.Is(err, ErrNoMove) {
					t.Errorf("%s: %v", fen, err)
				}
				continue
			}
			best(t, e, g, o)
		}
	}
}

func TestDeterministicAndVaried(t *testing.T) {
	a, b := New(), New()
	g := game(t, "r1bq1rk1/ppp2ppp/2np1n2/2b1p3/2B1P3/2NP1N2/PPP2PPP/R1BQ1RK1 w - - 0 7")
	for level := MinLevel; level <= MaxLevel; level++ {
		o := Options{Level: level, Seed: 42, MaxNodes: 20_000}
		m1, i1 := best(t, a, g, o)
		best(t, b, chess.NewGame(), o) // other work in between must not matter
		m2, i2 := best(t, b, g, o)
		if m1 != m2 || i1.Score != i2.Score || i1.Nodes != i2.Nodes {
			t.Errorf("level %d: %s %+v, then %s %+v", level, m1.UCI(), i1, m2.UCI(), i2)
		}
	}
	for _, level := range []int{1, 3, 8} {
		seen := map[chess.Move]bool{}
		for seed := range uint64(30) {
			m, _ := best(t, a, chess.NewGame(), Options{Level: level, Seed: seed + 1, MaxNodes: 5000})
			seen[m] = true
		}
		if len(seen) < 2 {
			t.Errorf("level %d always opens the same", level)
		}
	}
}

// The evaluation must not favour a colour: the mirrored position scores the same.
func TestEvaluateSymmetric(t *testing.T) {
	for _, fen := range []string{
		chess.StartFEN,
		"r3k2r/p1ppqpb1/bn2pnp1/3PN3/1p2P3/2N2Q1p/PPPBBPPP/R3K2R w KQkq - 0 1",
		"8/2p5/3p4/KP5r/1R3p1k/8/4P1P1/8 w - - 0 1",
		"8/8/8/3k4/8/8/8/2B1KN2 w - - 0 1",
		"r3k3/8/8/8/3K4/8/8/8 w - - 0 1",
	} {
		p := game(t, fen).Position()
		f := strings.Fields(fen)
		ranks := strings.Split(f[0], "/")
		slices.Reverse(ranks)
		swap := func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z':
				return r - 32
			case r >= 'A' && r <= 'Z':
				return r + 32
			}
			return r
		}
		q := game(t, strings.Map(swap, strings.Join(ranks, "/"))+" b - - 0 1").Position()
		if a, b := evaluate(&p), evaluate(&q); a != b {
			t.Errorf("%s: %d as White, %d as Black", fen, a, b)
		}
	}
	p := chess.Start()
	if v := evaluate(&p); v < 0 || v > 30 {
		t.Errorf("start position scores %d", v)
	}
}

func TestBookAndNames(t *testing.T) {
	if n := len(book()); n < 80 {
		t.Errorf("only %d book positions", n)
	}
	if LevelName(1) != "1 · beginner" || LevelName(8) != "8 · strong club player" || LevelName(99) != LevelName(8) {
		t.Errorf("%q %q", LevelName(1), LevelName(8))
	}
}

const middlegame = "r2q1rk1/1b1nbppp/pp1ppn2/8/2PNP3/1PN1B3/P2QBPPP/R4RK1 w - - 0 12"

// The time and depth of each level in a middlegame, with its own limits.
func BenchmarkLevels(b *testing.B) {
	e := New()
	g := game(b, middlegame)
	for level := MinLevel; level <= MaxLevel; level++ {
		b.Run(LevelName(level)[:1], func(b *testing.B) {
			var depth, nodes int
			for b.Loop() {
				_, info := best(b, e, g, Options{Level: level, Seed: 1})
				depth, nodes = info.Depth, nodes+info.Nodes
			}
			b.ReportMetric(float64(depth), "depth")
			b.ReportMetric(float64(nodes)/b.Elapsed().Seconds(), "nodes/s")
		})
	}
}

func BenchmarkEvaluate(b *testing.B) {
	p := game(b, middlegame).Position()
	for b.Loop() {
		evaluate(&p)
	}
}
