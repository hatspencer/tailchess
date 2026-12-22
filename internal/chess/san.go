package chess

import (
	"errors"
	"fmt"
	"strings"
)

// The ways a move can be refused; test with errors.Is.
var (
	ErrIllegalMove    = errors.New("illegal move")
	ErrAmbiguousMove  = errors.New("ambiguous move")
	ErrNeedsPromotion = errors.New("the pawn needs a promotion piece")
	ErrGameOver       = errors.New("the game is over")
)

// SAN is the move as a score sheet has it: "Nbd2", "exd6", "O-O", "e8=Q+", "Qh4#". A move
// that is not legal comes back in UCI form.
func (p Position) SAN(m Move) string {
	var buf [256]Move
	legal := p.generate(buf[:0], false)
	found := false
	pt := p.at(m.From).Type()
	rivals, sameFile, sameRank := false, false, false
	for _, l := range legal {
		if l == m {
			found = true
		}
		if l.To == m.To && l.From != m.From && p.Board[l.From].Type() == pt {
			rivals = true
			sameFile = sameFile || l.From.File() == m.From.File()
			sameRank = sameRank || l.From.Rank() == m.From.Rank()
		}
	}
	if !found {
		return m.UCI()
	}

	var s string
	switch {
	case p.IsCastle(m):
		s = "O-O"
		if m.To < m.From {
			s = "O-O-O"
		}
	case pt == Pawn:
		if p.IsCapture(m) {
			s = m.From.String()[:1] + "x"
		}
		s += m.To.String()
		if m.Promo != NoType {
			s += "=" + m.Promo.Letter()
		}
	default:
		s = pt.Letter()
		from := m.From.String()
		switch {
		case !rivals:
		case !sameFile:
			s += from[:1]
		case !sameRank:
			s += from[1:]
		default:
			s += from
		}
		if p.IsCapture(m) {
			s += "x"
		}
		s += m.To.String()
	}
	if next := p.Make(m); next.InCheck() {
		if next.HasLegalMoves() {
			s += "+"
		} else {
			s += "#"
		}
	}
	return s
}

// ParseSAN reads a legal move the way people type one: SAN with or without its decoration
// ("exd5", "ed5", "Nf3+", "0-0", "e8Q", "e8=q"), UCI ("e7e8q", "e2-e4"), and piece letters in
// lower case. A "b" is the pawn on the b-file when that pawn can make the move, else a bishop.
func (p Position) ParseSAN(s string) (Move, error) {
	if len(s) > 32 {
		return Move{}, fmt.Errorf("%s is not a move", quote(s))
	}
	t := strings.TrimSpace(s)
	t = strings.TrimSpace(strings.TrimRight(t, "+#!?"))
	t = strings.TrimSpace(strings.TrimSuffix(t, "e.p."))

	switch strings.ReplaceAll(strings.ToUpper(strings.ReplaceAll(t, "-", "")), "0", "O") {
	case "OO":
		return p.castling(s, 2)
	case "OOO":
		return p.castling(s, -2)
	}

	t = strings.NewReplacer("-", "", "x", "", "X", "", ":", "", "=", "", "/", "", "(", "", ")", "").Replace(t)
	// "B1c3" is a bishop from the first rank, "b1c3" the piece on b1; "B1C3" is shouted UCI.
	bishop := len(t) > 2 && t[0] == 'B' && t[2] >= 'a'
	if m, err := ParseUCI(t); err == nil && !bishop {
		if p.IsLegal(m) {
			return m, nil
		}
		if p.IsPromotion(m.From, m.To) && m.Promo == NoType && p.IsLegal(Move{m.From, m.To, Queen}) {
			return Move{}, fmt.Errorf("%s: %w", quote(s), ErrNeedsPromotion)
		}
		return Move{}, fmt.Errorf("%s: %w", quote(s), ErrIllegalMove)
	}

	m, err := p.matchSAN(t)
	if err != nil && !errors.Is(err, ErrNeedsPromotion) && t != "" && strings.IndexByte("nbrqkp", t[0]) >= 0 {
		// The first reading, if it was one, says more about "bc3" than the second does.
		m2, err2 := p.matchSAN(strings.ToUpper(t[:1]) + t[1:])
		if err2 == nil || errors.Is(err, errNotAMove) {
			m, err = m2, err2
		}
	}
	if err != nil {
		return Move{}, fmt.Errorf("%s: %w", quote(s), err)
	}
	return m, nil
}

var errNotAMove = errors.New("not a move")

func (p *Position) castling(s string, step int) (Move, error) {
	if k := p.king(p.Turn); k == 4 || k == 60 {
		if m := (Move{From: k, To: Square(int(k) + step)}); p.IsLegal(m) {
			return m, nil
		}
	}
	return Move{}, fmt.Errorf("%s: %w", quote(s), ErrIllegalMove)
}

// matchSAN finds the one legal move for [piece][file][rank]square[promotion].
func (p *Position) matchSAN(s string) (Move, error) {
	pt := Pawn
	if s != "" {
		if i := strings.IndexByte("PNBRQK", s[0]); i >= 0 {
			pt, s = Pawn+PieceType(i), s[1:]
		}
	}
	promo := NoType
	if n := len(s); pt == Pawn && n > 2 {
		if promo = promotionPiece(s[n-1]); promo != NoType {
			s = s[:n-1]
		}
	}
	if len(s) < 2 {
		return Move{}, errNotAMove
	}
	to, ok := parseSquare(s[len(s)-2:])
	if !ok {
		return Move{}, errNotAMove
	}
	file, rank := -1, -1
	s = s[:len(s)-2]
	if s != "" && s[0] >= 'a' && s[0] <= 'h' {
		file, s = int(s[0]-'a'), s[1:]
	}
	if s != "" && s[0] >= '1' && s[0] <= '8' {
		rank, s = int(s[0]-'1'), s[1:]
	}
	if s != "" {
		return Move{}, errNotAMove
	}

	var buf [256]Move
	var found Move
	n, needsPromotion := 0, false
	for _, m := range p.generate(buf[:0], false) {
		if m.To != to || p.Board[m.From].Type() != pt ||
			file >= 0 && m.From.File() != file || rank >= 0 && m.From.Rank() != rank {
			continue
		}
		if m.Promo != promo {
			needsPromotion = needsPromotion || promo == NoType
			continue
		}
		found = m
		n++
	}
	switch {
	case n == 1:
		return found, nil
	case n > 1:
		return Move{}, ErrAmbiguousMove
	case needsPromotion:
		return Move{}, ErrNeedsPromotion
	}
	return Move{}, ErrIllegalMove
}
