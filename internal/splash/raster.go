package splash

import (
	"math"
	"strconv"
	"strings"
	"sync"
)

// texel is one point of a sprite. The numbers are averages over its area.
type texel struct {
	// a is how much of the area the piece covers, 0 to 1. The other numbers are of that part.
	a float32
	// tone is how much lighter or darker than its material the piece is, -1 to 1.
	tone float32
	// accent and eye are the parts of these materials. The rest is body.
	accent, eye float32
}

// sprite is a piece as texels, two to a unit in each direction. A pixel of the grid is two
// texels high, so a piece can move by half a pixel down.
type sprite struct {
	w, h int
	t    []texel
}

// The pieces do not change, so each one is rasterised once, at its first use.
var (
	letterSprites = sync.OnceValue(func() map[rune]*sprite {
		out := map[rune]*sprite{}
		for r, shapes := range glyphs {
			out[r] = rasterise(shapes, tileW, tileH, nil)
		}
		return out
	})
	knightSprites = sync.OnceValue(func() map[pose]*sprite {
		out := map[pose]*sprite{}
		for _, p := range []pose{{}, {left: true}, {nod: true}} {
			// A nod puts the muzzle into the gap before the rank.
			out[p] = rasterise(knight, knightW+markGap, knightH, p.bend)
		}
		return out
	})
)

type point struct{ x, y float64 }

// The light comes from the upper left.
var light = point{-0.6, -0.8}

const (
	// samples is the number of samples of a texel in each direction.
	samples = 3
	// relief is how much an edge that faces the light is lighter, and one that faces away darker.
	relief = 0.42
)

// rasterise draws the shapes on a sprite of w by h units. The function bend moves each point of
// an outline; nil leaves them.
func rasterise(shapes []shape, w, h int, bend func(point) point) *sprite {
	s := &sprite{w: 2 * w, h: 2 * h}
	type sample struct {
		on   bool
		tone float64
		of   material
	}
	const step = 0.5 / samples
	sw, sh := s.w*samples, s.h*samples
	all := make([]sample, sw*sh)
	for _, sp := range shapes {
		outline := parsePath(sp.path)
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, ring := range outline {
			for i, p := range ring {
				if bend != nil {
					p = bend(p)
					ring[i] = p
				}
				x0, y0, x1, y1 = min(x0, p.x), min(y0, p.y), max(x1, p.x), max(y1, p.y)
			}
		}
		for j := max(int(y0/step), 0); j < min(int(y1/step)+1, sh); j++ {
			for i := max(int(x0/step), 0); i < min(int(x1/step)+1, sw); i++ {
				p := point{(float64(i) + .5) * step, (float64(j) + .5) * step}
				in, far, out := edge(outline, p)
				if !in {
					continue
				}
				tone := sp.tone
				if sp.bevel > 0 && far < sp.bevel {
					tone += relief * (1 - far/sp.bevel) * (out.x*light.x + out.y*light.y)
				}
				all[j*sw+i] = sample{on: true, tone: tone, of: sp.of}
			}
		}
	}
	s.t = make([]texel, s.w*s.h)
	for i := range s.t {
		var n, tone float32
		var of [eye + 1]float32
		for j := range samples * samples {
			c := all[((i/s.w)*samples+j/samples)*sw+(i%s.w)*samples+j%samples]
			if c.on {
				n++
				tone += float32(c.tone)
				of[c.of]++
			}
		}
		if n > 0 {
			s.t[i] = texel{a: n / (samples * samples), tone: tone / n, accent: of[accent] / n, eye: of[eye] / n}
		}
	}
	return s
}

// edge reports whether p is inside the outline, how far the nearest edge is, and the direction
// out of the shape there.
func edge(outline [][]point, p point) (in bool, far float64, out point) {
	best := math.Inf(1)
	for _, ring := range outline {
		b := ring[len(ring)-1]
		for _, a := range ring {
			if (a.y > p.y) != (b.y > p.y) && p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x {
				in = !in
			}
			d := point{b.x - a.x, b.y - a.y}
			u := 0.0
			if l := d.x*d.x + d.y*d.y; l > 0 {
				u = min(max(((p.x-a.x)*d.x+(p.y-a.y)*d.y)/l, 0), 1)
			}
			to := point{a.x + u*d.x - p.x, a.y + u*d.y - p.y}
			if l := to.x*to.x + to.y*to.y; l < best {
				best, out = l, to
			}
			b = a
		}
	}
	far = math.Sqrt(best)
	if far > 0 {
		out.x, out.y = out.x/far, out.y/far
	}
	return in, far, out
}

// curveSteps is the number of lines for a curve. The largest curve is some units long.
const curveSteps = 8

// parsePath is the outline of shape.path as closed rings of points.
func parsePath(path string) [][]point {
	f := strings.Fields(path)
	num := func(n int) []float64 {
		out := make([]float64, n)
		for i := range out {
			v, err := strconv.ParseFloat(f[i], 64)
			if err != nil {
				panic("splash: a bad outline: " + path)
			}
			out[i] = v
		}
		f = f[n:]
		return out
	}
	var rings [][]point
	var ring []point
	for len(f) > 0 {
		cmd := f[0]
		f = f[1:]
		switch cmd {
		case "M", "L":
			v := num(2)
			ring = append(ring, point{v[0], v[1]})
		case "C":
			v, a := num(6), ring[len(ring)-1]
			for i := 1; i <= curveSteps; i++ {
				u := float64(i) / curveSteps
				k0, k1, k2, k3 := (1-u)*(1-u)*(1-u), 3*u*(1-u)*(1-u), 3*u*u*(1-u), u*u*u
				ring = append(ring, point{k0*a.x + k1*v[0] + k2*v[2] + k3*v[4], k0*a.y + k1*v[1] + k2*v[3] + k3*v[5]})
			}
		case "Z":
			rings, ring = append(rings, ring), nil
		case "O":
			v := num(4)
			var o []point
			for i := range 3 * curveSteps {
				sin, cos := math.Sincos(2 * math.Pi * float64(i) / (3 * curveSteps))
				o = append(o, point{v[0] + v[2]*cos, v[1] + v[3]*sin})
			}
			rings = append(rings, o)
		default:
			panic("splash: a bad outline: " + path)
		}
	}
	return rings
}
