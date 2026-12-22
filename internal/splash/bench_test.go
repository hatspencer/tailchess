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
