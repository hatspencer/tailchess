package board

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"testing"
	"time"
)

// The pinned scenes: a hash of the pixels and of the characters over them, before the colours
// become sequences. A change that only makes the renderer faster keeps each hash. A wanted
// change of the picture gets the new hashes from the message of the test.
func TestPicturePins(t *testing.T) {
	quiet := NewScene(fen(startFEN))
	quiet.Cursor = sq("e4")
	at := func(s Scene, ms int) Scene { s.Now = time.Duration(ms) * time.Millisecond; return s }
	style := func(s Scene, st Style, th Theme) Scene { s.Style, s.Theme = st, th; return s }
	for _, c := range []struct {
		name  string
		depth string
		s     Scene
		w, h  int
	}{
		{"quiet", "truecolor", at(quiet, 700), 130, 65},
		{"quiet small", "truecolor", at(quiet, 700), 50, 25},
		{"glyphs", "truecolor", style(at(quiet, 700), Glyphs, Green), 34, 17},
		{"letters", "truecolor", style(at(quiet, 700), Letters, Mono), 34, 17},
		{"glide", "truecolor", at(busy(), 100), 130, 65},
		{"busy", "truecolor", at(busy(), 300), 82, 41},
		{"confetti", "truecolor", at(busy(), 900), 98, 49},
		{"morph", "truecolor", style(at(busy(), 400), Pixel, Midnight), 66, 33},
		{"still", "truecolor", still(busy()), 82, 41},
		{"busy 16", "16", at(busy(), 300), 82, 41},
	} {
		colour(t, c.depth)
		for _, flip := range []bool{false, true} {
			c.s.Flip = flip
			Render(c.s, c.w, c.h)
			h := fnv.New64a()
			b := binary.LittleEndian.AppendUint64(nil, uint64(c.w))
			for _, q := range shared.px {
				b = binary.LittleEndian.AppendUint32(b, uint32(q))
			}
			for i, r := range shared.over {
				if r != 0 {
					b = binary.LittleEndian.AppendUint32(b, uint32(i))
					b = binary.LittleEndian.AppendUint32(b, uint32(r))
					b = binary.LittleEndian.AppendUint32(b, uint32(shared.overC[i]))
				}
			}
			h.Write(b)
			key := fmt.Sprintf("%s flip=%v", c.name, flip)
			if got := h.Sum64(); got != pins[key] {
				t.Errorf("the picture changed: %q: %#x,", key, got)
			}
		}
	}
}

func still(s Scene) Scene { s.Still = true; return s }

var pins = map[string]uint64{
	"quiet flip=false":       0x5633fa3920bf87f4,
	"quiet flip=true":        0x1d0ec511d9965f68,
	"quiet small flip=false": 0xa1e6d770e1ff2a5d,
	"quiet small flip=true":  0x7e2577ca9064d4e9,
	"glyphs flip=false":      0xf975c53130fa0fab,
	"glyphs flip=true":       0x497c0040763be52f,
	"letters flip=false":     0xa213ca47197123eb,
	"letters flip=true":      0x7b49911aad339aa3,
	"glide flip=false":       0xcca4c2b2143ffd2c,
	"glide flip=true":        0x6e39091888fe8aa5,
	"busy flip=false":        0xc6b701d17296a458,
	"busy flip=true":         0x5b0773a6b490d340,
	"confetti flip=false":    0xc93ec16bf3094e92,
	"confetti flip=true":     0xfb2d6e701e928e6f,
	"morph flip=false":       0x72c22e2d885935e7,
	"morph flip=true":        0x6933355bc29ea069,
	"still flip=false":       0xe88a93c15c4ca5f6,
	"still flip=true":        0x81e5b73ed89f2bba,
	"busy 16 flip=false":     0xc6ece4d3254ccb01,
	"busy 16 flip=true":      0x7b23013cfbde4016,
}
