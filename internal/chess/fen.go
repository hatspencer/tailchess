package chess

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
)

const pieceLetters = "?PNBRQK??pnbrqk?"

// Rune is the FEN letter of the piece, upper case for White, and '.' for NoPiece.
func (p Piece) Rune() rune {
	if p == NoPiece || p > 15 {
		return '.'
	}
	return rune(pieceLetters[p])
}

// FEN is the position in Forsyth-Edwards notation.
func (p Position) FEN() string {
	var b strings.Builder
	for r := 7; r >= 0; r-- {
		empty := 0
		for f := range 8 {
			pc := p.Board[Sq(f, r)]
			if pc == NoPiece {
				empty++
				continue
			}
			if empty > 0 {
				b.WriteByte(byte('0' + empty))
				empty = 0
			}
			b.WriteRune(pc.Rune())
		}
		if empty > 0 {
			b.WriteByte(byte('0' + empty))
		}
		if r > 0 {
			b.WriteByte('/')
		}
	}
	turn := "w"
	if p.Turn == Black {
		turn = "b"
	}
	fmt.Fprintf(&b, " %s %s %s %d %d", turn, p.Castling, p.EnPassant, p.Halfmove, p.Fullmove)
	return b.String()
}

// ParseFEN reads a position and refuses one that chess cannot be played from: a missing king,
// a pawn on the last rank, the side that just moved left in check, castling rights without
// king and rook at home, an en passant square without its pawn. The two counters may be
// absent, and are then 0 and 1.
func ParseFEN(s string) (Position, error) {
	p, err := parseFEN(s)
	if err != nil {
		return Position{}, fmt.Errorf("invalid FEN: %w", err)
	}
	return p, nil
}

func parseFEN(s string) (Position, error) {
	p := Position{EnPassant: NoSquare, Fullmove: 1}
	if len(s) > 200 {
		return p, errors.New("too long")
	}
	f := strings.Fields(s)
	if len(f) != 4 && len(f) != 6 {
		return p, fmt.Errorf("%d fields, want 6", len(f))
	}

	ranks := strings.Split(f[0], "/")
	if len(ranks) != 8 {
		return p, fmt.Errorf("%d ranks, want 8", len(ranks))
	}
	for i, row := range ranks {
		file, afterDigit := 0, false
		for j := 0; j < len(row); j++ {
			c := row[j]
			if c >= '1' && c <= '8' && !afterDigit {
				file += int(c - '0')
				afterDigit = true
			} else {
				at := strings.IndexByte(pieceLetters, c)
				if c == '?' || at < 0 {
					return p, fmt.Errorf("unexpected %q in rank %d", c, 8-i)
				}
				if file > 7 {
					return p, fmt.Errorf("rank %d is too long", 8-i)
				}
				p.put(Sq(file, 7-i), Piece(at))
				file++
				afterDigit = false
			}
		}
		if file != 8 {
			return p, fmt.Errorf("rank %d has %d squares", 8-i, file)
		}
	}
	for c := White; c <= Black; c++ {
		switch {
		case p.Count(c, King) != 1:
			return p, fmt.Errorf("%s has %d kings", c, p.Count(c, King))
		case p.Count(c, Pawn) > 8:
			return p, fmt.Errorf("%s has %d pawns", c, p.Count(c, Pawn))
		case bits.OnesCount64(p.byColor[c]) > 16:
			return p, fmt.Errorf("%s has more than 16 pieces", c)
		}
	}
	if p.byType[Pawn]&(rank1|rank8) != 0 {
		return p, errors.New("a pawn stands on the first or last rank")
	}

	switch f[1] {
	case "w":
	case "b":
		p.Turn = Black
		p.key ^= zobrist.black
	default:
		return p, fmt.Errorf("side to move %s, want w or b", quote(f[1]))
	}
	if p.attackers(p.king(p.Turn^1), p.Turn, p.occupied()) != 0 {
		return p, fmt.Errorf("%s is in check but %s is to move", p.Turn^1, p.Turn)
	}

	if f[2] != "-" {
		for i := 0; i < len(f[2]); i++ {
			at := strings.IndexByte("KQkq", f[2][i])
			if at < 0 || p.Castling&(1<<at) != 0 {
				return p, fmt.Errorf("castling rights %s", quote(f[2]))
			}
			c, home, rook := Color(at/2), Square(at/2*56), Square(7)
			if at%2 == 1 {
				rook = 0
			}
			if p.Board[home+4] != NewPiece(c, King) || p.Board[home+rook] != NewPiece(c, Rook) {
				return p, fmt.Errorf("castling right %c without king and rook at home", f[2][i])
			}
			p.Castling |= 1 << at
		}
	}
	p.key ^= zobrist.castling[p.Castling]

	if f[3] != "-" {
		sq, ok := parseSquare(f[3])
		if !ok {
			return p, fmt.Errorf("en passant square %s", quote(f[3]))
		}
		rank, origin := 5, sq+8
		if p.Turn == Black {
			rank, origin = 2, sq-8
		}
		if sq.Rank() != rank || p.Board[sq] != NoPiece || p.Board[origin] != NoPiece ||
			p.Board[sq^8] != NewPiece(p.Turn^1, Pawn) {
			return p, fmt.Errorf("no pawn has just passed %s", sq)
		}
		p.EnPassant = sq
	}

	if len(f) == 6 {
		var ok bool
		if p.Halfmove, ok = parseCounter(f[4]); !ok {
			return p, fmt.Errorf("halfmove clock %s", quote(f[4]))
		}
		// Some programs number the first move 0; it means 1.
		if p.Fullmove, ok = parseCounter(f[5]); !ok {
			return p, fmt.Errorf("move number %s", quote(f[5]))
		}
		p.Fullmove = max(p.Fullmove, 1)
	}
	return p, nil
}

// parseCounter reads up to four digits: no sign, no overflow.
func parseCounter(s string) (int, bool) {
	if len(s) == 0 || len(s) > 4 || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}
