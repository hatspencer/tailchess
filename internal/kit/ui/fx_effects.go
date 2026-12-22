package ui

import (
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The effects themselves. Each is a pure frame function, a function of t in [0,1] or of
// elapsed time and nothing else, and a thin public wrapper that hands it to fxPlay with the
// lines the command would have printed anyway. The frame functions are what the tests
// drive, because a test has no terminal to watch.

// ── canvas ──────────────────────────────────────────────────────────────────

// canvas is a small grid of cells, rendered in runs of one style so a frame costs a
// handful of escape sequences per row rather than one per cell.
type canvas struct {
	w, h  int
	cells [][]rune
	style [][]*lipgloss.Style
}

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, cells: make([][]rune, h), style: make([][]*lipgloss.Style, h)}
	for y := 0; y < h; y++ {
		c.cells[y] = []rune(strings.Repeat(" ", w))
		c.style[y] = make([]*lipgloss.Style, w)
	}
	return c
}

func (c *canvas) set(x, y int, r rune, st *lipgloss.Style) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	c.cells[y][x] = r
	c.style[y][x] = st
}

func (c *canvas) blank(x, y int) bool {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return false
	}
	return c.cells[y][x] == ' '
}

// row renders cells [from, w) of row y, trailing blanks dropped.
func (c *canvas) row(y, from int) string {
	end := c.w
	for end > from && c.cells[y][end-1] == ' ' {
		end--
	}
	var b strings.Builder
	var run strings.Builder
	var cur *lipgloss.Style
	flush := func() {
		if run.Len() == 0 {
			return
		}
		if cur == nil {
			b.WriteString(run.String())
		} else {
			b.WriteString(cur.Render(run.String()))
		}
		run.Reset()
	}
	for x := from; x < end; x++ {
		st := c.style[y][x]
		if c.cells[y][x] == ' ' {
			st = cur
		}
		if st != cur {
			flush()
			cur = st
		}
		run.WriteRune(c.cells[y][x])
	}
	flush()
	return b.String()
}

func markPtr(frac float64) *lipgloss.Style {
	if len(fxMarks) == 0 {
		initAnim()
	}
	i := clampInt(int(frac*float64(len(fxMarks)-1)+0.5), 0, len(fxMarks)-1)
	return &fxMarks[i]
}

func partyPtr(i int) *lipgloss.Style {
	if len(fxParty) == 0 {
		initAnim()
	}
	return &fxParty[((i%len(fxParty))+len(fxParty))%len(fxParty)]
}

// ── the verdict heading: rainbow wave and spark burst, or a glitch ──────────

// headingLines is exactly what Heading prints, as lines: the blank line above, the title,
// the heavy rule under it.
func headingLines(text string) []string {
	width := visibleWidth(text)
	if width < ruleWidth {
		width = ruleWidth
	}
	return []string{"", gutter + StyleWhite.Render(text), gutter + StyleStep.Render(rule(bannerChar, width))}
}

// celebrateFrame is a passing verdict landing: the heavy rule draws out from its centre
// behind two hot tips, a band of the theme's colours travels along the title and leaves it
// settled behind it, and a spray of sparks bursts from the end of the title and burns out.
func celebrateFrame(lines []string, t float64) []string {
	g := visibleWidth(gutter)
	plain := []rune(ansi.Strip(lines[1]))[g:]
	tw := len(plain)
	bw := visibleWidth(lines[2]) - g
	width := max(g+tw, g+bw) + 30
	c := newCanvas(width, 3)

	// The bar, out from the middle. Done in the first part of the effect so the sparks
	// have something to fly over.
	mid := bw / 2
	h := easeOutCubic(t*1.7) * float64(bw/2+1)
	for x := 0; x < bw; x++ {
		d := math.Abs(float64(x - mid))
		switch {
		case d > h:
		case d > h-2 && t < 0.6:
			c.set(g+x, 2, '━', markPtr(1))
		default:
			c.set(g+x, 2, '━', &StyleStep)
		}
	}

	// The burst. Each spark's direction, speed and lifetime come from its index, so every
	// frame agrees with the last about where it is.
	ox, oy := float64(g+tw+1), 1.0
	for k := 0; k < 22; k++ {
		life := 0.55 + unit(uint64(k), 3)*0.45
		age := t / life
		if age >= 1 {
			continue
		}
		ang := (unit(uint64(k), 1)*1.6 - 0.8) * math.Pi
		speed := 0.35 + unit(uint64(k), 2)*0.65
		d := easeOutCubic(age) * speed
		x := int(math.Round(ox + math.Cos(ang)*d*28))
		y := int(math.Round(oy + math.Sin(ang)*d*1.6))
		if y == 1 && x < g+tw+1 {
			continue
		}
		glyph := '✦'
		switch {
		case age > 0.75:
			glyph = '·'
		case age > 0.45:
			glyph = '✧'
		}
		if c.blank(x, y) {
			c.set(x, y, glyph, partyPtr(k))
		}
	}

	// The wave: cells behind its trailing edge are the settled title, cells ahead of its
	// leading edge are too, and the band between them is coloured.
	const band = 12
	head := -band + int(t*float64(tw+2*band))
	a := clampInt(head-band, 0, tw)
	b := clampInt(head+band, 0, tw)
	var wave strings.Builder
	for i := a; i < b; i++ {
		r := plain[i]
		if r == ' ' {
			wave.WriteRune(r)
			continue
		}
		idx := int(math.Floor(float64(i)/2 + t*28))
		wave.WriteString(partyPtr(idx).Render(string(r)))
	}
	title := cutStyled(lines[1], 0, g+a) + wave.String() + cutStyled(lines[1], g+b, g+tw) + c.row(1, g+tw)

	return []string{c.row(0, 0), title, c.row(2, 0)}
}

// glitchGlyphs are one cell wide in every font that draws the wordmark.
var glitchGlyphs = []rune("▓▒░█▚▞▙▟▛▜")

// glitchFrame is a failing verdict: the block tears, shakes and corrupts, hard at first
// and settling to the plain heading as the effect ends. Jumpy on purpose: frames step on
// a coarse clock, because a glitch that moved smoothly would read as a sweep.
func glitchFrame(lines []string, t float64) []string {
	k := uint64(t * 24)
	inten := math.Pow(1-clamp01(t), 1.3)
	out := make([]string, len(lines))
	for r, line := range lines {
		ru := uint64(r)
		shake := 0
		if unit(k, ru, 1) < inten*0.85 {
			shake = int(unit(k, ru, 2) * 3)
		}
		pad := strings.Repeat(" ", shake)

		plain := []rune(ansi.Strip(line))
		if len(plain) == 0 {
			if unit(k, ru, 9) < inten*0.6 {
				n := 4 + int(unit(k, ru, 10)*30)
				off := int(unit(k, ru, 11) * 20)
				cv := newCanvas(off+n, 1)
				for x := off; x < off+n; x++ {
					if unit(k, ru, uint64(x), 12) < 0.5 {
						cv.set(x, 0, glitchGlyphs[int(unit(k, ru, uint64(x), 13)*float64(len(glitchGlyphs)))], &fxGlitch[2])
					}
				}
				out[r] = cv.row(0, 0)
			}
			continue
		}
		if unit(k, ru, 3) >= inten*0.95 {
			out[r] = pad + line
			continue
		}

		// A tear: one stretch of the row is drawn from a few cells along, as though the
		// scanline slipped.
		tearAt := int(unit(k, ru, 4) * float64(len(plain)))
		tearLen := int(unit(k, ru, 5) * 14)
		tearBy := 1 + int(unit(k, ru, 6)*4)

		cv := newCanvas(len(plain)+shake, 1)
		for x, ch := range plain {
			src := ch
			if x >= tearAt && x < tearAt+tearLen && x+tearBy < len(plain) {
				src = plain[x+tearBy]
			}
			st := &fxGlitch[0]
			u := unit(k, ru, uint64(x), 7)
			if src != ' ' && u < inten*0.25 {
				src = glitchGlyphs[int(unit(k, ru, uint64(x), 8)*float64(len(glitchGlyphs)))]
				st = &fxGlitch[int(unit(k, ru, uint64(x), 14)*2)]
			}
			cv.set(x+shake, 0, src, st)
		}
		out[r] = cv.row(0, 0)
	}
	return out
}

// HeadingVerdict is Heading for the line that closes a run with a verdict, and lands it:
// a burst when ok, a glitch when not. The heading left on screen is Heading's, exactly.
func (p *Printer) HeadingVerdict(ok bool, format string, a ...any) {
	haltWaiter()
	lines := headingLines(fmt.Sprintf(format, a...))
	p.mu.Lock()
	defer p.mu.Unlock()
	if ok {
		fxPlay(p.dest(), 300*time.Millisecond, 3, func(t float64) []string { return celebrateFrame(lines, t) }, lines)
		return
	}
	fxPlay(p.dest(), 260*time.Millisecond, 3, func(t float64) []string { return glitchFrame(lines, t) }, lines)
}

// ── typewriter ──────────────────────────────────────────────────────────────

// typeFrame is a styled line typed out to t of its width behind a hot caret.
func typeFrame(line string, t float64) string {
	w := visibleWidth(line)
	n := int(easeOutCubic(t) * float64(w))
	return cutStyled(line, 0, n) + markPtr(1).Render("▌")
}

// Typewriter prints line as though typed. The line left on screen is the line.
func (p *Printer) Typewriter(line string) {
	haltWaiter()
	p.mu.Lock()
	defer p.mu.Unlock()
	want := min(max(time.Duration(visibleWidth(line))*5*time.Millisecond, 140*time.Millisecond), 240*time.Millisecond)
	fxPlay(p.dest(), want, 1, func(t float64) []string { return []string{typeFrame(line, t)} }, []string{line})
}

// TypewriterWhile is Typewriter with work running underneath it, so the effect costs the
// run nothing it was not already spending waiting.
//
// A panic in work is carried back and raised here, on the caller's goroutine, once the effect
// has handed the terminal back, so the caller's own defers run as they would have had work
// run inline.
func (p *Printer) TypewriterWhile(line string, work func()) {
	done := make(chan struct{})
	var crashed any
	go func() {
		defer close(done)
		defer func() { crashed = recover() }()
		work()
	}()
	p.Typewriter(line)
	<-done
	if crashed != nil {
		panic(crashed)
	}
}

// ── the verdict line ────────────────────────────────────────────────────────

// waveBand is the cells the colour band covers as it travels along a verdict line.
const waveBand = 6

// waveFrame is a band of the theme's colours travelling along a styled line, leaving the
// line as it was behind and ahead of it.
func waveFrame(line string, t float64) []string {
	plain := []rune(ansi.Strip(line))
	w := len(plain)
	head := int(easeInOutSine(t) * float64(w+waveBand))
	from := clampInt(head-waveBand, 0, w)
	to := clampInt(head, 0, w)
	var b strings.Builder
	b.WriteString(cutStyled(line, 0, from))
	for x := from; x < to; x++ {
		b.WriteString(fxParty[(x-from)%len(fxParty)].Render(string(plain[x])))
	}
	b.WriteString(cutStyled(line, to, w))
	return []string{b.String()}
}

// VerdictLine is Plain for the one line a waiting command ends on, and lands it: a wave of
// colour along it when ok, a glitch when not. The line left on screen is Plain's, exactly.
func (p *Printer) VerdictLine(ok bool, format string, a ...any) {
	haltWaiter()
	line := fmt.Sprintf(format, a...)
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(fxParty) == 0 {
		initAnim()
	}
	if ok {
		fxPlay(p.dest(), 240*time.Millisecond, 1, func(t float64) []string { return waveFrame(line, t) }, []string{line})
		return
	}
	fxPlay(p.dest(), 220*time.Millisecond, 1, func(t float64) []string { return glitchFrame([]string{line}, t) }, []string{line})
}

// ── cascade ─────────────────────────────────────────────────────────────────

// cascadeFlash is how a row looks for the instant before it settles: its text, unstyled,
// in the hot end of the usable ramp.
func cascadeFlash(line string, cols int) string {
	return ansi.Truncate(markPtr(1).Render(ansi.Strip(line)), cols, "")
}

// cascade writes text a line at a time, each flashing hot before it settles, so a table
// arrives top to bottom instead of all at once. The text left behind is text.
func cascade(w io.Writer, text string, want time.Duration) {
	lines := strings.SplitAfter(text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	if !fxEnabledFor(w) || len(lines) < 2 {
		_, _ = fmt.Fprint(w, text)
		return
	}
	grant := fxGrant(want)
	if grant == 0 {
		_, _ = fmt.Fprint(w, text)
		return
	}
	per := min(grant/time.Duration(len(lines)), 24*time.Millisecond)
	cols := termWidthOr(80) - 1

	s := fxBegin(w)
	defer s.end()
	start := time.Now()
	for i, l := range lines {
		if s.stop() || time.Since(start) >= grant {
			_, _ = fmt.Fprint(w, strings.Join(lines[i:], ""))
			break
		}
		body := strings.TrimSuffix(l, "\n")
		_, _ = fmt.Fprint(w, cascadeFlash(body, cols)+"\x1b[K")
		fxSleep(per)
		_, _ = fmt.Fprint(w, "\r"+body+"\x1b[K"+strings.TrimPrefix(l, body))
	}
	fxCharge(time.Since(start), s.pressed)
}

// Cascade writes text through the cascade. Same bytes as Raw when effects are off.
func (p *Printer) Cascade(text string) {
	haltWaiter()
	p.mu.Lock()
	defer p.mu.Unlock()
	cascade(p.dest(), text, 260*time.Millisecond)
}

// CascadeListing is Listing, arriving a row at a time.
func (p *Printer) CascadeListing(rows [][]string) { p.Cascade(Table(rows, detailIndent)) }

// ── comet, starfield and the smooth bar: the progress line's track ──────────

// TrackWidth is the cells the progress line gives its track.
const TrackWidth = 14

// cometPeriod is one there-and-back of the comet.
const cometPeriod = 1800 * time.Millisecond

// starsAfter is how long a wait has to run before the stars come out. A short wait is a
// comet; a long one gets a sky to look at.
const starsAfter = 2500 * time.Millisecond

func tri(ph float64) float64 { return 1 - math.Abs(2*ph-1) }

// cometAt is a comet sweeping back and forth along width cells, eased at the turns, with a
// tail cooling behind it, over a field of stars on a long wait. Exactly width cells on
// every frame: it sits in the middle of a line whose tail is the operation's last output.
func cometAt(width int, elapsed time.Duration) string {
	if width <= 0 {
		return ""
	}
	c := newCanvas(width, 1)
	if elapsed >= starsAfter {
		slot := uint64(elapsed / (350 * time.Millisecond))
		for x := 0; x < width; x++ {
			u := unit(uint64(x), slot, 21)
			switch {
			case u < 0.025:
				c.set(x, 0, '✧', markPtr(0))
			case u < 0.14:
				c.set(x, 0, '·', &StyleDim)
			}
		}
	}
	at := func(ph float64) int {
		ph -= math.Floor(ph)
		return clampInt(int(math.Round(easeInOutSine(tri(ph))*float64(width-1))), 0, width-1)
	}
	ph := float64(elapsed%cometPeriod) / float64(cometPeriod)
	tail := []rune("••∙∙··")
	for k := len(tail); k >= 1; k-- {
		c.set(at(ph-float64(k)*0.012), 0, tail[k-1], markPtr(0.85-float64(k)*0.12))
	}
	c.set(at(ph), 0, '●', markPtr(1))
	out := c.row(0, 0)
	return out + strings.Repeat(" ", width-visibleWidth(out))
}

// eighths are the partial cells of a smooth bar, from empty to nearly full.
var eighths = []rune(" ▏▎▍▌▋▊▉")

// barAt is a bar filled to frac of width at eighth-cell resolution: a gradient up the
// ramp, a hot glowing head, and a glint that travels along the filled part.
func barAt(frac float64, width int, elapsed time.Duration) string {
	if width <= 0 {
		return ""
	}
	frac = clamp01(frac)
	n := int(frac*float64(width)*8 + 0.5)
	full, part := n/8, n%8
	c := newCanvas(width, 1)
	glint := float64(elapsed%(1400*time.Millisecond))/float64(1400*time.Millisecond)*float64(width+8) - 4
	for x := 0; x < width; x++ {
		switch {
		case x < full:
			st := markPtr(0.1 + 0.6*float64(x)/float64(width))
			if math.Abs(float64(x)-glint) < 1.5 || x == full-1 && part == 0 {
				st = markPtr(1)
			}
			c.set(x, 0, '█', st)
		case x == full && part > 0:
			c.set(x, 0, eighths[part], markPtr(1))
		default:
			c.set(x, 0, '─', &StyleDim)
		}
	}
	return c.row(0, 0)
}

// Comet and Bar are the track, gated: still and blank where nothing may move.
func Comet(width int, elapsed time.Duration) string {
	if !motion() {
		return strings.Repeat(" ", max(0, width))
	}
	return cometAt(width, elapsed)
}

func Bar(frac float64, width int, elapsed time.Duration) string {
	if !motion() {
		return StyleDim.Render(strings.Repeat("─", max(0, width)))
	}
	return barAt(frac, width, elapsed)
}

// ── sparkline drawing itself in ─────────────────────────────────────────────

// sparkDrawAt is a sparkline revealed left to right to t, behind a hot cursor cell.
func sparkDrawAt(width int, samples []int, t float64) string {
	full := Sparkline(width, samples)
	n := int(easeOutCubic(t) * float64(width))
	if n >= width {
		return full
	}
	return cutStyled(full, 0, n) + markPtr(1).Render("▕")
}

// ── the wordmark materialising ──────────────────────────────────────────────

// materialiseAt is one row of artwork at progress p of the opening: each column arrives at
// its own moment, rows dropping in top to bottom, and each arriving cell condenses out of
// shade blocks, white-hot, cooling to the brand colour.
func materialiseAt(row string, r int, p float64) string {
	if len(rampStyles) == 0 {
		initAnim()
	}
	runes := []rune(row)
	c := newCanvas(len(runes), 1)
	top, base := rampIdx(fracHot), rampIdx(fracRest)
	for x, ch := range runes {
		if ch == ' ' {
			continue
		}
		arrive := unit(uint64(x/2), 31)*0.45 + float64(r)*0.03
		age := p - arrive
		if age < 0 {
			continue
		}
		glyph := ch
		switch {
		case age < 0.05:
			glyph = '░'
		case age < 0.1:
			glyph = '▒'
		case age < 0.15:
			glyph = '▓'
		}
		idx := top - int(clamp01((age-0.1)/0.3)*float64(top-base))
		c.set(x, 0, glyph, &rampStyles[clampInt(idx, base, top)])
	}
	return c.row(0, 0)
}
