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
	"quiet flip=false":       0x1497de122c5a8d5d,
	"quiet flip=true":        0x3cc1540ff396eca1,
	"quiet small flip=false": 0xeb6e80bb5be3eb4e,
	"quiet small flip=true":  0xae57f250cf73bf26,
	"glyphs flip=false":      0xdc910c421b7ec5ab,
	"glyphs flip=true":       0x4739f57495e2cb2f,
	"letters flip=false":     0x1f0814cac29c512b,
	"letters flip=true":      0x35505957f0d57e3,
	"glide flip=false":       0x5a57574c7a441e76,
	"glide flip=true":        0x2e684cd12bcd3c68,
	"busy flip=false":        0x289a63384f8daaec,
	"busy flip=true":         0x7be5c0f974c19e31,
	"confetti flip=false":    0x43051c7300017aa,
	"confetti flip=true":     0x8783478de1f530cb,
	"morph flip=false":       0x7a11ec6917951671,
	"morph flip=true":        0x5831a3794bb8252c,
	"still flip=false":       0x37c1968e5384d76f,
	"still flip=true":        0x6b2b30b83a8b646f,
	"busy 16 flip=false":     0xe76ca540d4617431,
	"busy 16 flip=true":      0x5c278d976cf9ba8d,
}
