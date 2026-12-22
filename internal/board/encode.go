package board

import (
	"math/bits"
	"strconv"
	"unicode/utf8"

	"github.com/charmbracelet/colorprofile"
)

// Blocks is the set of block characters that a cell of the board is made of. A finer set needs
// a font, or a terminal that draws these characters itself.
type Blocks string

// The sets. An unknown name draws as Quadrant.
const (
	// Quadrant is the blocks of U+2580 to U+259F, which nearly each terminal has.
	Quadrant Blocks = "quadrant"
	// Octant is the 2 by 4 blocks of Unicode 16 too: each pixel of the board shows.
	Octant Blocks = "octant"
	// Half is the half blocks alone, for a font whose quadrants do not fit together.
	Half Blocks = "half"
)

// BlockSets are the names a setting may offer, the default first.
func BlockSets() []string { return []string{string(Quadrant), string(Octant), string(Half)} }

// A cell has 2 by 4 pixels, and a mask is a set of them: bit 0 is the upper left one, bit 1 the
// upper right one, bit 2 the left one of the second row, and so on.
const (
	cellW, cellH = 2, 4
	cellPx       = cellW * cellH
)

// blockElements are the characters from before Unicode 16 that are a mask of a cell. The first
// group is in each font with block characters; the second one came with the legacy computing
// symbols, and only the octants use it.
var blockElements = []struct {
	mask uint8
	r    rune
}{
	{0xf0, '▄'}, {0x0f, '▀'}, {0x55, '▌'}, {0xaa, '▐'},
	{0xc0, '▂'}, {0xfc, '▆'},
	{0x05, '▘'}, {0x0a, '▝'}, {0x50, '▖'}, {0xa0, '▗'}, {0xa5, '▚'}, {0x5a, '▞'},
	{0x5f, '▛'}, {0xaf, '▜'}, {0xf5, '▙'}, {0xfa, '▟'},
	{0x00, ' '}, {0xff, '█'},

	{0x03, '\U0001FB82'}, {0x3f, '\U0001FB85'}, // the upper quarter and three quarters
	{0x01, '\U0001CEA8'}, {0x02, '\U0001CEAB'}, {0x40, '\U0001CEA3'}, {0x80, '\U0001CEA0'}, // the corners
	{0x14, '\U0001FBE6'}, {0x28, '\U0001FBE7'}, // the middle of the left and of the right side
}

const plainElements = 18 // how many of blockElements are in the first group

// octants is the character of each mask. Unicode gives the octants that had no character yet
// the places from U+1CD00 on, in the order of the mask.
var octants = func() (t [256]rune) {
	for _, e := range blockElements {
		t[e.mask] = e.r
	}
	next := rune(0x1CD00)
	for m := range t {
		if t[m] == 0 {
			t[m], next = next, next+1
		}
	}
	return t
}()

// glyphSet is the characters that an encoder may use: rune for each mask, 0 for a mask without
// one, and one mask of each way to divide a cell in two.
type glyphSet struct {
	runes  [256]rune
	splits []uint8
}

var glyphSets = func() map[Blocks]*glyphSet {
	quad, half, oct := &glyphSet{}, &glyphSet{}, &glyphSet{runes: octants}
	for i, e := range blockElements[:plainElements] {
		quad.runes[e.mask] = e.r
		if i < 2 || e.r == ' ' {
			half.runes[e.mask] = e.r
		}
		if inverse := ^e.mask; e.mask != 0 && inverse != 0 && quad.runes[inverse] == 0 {
			quad.splits = append(quad.splits, e.mask)
		}
	}
	half.splits = quad.splits[:1]
	for m := 1; m < 128; m++ {
		oct.splits = append(oct.splits, uint8(m))
	}
	return map[Blocks]*glyphSet{Quadrant: quad, Half: half, Octant: oct}
}()

// block is the size of the smallest block of a set in pixels.
func (g *glyphSet) block() (w, h int) {
	switch {
	case g.runes[0x01] != 0:
		return 1, 1
	case g.runes[0x05] != 0:
		return 1, 2
	}
	return 2, 2
}

func setOf(b Blocks) *glyphSet {
	if s := glyphSets[b]; s != nil {
		return s
	}
	return glyphSets[Quadrant]
}

// cell is a character cell divided in two: the pixels of the mask have the colour ink, the
// others paper. A mask of 0 is a cell of one colour, paper.
type cell struct {
	mask       uint8
	ink, paper col
}

// fit finds the two colours and the shape that come closest to the pixels of a cell. flat is a
// terminal with a palette, which has no colour between two others.
func (g *glyphSet) fit(px *[cellPx]col, flat bool) cell {
	same, none := true, col(isRGB)
	for _, c := range px {
		same = same && c == px[0]
		none &= c
	}
	switch {
	case same:
		return cell{paper: px[0]}
	case flat || none == 0:
		return g.fitFlat(px)
	case len(g.splits) > 100:
		return g.fitFine(px)
	}
	return g.fitBlend(px)
}

// sum is colours added together.
type sum struct{ r, g, b int }

func (s sum) plus(t sum) sum  { return sum{s.r + t.r, s.g + t.g, s.b + t.b} }
func (s sum) minus(t sum) sum { return sum{s.r - t.r, s.g - t.g, s.b - t.b} }
func (s sum) square() int     { return s.r*s.r + s.g*s.g + s.b*s.b }

func sumOf(c col) sum { return sum{int(c >> 16 & 255), int(c >> 8 & 255), int(c & 255)} }

func (s sum) mean(n int) col {
	return isRGB | col((s.r+n/2)/n)<<16 | col((s.g+n/2)/n)<<8 | col((s.b+n/2)/n)
}

// level is the squared error of a whole cell below which nobody sees that it has two colours.
const level = 8 * 3 * 2

// packed is a sum with its three parts in one number, so that an addition is one instruction.
type packed uint64

func pack(c col) packed {
	return packed(c>>16&255)<<40 | packed(c>>8&255)<<20 | packed(c&255)
}

func (p packed) sum() sum { return sum{int(p >> 40), int(p >> 20 & 0xfffff), int(p & 0xfffff)} }

// weight is what makes the squares of the sums of n pixels comparable: 840 is a multiple of
// each n.
var weight = func() (t [cellPx + 1]int) {
	for n := 1; n <= cellPx; n++ {
		t[n] = 840 / n
	}
	return t
}()

// fitBlend tries each split. Each side has the mean of its pixels, and the error that is left
// is the least where |A|²/a + |B|²/b is the most: A and B are the sums of the two sides.
func (g *glyphSet) fitBlend(px *[cellPx]col) cell {
	var v [cellPx]packed
	var all packed
	squares := 0
	for i, c := range px {
		v[i] = pack(c)
		all += v[i]
		squares += sumOf(c).square()
	}
	if squares-all.sum().square()/cellPx < level {
		return cell{paper: all.sum().mean(cellPx)}
	}
	best, at, ink := -1, uint8(0), packed(0)
	for _, m := range g.splits {
		var a packed
		for rest := m; rest != 0; rest &= rest - 1 {
			a += v[bits.TrailingZeros8(rest)&(cellPx-1)]
		}
		n := bits.OnesCount8(m)
		if e := a.sum().square()*weight[n] + (all-a).sum().square()*weight[cellPx-n]; e > best {
			best, at, ink = e, m, a
		}
	}
	n := bits.OnesCount8(at)
	return whole(cell{at, ink.sum().mean(n), (all - ink).sum().mean(cellPx - n)})
}

// fitFine is for a set with each mask. The best split is a cut across the direction in which
// the colours differ most, so the pixels in that order give seven splits, not 127.
func (g *glyphSet) fitFine(px *[cellPx]col) cell {
	var v [cellPx]sum
	var all sum
	squares := 0
	for i, c := range px {
		v[i] = sumOf(c)
		all = all.plus(v[i])
		squares += v[i].square()
	}
	if squares-all.square()/cellPx < level {
		return cell{paper: all.mean(cellPx)}
	}
	// The direction is from the mean to the colour that is the furthest from it.
	var axis sum
	for _, c := range v {
		d := sum{c.r*cellPx - all.r, c.g*cellPx - all.g, c.b*cellPx - all.b}
		if d.square() > axis.square() {
			axis = d
		}
	}
	var order [cellPx]int
	var along [cellPx]int
	for i, c := range v {
		along[i] = c.r*axis.r + c.g*axis.g + c.b*axis.b
		j := i
		for ; j > 0 && along[order[j-1]] > along[i]; j-- {
			order[j] = order[j-1]
		}
		order[j] = i
	}
	best, at, ink := -1, uint8(0), sum{}
	m, a := uint8(0), sum{}
	for n := 1; n < cellPx; n++ {
		i := order[n-1]
		m, a = m|1<<i, a.plus(v[i])
		if along[i] == along[order[n]] {
			continue // the same colour does not go on two sides
		}
		if e := a.square()*weight[n] + all.minus(a).square()*weight[cellPx-n]; e > best {
			best, at, ink = e, m, a
		}
	}
	if at == 0 {
		return cell{paper: all.mean(cellPx)}
	}
	n := bits.OnesCount8(at)
	return whole(cell{at, ink.mean(n), all.minus(ink).mean(cellPx - n)})
}

// fitFlat is for colours without anything between them: palette indices, and the background of
// the terminal. Each side has one of the colours that are there, and the split and the colours
// that come closest to the pixels win.
func (g *glyphSet) fitFlat(px *[cellPx]col) cell {
	var colours [cellPx]col
	var where [cellPx]uint8
	n := 0
next:
	for i, c := range px {
		for k := range n {
			if colours[k] == c {
				where[k] |= 1 << i
				continue next
			}
		}
		// In the order of the colours and not of the pixels, so that the two halves of a
		// symmetrical piece agree on what wins when two are equally good.
		k := n
		for ; k > 0 && colours[k-1] > c; k-- {
			colours[k], where[k] = colours[k-1], where[k-1]
		}
		colours[k], where[k] = c, 1<<i
		n++
	}
	var off [cellPx][cellPx]int // how wrong a colour is in the place of another one
	for i := range n {
		for j := range i {
			off[i][j] = apart(colours[i], colours[j])
			off[j][i] = off[i][j]
		}
	}
	// nearest is the colour that is the least wrong on the pixels of a mask.
	nearest := func(m uint8) (c col, wrong int) {
		wrong = -1
		for i := range n {
			sum := 0
			for j := range n {
				sum += off[i][j] * bits.OnesCount8(where[j]&m)
			}
			if wrong < 0 || sum < wrong {
				c, wrong = colours[i], sum
			}
		}
		return c, wrong
	}
	c, best := nearest(0xff)
	out := cell{paper: c}
	for _, m := range g.splits {
		a, x := nearest(m)
		b, y := nearest(^m)
		if a == 0 && g.runes[^m] == 0 {
			continue // no character can show the background of the terminal as its ink
		}
		if x+y < best {
			best, out = x+y, cell{m, a, b}
		}
	}
	return whole(out)
}

// apart is how different two colours look, about: the squared distance in RGB. The background of
// the terminal is unlike each colour.
func apart(a, b col) int {
	if a == 0 || b == 0 {
		return 1 << 18
	}
	x, y := sumOf(usual(a)), sumOf(usual(b))
	return x.minus(y).square() + 1
}

// usual is a palette colour as most terminals show it.
func usual(c col) col {
	if c&isIndex == 0 {
		return c
	}
	return sixteen[c&15]
}

var sixteen = [16]col{0x000000, 0xaa0000, 0x00aa00, 0xaaaa00, 0x0000aa, 0xaa00aa, 0x00aaaa, 0xaaaaaa,
	0x555555, 0xff5555, 0x55ff55, 0xffff55, 0x5555ff, 0xff55ff, 0x55ffff, 0xffffff}

// whole is a cell whose two colours came out the same, as one colour.
func whole(c cell) cell {
	if c.ink == c.paper {
		return cell{paper: c.paper}
	}
	return c
}

// decimals are the numbers of a colour as text.
var decimals = func() (t [256]string) {
	for i := range t {
		t[i] = strconv.Itoa(i)
	}
	return t
}()

// appendColour adds the inside of the sequence that selects c.
func (k *inkwell) appendColour(line []byte, c col, back bool) []byte {
	if c&isRGB == 0 {
		return append(line, k.params(c, back)...)
	}
	if back {
		line = append(line, "48;2;"...)
	} else {
		line = append(line, "38;2;"...)
	}
	line = append(append(line, decimals[c>>16&255]...), ';')
	line = append(append(line, decimals[c>>8&255]...), ';')
	return append(line, decimals[c&255]...)
}

// drawn is the last frame that was turned into text. A row with the same pixels and characters
// is the same string, so in an animation only the rows that move cost anything.
type drawn struct {
	w, h   int
	depth  colorprofile.Profile
	blocks *glyphSet
	px     []col
	over   []rune
	overC  []col
	rows   []string
}

func (d *drawn) use(p *painter, g *glyphSet) {
	if d.w == p.w && d.h == p.h && d.depth == p.inks.depth && d.blocks == g {
		return
	}
	*d = drawn{p.w, p.h, p.inks.depth, g, make([]col, len(p.px)), make([]rune, len(p.over)), make([]col, len(p.over)), make([]string, p.h)}
}

// equal compares blocks of memory, which is several times faster than one colour at a time.
func equal[T comparable](a, b []T) bool {
	for len(a) >= 32 {
		if *(*[32]T)(a) != *(*[32]T)(b) {
			return false
		}
		a, b = a[32:], b[32:]
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// rows turns the buffer into text. A cell of one colour is a space on that colour, the cheapest
// cell for a terminal. A row depends on its own cells and nothing else.
func (p *painter) rows(g *glyphSet) []string {
	d := &p.last
	d.use(p, g)
	out := make([]string, p.h)
	wide := cellW * cellH * p.w
	for y := range out {
		px, over, overC := p.px[y*wide:][:wide], p.over[y*p.w:][:p.w], p.overC[y*p.w:][:p.w]
		px0, over0, overC0 := d.px[y*wide:][:wide], d.over[y*p.w:][:p.w], d.overC[y*p.w:][:p.w]
		if d.rows[y] == "" || !equal(px, px0) || !equal(over, over0) || !equal(overC, overC0) {
			d.rows[y] = p.encode(g, px, over, overC)
			copy(px0, px)
			copy(over0, over)
			copy(overC0, overC)
		}
		out[y] = d.rows[y]
	}
	return out
}

// turn picks between a mask and its inverse, which show the same with the colours exchanged: the
// one that keeps more of the colours already set. The ink is never the background of the terminal,
// which no sequence can select for it.
func (g *glyphSet) turn(c cell, fg, bg col) cell {
	inverse := cell{^c.mask, c.paper, c.ink}
	switch {
	case c.ink == 0:
		return inverse
	case c.paper == 0 || g.runes[inverse.mask] == 0 || c.ink == fg || c.paper == bg:
		return c
	case c.paper == fg || c.ink == bg:
		return inverse
	}
	return c
}

// encode writes one row.
func (p *painter) encode(g *glyphSet, px []col, over []rune, overC []col) string {
	line, n := p.row[:0], cellW*p.w
	var fg, bg col // in force; both 0 after a reset
	var sq [cellPx]col
	for x := range p.w {
		for i := range cellH {
			sq[2*i], sq[2*i+1] = px[i*n+2*x], px[i*n+2*x+1]
		}
		var c cell
		r := ' '
		if over[x] != 0 {
			r = over[x]
			c = cell{0, p.inks.nearest(overC[x]), p.inks.nearest(background(&sq))}
		} else {
			c = g.fit(&sq, p.flat)
			c.ink, c.paper = p.inks.nearest(c.ink), p.inks.nearest(c.paper)
			if c = whole(c); c.mask == 0 {
				c.ink = fg
				if c.paper == 0 {
					c.ink = 0
				}
			} else {
				c = g.turn(c, fg, bg)
				r = g.runes[c.mask]
			}
		}
		if c.ink == 0 && c.paper == 0 && (fg != 0 || bg != 0) {
			line = append(line, "\x1b[m"...)
		} else if c.ink != fg || c.paper != bg {
			line = append(line, "\x1b["...)
			if c.ink != fg {
				line = p.inks.appendColour(line, c.ink, false)
				if c.paper != bg {
					line = append(line, ';')
				}
			}
			if c.paper != bg {
				line = p.inks.appendColour(line, c.paper, true)
			}
			line = append(line, 'm')
		}
		fg, bg = c.ink, c.paper
		line = utf8.AppendRune(line, r)
	}
	if fg != 0 || bg != 0 {
		line = append(line, "\x1b[m"...)
	}
	p.row = line
	return string(line)
}

// background is the one colour of a cell under a character: the one of most of its pixels.
func background(px *[cellPx]col) col {
	best, hits := px[0], 0
	for _, c := range px {
		n := 0
		for _, q := range px {
			if q == c {
				n++
			}
		}
		if n > hits {
			best, hits = c, n
		}
	}
	return best
}
