package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// RevealStyle is how Reveal brings artwork onto the screen. Every style keeps the same
// guards and settles on the same still frame; only the half-second before it differs.
type RevealStyle int

const (
	// RevealCondense is the default: columns condense out of shade blocks, then one
	// highlight sweeps across the finished letters.
	RevealCondense RevealStyle = iota
	// RevealDecode decodes the artwork out of falling glyphs: each column's front falls at
	// its own pace, every cell it reaches cycles random glyphs white-hot, resolves to its
	// own glyph and cools to the brand colour. Blank cells flicker a faint trail and end
	// blank. Artwork with a cell that is not one column wide is condensed instead, because
	// a one-cell filler glyph in its place would change the row's width.
	RevealDecode
)

// revealStyle is the style Reveal uses; Options.Reveal sets it through Configure.
var revealStyle RevealStyle

// SetRevealStyle chooses how Reveal animates from here on.
func SetRevealStyle(s RevealStyle) { revealStyle = s }

// decodeFrames is the length of the decode; at 16 ms a frame it runs about 0.65 s.
const decodeFrames = 40

// decodeGlyphs are the filler glyphs: half-width katakana, digits and symbols. Every one is
// a single cell in every terminal, which full-width forms, emoji and the East Asian
// ambiguous-width characters are not, and a frame that changed width would smear the
// in-place redraw. A test measures each of them.
var decodeGlyphs = []rune("ｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄﾅﾆﾇﾈﾉﾊﾋﾌﾍﾎﾏﾐﾑﾒﾓﾔﾕﾖﾗﾘﾙﾚﾛﾜﾝ0123456789:=*+<>")

// Times within a decode, as fractions of the run.
const (
	decodeScrambleCool = 0.2  // a scrambling cell falling from white-hot to its last shade
	decodeSettleCool   = 0.15 // a resolved glyph cooling onto the brand colour
	decodeTrailLife    = 0.12 // a faint trail glyph lingering in a blank cell
)

// decode is one seeded run of the effect. A cell is reached by its column's falling front
// at arrive, scrambles until settle, then cools. Everything comes from the seed by hashing,
// so every row and every frame of one run agree, and a test can pin a run by its seed; only
// Reveal takes the seed from the clock.
type decode struct {
	art            [][]rune
	seed           uint64
	arrive, settle [][]float64
}

func newDecode(rows []string, seed uint64) *decode {
	d := &decode{seed: seed}
	for y, row := range rows {
		cells := []rune(row)
		arrive, settle := make([]float64, len(cells)), make([]float64, len(cells))
		for x := range cells {
			delay := unit(seed, uint64(x), 41) * 0.3
			fall := 0.18 + unit(seed, uint64(x), 42)*0.12
			arrive[x] = delay + fall*float64(y)/float64(len(rows))
			settle[x] = arrive[x] + 0.06 + unit(seed, uint64(x), uint64(y), 43)*0.14
		}
		d.art = append(d.art, cells)
		d.arrive = append(d.arrive, arrive)
		d.settle = append(d.settle, settle)
	}
	return d
}

// decodable reports whether every cell of rows is one column wide, the condition for
// swapping a cell's glyph without moving the cells after it.
func decodable(rows []string) bool {
	for _, row := range rows {
		for _, r := range row {
			if ansi.StringWidth(string(r)) != 1 {
				return false
			}
		}
	}
	return true
}

// row is row y at frame f, emitted in runs of one shade. A blank cell joins the run it
// lands in: a foreground colour paints nothing on a space, so that only shortens the frame.
func (d *decode) row(y, f int) string {
	if len(rampStyles) == 0 {
		initAnim()
	}
	t := float64(f) / float64(decodeFrames-1)
	var b, run strings.Builder
	runIdx := -1
	flush := func() {
		if run.Len() == 0 {
			return
		}
		if runIdx < 0 {
			b.WriteString(run.String())
		} else {
			b.WriteString(rampStyles[runIdx].Render(run.String()))
		}
		run.Reset()
	}
	for x := range d.art[y] {
		glyph, idx := d.cell(x, y, f, t)
		if glyph != ' ' && idx != runIdx {
			flush()
			runIdx = idx
		}
		run.WriteRune(glyph)
	}
	flush()
	return b.String()
}

// cell is the glyph and ramp stop of cell x, y at time t of frame f; a blank cell has no
// stop of its own.
func (d *decode) cell(x, y, f int, t float64) (rune, int) {
	top, rest := rampIdx(fracHot), rampIdx(fracRest)
	ch, age := d.art[y][x], t-d.arrive[y][x]
	switch {
	case age < 0:
		return ' ', -1
	case ch == ' ':
		// Under half the blank cells carry a trail, and only for a moment.
		if age >= decodeTrailLife || unit(d.seed, uint64(x), uint64(y), 44) < 0.4 {
			return ' ', -1
		}
		return d.scramble(x, y, f), clampInt(rest-1-int(clamp01(age/decodeTrailLife)*float64(rest-1)), 0, top)
	case t < d.settle[y][x]:
		return d.scramble(x, y, f), clampInt(top-int(clamp01(age/decodeScrambleCool)*3), rest, top)
	default:
		return ch, clampInt(rest+int((1-clamp01((t-d.settle[y][x])/decodeSettleCool))*3+0.5), rest, top)
	}
}

// scramble is the filler glyph cell x, y shows at frame f; it changes every other frame.
func (d *decode) scramble(x, y, f int) rune {
	return decodeGlyphs[int(unit(d.seed, uint64(x), uint64(y), uint64(f/2), 45)*float64(len(decodeGlyphs)))]
}
