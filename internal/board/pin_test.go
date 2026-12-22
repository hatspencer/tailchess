package board

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"testing"
	"time"
)

// The pinned scenes: a hash of the pixels and of the characters over them, before the encoder
// makes text of them. A change that only makes the renderer faster keeps each hash. A wanted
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
		{"glide", "truecolor", at(busy(), 50), 130, 65},
		{"busy", "truecolor", at(busy(), 150), 82, 41},
		{"confetti", "truecolor", at(busy(), 900), 98, 49},
		{"morph", "truecolor", style(at(busy(), 200), Pixel, Midnight), 66, 33},
		{"still", "truecolor", still(busy()), 82, 41},
		{"busy 16", "16", at(busy(), 150), 82, 41},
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
	"quiet flip=false":       0xe9581ec189a760cb,
	"quiet flip=true":        0xba14d92e468be96f,
	"quiet small flip=false": 0xa7ab246fef7d48a1,
	"quiet small flip=true":  0xf3662b0008adade5,
	"glyphs flip=false":      0xc38233888ae30a53,
	"glyphs flip=true":       0x90517198bef4777,
	"letters flip=false":     0x575a82a7e2cb6fe3,
	"letters flip=true":      0xedfb4c574411d85b,
	"glide flip=false":       0xfd1d35ec960f1356,
	"glide flip=true":        0x78aa6cdfc49862eb,
	"busy flip=false":        0x70e6a1b7274882bd,
	"busy flip=true":         0xfb37d6a8aec28474,
	"confetti flip=false":    0x473e18c39549e081,
	"confetti flip=true":     0x67dbdb85cb902f59,
	"morph flip=false":       0x8d67aed6eee10a92,
	"morph flip=true":        0xf3d9a3a0c2a5cde6,
	"still flip=false":       0x343f7dcf79ded7b5,
	"still flip=true":        0xf8f1a2c2af3d5d09,
	"busy 16 flip=false":     0xdb71548acab7190b,
	"busy 16 flip=true":      0x2a4d72326cae9eba,
}
