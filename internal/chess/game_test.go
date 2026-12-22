package chess

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestSANRoundTrip(t *testing.T) {
	walk(func(p Position) {
		seen := map[string]bool{}
		for _, m := range p.LegalMoves() {
			san := p.SAN(m)
			if seen[san] {
				t.Fatalf("%s: two moves are %s", p.FEN(), san)
			}
			seen[san] = true
			for _, s := range []string{san, strings.TrimRight(san, "+#"), m.UCI()} {
				if got, err := p.ParseSAN(s); err != nil || got != m {
					t.Fatalf("%s: %q reads as %s, %v; want %s", p.FEN(), s, got.UCI(), err, m.UCI())
				}
			}
		}
	})
}

func TestSAN(t *testing.T) {
	for _, c := range []struct{ fen, uci, san string }{
		{StartFEN, "g1f3", "Nf3"},
		{StartFEN, "e2e5", "e2e5"}, // not legal
		{"4k3/8/8/8/8/8/8/1N2KN2 w - - 0 1", "b1d2", "Nbd2"},
		{"4k3/8/8/1N6/8/8/8/1N2K3 w - - 0 1", "b1c3", "N1c3"},
		{"4k3/8/8/1N6/8/8/8/1N1NK3 w - - 0 1", "b1c3", "Nb1c3"},
		{"4k3/8/8/8/1b6/2N5/8/4K1N1 w - - 0 1", "g1e2", "Ne2"}, // the other knight is pinned
		{"4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1", "e5d6", "exd6"},
		{"7k/P7/8/8/8/8/8/4K3 w - - 0 1", "a7a8q", "a8=Q+"},
		{"5rk1/5ppp/8/8/8/8/8/4K2R w K - 0 1", "e1g1", "O-O"},
		{"6k1/5ppp/8/8/8/8/8/R3K3 w Q - 0 1", "a1a8", "Ra8#"},
		{"3k4/8/8/8/8/8/8/R3K3 w Q - 0 1", "e1c1", "O-O-O+"},
	} {
		m, err := ParseUCI(c.uci)
		if err != nil {
			t.Fatal(err)
		}
		if got := mustFEN(t, c.fen).SAN(m); got != c.san {
			t.Errorf("%s in %s is %s, want %s", c.uci, c.fen, got, c.san)
		}
	}
}

func TestParseSANTolerant(t *testing.T) {
	const (
		promo    = "3rk3/4P3/8/8/8/8/8/4K3 w - - 0 1"
		straight = "7k/4P3/8/8/8/8/8/4K3 w - - 0 1"
		castle   = "r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1"
		bishop   = "4k3/8/8/8/8/2n5/1P6/B3K3 w - - 0 1"
		bishop2  = "4k3/8/8/8/8/2n5/8/B3K3 w - - 0 1"
		passant  = "4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1"
	)
	for _, c := range []struct{ fen, text, uci string }{
		{StartFEN, "e4", "e2e4"}, {StartFEN, " e4! ", "e2e4"}, {StartFEN, "Pe4", "e2e4"},
		{StartFEN, "nf3", "g1f3"}, {StartFEN, "Nf3+", "g1f3"}, {StartFEN, "Ng1-f3", "g1f3"},
		{StartFEN, "E2E4", "e2e4"}, {StartFEN, "e2-e4", "e2e4"},
		{castle, "0-0", "e1g1"}, {castle, "o-o", "e1g1"}, {castle, "OOO", "e1c1"},
		{castle, "0-0-0", "e1c1"}, {castle, "e1g1", "e1g1"}, {castle, "O-O+", "e1g1"},
		{straight, "e8Q", "e7e8q"}, {straight, "e8=n", "e7e8n"}, {straight, "e8(R)", "e7e8r"},
		{straight, "e7e8q", "e7e8q"}, {straight, "e7e8=Q", "e7e8q"}, {promo, "ed8b", "e7d8b"},
		{bishop, "bxc3", "b2c3"}, {bishop2, "bxc3", "a1c3"}, {bishop2, "bc3", "a1c3"},
		{"4k3/8/8/8/8/8/8/BN2K3 w - - 0 1", "B1c3", "a1c3"}, {"4k3/8/8/8/8/8/8/BN2K3 w - - 0 1", "B1C3", "b1c3"},
		{passant, "ed6", "e5d6"}, {passant, "exd6 e.p.", "e5d6"},
	} {
		if m, err := mustFEN(t, c.fen).ParseSAN(c.text); err != nil || m.UCI() != c.uci {
			t.Errorf("%q reads as %s, %v; want %s", c.text, m.UCI(), err, c.uci)
		}
	}
	for _, c := range []struct {
		fen, text string
		want      error
	}{
		{StartFEN, "e5", ErrIllegalMove}, {StartFEN, "O-O", ErrIllegalMove}, {StartFEN, "e2e5", ErrIllegalMove},
		{"4k3/8/8/8/8/8/8/1N2KN2 w - - 0 1", "Nd2", ErrAmbiguousMove},
		{straight, "e8", ErrNeedsPromotion}, {straight, "e7e8", ErrNeedsPromotion},
		{StartFEN, "", errNotAMove}, {StartFEN, "hello", errNotAMove}, {StartFEN, "Nz9", errNotAMove},
	} {
		if _, err := mustFEN(t, c.fen).ParseSAN(c.text); !errors.Is(err, c.want) {
			t.Errorf("%q: %v, want %v", c.text, err, c.want)
		}
	}
}

func TestParseUCI(t *testing.T) {
	for _, s := range []string{"", "e2", "e2e9", "i2e4", "e2e4k", "e2e4p", "e2e2", "0000", "e2e4qq", "\u212a2e4"} {
		if m, err := ParseUCI(s); err == nil {
			t.Errorf("%q was accepted as %v", s, m)
		}
	}
}

func outcome(t *testing.T, g *Game, wantR Result, wantWhy Reason) {
	t.Helper()
	if r, why := g.Outcome(); r != wantR || why != wantWhy {
		t.Errorf("%s: %s by %q, want %s by %q", g.Position().FEN(), r, why, wantR, wantWhy)
	}
}

func claim(t *testing.T, g *Game, wantOK bool, wantWhy Reason) {
	t.Helper()
	if ok, why := g.CanClaimDraw(); ok != wantOK || why != wantWhy {
		t.Errorf("after %d plies: claim %v by %q, want %v by %q", g.Ply(), ok, why, wantOK, wantWhy)
	}
}

func fromFEN(t *testing.T, fen string) *Game {
	t.Helper()
	g, err := NewGameFEN(fen)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestCheckmateAndStalemate(t *testing.T) {
	g := NewGame()
	play(t, g, "f3", "e5", "g4")
	outcome(t, g, InProgress, NoReason)
	play(t, g, "Qh4#")
	outcome(t, g, BlackWins, Checkmate)
	if err := g.Push(Move{From: Sq(4, 1), To: Sq(4, 3)}); !errors.Is(err, ErrGameOver) {
		t.Errorf("a move after mate: %v", err)
	}
	if !g.Pop() || g.Ply() != 3 {
		t.Error("the mate cannot be taken back")
	}
	outcome(t, g, InProgress, NoReason)

	outcome(t, fromFEN(t, "k7/2Q5/2K5/8/8/8/8/8 b - - 0 1"), Draw, Stalemate)
	// Mate on the last ply of the 75 moves is still mate.
	g = fromFEN(t, "6k1/5ppp/8/8/8/8/8/R3K3 w - - 149 100")
	play(t, g, "Ra8")
	outcome(t, g, WhiteWins, Checkmate)
}

func TestRepetition(t *testing.T) {
	g := NewGame()
	round := []string{"Nf3", "Nf6", "Ng1", "Ng8"}
	play(t, g, round...)
	claim(t, g, false, NoReason)
	play(t, g, round...)
	claim(t, g, true, ThreefoldRepetition)
	outcome(t, g, InProgress, NoReason)
	g.Pop()
	claim(t, g, false, NoReason)
	play(t, g, "Ng8")
	play(t, g, round...)
	outcome(t, g, InProgress, NoReason)
	play(t, g, round...)
	outcome(t, g, Draw, FivefoldRepetition)
	claim(t, g, false, NoReason)
	if err := g.PushSAN("e4"); !errors.Is(err, ErrGameOver) {
		t.Errorf("a move after the fifth repetition: %v", err)
	}

	// The first occurrence had castling rights, so it was another position.
	g = fromFEN(t, "4k3/p7/8/8/8/8/P7/4K2R w K - 0 1")
	round = []string{"Rg1", "Kd8", "Rh1", "Ke8"}
	play(t, g, round...)
	play(t, g, round...)
	claim(t, g, false, NoReason)
	play(t, g, round...)
	claim(t, g, true, ThreefoldRepetition)
}

func TestMoveCountDraws(t *testing.T) {
	g := fromFEN(t, "4k3/p7/8/8/8/8/P7/4K2R w - - 99 80")
	claim(t, g, false, NoReason)
	play(t, g, "Rh2")
	claim(t, g, true, FiftyMoves)
	g = fromFEN(t, "4k3/p7/8/8/8/8/P7/4K2R w - - 149 80")
	outcome(t, g, InProgress, NoReason)
	play(t, g, "Rh2")
	outcome(t, g, Draw, SeventyFiveMoves)
	g.Pop()
	play(t, g, "a3")
	outcome(t, g, InProgress, NoReason)
}

func TestInsufficientMaterialEndsTheGame(t *testing.T) {
	g := fromFEN(t, "4k3/8/8/8/8/8/3p4/4K3 w - - 0 1")
	outcome(t, g, InProgress, NoReason)
	if !g.InsufficientMaterial(White) || g.InsufficientMaterial(Black) {
		t.Error("only the pawn can win")
	}
	play(t, g, "Kxd2")
	outcome(t, g, Draw, InsufficientMaterial)
}

func TestGameRecord(t *testing.T) {
	g := NewGame()
	if _, ok := g.LastMove(); ok || g.Pop() {
		t.Error("a new game has a last move")
	}
	play(t, g, "e4", "d5", "exd5", "Qxd5", "Nc3", "Qxd2+", "Bxd2")
	if got := g.Captured(White); !slices.Equal(got, []PieceType{Pawn, Queen}) {
		t.Errorf("White captured %v", got)
	}
	if got := g.Captured(Black); !slices.Equal(got, []PieceType{Pawn, Pawn}) {
		t.Errorf("Black captured %v", got)
	}
	if got := strings.Join(g.SANs(), " "); got != "e4 d5 exd5 Qxd5 Nc3 Qxd2+ Bxd2" {
		t.Errorf("the score is %s", got)
	}
	if m, _ := g.LastMove(); m.UCI() != "c1d2" || g.Moves()[0].UCI() != "e2e4" {
		t.Error("the moves are wrong")
	}
	if g.PositionAt(0) != Start() || g.PositionAt(-3) != Start() || g.PositionAt(99) != g.Position() {
		t.Error("PositionAt is wrong")
	}
	c := g.Clone()
	g.Pop()
	play(t, g, "Kxd2")
	if c.SANs()[6] != "Bxd2" {
		t.Error("the clone shares its moves")
	}
	if err := g.Push(Move{From: 200, To: 255, Promo: 99}); !errors.Is(err, ErrIllegalMove) {
		t.Errorf("a hostile move: %v", err)
	}

	// En passant takes from a square that is not the target.
	g = NewGame()
	play(t, g, "e4", "a6", "e5", "d5", "exd6")
	if got := g.Captured(White); !slices.Equal(got, []PieceType{Pawn}) {
		t.Errorf("en passant captured %v", got)
	}
}

func TestResultAndReasonJSON(t *testing.T) {
	type doc struct {
		R Result
		W Reason
	}
	for r := InProgress; r <= Draw; r++ {
		for w := NoReason; w <= Abandoned; w++ {
			b, err := json.Marshal(doc{r, w})
			if err != nil {
				t.Fatal(err)
			}
			var d doc
			if err := json.Unmarshal(b, &d); err != nil || d != (doc{r, w}) {
				t.Errorf("%s reads back as %v, %v", b, d, err)
			}
		}
	}
	if err := json.Unmarshal([]byte(`{"R":"2-0"}`), &doc{}); err == nil {
		t.Error("the result 2-0 was accepted")
	}
	if c, ok := BlackWins.Winner(); !ok || c != Black || Win(White) != WhiteWins {
		t.Error("Winner is wrong")
	}
	if _, ok := Draw.Winner(); ok {
		t.Error("a draw has a winner")
	}
}

var famous = []struct {
	name, pgn, last string
	plies           int
	mate            bool
}{
	{"opera", `[Event "Paris Opera"]
[Site "Paris FRA"]
[Date "1858.??.??"]
[Round "?"]
[White "Paul Morphy"]
[Black "Duke Karl / Count Isouard"]
[Result "1-0"]
[ECO "C41"]

1.e4 e5 2.Nf3 d6 3.d4 Bg4 {This is a weak move; [%clk 0:01]} 4.dxe5 Bxf3 5.Qxf3 dxe5 6.Bc4 Nf6
7.Qb3 Qe7 8.Nc3 c6 9.Bg5 b5 $4 10.Nxb5 cxb5 11.Bxb5+ Nbd7 12.O-O-O Rd8
13.Rxd7 Rxd7 14.Rd1 Qe6 15.Bxd7+ Nxd7 16.Qb8+ Nxb8 17.Rd8# 1-0`, "Rd8#", 33, true},
	{"immortal", `[Event "London"]
[White "Anderssen, Adolf"]
[Black "Kieseritzky, Lionel"]
[Result "1-0"]

1. e4 e5 2. f4 exf4 3. Bc4 Qh4+ 4. Kf1 b5 5. Bxb5 Nf6 6. Nf3 Qh6 7. d3 Nh5 8. Nh4 Qg5
9. Nf5 c6 10. g4 Nf6 11. Rg1 cxb5 12. h4 Qg6 13. h5 Qg5 14. Qf3 Ng8 15. Bxf4 Qf6
16. Nc3 Bc5 17. Nd5 Qxb2 18. Bd6 Bxg1 (18... Qxa1+ 19. Ke2 (19. Kg2 $1) 19... Qb2) 19. e5 Qxa1+
20. Ke2 Na6 21. Nxg7+ Kd8 22. Qf6+ Nxf6 23. Be7# 1-0`, "Be7#", 45, true},
	{"game of the century", `[White "Donald Byrne"]
[Black "Robert James Fischer"]
[Result "0-1"]

1. Nf3 Nf6 2. c4 g6 3. Nc3 Bg7 4. d4 O-O 5. Bf4 d5 6. Qb3 dxc4 7. Qxc4 c6 8. e4 Nbd7
9. Rd1 Nb6 10. Qc5 Bg4 11. Bg5 Na4 12. Qa3 Nxc3 13. bxc3 Nxe4 14. Bxe7 Qb6 15. Bc4 Nxc3
16. Bc5 Rfe8+ 17. Kf1 Be6 18. Bxb6 Bxc4+ 19. Kg1 Ne2+ 20. Kf1 Nxd4+ 21. Kg1 Ne2+ 22. Kf1
Nc3+ 23. Kg1 axb6 24. Qb4 Ra4 25. Qxb6 Nxd1 26. h3 Rxa2 27. Kh2 Nxf2 28. Re1 Rxe1 29. Qd8+
Bf8 30. Nxe1 Bd5 31. Nf3 Ne4 32. Qb8 b5 33. h4 h5 34. Ne5 Kg7 35. Kg1 Bc5+ 36. Kf1 Ng3+
37. Ke1 Bb4+ 38. Kd1 Bb3+ 39. Kc1 Ne2+ 40. Kb1 Nc3+ 41. Kc1 Rc2# 0-1`, "Rc2#", 82, true},
}

func TestFamousGames(t *testing.T) {
	for _, c := range famous {
		g, tags, err := ParsePGN(c.pgn)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		sans := g.SANs()
		if len(sans) != c.plies || sans[len(sans)-1] != c.last || g.Position().IsCheckmate() != c.mate {
			t.Errorf("%s: %d plies to %s in %s", c.name, len(sans), sans[len(sans)-1], g.Position().FEN())
		}
		out := g.PGN(tags)
		for line := range strings.Lines(out) {
			if !strings.HasPrefix(line, "[") && len(line) > 80 {
				t.Errorf("%s: a line of %d", c.name, len(line))
			}
		}
		g2, tags2, err := ParsePGN(out)
		if err != nil {
			t.Fatalf("%s: written PGN: %v\n%s", c.name, err, out)
		}
		if !slices.Equal(g2.Moves(), g.Moves()) || tags2.Get("White") != tags.Get("White") || g2.PGN(tags2) != out {
			t.Errorf("%s: the round trip changed the game", c.name)
		}
	}
}

func TestPGNOutput(t *testing.T) {
	g := fromFEN(t, "4k3/8/8/8/8/8/4P3/4K3 b - - 0 7")
	play(t, g, "Ke7", "e4", "Ke6")
	got := g.PGN(Tags{{"Black", `A "B" \ C` + "\n]"}, {"Mode", "10+5"}, {"Result", "0-1"}, {"bad name", "x"}, {"FEN", "x"}})
	want := `[Event "?"]
[Site "?"]
[Date "????.??.??"]
[Round "?"]
[White "?"]
[Black "A \"B\" \\ C ]"]
[Result "0-1"]
[SetUp "1"]
[FEN "4k3/8/8/8/8/8/4P3/4K3 b - - 0 7"]
[Mode "10+5"]

7... Ke7 8. e4 Ke6 0-1
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	g2, tags, err := ParsePGN(got)
	if err != nil || g2.Position() != g.Position() || tags.Get("Black") != `A "B" \ C ]` {
		t.Errorf("reads back as %v, %v", tags, err)
	}
}

func TestParsePGNCases(t *testing.T) {
	for _, c := range []struct {
		name, pgn, sans, result string
	}{
		{"moves only", "1. e4 e5", "e4 e5", "*"},
		{"terminator gives the result", "1.e4 1/2-1/2", "e4", "1/2-1/2"},
		{"second game ignored", "[White \"a\"]\n\n1. e4 *\n\n[White \"b\"]\n\n1. d4 *", "e4", "*"},
		{"second game, no terminator", "[White \"a\"]\n\n1. e4\n\n[White \"b\"]\n\n1. d4 *", "e4", "*"},
		{"line comment and escape", "% x (\n1. e4 ; best (by test\n1... c5 !? *", "e4 c5", "*"},
		{"byte order mark, CRLF", "\ufeff[White \"a\"]\r\n\r\n1. e4\r\n*\r\n", "e4", "*"},
		{"zeros to castle", "1. Nf3 a6 2. g3 b6 3. Bg2 c6 4.0-0 d6", "Nf3 a6 g3 b6 Bg2 c6 O-O d6", "*"},
		{"tags only", "[White \"a\"]", "", "*"},
	} {
		g, tags, err := ParsePGN(c.pgn)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := strings.Join(g.SANs(), " "); got != c.sans || tags.Get("Result") != c.result {
			t.Errorf("%s: %q %s", c.name, got, tags.Get("Result"))
		}
	}
	for name, pgn := range map[string]string{
		"empty": " \n", "illegal": "1. e5", "not a move": "1. hello", "open comment": "1. e4 {x",
		"open variation": "1. e4 (e5", "stray bracket": "1. e4 )", "stray brace": "1. e4 }",
		"bad tag": "[White a]\n1. e4", "open tag": "[White \"a", "bad FEN": "[FEN \"x\"]\n1. e4",
		"huge": strings.Repeat(" ", maxPGN+1), "deep": strings.Repeat("(", 100000),
	} {
		if _, _, err := ParsePGN(pgn); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func FuzzParseSAN(f *testing.F) {
	for _, s := range []string{"e4", "Nf3", "exd5", "0-0", "e8=Q", "e7e8q", "bxc3", "--", "O-O-O#", "x", "\xff"} {
		f.Add(kiwipete, s)
		f.Add(StartFEN, s)
	}
	f.Fuzz(func(t *testing.T, fen, s string) {
		p, err := ParseFEN(fen)
		if err != nil {
			p = Start()
		}
		_, _ = ParseUCI(s)
		if m, err := p.ParseSAN(s); err == nil && !p.IsLegal(m) {
			t.Fatalf("%q gave the illegal %s in %s", s, m.UCI(), p.FEN())
		}
	})
}

func FuzzParsePGN(f *testing.F) {
	for _, c := range famous {
		f.Add(c.pgn)
	}
	f.Add("[FEN \"4k3/8/8/8/8/8/4P3/4K3 b - - 0 7\"]\n7... Ke7 (7... Kd7 {x}) 8. e4 *")
	f.Add("[A \"\\\\\\\"\"]\n%\n1.e4;\n$1 ( [ ) *")
	f.Fuzz(func(t *testing.T, s string) {
		g, tags, err := ParsePGN(s)
		if err != nil {
			return
		}
		out := g.PGN(tags)
		g2, tags2, err := ParsePGN(out)
		if err != nil {
			t.Fatalf("written PGN does not read: %v\n%s", err, out)
		}
		if !slices.Equal(g2.Moves(), g.Moves()) || g2.PGN(tags2) != out {
			t.Fatalf("the round trip changed the game:\n%s", out)
		}
	})
}
