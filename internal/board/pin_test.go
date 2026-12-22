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
	"quiet flip=false":       0x561feb128763f69e,
	"quiet flip=true":        0xc20b063c8967a746,
	"quiet small flip=false": 0xb8b7dc69cdbbaadf,
	"quiet small flip=true":  0x5d64fff76de743bf,
	"glyphs flip=false":      0xf054ca00bc0b80ff,
	"glyphs flip=true":       0x5bfd39ffc0ce3263,
	"letters flip=false":     0x8bec7ac918ab34cf,
	"letters flip=true":      0xb6aea1ee5655e48f,
	"glide flip=false":       0x38f38fdbb603deb1,
	"glide flip=true":        0x8bd28e7644f9a4a5,
	"busy flip=false":        0x3f633473b525485c,
	"busy flip=true":         0xf368d866cd857315,
	"confetti flip=false":    0xf1093fc7fa901888,
	"confetti flip=true":     0x69f6bfe53c1a47f4,
	"morph flip=false":       0xb88c13ad34a347f7,
	"morph flip=true":        0x8ea9108c27eb4473,
	"still flip=false":       0xa50d7063a5d90124,
	"still flip=true":        0xfa5719a0acdf0dfc,
	"busy 16 flip=false":     0xdb71548acab7190b,
	"busy 16 flip=true":      0x2a4d72326cae9eba,
}
