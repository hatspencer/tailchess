package board

import (
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/chess"
	"tailchess/internal/kit/ui"
)

// Theme is the name of a board's colours. An unknown name draws as Classic.
type Theme string

// The themes.
const (
	Classic  Theme = "classic"
	Green    Theme = "green"
	Blue     Theme = "blue"
	Midnight Theme = "midnight"
	Mono     Theme = "mono"
)

// Themes are the names a setting may offer, the default first.
func Themes() []string {
	return []string{string(Classic), string(Green), string(Blue), string(Midnight), string(Mono)}
}

// col is a colour of the pixel buffer: 0 is none (the terminal's own background), isRGB|0xrrggbb
// a true colour, isIndex|n a palette index.
type col uint32

const (
	isRGB   col = 1 << 24
	isIndex col = 2 << 24
)

func hexCol(h string) col {
	v, err := strconv.ParseUint(strings.TrimPrefix(h, "#"), 16, 32)
	if err != nil {
		return isRGB
	}
	return isRGB | col(v)
}

func (c col) hex() string {
	const digits = "0123456789abcdef"
	b := [7]byte{'#'}
	for i := range 6 {
		b[6-i] = digits[c>>(4*i)&15]
	}
	return string(b[:])
}

// snapAt is the strength from which a blend of two palette colours is the second one. A
// sixteen-colour terminal has nothing between two colours, so a tint is there or it is not;
// a soft shadow stays below this and a highlight above it.
const snapAt = 0.4

// mix blends a towards b by f. Onto no colour at all, b shows once it is strong enough.
func mix(a, b col, f float64) col {
	switch {
	case f <= 0 || b == 0:
		return a
	case f >= 1:
		return b
	case a&isRGB == 0 || b&isRGB == 0:
		if f >= snapAt {
			return b
		}
		return a
	}
	k := uint32(f*256 + 0.5)
	x, y := uint32(a), uint32(b)
	rb := ((x&0xff00ff)*(256-k) + (y&0xff00ff)*k) >> 8 & 0xff00ff
	g := ((x&0x00ff00)*(256-k) + (y&0x00ff00)*k) >> 8 & 0x00ff00
	return isRGB | col(rb|g)
}

// inks are the tones of one side's pieces, indexed by tone.
type inks [tones]col

// themeDef is a theme as written: true colours, and for a sixteen-colour terminal the palette
// index of each role. The indices are chosen, not computed: the nearest of sixteen would give
// both squares of a wooden board the same colour.
type themeDef struct {
	light, dark string
	// plain are the hues of the two squares under glyphs and letters, when the 256 colours tell
	// them apart better from the marks than those of light and dark. Empty is light and dark.
	plain                                      [2]string
	last, selected, cursor, check, target, won string
	white, black                               [5]string // outline, body, light, shade, detail

	light16, dark16 uint8
	glyph16         uint8 // the square beside bright black when glyphs, not sprites, are drawn
	last16          uint8
}

var (
	ivory = [5]string{"#1c120a", "#f7edd8", "#ffffff", "#c2a77c", "#4a3521"}
	ebony = [5]string{"#050403", "#2c2420", "#8f7f72", "#120e0c", "#dccab5"}
)

var themeDefs = map[Theme]themeDef{
	Classic: {
		light: "#efd6a8", dark: "#935a34", plain: [2]string{"#e2c596", "#a8744a"},
		last: "#e3c63b", selected: "#7fb04c", cursor: "#2f8fd8", check: "#e0322b", target: "#3f7f4a", won: "#ffd75a",
		white: ivory, black: ebony,
		light16: 7, dark16: 3, glyph16: 3, last16: 6,
	},
	Green: {
		light: "#e9ecce", dark: "#5f8743",
		last: "#e6dc3e", selected: "#e0a63a", cursor: "#2c86d6", check: "#e0322b", target: "#2f5d3a", won: "#ffd75a",
		white: [5]string{"#1d2616", "#f8f8ee", "#ffffff", "#b3ba98", "#4a5a3a"},
		black: [5]string{"#050604", "#272c26", "#84907f", "#0f110e", "#cfdccf"},
		// Bright green for the last move would drown in green squares.
		light16: 7, dark16: 2, glyph16: 2, last16: 3,
	},
	Blue: {
		light: "#dbe7f0", dark: "#4f7da6",
		last: "#7fd0c4", selected: "#e8b84a", cursor: "#f07b2e", check: "#e0322b", target: "#27506f", won: "#ffd75a",
		white:   [5]string{"#14222e", "#f7fafd", "#ffffff", "#a5b8c7", "#3f5669"},
		black:   [5]string{"#05080b", "#232c35", "#7d90a2", "#0e1318", "#cddceb"},
		light16: 7, dark16: 6, glyph16: 6, last16: 3,
	},
	Midnight: {
		light: "#7882b6", dark: "#30366a",
		last: "#8a63c9", selected: "#3f9c93", cursor: "#5fd7ff", check: "#e8384f", target: "#8fe3d0", won: "#ffd75a",
		white: [5]string{"#0d1026", "#eef0ff", "#ffffff", "#a6acd6", "#4a5088"},
		// On a dark board a black piece needs a rim of light, not of shadow.
		black:   [5]string{"#b9c1ee", "#0f1124", "#3b4170", "#07080f", "#98a2dc"},
		light16: 4, dark16: 8, glyph16: 5, last16: 6,
	},
	Mono: {
		light: "#dadada", dark: "#747474",
		last: "#c9b04a", selected: "#4f86bd", cursor: "#1f6fc0", check: "#d8433c", target: "#444444", won: "#f4e3a1",
		white:   [5]string{"#141414", "#fafafa", "#ffffff", "#b4b4b4", "#4a4a4a"},
		black:   [5]string{"#000000", "#282828", "#8a8a8a", "#0e0e0e", "#d4d4d4"},
		light16: 7, dark16: 8, glyph16: 6, last16: 3,
	},
}

// palette is a theme brought to the terminal: what the painter draws with.
type palette struct {
	square                                     [2]col // light, dark
	last, selected, cursor, check, target, won col
	flash, shadow, label                       col
	piece                                      [2]inks // by chess.Color
	confetti                                   []col
	// frame is the wood around the board and written the coordinates on it. A frame of 0 is none.
	frame, written col

	flat    bool // no colour lies between two others: one tone for each block
	blockW  int  // the size of a block of the characters in use, in pixels
	blockH  int
	look    look
	painted map[spriteKey]*picture
	tiles   map[tileKey][]col
}

// picture is a piece in the colours of a side: a colour for each pixel, and how much of the pixel
// it covers, 0 to 1.
type picture struct {
	*sprite
	ink   []col
	cover []float32
}

// picture is the piece q on squares of n pixels.
func (p *palette) picture(q chess.Piece, n int) *picture {
	key := spriteKey{n: n, piece: q}
	if v := p.painted[key]; v != nil {
		return v
	}
	crisp := crispness(n)
	v := &picture{sprite: spriteOf(shapeKey{q.Type(), n, p.rim(n), p.flat}), ink: make([]col, n*n), cover: make([]float32, n*n)}
	ink := &p.piece[q.Color()]
	for i := range v.part {
		if p.flat {
			// A block has one tone, so that a cell never has to choose between its pixels.
			x, y := i%n, i/n
			if t := v.flat(x-x%p.blockW, y-y%p.blockH, p.blockW, p.blockH); t != toneNone {
				v.ink[i], v.cover[i] = ink[t], 1
			}
			continue
		}
		v.cover[i] = 1 - v.part[i][toneNone]
		if v.cover[i] < 1.0/256 {
			v.cover[i] = 0
			continue
		}
		// A pixel with two tones in it leans to the one it has more of. The mean of a dark line
		// and a light body is a colour of neither, and many such pixels are a piece out of focus.
		var share [tones]float32
		all := float32(0)
		for t := toneOutline; t < tones; t++ {
			w := float64(v.part[i][t] / v.cover[i])
			if t == toneOutline || t == toneDetail {
				w *= lineWeight
			}
			share[t] = float32(math.Pow(w, crisp))
			all += share[t]
		}
		var r, g, b float32
		for t := toneOutline; t < tones; t++ {
			w := share[t] / all
			c := ink[t]
			r += w * float32(c>>16&255)
			g += w * float32(c>>8&255)
			b += w * float32(c&255)
		}
		v.ink[i] = isRGB | col(r+0.5)<<16 | col(g+0.5)<<8 | col(b+0.5)
		if n < 16 {
			// So few pixels hold no soft edge: it would be wider than what it goes around.
			v.cover[i] = min(1, max(0, 2.2*v.cover[i]-0.6))
		} else if n < 24 {
			v.cover[i] = min(1, max(0, 1.5*v.cover[i]-0.25))
		}
	}
	p.painted[key] = v
	return v
}

// lineWeight is how much more a line counts in a pixel than the body that it lies on.
const lineWeight = 1.35

// crispness is how far a pixel leans to its main tone: 1 is the plain mean. A small piece has
// few pixels for each line, so it leans further.
func crispness(n int) float64 {
	switch {
	case n <= 16:
		return 2.4
	case n <= 20:
		return 2
	case n <= 24:
		return 1.7
	}
	return 1.45
}

// rim is how wide the outline of a piece is, in pixels.
func (p *palette) rim(n int) float64 {
	switch {
	case p.look == silhouette:
		return 0
	case p.flat:
		return 1
	}
	return max(1, 0.25+float64(n)/26)
}

// look is what the pieces on a board are, which decides how far its squares have to give way.
type look uint8

const (
	outlined   look = iota // sprites with a rim of their own: the squares as the theme has them
	silhouette             // the small sprites of a palette
	characters             // glyphs and letters
)

// look takes the depth of the colours too: with smooth edges a rim holds at each size, and in the
// flat colours of a palette it would leave nothing of the body of a small piece.
func (l Layout) look(depth colorprofile.Profile) look {
	switch {
	case l.Style != Pixel:
		return characters
	case l.SqH < 6 && depth < colorprofile.TrueColor:
		return silhouette
	}
	return outlined
}

type paletteKey struct {
	theme  Theme
	look   look
	depth  colorprofile.Profile
	blockW int
	blockH int
}

// palette brings the theme to a colour depth: sixteen named colours, or computed ones.
func (d themeDef) palette(depth colorprofile.Profile, lk look) *palette {
	if depth <= colorprofile.ANSI {
		return d.palette16(lk)
	}
	p := &palette{
		square: [2]col{hexCol(d.light), hexCol(d.dark)},
		last:   hexCol(d.last), selected: hexCol(d.selected), cursor: hexCol(d.cursor),
		check: hexCol(d.check), target: hexCol(d.target), won: hexCol(d.won),
		flash: hexCol("#fffdf0"), shadow: hexCol("#000000"),
		label: withLuminance(d.dark, 0.2),
		frame: hexCol(ui.Mix(d.dark, "#000000", 0.62)), written: hexCol(ui.Mix(d.light, d.dark, 0.25)),
	}
	for i, side := range [2][5]string{d.white, d.black} {
		p.piece[i] = inks{0, hexCol(side[0]), hexCol(side[1]), hexCol(side[2]), hexCol(side[3]), hexCol(side[4])}
		p.piece[i][toneGlint] = mix(p.piece[i][toneLight], hexCol("#ffffff"), 0.62)
		// A dark shadow on a white piece is dirt, and on a black one it is depth.
		p.piece[i][toneDeep] = mix(p.piece[i][toneShade], hexCol("#000000"), 0.2+0.3*float64(i))
	}
	for _, h := range []string{"#ffd75a", "#ff8a5c", "#7fd8be", "#8fb8ff", "#f3a6d0", "#fff6dc"} {
		p.confetti = append(p.confetti, hexCol(h))
	}
	if depth < colorprofile.TrueColor {
		// The dark side of a white piece is close to a light square, and here no blend leads to it. The same
		// goes for the light on a black piece.
		f := 0.5
		if lk == silhouette {
			f = 0.25
		}
		p.piece[0][toneShade] = mix(p.piece[0][toneBody], p.piece[0][toneShade], f)
		p.piece[1][toneLight] = mix(p.piece[1][toneBody], p.piece[1][toneLight], f)
	}
	if lk == silhouette {
		// Without a rim the body alone has to stand out: a white one on the light squares, a
		// black one on the dark squares.
		p.square[0] = withLuminance(d.light, min(0.42, max(0.27, ui.Luminance(d.light))))
		p.square[1] = withLuminance(d.dark, max(0.1, ui.Luminance(d.dark)))
		p.piece[0][toneBody], p.piece[0][toneShade] = hexCol("#ffffff"), hexCol(ui.Mix(d.white[1], d.white[3], 0.25))
		p.piece[1][toneBody], p.piece[1][toneShade] = hexCol("#1b1715"), hexCol("#0a0807")
	}
	if lk == characters {
		// A glyph has no outline of its own, so both squares move to the middle: dark enough
		// for a white piece, light enough for a black one.
		hue := [2]string{d.light, d.dark}
		if d.plain[0] != "" {
			hue = d.plain
		}
		p.square = [2]col{withLuminance(hue[0], 0.27), withLuminance(hue[1], 0.125)}
		p.target = hexCol(d.won)
		p.piece[0][toneBody], p.piece[1][toneBody] = hexCol("#ffffff"), hexCol("#000000")
		for _, c := range []*col{&p.last, &p.selected, &p.cursor, &p.check, &p.won} {
			*c = withLuminance(c.hex(), min(0.25, ui.Luminance(c.hex())))
		}
	}
	return p
}

func (d themeDef) palette16(lk look) *palette {
	ix := func(n uint8) col { return isIndex | col(n) }
	p := &palette{
		square: [2]col{ix(d.light16), ix(d.dark16)},
		last:   ix(d.last16), selected: ix(12), cursor: ix(14), check: ix(9), target: ix(5), won: ix(11),
		flash: ix(15), shadow: ix(0), label: ix(8),
		piece: [2]inks{
			{0, ix(0), ix(15), ix(15), ix(15), ix(8)},
			{0, ix(0), ix(0), ix(8), ix(0), ix(7)},
		},
		confetti: []col{ix(11), ix(9), ix(14), ix(12), ix(13), ix(15)},
	}
	if d.dark16 == 8 {
		p.piece[1][toneOutline] = ix(7)
		p.piece[1][toneLight] = ix(0)
		if d.light16 == 7 {
			p.piece[1][toneOutline], p.piece[1][toneDetail] = ix(0), ix(8)
		}
	}
	if lk != outlined {
		p.square = [2]col{ix(d.glyph16), ix(8)}
		p.target = ix(11)
		p.piece[1][toneLight] = ix(0) // bright black is a square now
	}
	return p
}

// withLuminance scales a colour until its relative luminance is lum, keeping its hue: towards
// black when it is too bright, towards white when it is too dark.
func withLuminance(hex string, lum float64) col {
	end := "#000000"
	if ui.Luminance(hex) < lum {
		end = "#ffffff"
	}
	lo, hi := 0.0, 1.0
	for range 12 {
		mid := (lo + hi) / 2
		if math.Signbit(ui.Luminance(ui.Mix(hex, end, mid))-lum) == (end == "#ffffff") {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hexCol(ui.Mix(hex, end, hi))
}

// inkwell turns colours into the parameters of an SGR sequence for the profile in force, each
// one once. Formatting a colour per cell is what makes a naive renderer slow.
type inkwell struct {
	depth    colorprofile.Profile
	palettes map[paletteKey]*palette
	near     map[col]col
	fg, bg   map[col]string
}

// inkLimit bounds the caches: a pulsing square passes through many shades, and a session is
// hours long.
const inkLimit = 8192

func (k *inkwell) use(depth colorprofile.Profile) {
	if k.fg != nil && k.depth == depth && len(k.near) < inkLimit && len(k.fg) < inkLimit && len(k.bg) < inkLimit {
		return
	}
	k.depth = depth
	k.palettes = map[paletteKey]*palette{}
	k.near, k.fg, k.bg = map[col]col{}, map[col]string{}, map[col]string{}
}

func (k *inkwell) palette(t Theme, lk look, b Blocks) *palette {
	w, h := setOf(b).block()
	if _, ok := themeDefs[t]; !ok {
		t = Classic
	}
	key := paletteKey{t, lk, k.depth, w, h}
	p := k.palettes[key]
	if p == nil {
		p = themeDefs[t].palette(k.depth, lk)
		p.blockW, p.blockH = w, h
		p.look, p.flat = lk, k.depth < colorprofile.TrueColor
		p.painted, p.tiles = map[spriteKey]*picture{}, map[tileKey][]col{}
		k.palettes[key] = p
	}
	return p
}

// nearest is c as the terminal will show it. Two colours that come out the same are then one
// colour to the encoder, and their run is not split.
func (k *inkwell) nearest(c col) col {
	if k.depth == colorprofile.TrueColor || c&isRGB == 0 {
		return c
	}
	n, ok := k.near[c]
	if !ok {
		n = c
		if k.depth == colorprofile.ANSI256 {
			n = nearest256(c)
		}
		k.near[c] = n
	}
	return n
}

// lab is a colour in Oklab, where a distance is about what the eye sees.
type lab struct{ l, a, b float64 }

func labOf(r, g, b float64) lab {
	lin := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b = lin(r), lin(g), lin(b)
	x := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	y := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	z := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return lab{
		0.2104542553*x + 0.7936177850*y - 0.0040720468*z,
		1.9779984951*x - 2.4285922050*y + 0.4505937099*z,
		0.0259040371*x + 0.7827717662*y - 0.8086757660*z,
	}
}

// labs is the fixed part of the 256 colours: the cube and the grey ramp. The first sixteen
// belong to the user's terminal and look like anything.
var labs = sync.OnceValue(func() (t [240]lab) {
	level := func(i int) float64 {
		if i == 0 {
			return 0
		}
		return float64(55 + 40*i)
	}
	for i := range 216 {
		t[i] = labOf(level(i/36), level(i/6%6), level(i%6))
	}
	for i := range 24 {
		v := float64(8 + 10*i)
		t[216+i] = labOf(v, v, v)
	}
	return t
})

// nearest256 is the palette index closest to a true colour, with the hue weighted above the
// brightness. The usual nearest in RGB turns the wood of the board yellow and the rim of its
// black pieces teal.
func nearest256(c col) col {
	want := labOf(float64(c>>16&255), float64(c>>8&255), float64(c&255))
	best, at := math.MaxFloat64, 0
	for i, v := range labs() {
		dl, da, db := v.l-want.l, v.a-want.a, v.b-want.b
		if d := dl*dl + 3*(da*da+db*db); d < best {
			best, at = d, i
		}
	}
	return isIndex | col(16+at)
}

// params is the inside of the sequence that selects c, without the escape and the final m.
func (k *inkwell) params(c col, back bool) string {
	m := k.fg
	if back {
		m = k.bg
	}
	s, ok := m[c]
	if ok {
		return s
	}
	var v ansi.Color
	switch {
	case c == 0:
		s = "39"
		if back {
			s = "49"
		}
	case c&isRGB != 0:
		v = ui.HexColor(c.hex())
	case c&0xff < 16:
		v = ansi.BasicColor(c & 0xff)
	default:
		v = ansi.IndexedColor(c & 0xff)
	}
	if v != nil {
		st := ansi.NewStyle()
		if back {
			st = st.BackgroundColor(v)
		} else {
			st = st.ForegroundColor(v)
		}
		s = strings.TrimSuffix(strings.TrimPrefix(st.String(), "\x1b["), "m")
	}
	m[c] = s
	return s
}
