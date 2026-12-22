package chess

import (
	"fmt"
	"strings"
)

const everywhere = ^bitboard(0)

// LegalMoves is every legal move of the side to move, in no promised order.
func (p Position) LegalMoves() []Move {
	return p.generate(make([]Move, 0, 48), false)
}

// AppendLegalMoves appends the legal moves to dst. It allocates only when dst is too small;
// a capacity of 256 always suffices for positions a game can reach.
func (p *Position) AppendLegalMoves(dst []Move) []Move { return p.generate(dst, false) }

// AppendCaptures appends the legal moves that change the material: captures, en passant and
// promotions, these to a queen only. It is what a quiescence search wants.
func (p *Position) AppendCaptures(dst []Move) []Move { return p.generate(dst, true) }

// LegalFrom is the legal moves of the piece on sq; a promotion is four of them.
func (p Position) LegalFrom(sq Square) []Move {
	var buf [256]Move
	var out []Move
	for _, m := range p.generate(buf[:0], false) {
		if m.From == sq {
			out = append(out, m)
		}
	}
	return out
}

// IsLegal reports whether m is a legal move. Any value of m is safe to ask about.
func (p Position) IsLegal(m Move) bool {
	var buf [256]Move
	for _, l := range p.generate(buf[:0], false) {
		if l == m {
			return true
		}
	}
	return false
}

// HasLegalMoves reports whether the side to move can move at all.
func (p Position) HasLegalMoves() bool {
	var buf [256]Move
	return len(p.generate(buf[:0], false)) > 0
}

// IsCheckmate reports whether the side to move is mated.
func (p Position) IsCheckmate() bool { return p.InCheck() && !p.HasLegalMoves() }

// IsStalemate reports whether the side to move has no move and is not in check.
func (p Position) IsStalemate() bool { return !p.InCheck() && !p.HasLegalMoves() }

// enPassantPawns is the pawns that may legally capture en passant now.
func (p *Position) enPassantPawns() bitboard {
	us, them := p.Turn, p.Turn^1
	king := p.king(us)
	if p.EnPassant >= NoSquare || king >= NoSquare {
		return 0
	}
	passed := bit(p.EnPassant ^ 8)
	var legal bitboard
	for b := pawnAttacks[them][p.EnPassant] & p.byType[Pawn] & p.byColor[us]; b != 0; b &= b - 1 {
		// Two pawns leave a line at once, which no pin test sees, so look at the board after
		// the capture. That covers a capture out of check as well.
		from := b & -b
		occ := p.occupied()&^(from|passed) | bit(p.EnPassant)
		if p.attackers(king, them, occ)&^passed == 0 {
			legal |= from
		}
	}
	return legal
}

func appendTo(dst []Move, from Square, targets bitboard) []Move {
	for ; targets != 0; targets &= targets - 1 {
		dst = append(dst, Move{From: from, To: first(targets)})
	}
	return dst
}

// generate appends the legal moves. Checks and pins are worked out first, so no move has to
// be tried and taken back.
func (p *Position) generate(dst []Move, capturesOnly bool) []Move {
	us, them := p.Turn, p.Turn^1
	own, enemy := p.byColor[us], p.byColor[them]
	occ := own | enemy
	king := p.king(us)
	if king >= NoSquare { // the zero Position
		return dst
	}
	wanted := ^own
	if capturesOnly {
		wanted = enemy
	}

	for b := kingAttacks[king] & wanted; b != 0; b &= b - 1 {
		// Without the king on the board, or he would shelter the square behind himself.
		if to := first(b); p.attackers(to, them, occ&^bit(king)) == 0 {
			dst = append(dst, Move{From: king, To: to})
		}
	}

	checkers := p.attackers(king, them, occ)
	if several(checkers) {
		return dst
	}
	answer := everywhere // the squares that end the check: capture or interpose
	if checkers != 0 {
		answer = checkers | between[king][first(checkers)]
	}

	straight, diagonal := p.byType[Rook]|p.byType[Queen], p.byType[Bishop]|p.byType[Queen]
	var pinned bitboard
	snipers := enemy & (rookAttacks(king, 0)&straight | bishopAttacks(king, 0)&diagonal)
	for ; snipers != 0; snipers &= snipers - 1 {
		if b := between[king][first(snipers)] & occ; b != 0 && !several(b) {
			pinned |= b & own
		}
	}

	allowed := wanted & answer
	for b := own &^ (p.byType[Pawn] | p.byType[King]); b != 0; b &= b - 1 {
		from := first(b)
		var t bitboard
		switch p.Board[from].Type() {
		case Knight:
			t = knightAttacks[from]
		case Bishop:
			t = bishopAttacks(from, occ)
		case Rook:
			t = rookAttacks(from, occ)
		case Queen:
			t = rookAttacks(from, occ) | bishopAttacks(from, occ)
		}
		t &= allowed
		if pinned&bit(from) != 0 {
			t &= lines[king][from]
		}
		dst = appendTo(dst, from, t)
	}

	for b := own & p.byType[Pawn]; b != 0; b &= b - 1 {
		from := first(b)
		t := pawnAttacks[us][from] & enemy
		var push, double bitboard
		if us == White {
			push = bit(from) << 8 &^ occ
			double = push & (0xff << 16) << 8 &^ occ
		} else {
			push = bit(from) >> 8 &^ occ
			double = push & (0xff << 40) >> 8 &^ occ
		}
		if capturesOnly {
			push, double = push&(rank1|rank8), 0
		}
		t = (t | push | double) & answer
		if pinned&bit(from) != 0 {
			t &= lines[king][from]
		}
		if t&(rank1|rank8) == 0 {
			dst = appendTo(dst, from, t)
			continue
		}
		for ; t != 0; t &= t - 1 {
			to := first(t)
			dst = append(dst, Move{from, to, Queen})
			if !capturesOnly {
				dst = append(dst, Move{from, to, Rook}, Move{from, to, Bishop}, Move{from, to, Knight})
			}
		}
	}
	if p.EnPassant < NoSquare {
		for b := p.enPassantPawns(); b != 0; b &= b - 1 {
			dst = append(dst, Move{From: first(b), To: p.EnPassant})
		}
	}

	if capturesOnly || checkers != 0 {
		return dst
	}
	kingside, queenside := WhiteKingside, WhiteQueenside
	if us == Black {
		kingside, queenside = BlackKingside, BlackQueenside
	}
	if p.Castling&kingside != 0 && occ&(bit(king+1)|bit(king+2)) == 0 &&
		p.attackers(king+1, them, occ) == 0 && p.attackers(king+2, them, occ) == 0 {
		dst = append(dst, Move{From: king, To: king + 2})
	}
	if p.Castling&queenside != 0 && occ&(bit(king-1)|bit(king-2)|bit(king-3)) == 0 &&
		p.attackers(king-1, them, occ) == 0 && p.attackers(king-2, them, occ) == 0 {
		dst = append(dst, Move{From: king, To: king - 2})
	}
	return dst
}

func parseSquare(s string) (Square, bool) {
	if len(s) != 2 || s[0] < 'a' || s[0] > 'h' || s[1] < '1' || s[1] > '8' {
		return NoSquare, false
	}
	return Sq(int(s[0]-'a'), int(s[1]-'1')), true
}

// ParseSquare reads a square name such as "e4".
func ParseSquare(s string) (Square, error) {
	sq, ok := parseSquare(s)
	if !ok {
		return NoSquare, fmt.Errorf("%s is not a square", quote(s))
	}
	return sq, nil
}

// ParseUCI reads a move such as "e2e4" or "e7e8q", in either case. It knows no position: the
// move can still be illegal.
func ParseUCI(s string) (Move, error) {
	bad := fmt.Errorf("%s is not a move like e2e4 or e7e8q", quote(s))
	if len(s) != 4 && len(s) != 5 {
		return Move{}, bad
	}
	l := strings.ToLower(s)
	if len(l) != len(s) {
		return Move{}, bad
	}
	from, ok1 := parseSquare(l[:2])
	to, ok2 := parseSquare(l[2:4])
	if !ok1 || !ok2 || from == to {
		return Move{}, bad
	}
	m := Move{From: from, To: to}
	if len(l) == 5 {
		if m.Promo = promotionPiece(l[4]); m.Promo == NoType {
			return Move{}, bad
		}
	}
	return m, nil
}

// promotionPiece is the piece of a letter a pawn can become, NoType for any other letter.
func promotionPiece(c byte) PieceType {
	switch c | 0x20 {
	case 'q':
		return Queen
	case 'r':
		return Rook
	case 'b':
		return Bishop
	case 'n':
		return Knight
	}
	return NoType
}

// quote shows foreign text in an error message: escaped, and cut when long.
func quote(s string) string {
	if len(s) > 40 {
		return fmt.Sprintf("%q...", s[:40])
	}
	return fmt.Sprintf("%q", s)
}
