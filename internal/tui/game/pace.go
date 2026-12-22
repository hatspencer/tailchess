package game

import "time"

// The pace is the rate of the picture while pieces move. The clocks, the keys and the network do
// not wait for it: a frame always shows the newest state. While Bubble Tea shows a frame, the
// update loop waits, and thus a key also. A large grid therefore gets fewer frames.

// paceRates are the rates of the auto pace in frames a second. A grid with more cells than
// paceCells[i] starts at paceRates[i+1] or slower.
var (
	paceRates = []int{30, 20, 15, 10}
	paceCells = []int{60_000, 120_000}
)

// The model knows the time of its own render. A full frame takes about teaFactor times that
// with Bubble Tea v2.4.1 (BenchmarkTeaPath, the films with a move). The pace goes one rate down
// after slowAfter frames in a row over slow of the frame time. It goes up again after fastAfter
// frames under fast of the shorter frame time. The gap stops a flicker between two rates.
const (
	teaFactor = 6
	slow      = 0.9
	fast      = 0.6
	slowAfter = 30
	fastAfter = 90
	maxFPS    = 60
)

// pacer is the pace of one screen.
type pacer struct {
	fps         int // a fixed rate, 0 for auto
	at, first   int // the rate in force and the fastest one of this grid, in paceRates
	cost        time.Duration
	over, under int
}

// resize sets the grid. The measure starts again.
func (p *pacer) resize(w, h int) {
	first := 0
	for first < len(paceCells) && w*h > paceCells[first] {
		first++
	}
	*p = pacer{fps: p.fps, at: first, first: first}
}

// interval is the time from one frame to the next.
func (p *pacer) interval() time.Duration {
	rate := paceRates[p.at]
	if p.fps > 0 {
		rate = min(p.fps, maxFPS)
	}
	return (time.Second / time.Duration(rate)).Truncate(time.Millisecond)
}

// drawn takes in the time of one render of the model.
func (p *pacer) drawn(d time.Duration) {
	if p.fps > 0 || d <= 0 {
		return
	}
	if p.cost == 0 {
		p.cost = d
	}
	// One slow frame counts as two at most.
	p.cost += (min(d, 2*p.cost) - p.cost) / 8

	full := float64(p.cost * teaFactor)
	time := func(at int) float64 { return 1e9 / float64(paceRates[at]) }
	switch {
	case full > slow*time(p.at) && p.at+1 < len(paceRates):
		p.under = 0
		if p.over++; p.over == slowAfter {
			p.at, p.over = p.at+1, 0
		}
	case p.at > p.first && full < fast*time(p.at-1):
		p.over = 0
		if p.under++; p.under == fastAfter {
			p.at, p.under = p.at-1, 0
		}
	default:
		p.over, p.under = 0, 0
	}
}
