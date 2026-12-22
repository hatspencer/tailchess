package chess

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// The published counts of the special leaf moves of perft pin the detection itself: a node
// count stays right when a mate is taken for a check, these do not.
func TestPerftDetails(t *testing.T) {
	type details struct{ enPassant, castles, promotions, checks, mates int }
	fens := map[string]string{}
	for _, c := range perftCases {
		fens[c.name] = c.fen
	}
	for _, c := range []struct {
		name  string
		depth int
		want  details
	}{
		{"start", 4, details{0, 0, 0, 469, 8}},
		{"kiwipete", 3, details{45, 3162, 0, 993, 1}},
		{"position 3", 4, details{123, 0, 0, 1680, 17}},
		{"position 3", 5, details{1165, 0, 0, 52950, 0}},
		{"position 4", 3, details{4, 0, 120, 38, 22}},
		{"position 4", 4, details{0, 7795, 60032, 15492, 5}},
	} {
		var got details
		var count func(p Position, depth int)
		count = func(p Position, depth int) {
			for _, m := range p.LegalMoves() {
				next := p.Make(m)
				if depth > 1 {
					count(next, depth-1)
					continue
				}
				got.enPassant += int(b2u(p.IsEnPassant(m)))
				got.castles += int(b2u(p.IsCastle(m)))
				got.promotions += int(b2u(m.Promo != NoType))
				got.checks += int(b2u(next.InCheck()))
				got.mates += int(b2u(next.IsCheckmate()))
			}
		}
		count(mustFEN(t, fens[c.name]), c.depth)
		if got != c.want {
			t.Errorf("%s at depth %d: %+v, want %+v", c.name, c.depth, got, c.want)
		}
	}
}

// Positions that are easily misjudged, with every legal move of the side to move.
func TestLegalMovesDecideTheGame(t *testing.T) {
	for _, c := range []struct {
		name, fen string
		check     bool
		legal     string // UCI, sorted
	}{
		// A player reported this one as a missed mate. The bishop can step between.
		{"reported: only Bc1", "2kr1b1r/p4ppp/1pn5/1bp5/4nP2/3PBN2/2P1B1PP/q2K3R w - - 0 1", true, "e3c1"},
		{"reported, without the bishop", "2kr1b1r/p4ppp/1pn5/1bp5/4nP2/3P1N2/2P1B1PP/q2K3R w - - 0 1", true, ""},

		{"only a capture by a rook", "R5k1/5ppp/8/8/8/8/r7/6K1 b - - 0 1", true, "a2a8"},
		{"only an interposition", "R5k1/5ppp/8/8/8/8/3r4/6K1 b - - 0 1", true, "d2d8"},
		{"a free knight interposes", "R5k1/6pp/3Nn3/8/8/8/8/6K1 b - - 0 1", true, "e6d8 e6f8"},
		{"a pinned knight does not", "R5k1/6pp/3Nn3/8/8/1B6/8/6K1 b - - 0 1", true, ""},
		{"no step back along the line of check", "4k3/8/8/8/8/8/3PPP2/r3K3 w - - 0 1", true, ""},
		{"double check: only the king moves", "rnbk1b1r/pp3ppp/2p5/4q1B1/4n3/8/PPP2PPP/2KR1BNR b - - 1 10", true, "d8c7 d8e8"},

		{"only en passant, in check", "1r1r3k/8/8/3pP3/2K5/7r/8/6b1 w - d6 0 1", true, "e5d6"},
		{"the same without the right", "1r1r3k/8/8/3pP3/2K5/7r/8/6b1 w - - 0 1", true, ""},
		{"only en passant, not in check", "7k/8/4p3/3pP3/8/1q6/8/K7 w - d6 0 1", false, "e5d6"},
		{"the same without the right", "7k/8/4p3/3pP3/8/1q6/8/K7 w - - 0 1", false, ""},
		{"en passant would open the rank", "1rb3k1/8/4p3/K2pP2r/8/8/1n6/8 w - d6 0 1", false, ""},

		{"queen and king, White to move", "8/8/8/8/8/2k5/2q5/K7 w - - 0 1", false, ""},
		{"a pinned bishop", "kb5R/8/1K6/8/8/8/8/8 b - - 0 1", false, ""},
		{"a pinned knight and a blocked pawn", "kn5R/8/1K6/p7/P7/8/8/8 b - - 0 1", false, ""},
	} {
		p := mustFEN(t, c.fen)
		var moves []string
		for _, m := range p.LegalMoves() {
			moves = append(moves, m.UCI())
		}
		slices.Sort(moves)
		if got := strings.Join(moves, " "); got != c.legal {
			t.Errorf("%s: legal moves %q, want %q", c.name, got, c.legal)
		}
		stuck := c.legal == ""
		if p.InCheck() != c.check || p.IsCheckmate() != (c.check && stuck) || p.IsStalemate() != (!c.check && stuck) {
			t.Errorf("%s: check %v, mate %v, stalemate %v", c.name, p.InCheck(), p.IsCheckmate(), p.IsStalemate())
		}
		switch g := fromFEN(t, c.fen); {
		case !stuck:
			outcome(t, g, InProgress, NoReason)
		case c.check:
			outcome(t, g, Win(p.Turn.Other()), Checkmate)
		default:
			outcome(t, g, Draw, Stalemate)
		}
	}
}

// The moves are in full SAN, so this pins the + and # as well as the outcome.
func TestGameEndings(t *testing.T) {
	for _, c := range []struct {
		name, fen, moves string
		result           Result
		why              Reason
	}{
		{"back rank", "6k1/5ppp/8/8/8/8/5PPP/3R2K1 w - - 0 1", "Rd8#", WhiteWins, Checkmate},
		{"back rank, Black", "3r2k1/5ppp/8/8/8/8/5PPP/6K1 b - - 0 1", "Rd1#", BlackWins, Checkmate},
		{"smothered", "6rk/6pp/8/6N1/8/8/8/6K1 w - - 0 1", "Nf7#", WhiteWins, Checkmate},
		{"the pawn that could take is pinned", StartFEN,
			"e4 c6 d4 d5 Nc3 dxe4 Nxe4 Nd7 Qe2 Ngf6 Nd6#", WhiteWins, Checkmate},
		{"double check", "3qkr2/5p2/8/8/8/8/4B3/4R1K1 w - - 0 1", "Bb5#", WhiteWins, Checkmate},
		{"the bishop alone lets the queen between", "3qkr2/5p2/8/8/8/8/4B3/6K1 w - - 0 1", "Bb5+ Qd7", InProgress, NoReason},
		{"double check, then mate", "rnb1kb1r/pp3ppp/2p5/4q3/4n3/3Q4/PPPB1PPP/2KR1BNR w kq - 0 9",
			"Qd8+ Kxd8 Bg5+ Kc7 Bd8#", WhiteWins, Checkmate},
		{"promotion to a queen", "6k1/4Pppp/8/8/8/8/8/6K1 w - - 0 1", "e8=Q#", WhiteWins, Checkmate},
		{"promotion to a knight", "6br/5Ppk/7p/8/8/8/8/6K1 w - - 0 1", "f8=N#", WhiteWins, Checkmate},
		{"en passant", "3rkr2/3p1p2/8/4P3/8/7B/8/4R1K1 b - - 0 1", "d5 exd6#", WhiteWins, Checkmate},
		{"castling kingside", "5k2/8/8/8/8/8/4R1R1/4K2R w K - 0 1", "O-O#", WhiteWins, Checkmate},
		{"castling queenside", "3k4/8/8/8/8/8/2R1R3/R3K3 w Q - 0 1", "O-O-O#", WhiteWins, Checkmate},
		{"queen stalemates", "k7/8/2K5/8/8/8/8/2Q5 w - - 0 1", "Qc2 Kb8 Qh7 Ka8 Qc7", Draw, Stalemate},
		{"promotion stalemates", "8/k1P5/2K5/8/8/8/8/8 w - - 0 1", "c8=Q", Draw, Stalemate},
		{"check from a passed pawn, taken", "4k3/3p4/8/4P3/2K5/8/8/8 b - - 0 1", "d5+ exd6", InProgress, NoReason},
		{"check from an en passant capture", "8/2k5/8/3pP3/8/8/8/4K3 w - d6 0 1", "exd6+", InProgress, NoReason},
	} {
		g := fromFEN(t, c.fen)
		moves := strings.Fields(c.moves)
		play(t, g, moves...)
		if got := g.SANs(); !slices.Equal(got, moves) {
			t.Errorf("%s: the score is %v, want %v", c.name, got, moves)
		}
		outcome(t, g, c.result, c.why)
	}
}

func TestEnPassantRight(t *testing.T) {
	for _, c := range []struct {
		name, start, before, fen, wait, capture, after string
	}{
		{"White", StartFEN, "e4 a6 e5 d5", "rnbqkbnr/1pp1pppp/p7/3pP3/8/8/PPPP1PPP/RNBQKBNR w KQkq d6 0 3",
			"Nf3 h6", "exd6", "rnbqkbnr/1pp1pppp/p2P4/8/8/8/PPPP1PPP/RNBQKBNR b KQkq - 0 3"},
		{"Black", StartFEN, "a3 e5 a4 e4 d4", "rnbqkbnr/pppp1ppp/8/8/P2Pp3/8/1PP1PPPP/RNBQKBNR b KQkq d3 0 3",
			"Nc6 Nc3", "exd3", "rnbqkbnr/pppp1ppp/8/8/P7/3p4/1PP1PPPP/RNBQKBNR w KQkq - 0 4"},
		{"the first move of the record", "4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1", "", "4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1",
			"Kd1 Kd8", "exd6", "4k3/8/3P4/8/8/8/8/4K3 b - - 0 1"},
	} {
		g := fromFEN(t, c.start)
		play(t, g, strings.Fields(c.before)...)
		if got := g.Position().FEN(); got != c.fen {
			t.Errorf("%s: before: %s, want %s", c.name, got, c.fen)
		}
		if p := mustFEN(t, c.fen); p != g.Position() {
			t.Errorf("%s: the FEN reads back as %s", c.name, p.FEN())
		}

		// The right lasts for one move only.
		late := g.Clone()
		play(t, late, strings.Fields(c.wait)...)
		if err := late.PushSAN(c.capture); !errors.Is(err, ErrIllegalMove) {
			t.Errorf("%s: a move later, %s gives %v", c.name, c.capture, err)
		}
		if late.Position().EnPassant != NoSquare {
			t.Errorf("%s: the right is still there: %s", c.name, late.Position().FEN())
		}

		play(t, g, c.capture)
		if got := g.Position().FEN(); got != c.after {
			t.Errorf("%s: after: %s, want %s", c.name, got, c.after)
		}
		if got := g.SANs(); got[len(got)-1] != c.capture {
			t.Errorf("%s: written as %s", c.name, got[len(got)-1])
		}
		g2, _, err := ParsePGN(g.PGN(nil))
		if err != nil || !slices.Equal(g2.Moves(), g.Moves()) || g2.Position() != g.Position() {
			t.Errorf("%s: the PGN does not give the game back: %v\n%s", c.name, err, g.PGN(nil))
		}
	}

	if p := mustFEN(t, "7K/8/8/8/k2Pp2R/8/8/8 b - d3 0 1"); p.IsLegal(Move{From: Sq(4, 3), To: Sq(3, 2)}) {
		t.Error("Black may expose his king on the rank")
	}
}
