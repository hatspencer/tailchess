// Package chess is the rules of chess: positions, legal moves, FEN, SAN, PGN and how a game
// ends. It is pure: no clock, no network, no terminal. Every other package builds on these
// types, so their names and meanings are a contract.
package chess

// Color is a side.
type Color uint8

const (
	White Color = iota
	Black
)

// Other is the opposite side.
func (c Color) Other() Color { return c ^ 1 }

// String is "white" or "black".
func (c Color) String() string {
	if c == White {
		return "white"
	}
	return "black"
}

// PieceType is a kind of piece. NoType is the zero value.
type PieceType uint8

const (
	NoType PieceType = iota
	Pawn
	Knight
	Bishop
	Rook
	Queen
	King
)

// Letter is the upper-case SAN letter: "N", "B", "R", "Q", "K", and "P" for a pawn.
func (t PieceType) Letter() string {
	if t > King {
		return ""
	}
	return [...]string{"", "P", "N", "B", "R", "Q", "K"}[t]
}

// Piece is a coloured piece. NoPiece, the zero value, is an empty square.
type Piece uint8

// NoPiece is an empty square.
const NoPiece Piece = 0

// NewPiece makes the piece of colour c and type t. NewPiece(c, NoType) is NoPiece.
func NewPiece(c Color, t PieceType) Piece {
	if t == NoType {
		return NoPiece
	}
	return Piece(uint8(t) | uint8(c)<<3)
}

// Type is the kind of the piece, NoType for NoPiece.
func (p Piece) Type() PieceType { return PieceType(p & 7) }

// Color is the side of the piece. It is White for NoPiece: test p != NoPiece first.
func (p Piece) Color() Color { return Color(p >> 3 & 1) }

// Square is a square of the board: 0 is a1, 1 is b1, 7 is h1, 8 is a2, 63 is h8.
type Square uint8

// NoSquare is no square at all (an absent en passant target, for instance).
const NoSquare Square = 64

// Sq makes the square of file (0 is a) and rank (0 is rank 1).
func Sq(file, rank int) Square { return Square(rank*8 + file) }

// File is 0 for the a-file to 7 for the h-file.
func (s Square) File() int { return int(s) & 7 }

// Rank is 0 for the first rank to 7 for the eighth.
func (s Square) Rank() int { return int(s) >> 3 }

// String is the algebraic name, "e4", and "-" for NoSquare.
func (s Square) String() string {
	if s >= NoSquare {
		return "-"
	}
	return string([]byte{byte('a' + s.File()), byte('1' + s.Rank())})
}

// Move is a move by its squares. Promo is the piece a pawn becomes on the last rank and
// NoType otherwise. Castling is the king's move of two squares (e1g1, e1c1, e8g8, e8c8).
type Move struct {
	From, To Square
	Promo    PieceType
}

// UCI is the move in long algebraic form: "e2e4", "e7e8q", "e1g1".
func (m Move) UCI() string {
	s := m.From.String() + m.To.String()
	if l := m.Promo.Letter(); l != "" {
		s += string([]byte{l[0] + 'a' - 'A'})
	}
	return s
}
