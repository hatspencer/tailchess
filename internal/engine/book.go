package engine

import (
	"math/rand/v2"
	"strings"
	"sync"

	"tailchess/internal/chess"
)

// openings are main lines, a few moves each. A position reached by any of them offers the
// next moves of all that go through it, so transpositions work.
const openings = `
e4 e5 Nf3 Nc6 Bb5 a6 Ba4 Nf6 O-O Be7 Re1 b5 Bb3 d6
e4 e5 Nf3 Nc6 Bb5 Nf6 O-O Nxe4 d4 Nd6
e4 e5 Nf3 Nc6 Bc4 Bc5 c3 Nf6 d3 d6
e4 e5 Nf3 Nc6 Bc4 Nf6 d3 Bc5 O-O d6
e4 e5 Nf3 Nc6 d4 exd4 Nxd4 Nf6 Nc3 Bb4
e4 e5 Nf3 Nf6 Nxe5 d6 Nf3 Nxe4 d4 d5
e4 e5 Nc3 Nf6 Bc4 Nc6 d3 Bb4
e4 c5 Nf3 d6 d4 cxd4 Nxd4 Nf6 Nc3 a6 Be3 e5
e4 c5 Nf3 Nc6 d4 cxd4 Nxd4 Nf6 Nc3 d6
e4 c5 Nf3 e6 d4 cxd4 Nxd4 Nc6 Nc3 Qc7
e4 c5 c3 Nf6 e5 Nd5 d4 cxd4
e4 e6 d4 d5 Nc3 Nf6 Bg5 Be7 e5 Nfd7
e4 e6 d4 d5 e5 c5 c3 Nc6 Nf3 Qb6
e4 c6 d4 d5 Nc3 dxe4 Nxe4 Bf5 Ng3 Bg6
e4 c6 d4 d5 exd5 cxd5 Bd3 Nc6 c3 Nf6
e4 d5 exd5 Qxd5 Nc3 Qa5 d4 Nf6
d4 d5 c4 e6 Nc3 Nf6 Bg5 Be7 e3 O-O
d4 d5 c4 c6 Nf3 Nf6 Nc3 dxc4 a4 Bf5
d4 d5 c4 dxc4 Nf3 Nf6 e3 e6 Bxc4 c5
d4 d5 Nf3 Nf6 Bf4 e6 e3 c5 c3 Nc6
d4 Nf6 c4 e6 Nc3 Bb4 e3 O-O Bd3 d5
d4 Nf6 c4 e6 Nf3 b6 g3 Bb7 Bg2 Be7
d4 Nf6 c4 g6 Nc3 Bg7 e4 d6 Nf3 O-O Be2 e5
d4 Nf6 c4 g6 Nc3 d5 cxd5 Nxd5 e4 Nxc3 bxc3 Bg7
c4 e5 Nc3 Nf6 Nf3 Nc6 g3 d5
c4 Nf6 Nc3 e6 e4 d5
Nf3 d5 g3 Nf6 Bg2 e6 O-O Be7
Nf3 Nf6 c4 g6 Nc3 Bg7
`

// book maps a position to the moves the lines continue with, a move of more lines more often.
var book = sync.OnceValue(func() map[uint64][]chess.Move {
	b := map[uint64][]chess.Move{}
	for line := range strings.Lines(openings) {
		p := chess.Start()
		for san := range strings.FieldsSeq(line) {
			m, err := p.ParseSAN(san)
			if err != nil {
				panic("opening table: " + strings.TrimSpace(line) + ": " + err.Error())
			}
			b[p.Hash()] = append(b[p.Hash()], m)
			p = p.Make(m)
		}
	}
	return b
})

func bookMove(p *chess.Position, rng *rand.Rand) (chess.Move, bool) {
	moves := book()[p.Hash()]
	if len(moves) == 0 {
		return chess.Move{}, false
	}
	m := moves[rng.IntN(len(moves))]
	return m, p.IsLegal(m)
}
