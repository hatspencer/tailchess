package chess

import "math/bits"

// A bitboard is a set of squares, bit n for Square n. Positions keep one per piece type and
// per colour next to the mailbox, because the computer opponent generates millions of moves.
type bitboard = uint64

func bit(s Square) bitboard       { return 1 << (s & 63) }
func first(b bitboard) Square     { return Square(bits.TrailingZeros64(b)) }
func several(b bitboard) bool     { return b&(b-1) != 0 }
func onBoard(file, rank int) bool { return file >= 0 && file < 8 && rank >= 0 && rank < 8 }

const (
	rank1, rank8 bitboard = 0xff, 0xff << 56
	lightSquares bitboard = 0x55aa55aa55aa55aa
)

// The ray directions. The first four grow the square number, the last four shrink it, which
// decides from which end the nearest blocker is found.
var directions = [8][2]int{{0, 1}, {1, 0}, {1, 1}, {-1, 1}, {0, -1}, {-1, 0}, {-1, -1}, {1, -1}}

const (
	north = iota
	east
	northEast
	northWest
	south
	west
	southWest
	southEast
)

var (
	knightAttacks [64]bitboard
	kingAttacks   [64]bitboard
	pawnAttacks   [2][64]bitboard // the squares a pawn of that colour attacks
	rays          [8][64]bitboard
	between       [64][64]bitboard // the squares strictly between two aligned squares
	lines         [64][64]bitboard // the whole line through two aligned squares
)

func init() {
	leap := func(s Square, df, dr int) bitboard {
		if f, r := s.File()+df, s.Rank()+dr; onBoard(f, r) {
			return bit(Sq(f, r))
		}
		return 0
	}
	for s := Square(0); s < 64; s++ {
		for _, d := range [8][2]int{{1, 2}, {2, 1}, {2, -1}, {1, -2}, {-1, -2}, {-2, -1}, {-2, 1}, {-1, 2}} {
			knightAttacks[s] |= leap(s, d[0], d[1])
		}
		for i, d := range directions {
			kingAttacks[s] |= leap(s, d[0], d[1])
			for n := 1; n < 8; n++ {
				rays[i][s] |= leap(s, n*d[0], n*d[1])
			}
		}
		pawnAttacks[White][s] = leap(s, -1, 1) | leap(s, 1, 1)
		pawnAttacks[Black][s] = leap(s, -1, -1) | leap(s, 1, -1)
	}
	for s := Square(0); s < 64; s++ {
		for i := range directions {
			opposite := (i + 4) % 8
			for b := rays[i][s]; b != 0; b &= b - 1 {
				t := first(b)
				between[s][t] = rays[i][s] & rays[opposite][t]
				lines[s][t] = rays[i][s] | rays[opposite][s] | bit(s)
			}
		}
	}
}

// up and down follow one ray to its first blocker, the blocker included. The sentinel bit is
// the corner the ray cannot leave, whose own ray is empty.
func up(dir int, s Square, occ bitboard) bitboard {
	r := rays[dir][s]
	return r ^ rays[dir][bits.TrailingZeros64(r&occ|1<<63)&63]
}

func down(dir int, s Square, occ bitboard) bitboard {
	r := rays[dir][s]
	return r ^ rays[dir][(63-bits.LeadingZeros64(r&occ|1))&63]
}

func rookAttacks(s Square, occ bitboard) bitboard {
	return up(north, s, occ) | up(east, s, occ) | down(south, s, occ) | down(west, s, occ)
}

func bishopAttacks(s Square, occ bitboard) bitboard {
	return up(northEast, s, occ) | up(northWest, s, occ) | down(southWest, s, occ) | down(southEast, s, occ)
}
