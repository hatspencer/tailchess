package engine

import (
	"math/bits"

	"tailchess/internal/chess"
)

// Precomputed squares, as bits: bit 0 is a1, as in chess.Square.
var (
	rays          [8][64]uint64 // the first four go up the board, the last four down
	knightAttacks [64]uint64
	kingAttacks   [64]uint64
	passedMask    [2][64]uint64 // where an enemy pawn would stop or take a pawn
	fileMask      [8]uint64
	besideMask    [8]uint64        // the neighbouring files
	pst           [2][16][64]int32 // material and square, middlegame and endgame, white positive
)

const darkSquares = 0xaa55aa55aa55aa55

func init() {
	dirs := [8][2]int{{0, 1}, {1, 0}, {1, 1}, {-1, 1}, {0, -1}, {-1, 0}, {-1, -1}, {1, -1}}
	step := func(s, df, dr int) (uint64, bool) {
		f, r := s&7+df, s>>3+dr
		if f < 0 || f > 7 || r < 0 || r > 7 {
			return 0, false
		}
		return 1 << (r*8 + f), true
	}
	for f := range 8 {
		fileMask[f] = 0x0101010101010101 << f
	}
	for f := range 8 {
		if f > 0 {
			besideMask[f] |= fileMask[f-1]
		}
		if f < 7 {
			besideMask[f] |= fileMask[f+1]
		}
	}
	for s := range 64 {
		for d, v := range dirs {
			for n := 1; ; n++ {
				b, ok := step(s, v[0]*n, v[1]*n)
				if !ok {
					break
				}
				rays[d][s] |= b
			}
			b, _ := step(s, v[0], v[1])
			kingAttacks[s] |= b
		}
		for _, v := range [8][2]int{{1, 2}, {2, 1}, {2, -1}, {1, -2}, {-1, -2}, {-2, -1}, {-2, 1}, {-1, 2}} {
			b, _ := step(s, v[0], v[1])
			knightAttacks[s] |= b
		}
		f, r := s&7, s>>3
		files := fileMask[f] | besideMask[f]
		if r < 7 {
			passedMask[chess.White][s] = files & (^uint64(0) << (8 * (r + 1)))
		}
		passedMask[chess.Black][s] = files & (1<<(8*r) - 1)
	}
	for t := chess.Pawn; t <= chess.King; t++ {
		for s := range 64 {
			for phase := range 2 {
				// The tables are written as seen by White, eighth rank first.
				pst[phase][chess.NewPiece(chess.White, t)][s] = int32(pieceValue[phase][t] + squareValue[phase][t][s^56])
				pst[phase][chess.NewPiece(chess.Black, t)][s] = -int32(pieceValue[phase][t] + squareValue[phase][t][s])
			}
		}
	}
}

func rayUp(d, s int, occ uint64) uint64 {
	r := rays[d][s]
	if b := r & occ; b != 0 {
		r ^= rays[d][bits.TrailingZeros64(b)]
	}
	return r
}

func rayDown(d, s int, occ uint64) uint64 {
	r := rays[d][s]
	if b := r & occ; b != 0 {
		r ^= rays[d][63-bits.LeadingZeros64(b)]
	}
	return r
}

func rookAttacks(s int, occ uint64) uint64 {
	// Direction 1 goes right, up in square numbers; 5 goes left.
	return rayUp(0, s, occ) | rayUp(1, s, occ) | rayDown(4, s, occ) | rayDown(5, s, occ)
}

func bishopAttacks(s int, occ uint64) uint64 {
	return rayUp(2, s, occ) | rayUp(3, s, occ) | rayDown(6, s, occ) | rayDown(7, s, occ)
}

// Weights by piece type.
var (
	phaseWeight = [8]int{chess.Knight: 1, chess.Bishop: 1, chess.Rook: 2, chess.Queen: 4}
	// Mobility: points per reachable square above the usual number.
	mobilityMG    = [8]int{chess.Knight: 4, chess.Bishop: 4, chess.Rook: 2, chess.Queen: 1}
	mobilityEG    = [8]int{chess.Knight: 4, chess.Bishop: 5, chess.Rook: 4, chess.Queen: 3}
	mobilityUsual = [8]int{chess.Knight: 4, chess.Bishop: 6, chess.Rook: 7, chess.Queen: 13}
	// Danger to a king per square next to him that a piece reaches.
	kingDanger = [8]int{chess.Knight: 7, chess.Bishop: 6, chess.Rook: 9, chess.Queen: 14}

	passedMG = [8]int{0, 0, 2, 6, 14, 28, 45, 0} // by the rank as its owner counts
	passedEG = [8]int{0, 5, 10, 20, 38, 65, 100, 0}
)

const fullPhase = 24

// evaluate is the static judgement of p in centipawns for its side to move.
func evaluate(p *chess.Position) int {
	var pieces [2][8]uint64
	var mg32, eg32 int32
	for s, pc := range &p.Board {
		if pc != chess.NoPiece {
			pieces[pc>>3&1][pc&7] |= 1 << s
			mg32 += pst[0][pc&15][s]
			eg32 += pst[1][pc&15][s]
		}
	}
	mg, eg := int(mg32), int(eg32)
	var all, pawnHits [2]uint64
	for c := range 2 {
		for t := chess.Pawn; t <= chess.King; t++ {
			all[c] |= pieces[c][t]
		}
	}
	occ := all[0] | all[1]
	const notA, notH = ^uint64(0x0101010101010101), ^uint64(0x8080808080808080)
	pawnHits[0] = pieces[0][chess.Pawn]&notA<<7 | pieces[0][chess.Pawn]&notH<<9
	pawnHits[1] = pieces[1][chess.Pawn]&notH>>7 | pieces[1][chess.Pawn]&notA>>9

	phase := 0
	var minors, majors [2]int
	sign := 1
	for c := range 2 {
		own, enemy := &pieces[c], &pieces[c^1]
		pawns := own[chess.Pawn]
		var m, e int

		for b := pawns; b != 0; b &= b - 1 {
			s := bits.TrailingZeros64(b)
			f, rank := s&7, s>>3^(7*c)
			if pawns&besideMask[f] == 0 {
				m -= 10
				e -= 12
			}
			ahead := passedMask[c][s]
			if pawns&fileMask[f]&ahead != 0 {
				m -= 8
				e -= 18
			} else if enemy[chess.Pawn]&ahead == 0 {
				m += passedMG[rank]
				e += passedEG[rank]
				if occ&fileMask[f]&ahead == 0 {
					e += passedEG[rank] / 4
				}
			}
		}

		enemyKing := bits.TrailingZeros64(enemy[chess.King]) & 63
		zone := kingAttacks[enemyKing]
		danger, attackers := 0, 0
		for t := chess.Knight; t <= chess.Queen; t++ {
			for b := own[t]; b != 0; b &= b - 1 {
				s := bits.TrailingZeros64(b)
				phase += phaseWeight[t]
				var hits uint64
				switch t {
				case chess.Knight:
					hits = knightAttacks[s]
					minors[c]++
				case chess.Bishop:
					hits = bishopAttacks(s, occ)
					minors[c]++
				case chess.Rook:
					hits = rookAttacks(s, occ)
					majors[c]++
					if f := fileMask[s&7]; f&pawns == 0 {
						m += 8
						if f&enemy[chess.Pawn] == 0 {
							m += 10
							e += 4
						}
					}
				case chess.Queen:
					hits = rookAttacks(s, occ) | bishopAttacks(s, occ)
					majors[c] += 2
				}
				free := bits.OnesCount64(hits&^all[c]&^pawnHits[c^1]) - mobilityUsual[t]
				m += free * mobilityMG[t]
				e += free * mobilityEG[t]
				if n := bits.OnesCount64(hits & zone); n != 0 {
					attackers++
					danger += n * kingDanger[t]
				}
			}
		}
		if attackers > 1 { // one piece alone gives no attack
			m += danger * min(attackers, 5) / 4
		}
		if own[chess.Bishop]&darkSquares != 0 && own[chess.Bishop]&^darkSquares != 0 {
			m += 25
			e += 45
		}

		// The pawns in front of the own king, while he is at home.
		king := bits.TrailingZeros64(own[chess.King]) & 63
		if king>>3^(7*c) <= 1 {
			front := kingAttacks[king] & passedMask[c][king]
			m += 9 * bits.OnesCount64(front&pawns)
			if fileMask[king&7]&pawns == 0 {
				m -= 18
			}
		}
		mg += sign * m
		eg += sign * e
		sign = -1
	}

	phase = min(phase, fullPhase)
	score := (mg*phase + eg*(fullPhase-phase)) / fullPhase

	// Endings.
	strong := chess.White
	if score < 0 {
		strong = chess.Black
	}
	weak := strong.Other()
	if pieces[strong][chess.Pawn] == 0 {
		lead := 3*minors[strong] + 5*majors[strong] - 3*minors[weak] - 5*majors[weak]
		switch {
		case majors[strong] == 0 && minors[strong] <= 1:
			return 0 // cannot win
		case majors[strong] == 0 && pieces[strong][chess.Bishop] == 0 && minors[strong] == 2:
			score /= 16 // two knights force nothing
		case lead <= 3 && pieces[weak][chess.Pawn] == 0:
			score /= 4 // a minor piece ahead without pawns is rarely enough
		}
	}
	if minors[weak]+majors[weak] == 0 && pieces[weak][chess.Pawn] == 0 &&
		(majors[strong] > 0 || minors[strong] >= 2) {
		bonus := driveBonus(pieces[strong], bits.TrailingZeros64(pieces[weak][chess.King])&63)
		if strong == chess.Black {
			bonus = -bonus
		}
		score += bonus
	}

	if p.Turn == chess.Black {
		score = -score
	}
	// Progress counts: with nothing happening the fifty-move draw comes nearer.
	return score*(200-min(p.Halfmove, 100))/200 + 8
}

// driveBonus leads to mating a lone king: push him to the edge, or for bishop and knight to a
// corner of the bishop's colour, and bring the own king near.
func driveBonus(own [8]uint64, lone int) int {
	king := bits.TrailingZeros64(own[chess.King]) & 63
	f, r := lone&7, lone>>3
	edge := max(3-f, f-4) + max(3-r, r-4) // 0 in the centre, 6 in a corner
	near := 14 - abs(king&7-f) - abs(king>>3-r)
	bonus := 20*edge + 8*near
	if own[chess.Rook]|own[chess.Queen]|own[chess.Pawn] == 0 && own[chess.Knight] != 0 && own[chess.Bishop] != 0 {
		// a1 and h8 are dark; for a light bishop look at the board mirrored.
		if own[chess.Bishop]&darkSquares == 0 {
			f = 7 - f
		}
		bonus += 30 * (7 - min(f+r, 14-f-r))
	}
	return bonus
}

func abs(n int) int { return max(n, -n) }
