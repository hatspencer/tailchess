package board

import (
	"math"
	"sort"

	"tailchess/internal/chess"
)

// tone is what a piece is made of at one point. A piece is one drawing for both sides; the theme
// decides what each tone looks like for White and for Black.
type tone uint8

const (
	toneNone    tone = iota
	toneOutline      // the rim: dark on both sides, so a white piece holds on a light square
	toneBody
	toneLight  // towards the light, upper left
	toneShade  // away from it
	toneDetail // a line inside the body (an eye, the cut of the mitre): dark on White, light on Black
	toneGlint  // where the light comes back from the polish
	toneDeep   // the side that no light reaches
	tones
)

// sprite is a piece at one size, without colours: how much of each tone is in each pixel.
type sprite struct {
	n int
	// part is the share of each tone in a pixel, 0 to 1. The share of toneNone is what the piece
	// leaves free, so the sum is 1.
	part [][tones]float32
	// shadow is the soft outline of the piece, 0 to 1.
	shadow []float32
}

// flat is the one tone of a block of w by h pixels, where no two colours can be blended: the
// piece where it covers half of the block. x, y is the upper left pixel.
func (s *sprite) flat(x, y, w, h int) tone {
	var p [tones]float32
	for i := range w * h {
		for t, v := range s.part[(y+i/w)*s.n+x+i%w] {
			p[t] += v / float32(w*h)
		}
	}
	p[toneLight] += p[toneGlint]
	p[toneShade] += p[toneDeep]
	if p[toneNone] > 0.52 {
		return toneNone
	}
	switch piece := 1 - p[toneNone]; {
	case p[toneOutline] > 0.5*piece:
		return toneOutline
	case p[toneDetail] > 0.4*piece:
		return toneDetail
	case p[toneLight] > 0.6*piece:
		return toneLight
	case p[toneShade] > 0.5*piece:
		return toneShade
	}
	return toneBody
}

type spriteKey struct {
	n     int
	piece chess.Piece
}

type shapeKey struct {
	t   chess.PieceType
	n   int
	rim float64
	// plain is without the fine lines and the seams, which one flat tone would make coarse.
	plain bool
}

// shapes are the sprites made so far. There are at most two for each piece and size. The lock of
// the painter guards them.
var shapes = map[shapeKey]*sprite{}

func spriteOf(k shapeKey) *sprite {
	if shapes[k] == nil {
		shapes[k] = rasterise(k)
	}
	return shapes[k]
}

// spriteSizes are the pixel sizes of a square with room for a drawing, largest first.
var spriteSizes = []int{32, 24, 20, 16, 12}

// light is where the light comes from: the upper left, in front of the board.
var light = func() [3]float64 {
	v := [3]float64{-0.62, -0.5, 0.75}
	l := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
	return [3]float64{v[0] / l, v[1] / l, v[2] / l}
}()

// rasterise brings the drawing of a piece to n by n pixels. It works on a grid that is several
// times finer and takes the mean of each pixel, which is what makes the edges smooth. The rim is the
// width of the outline in pixels, 0 for none.
func rasterise(key shapeKey) *sprite {
	n, rim := key.n, key.rim
	k := (191 + n) / n
	m := n * k
	unit := 100 / float64(m) // units for each point of the grid
	px := 100 / float64(n)   // units for each pixel
	d := &drawings[key.t]
	parts := d.parts
	if d.small != nil && (n < 20 || key.plain && n < 32) {
		parts = d.small
	}

	type point struct{ outline, light, shade, detail, glint, deep float32 }
	grid, whole := make([]point, m*m), make([]bool, m*m)
	for _, pa := range parts {
		in := fill(flatten(pa.path), m)
		seam := 0.0
		if !key.plain && n >= 20 {
			seam = max(0.4*px, 1.2)
		}
		var edge []float64
		if seam > 0 || pa.solid == carved {
			edge = edgeDistance(in, m)
		}
		shade := lathe(in, m)
		if pa.solid == carved {
			shade = carve(edge, m)
		}
		for i, ok := range in {
			if !ok {
				continue
			}
			whole[i] = true
			nx, ny, nz := shade(i%m, i/m)
			front := light[2]
			v := nx*light[0] + ny*light[1] + nz*light[2] - front
			// The light has steps, as on polished wood: a tone has an edge that the eye can find.
			var q point
			if v > 0 {
				a := v / (1 - front)
				q.glint = float32(step(0.66, 0.9, a))
				q.light = float32(step(0.14, 0.6, a)) * (1 - q.glint)
			} else {
				b := -v / front
				q.deep = float32(step(0.85, 1.5, b))
				q.shade = float32(step(0.1, 0.62, b)) * (1 - q.deep)
			}
			if seam > 0 && edge[i]*unit < seam {
				const keep = 1 - seamInk
				q = point{outline: seamInk, light: q.light * keep, shade: q.shade * keep, glint: q.glint * keep, deep: q.deep * keep}
			}
			grid[i] = q
		}
	}
	for _, l := range d.lines {
		if n < l.from || l.from > 20 && key.plain {
			continue
		}
		path, half := flatten(l.path), max(l.width, 0.85*px)/2
		lo, hi := path[0], path[0]
		for _, q := range path {
			lo, hi = pt{min(lo.x, q.x), min(lo.y, q.y)}, pt{max(hi.x, q.x), max(hi.y, q.y)}
		}
		for y := max(0, int((lo.y-half)/unit)); y < min(m, int((hi.y+half)/unit)+1); y++ {
			for x := max(0, int((lo.x-half)/unit)); x < min(m, int((hi.x+half)/unit)+1); x++ {
				if whole[y*m+x] && distanceTo(path, (float64(x)+0.5)*unit, (float64(y)+0.5)*unit) < half {
					keep := float32(l.faint)
					q := grid[y*m+x]
					grid[y*m+x] = point{detail: 1 - keep, outline: q.outline * keep, light: q.light * keep,
						shade: q.shade * keep, glint: q.glint * keep, deep: q.deep * keep}
				}
			}
		}
	}
	if rim > 0 {
		// The rim lies outside the drawing, so that it takes nothing from a thin part.
		free := make([]bool, m*m)
		for i, ok := range whole {
			free[i] = !ok
		}
		for i, e := range edgeDistance(free, m) {
			if free[i] && e*unit < rim*px {
				whole[i], grid[i] = true, point{outline: 1}
			}
		}
	}

	s := &sprite{n: n, part: make([][tones]float32, n*n), shadow: make([]float32, n*n)}
	each := 1 / float32(k*k)
	for i, q := range grid {
		if whole[i] {
			p := &s.part[i/m/k*n+i%m/k]
			p[toneOutline] += q.outline * each
			p[toneLight] += q.light * each
			p[toneShade] += q.shade * each
			p[toneDetail] += q.detail * each
			p[toneGlint] += q.glint * each
			p[toneDeep] += q.deep * each
			p[toneBody] += (1 - q.outline - q.light - q.shade - q.detail - q.glint - q.deep) * each
			p[toneNone] -= each
		}
	}
	for i := range s.part {
		s.part[i][toneNone]++
	}
	s.blur()
	return s
}

// seamInk is how much of the outline a seam between two parts has.
const seamInk = 0.5

// step goes from 0 at a to 1 at b, smooth at both ends.
func step(a, b, v float64) float64 {
	t := min(max((v-a)/(b-a), 0), 1)
	return t * t * (3 - 2*t)
}

// blur makes the soft shadow from what the piece covers.
func (s *sprite) blur() {
	r := max(1, s.n/16)
	for y := range s.n {
		for x := range s.n {
			sum, n := float32(0), float32(0)
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					w := float32(r+1-max(dx, -dx)) * float32(r+1-max(dy, -dy))
					n += w
					if u, v := x+dx, y+dy; u >= 0 && v >= 0 && u < s.n && v < s.n {
						sum += w * (1 - s.part[v*s.n+u][toneNone])
					}
				}
			}
			s.shadow[y*s.n+x] = sum / n
		}
	}
}

// fill is which points of a grid of m by m are inside a polygon.
func fill(poly []pt, m int) []bool {
	in := make([]bool, m*m)
	var cuts []float64
	for y := range m {
		v := (float64(y) + 0.5) * 100 / float64(m)
		cuts = cuts[:0]
		for i, a := range poly {
			b := poly[(i+1)%len(poly)]
			if (a.y <= v) != (b.y <= v) {
				cuts = append(cuts, a.x+(v-a.y)/(b.y-a.y)*(b.x-a.x))
			}
		}
		sort.Float64s(cuts)
		for i := 0; i+1 < len(cuts); i += 2 {
			from := max(0, int(math.Ceil(cuts[i]*float64(m)/100-0.5)))
			to := min(m-1, int(math.Floor(cuts[i+1]*float64(m)/100-0.5)))
			for x := from; x <= to; x++ {
				in[y*m+x] = true
			}
		}
	}
	return in
}

// normal is the direction of a surface at a point of the grid: right, down and to the viewer.
type normal func(x, y int) (nx, ny, nz float64)

// lathe is the surface of a part that is round about a vertical axis: each row is a circle as
// wide as the part, and the slope of the profile turns it up or down.
func lathe(in []bool, m int) normal {
	mid, half := make([]float64, m), make([]float64, m)
	for y := range m {
		l, r := -1, -1
		for x, ok := range in[y*m : (y+1)*m] {
			if ok {
				if l < 0 {
					l = x
				}
				r = x
			}
		}
		if l >= 0 {
			mid[y], half[y] = float64(l+r)/2, float64(r-l+1)/2
		}
	}
	slope := make([]float64, m)
	reach := max(1, m/64)
	for y := range m {
		if half[y] == 0 {
			continue
		}
		a, b := y, y
		for range reach {
			if a > 0 && half[a-1] > 0 {
				a--
			}
			if b < m-1 && half[b+1] > 0 {
				b++
			}
		}
		if b > a {
			slope[y] = min(max((half[b]-half[a])/float64(b-a), -2), 2)
		}
	}
	return func(x, y int) (nx, ny, nz float64) {
		u := min(max((float64(x)-mid[y])/max(half[y], 1), -1), 1)
		c := 1 / math.Sqrt(1+slope[y]*slope[y])
		return u * c, -slope[y] * c, math.Sqrt(1-u*u) * c
	}
}

// carve is a flat surface that falls off round to its edges.
func carve(edge []float64, m int) normal {
	round := 0.13 * float64(m)
	reach := max(1, m/48)
	at := func(x, y int) float64 {
		return min(edge[min(max(y, 0), m-1)*m+min(max(x, 0), m-1)], round)
	}
	return func(x, y int) (nx, ny, nz float64) {
		gx := (at(x+reach, y) - at(x-reach, y)) / float64(2*reach)
		gy := (at(x, y+reach) - at(x, y-reach)) / float64(2*reach)
		tilt := 0.95 * (1 - at(x, y)/round)
		nx, ny = -gx*tilt, -gy*tilt
		return nx, ny, math.Sqrt(max(0, 1-nx*nx-ny*ny))
	}
}

// edgeDistance is how far each point inside a shape is from the outside, in points of the grid,
// and 0 outside. It is the exact transform of Felzenszwalb and Huttenlocher: the lower envelope
// of parabolas, first along the columns and then along the rows.
func edgeDistance(in []bool, m int) []float64 {
	const far = 1e12
	d := make([]float64, m*m)
	for i, ok := range in {
		if ok {
			d[i] = far
		}
	}
	f, g := make([]float64, m), make([]float64, m)
	at, from := make([]int, m), make([]float64, m+1)
	pass := func(start, step int) {
		for i := range m {
			f[i] = d[start+i*step]
		}
		k := 0
		at[0], from[0], from[1] = 0, -far, far
		for q := 1; q < m; q++ {
			// Where the parabola of q goes below the last one of the envelope. One that is below
			// all of the last one takes its place.
			meet := func() float64 {
				p := at[k]
				return (f[q] + float64(q*q) - f[p] - float64(p*p)) / float64(2*(q-p))
			}
			s := meet()
			for s <= from[k] {
				k--
				s = meet()
			}
			k++
			at[k], from[k], from[k+1] = q, s, far
		}
		k = 0
		for q := range m {
			for from[k+1] < float64(q) {
				k++
			}
			g[q] = float64((q-at[k])*(q-at[k])) + f[at[k]]
		}
		for i := range m {
			d[start+i*step] = g[i]
		}
	}
	for x := range m {
		pass(x, m)
	}
	for y := range m {
		pass(y*m, 1)
	}
	for i := range d {
		// To the edge between two points, not to the middle of the point outside.
		d[i] = max(0, math.Sqrt(d[i])-0.5)
	}
	return d
}
