package chess

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

const kiwipete = "r3k2r/p1ppqpb1/bn2pnp1/3PN3/1p2P3/2N2Q1p/PPPBBPPP/R3K2R w KQkq - 0 1"

var perftCases = []struct {
	name, fen string
	nodes     []int // by depth, from 1
}{
	{"start", StartFEN, []int{20, 400, 8902, 197281, 4865609}},
	{"kiwipete", kiwipete, []int{48, 2039, 97862, 4085603}},
	{"position 3", "8/2p5/3p4/KP5r/1R3p1k/8/4P1P1/8 w - - 0 1", []int{14, 191, 2812, 43238, 674624}},
	{"position 4", "r3k2r/Pppp1ppp/1b3nbN/nP6/BBP1P3/q4N2/Pp1P2PP/R2Q1RK1 w kq - 0 1", []int{6, 264, 9467, 422333}},
	{"position 5", "rnbq1k1r/pp1Pbppp/2p5/8/2B5/8/PPP1NnPP/RNBQK2R w KQ - 1 8", []int{44, 1486, 62379, 2103487}},
	{"position 6", "r4rk1/1pp1qppp/p1np1n2/2b1p1B1/2B1P1b1/P1NP1N2/1PP1QPPP/R4RK1 w - - 0 10", []int{46, 2079, 89890, 3894594}},
}

func perft(p *Position, depth int) int {
	var buf [256]Move
	moves := p.AppendLegalMoves(buf[:0])
	if depth == 1 {
		return len(moves)
	}
	n := 0
	for _, m := range moves {
		next := p.Make(m)
		n += perft(&next, depth-1)
	}
	return n
}

func TestPerft(t *testing.T) {
	for _, c := range perftCases {
		p := mustFEN(t, c.fen)
		for i, want := range c.nodes {
			if testing.Short() && want > 1_000_000 {
				continue
			}
			start := time.Now()
			if got := perft(&p, i+1); got != want {
				t.Errorf("%s: perft(%d) = %d, want %d", c.name, i+1, got, want)
			}
			if want > 1_000_000 {
				t.Logf("%s: perft(%d) in %v", c.name, i+1, time.Since(start))
			}
		}
	}
}

func BenchmarkPerft4(b *testing.B) {
	p := Start()
	b.ReportAllocs()
	for b.Loop() {
		perft(&p, 4)
	}
}

func mustFEN(t testing.TB, fen string) Position {
	t.Helper()
	p, err := ParseFEN(fen)
	if err != nil {
		t.Fatalf("%s: %v", fen, err)
	}
	return p
}

func play(t testing.TB, g *Game, sans ...string) {
	t.Helper()
	for _, s := range sans {
		if err := g.PushSAN(s); err != nil {
			t.Fatalf("%s in %s: %v", s, g.Position().FEN(), err)
		}
	}
}

// walk calls f on many positions: random games from every perft position.
func walk(f func(p Position)) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, c := range perftCases {
		for range 10 {
			p, _ := ParseFEN(c.fen)
			for range 80 {
				f(p)
				moves := p.LegalMoves()
				if len(moves) == 0 {
					break
				}
				p = p.Make(moves[r.IntN(len(moves))])
			}
		}
	}
}

// A position reached by moves equals, private indexes and hash included, the one its FEN
// makes. This pins FEN and the incremental updates of Make at once.
func TestFENRoundTripAndIncrementalState(t *testing.T) {
	walk(func(p Position) {
		q := mustFEN(t, p.FEN())
		if q != p {
			t.Fatalf("%s: not the same after a round trip: %s", p.FEN(), q.FEN())
		}
	})
	if got := Start().FEN(); got != StartFEN {
		t.Errorf("start is %s", got)
	}
}

func TestAppendCaptures(t *testing.T) {
	walk(func(p Position) {
		var want []string
		for _, m := range p.LegalMoves() {
			if m.Promo == Queen || m.Promo == NoType && p.IsCapture(m) {
				want = append(want, m.UCI())
			}
		}
		var got []string
		for _, m := range p.AppendCaptures(nil) {
			got = append(got, m.UCI())
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: captures %v, want %v", p.FEN(), got, want)
		}
	})
}

func TestParseFENRefuses(t *testing.T) {
	for name, fen := range map[string]string{
		"empty":                "",
		"three fields":         "8/8/8/8/8/8/8/K1k5 w -",
		"seven ranks":          "8/8/8/8/8/8/K1k5 w - - 0 1",
		"long rank":            "9/8/8/8/8/8/8/K1k5 w - - 0 1",
		"overfull rank":        "8p/8/8/8/8/8/8/K1k5 w - - 0 1",
		"short rank":           "7/8/8/8/8/8/8/K1k5 w - - 0 1",
		"two digits":           "44/8/8/8/8/8/8/K1k5 w - - 0 1",
		"bad letter":           "x7/8/8/8/8/8/8/K1k5 w - - 0 1",
		"placeholder letter":   "?7/8/8/8/8/8/8/K1k5 w - - 0 1",
		"no black king":        "8/8/8/8/8/8/8/K7 w - - 0 1",
		"two white kings":      "8/8/8/8/8/8/8/K1k1K3 w - - 0 1",
		"pawn on last rank":    "P7/8/8/8/8/8/8/K1k5 w - - 0 1",
		"nine pawns":           "8/8/8/P7/PPPPPPPP/8/8/K1k5 w - - 0 1",
		"seventeen pieces":     "8/8/8/NNNNNNNN/NNNNNNNN/8/7k/K7 w - - 0 1",
		"side to move":         "8/8/8/8/8/8/8/K1k5 x - - 0 1",
		"kings touch":          "8/8/8/8/8/8/8/Kk6 w - - 0 1",
		"mover gives check":    "8/8/8/8/8/8/8/K1k4R w - - 0 1",
		"castling letters":     "4k3/8/8/8/8/8/8/4K2R w X - 0 1",
		"castling twice":       "4k3/8/8/8/8/8/8/4K2R w KK - 0 1",
		"castling, no rook":    "4k3/8/8/8/8/8/8/4K3 w K - 0 1",
		"castling, king moved": "4k3/8/8/8/8/8/8/3K3R w K - 0 1",
		"en passant, no pawn":  "4k3/8/8/8/8/8/8/4K3 w - e6 0 1",
		"en passant rank":      "4k3/8/8/4p3/8/8/8/4K3 w - e4 0 1",
		"en passant garbage":   "4k3/8/8/4p3/8/8/8/4K3 w - zz 0 1",
		"negative clock":       "4k3/8/8/8/8/8/8/4K3 w - - -1 1",
		"huge move number":     "4k3/8/8/8/8/8/8/4K3 w - - 0 99999999999999999999",
	} {
		if p, err := ParseFEN(fen); err == nil {
			t.Errorf("%s: %q was accepted as %s", name, fen, p.FEN())
		}
	}
	if p := mustFEN(t, "4k3/8/8/8/8/8/8/4K3 b - -"); p.Fullmove != 1 || p.Turn != Black {
		t.Errorf("four fields gave %s", p.FEN())
	}
}

func TestZeroPositionDoesNotPanic(t *testing.T) {
	var p Position
	if p.InCheck() || p.HasLegalMoves() || p.KingSquare(White) != NoSquare || p.IsLegal(Move{}) {
		t.Error("the zero position has a king")
	}
	_, _ = p.Hash(), p.FEN()
}

func TestEnPassant(t *testing.T) {
	for _, c := range []struct {
		name, fen, move string
		legal           bool
	}{
		{"plain", "4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1", "e5d6", true},
		{"both pawns leave the king's rank", "4k3/8/8/K2pP2r/8/8/8/8 w - d6 0 1", "e5d6", false},
		{"pinned on a file", "4r1k1/8/8/3pP3/8/8/8/4K3 w - d6 0 1", "e5d6", false},
		{"pinned on a diagonal, leaves it", "4k3/8/7b/3pP1P1/8/8/8/2K5 w - d6 0 1", "e5d6", true},
		{"pinned on a diagonal, stays on it", "4k3/2b5/8/3pP3/8/6K1/8/8 w - d6 0 1", "e5d6", true},
		{"captured pawn shelters the king from a bishop", "4k3/8/8/8/2pPp3/8/8/B3K2b b - d3 0 1", "e4d3", true},
		{"captures the pawn that gives check", "8/8/8/2k5/3Pp3/8/8/4K3 b - d3 0 1", "e4d3", true},
		{"interposes", "4k3/8/8/1b1pP3/8/8/8/5K2 w - d6 0 1", "e5d6", false},
	} {
		p := mustFEN(t, c.fen)
		m, _ := ParseUCI(c.move)
		if got := p.IsLegal(m); got != c.legal {
			t.Errorf("%s: legal = %v", c.name, got)
		}
		if !c.legal {
			continue
		}
		if !p.IsEnPassant(m) || !p.IsCapture(m) || p.CapturedSquare(m) != m.To^8 {
			t.Errorf("%s: not classified as en passant", c.name)
		}
		if next := p.Make(m); next.Count(p.Turn.Other(), Pawn) != p.Count(p.Turn.Other(), Pawn)-1 {
			t.Errorf("%s: the passed pawn is still there", c.name)
		}
	}
}

func TestHashIgnoresUselessEnPassant(t *testing.T) {
	same := func(a, b string) bool { return mustFEN(t, a).Hash() == mustFEN(t, b).Hash() }
	if !same("4k3/8/8/3p4/8/8/8/4K3 w - d6 0 1", "4k3/8/8/3p4/8/8/8/4K3 w - - 7 9") {
		t.Error("no pawn can capture, but the hash differs")
	}
	if !same("4k3/8/8/K2pP2r/8/8/8/8 w - d6 0 1", "4k3/8/8/K2pP2r/8/8/8/8 w - - 0 1") {
		t.Error("the capture is illegal, but the hash differs")
	}
	if same("4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1", "4k3/8/8/3pP3/8/8/8/4K3 w - - 0 1") {
		t.Error("the capture is legal, but the hash is the same")
	}
	if same("4k3/8/8/8/8/8/8/4K3 w - - 0 1", "4k3/8/8/8/8/8/8/4K3 b - - 0 1") {
		t.Error("the turn is not in the hash")
	}
	if same("4k3/8/8/8/8/8/8/4K2R w K - 0 1", "4k3/8/8/8/8/8/8/4K2R w - - 0 1") {
		t.Error("castling is not in the hash")
	}
}

func TestCastling(t *testing.T) {
	for _, c := range []struct {
		name, fen   string
		king, queen bool
	}{
		{"free", "4k3/8/8/8/8/8/8/R3K2R w KQ - 0 1", true, true},
		{"no rights", "4k3/8/8/8/8/8/8/R3K2R w - - 0 1", false, false},
		{"in check", "4k3/8/8/8/4r3/8/8/R3K2R w KQ - 0 1", false, false},
		{"through check", "3rkr2/8/8/8/8/8/8/R3K2R w KQ - 0 1", false, false},
		{"into check", "2r1k1r1/8/8/8/8/8/8/R3K2R w KQ - 0 1", false, false},
		{"only the rook is attacked", "1r2k2r/8/8/8/8/8/8/R3K2R w KQ - 0 1", true, true},
		{"blocked", "4k3/8/8/8/8/8/8/RN2K1NR w KQ - 0 1", false, false},
		{"black", "r3k2r/8/8/8/8/8/8/4K3 b kq - 0 1", true, true},
	} {
		p := mustFEN(t, c.fen)
		k := p.KingSquare(p.Turn)
		if got := p.IsLegal(Move{From: k, To: k + 2}); got != c.king {
			t.Errorf("%s: kingside = %v", c.name, got)
		}
		if got := p.IsLegal(Move{From: k, To: k - 2}); got != c.queen {
			t.Errorf("%s: queenside = %v", c.name, got)
		}
	}

	p := mustFEN(t, "r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1")
	m := Move{From: Sq(4, 0), To: Sq(2, 0)}
	if from, to := p.CastleRookMove(m); !p.IsCastle(m) || from != Sq(0, 0) || to != Sq(3, 0) {
		t.Errorf("the rook goes %s%s", from, to)
	}
	if got := p.Make(m).FEN(); got != "r3k2r/8/8/8/8/8/8/2KR3R b kq - 1 1" {
		t.Errorf("after O-O-O: %s", got)
	}
	// Taking a rook at home ends the right on both sides.
	if got := p.Make(Move{From: Sq(7, 0), To: Sq(7, 7)}).Castling.String(); got != "Qq" {
		t.Errorf("after Rxh8 the rights are %s", got)
	}
}

func TestPromotion(t *testing.T) {
	p := mustFEN(t, "3rk3/4P3/8/8/8/8/8/4K3 w - - 0 1")
	if got := len(p.LegalFrom(Sq(4, 6))); got != 4 { // exd8 in four ways; e8 is blocked
		t.Errorf("%d promotions, want 4", got)
	}
	if !p.IsPromotion(Sq(4, 6), Sq(3, 7)) || p.IsPromotion(Sq(4, 0), Sq(4, 1)) || p.IsPromotion(NoSquare, NoSquare) {
		t.Error("IsPromotion is wrong")
	}
	if p.IsLegal(Move{From: Sq(4, 6), To: Sq(3, 7)}) {
		t.Error("a promotion without a piece is legal")
	}
	next := p.Make(Move{Sq(4, 6), Sq(3, 7), Knight})
	if next.Board[Sq(3, 7)] != NewPiece(White, Knight) || next.Material(White) != 3 || next.Material(Black) != 0 {
		t.Errorf("after exd8=N: %s", next.FEN())
	}
}

func TestInsufficientMaterial(t *testing.T) {
	for _, c := range []struct {
		name, fen    string
		white, black bool
	}{
		{"bare kings", "4k3/8/8/8/8/8/8/4K3 w - - 0 1", true, true},
		{"knight", "4k3/8/8/8/8/8/8/4K1N1 w - - 0 1", true, true},
		{"bishop", "4k3/8/8/8/8/8/8/4KB2 w - - 0 1", true, true},
		{"two knights", "4k3/8/8/8/8/8/8/4K1NN w - - 0 1", false, true},
		{"bishops of one colour", "4kb2/8/8/8/8/8/8/2B1K3 w - - 0 1", true, true},
		{"bishops of both colours", "2b1k3/8/8/8/8/8/8/2B1K3 w - - 0 1", false, false},
		{"knight each", "4k1n1/8/8/8/8/8/8/4K1N1 w - - 0 1", false, false},
		{"knight against queen", "3qk3/8/8/8/8/8/8/4K1N1 w - - 0 1", true, false},
		{"knight against rook", "r3k3/8/8/8/8/8/8/4K1N1 w - - 0 1", false, false},
		{"bishop against pawn", "4k3/p7/8/8/8/8/8/4KB2 w - - 0 1", false, false},
		{"pawn", "4k3/8/8/8/8/8/P7/4K3 w - - 0 1", false, true},
	} {
		p := mustFEN(t, c.fen)
		if w, b := p.InsufficientMaterial(White), p.InsufficientMaterial(Black); w != c.white || b != c.black {
			t.Errorf("%s: white %v black %v", c.name, w, b)
		}
	}
}

func FuzzParseFEN(f *testing.F) {
	for _, c := range perftCases {
		f.Add(c.fen)
	}
	f.Add("4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1")
	f.Add("44/8/8/8/8/8/8/8 w KQkq e9 -1 0")
	f.Fuzz(func(t *testing.T, s string) {
		p, err := ParseFEN(s)
		if err != nil {
			return
		}
		if q, err := ParseFEN(p.FEN()); err != nil || q != p {
			t.Fatalf("%q: round trip gave %q, %v", s, q.FEN(), err)
		}
		for _, m := range p.LegalMoves() {
			next := p.Make(m)
			if next.Attacked(next.KingSquare(p.Turn), next.Turn) {
				t.Fatalf("%q: %s leaves the king in check", s, m.UCI())
			}
			if got, err := p.ParseSAN(p.SAN(m)); err != nil || got != m {
				t.Fatalf("%q: %s reads back as %s, %v", s, p.SAN(m), got.UCI(), err)
			}
		}
	})
}
