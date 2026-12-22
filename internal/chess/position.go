package chess

import "math/bits"

// CastlingRights is the set of castlings still possible as far as king and rooks have not moved.
type CastlingRights uint8

const (
	WhiteKingside CastlingRights = 1 << iota
	WhiteQueenside
	BlackKingside
	BlackQueenside
)

// String is the FEN form: "KQkq", or "-" for none.
func (r CastlingRights) String() string {
	s := ""
	for i, c := range "KQkq" {
		if r&(1<<i) != 0 {
			s += string(c)
		}
	}
	if s == "" {
		return "-"
	}
	return s
}

// Position is everything the rules need to know about one moment of a game, except the
// history that repetition needs. It is a comparable value: copy it freely.
//
// The fields are for reading. Private indexes mirror them, so make a position with Start,
// ParseFEN or Make and never by writing fields, and send it elsewhere as its FEN.
type Position struct {
	Board    [64]Piece
	Turn     Color
	Castling CastlingRights
	// EnPassant is the square a pawn just skipped with a double step, NoSquare otherwise. It
	// is set after every double step, also when nothing can capture there.
	EnPassant Square
	// Halfmove counts the plies since the last capture or pawn move.
	Halfmove int
	// Fullmove is the move number, from 1, growing after Black's move.
	Fullmove int

	byType  [7]bitboard
	byColor [2]bitboard
	key     uint64 // the hash of the pieces, castling rights and turn; Hash adds en passant
}

// StartFEN is the standard starting position.
const StartFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

var startPosition = func() Position {
	p, err := ParseFEN(StartFEN)
	if err != nil {
		panic(err)
	}
	return p
}()

// Start is the standard starting position.
func Start() Position { return startPosition }

// Zobrist keys, filled from a fixed seed so hashes are the same in every process.
var zobrist = func() (z struct {
	piece     [16][64]uint64
	castling  [16]uint64
	enPassant [8]uint64
	black     uint64
}) {
	seed := uint64(0x7461696c63686573)
	next := func() uint64 { // splitmix64
		seed += 0x9e3779b97f4a7c15
		x := seed
		x = (x ^ x>>30) * 0xbf58476d1ce4e5b9
		x = (x ^ x>>27) * 0x94d049bb133111eb
		return x ^ x>>31
	}
	for i := range z.piece {
		for j := range z.piece[i] {
			z.piece[i][j] = next()
		}
	}
	for i := range z.castling {
		z.castling[i] = next()
	}
	for i := range z.enPassant {
		z.enPassant[i] = next()
	}
	z.black = next()
	return z
}()

// castlingLost is the rights that end when a piece leaves or reaches a square.
var castlingLost = [64]CastlingRights{
	0: WhiteQueenside, 4: WhiteKingside | WhiteQueenside, 7: WhiteKingside,
	56: BlackQueenside, 60: BlackKingside | BlackQueenside, 63: BlackKingside,
}

func (p *Position) put(s Square, pc Piece) {
	p.Board[s] = pc
	p.byType[pc.Type()] |= bit(s)
	p.byColor[pc.Color()] |= bit(s)
	p.key ^= zobrist.piece[pc&15][s&63]
}

func (p *Position) take(s Square) {
	pc := p.Board[s]
	p.Board[s] = NoPiece
	p.byType[pc.Type()] &^= bit(s)
	p.byColor[pc.Color()] &^= bit(s)
	p.key ^= zobrist.piece[pc&15][s&63]
}

func (p *Position) occupied() bitboard { return p.byColor[White] | p.byColor[Black] }

// Hash identifies the position for repetition and transposition tables. Two positions with
// the same pieces, turn, castling rights and en passant possibility hash the same, whatever
// their move counters; an en passant square counts only when a capture there is legal, as the
// repetition rule has it.
func (p Position) Hash() uint64 {
	if p.EnPassant < NoSquare && p.enPassantPawns() != 0 {
		return p.key ^ zobrist.enPassant[p.EnPassant.File()]
	}
	return p.key
}

// KingSquare is where the king of c stands.
func (p Position) KingSquare(c Color) Square { return p.king(c) }

func (p *Position) king(c Color) Square {
	return first(p.byType[King] & p.byColor[c&1]) // 64, NoSquare, when there is none
}

// attackers is the set of pieces of colour by that attack s, given the occupied squares.
func (p *Position) attackers(s Square, by Color, occ bitboard) bitboard {
	t := &p.byType
	return p.byColor[by] & (pawnAttacks[by^1][s]&t[Pawn] |
		knightAttacks[s]&t[Knight] |
		kingAttacks[s]&t[King] |
		rookAttacks(s, occ)&(t[Rook]|t[Queen]) |
		bishopAttacks(s, occ)&(t[Bishop]|t[Queen]))
}

// Attacked reports whether a piece of colour by attacks sq, pinned or not.
func (p Position) Attacked(sq Square, by Color) bool {
	return sq < NoSquare && p.attackers(sq, by&1, p.occupied()) != 0
}

// InCheck reports whether the side to move is in check.
func (p Position) InCheck() bool {
	k := p.king(p.Turn)
	return k < NoSquare && p.attackers(k, p.Turn^1, p.occupied()) != 0
}

// Make is the position after m, which must be legal (see IsLegal, or use Game.Push).
func (p Position) Make(m Move) Position {
	us := p.Turn
	pc := p.Board[m.From]
	p.Halfmove++
	if p.Board[m.To] != NoPiece {
		p.take(m.To)
		p.Halfmove = 0
	}
	p.take(m.From)
	enPassant := NoSquare
	switch pc.Type() {
	case Pawn:
		p.Halfmove = 0
		if m.To == p.EnPassant {
			p.take(m.To ^ 8)
		} else if m.To == m.From+16 || m.From == m.To+16 {
			enPassant = (m.From + m.To) / 2
		}
		if m.Promo != NoType {
			pc = NewPiece(us, m.Promo)
		}
	case King:
		if from, to := castleRook(m); from != NoSquare {
			rook := p.Board[from]
			p.take(from)
			p.put(to, rook)
		}
	}
	p.put(m.To, pc)
	p.EnPassant = enPassant
	if lost := (castlingLost[m.From] | castlingLost[m.To]) & p.Castling; lost != 0 {
		p.key ^= zobrist.castling[p.Castling&15]
		p.Castling &^= lost
		p.key ^= zobrist.castling[p.Castling&15]
	}
	if us == Black {
		p.Fullmove++
	}
	p.Turn = us ^ 1
	p.key ^= zobrist.black
	return p
}

// MakeNull passes the turn, for the null-move pruning of an engine. It is not a chess move
// and must not be used in check.
func (p Position) MakeNull() Position {
	p.EnPassant = NoSquare
	p.Halfmove++
	if p.Turn == Black {
		p.Fullmove++
	}
	p.Turn ^= 1
	p.key ^= zobrist.black
	return p
}

// castleRook is the rook's part of a king move of two squares, NoSquare for any other.
func castleRook(m Move) (from, to Square) {
	switch {
	case m.To == m.From+2:
		return m.From + 3, m.From + 1
	case m.From == m.To+2:
		return m.From - 4, m.From - 1
	}
	return NoSquare, NoSquare
}

func (p *Position) at(s Square) Piece {
	if s >= NoSquare {
		return NoPiece
	}
	return p.Board[s]
}

// IsEnPassant reports whether m, a legal move, captures en passant.
func (p Position) IsEnPassant(m Move) bool {
	return p.EnPassant < NoSquare && m.To == p.EnPassant && p.at(m.From).Type() == Pawn &&
		m.From.File() != m.To.File()
}

// IsCapture reports whether m, a legal move, captures, en passant included.
func (p Position) IsCapture(m Move) bool { return p.CapturedSquare(m) != NoSquare }

// CapturedSquare is where the piece that m captures stands: m.To, the square of the passed
// pawn for en passant, or NoSquare when m captures nothing.
func (p Position) CapturedSquare(m Move) Square {
	if p.at(m.To) != NoPiece {
		return m.To
	}
	if p.IsEnPassant(m) {
		return m.To ^ 8
	}
	return NoSquare
}

// IsCastle reports whether m, a legal move, is castling.
func (p Position) IsCastle(m Move) bool {
	from, _ := castleRook(m)
	return from != NoSquare && p.at(m.From).Type() == King
}

// CastleRookMove is the rook's move of a castling m, and NoSquare twice for any other move.
func (p Position) CastleRookMove(m Move) (from, to Square) {
	if !p.IsCastle(m) {
		return NoSquare, NoSquare
	}
	return castleRook(m)
}

// IsPromotion reports whether from holds a pawn and to is its last rank, so that a move
// between them needs a promotion piece. It does not say that the move is legal.
func (p Position) IsPromotion(from, to Square) bool {
	pc := p.at(from)
	return pc.Type() == Pawn && to < NoSquare && to.Rank() == 7*int(pc.Color()^1)
}

// Value is the usual count of a piece in pawns: 1, 3, 3, 5, 9, and 0 for a king.
func (t PieceType) Value() int {
	if t > King {
		return 0
	}
	return [...]int{0, 1, 3, 3, 5, 9, 0}[t]
}

// Material is the sum of the piece values of c, in pawns.
func (p Position) Material(c Color) int {
	n := 0
	for t := Pawn; t < King; t++ {
		n += t.Value() * p.Count(c, t)
	}
	return n
}

// Count is how many pieces of type t the side c has.
func (p Position) Count(c Color, t PieceType) int {
	if t == NoType || t > King {
		return 0
	}
	return bits.OnesCount64(p.byColor[c&1] & p.byType[t])
}

// InsufficientMaterial reports whether c cannot mate by any sequence of legal moves, however
// badly the other side plays, judged by the pieces alone. When c's opponent runs out of time,
// the game is then a draw.
func (p Position) InsufficientMaterial(c Color) bool {
	own, other := p.byColor[c&1], p.byColor[c&1^1]
	t := &p.byType
	switch {
	case own&(t[Pawn]|t[Rook]|t[Queen]) != 0:
		return false
	case own&t[Knight] != 0:
		// A lone knight mates only a king boxed in by its own men, and a queen never boxes it
		// in: she could always take the knight or step between.
		return !several(own&^t[King]) && other&^(t[King]|t[Queen]) == 0
	case own&t[Bishop] != 0:
		oneColour := t[Bishop]&lightSquares == 0 || t[Bishop]&^lightSquares == 0
		return oneColour && t[Pawn]|t[Knight] == 0
	}
	return true
}

// DeadPosition reports whether neither side has the material to mate: the game is a draw.
func (p Position) DeadPosition() bool {
	return p.InsufficientMaterial(White) && p.InsufficientMaterial(Black)
}
