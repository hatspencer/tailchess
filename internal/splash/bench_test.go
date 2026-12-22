package splash

import (
	"fmt"
	"testing"
	"time"
)

func BenchmarkFrame(b *testing.B) {
	for _, p := range []string{"truecolor", "256"} {
		for _, s := range [][2]int{{80, 24}, {200, 60}, {400, 120}} {
			b.Run(fmt.Sprintf("%s/%dx%d", p, s[0], s[1]), func(b *testing.B) {
				colour(b, p, true)
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					View(s[0], s[1], time.Duration(i%78)*Tick)
				}
			})
		}
	}
}

func BenchmarkMark(b *testing.B) {
	for _, p := range []string{"truecolor", "256"} {
		b.Run(p, func(b *testing.B) {
			colour(b, p, true)
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				MarkRowsAt(100, 40, time.Duration(i%75)*sweepTick)
			}
		})
	}
}

// The outlines become pixels once in a run, in the first frame that shows them.
func BenchmarkRasterise(b *testing.B) {
	for b.Loop() {
		for _, s := range glyphs {
			rasterise(s, tileW, tileH, nil)
		}
		rasterise(knight, knightW+markGap, knightH, pose{}.bend)
	}
}
