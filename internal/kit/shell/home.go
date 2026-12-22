package shell

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
	"tailchess/internal/kit/version"
)

// The home page is what the shell opens on: the tool's name in the box font with the session's
// facts beside it, then the hero (the tool's art, its spaced title, the verdict, a few facts
// and a dim meta line, stars behind), a glow rule, and the tool's cards. The pieces are
// exported so a tool with a full-screen view of its own can draw the same header and cards
// rather than a variant of them. A tool keeps its own art and its own data.

// HomeTab is the name of the shell's first tab.
const HomeTab = "home"

// Header draws the header rows: word in the box font in the accent, swept now and then, the
// narrow mark short when the full one would crowd the facts out, and up to three fact rows
// beside it. Exactly three rows, each at most w cells.
func Header(word, short string, w int, facts []string, clock time.Duration, busy, motion bool) []string {
	return HeaderRows(Logo(word, short, w), w, facts, clock, busy, motion)
}

// HeaderRows is Header with the mark given as rows: the box font, a tool's own art, or one
// row with the plain name. One row for each row of the mark, each at most w cells. A mark
// with fewer rows than facts carries the facts that are left on its last row.
func HeaderRows(logo []string, w int, facts []string, clock time.Duration, busy, motion bool) []string {
	return markRows(logo, facts, w, func(row string) string {
		if motion {
			return ui.WordmarkSweep(row, clock, busy)
		}
		return ui.StyleAccent.Render(row)
	})
}

// markRows puts the facts beside the mark: fact i on row i, and on the last row every fact
// that is left, so a one-row mark still shows them all.
func markRows(logo, facts []string, w int, render func(string) string) []string {
	col := 0
	for _, row := range logo {
		col = max(col, ansi.StringWidth(row))
	}
	if col > 0 {
		col += markGap
	}
	out := make([]string, len(logo))
	for i, row := range logo {
		line := ""
		if row != "" {
			line = render(row)
		}
		fact := ""
		if i < len(facts) {
			fact = facts[i]
		}
		if i == len(logo)-1 && len(facts) > len(logo) {
			var rest []string
			for _, f := range facts[i:] {
				if f != "" {
					rest = append(rest, f)
				}
			}
			fact = strings.Join(rest, ui.StyleDim.Render("  ·  "))
		}
		if fact != "" {
			line = pad(line, col) + fact
		}
		out[i] = clipTo(line, w)
	}
	return out
}

// Logo is the mark that fits a header w wide: Mark(word), or Mark(short) when the full one
// would leave the facts less than factsMin cells.
func Logo(word, short string, w int) []string {
	full := Mark(word)
	if short == "" || w >= ansi.StringWidth(full[0])+markGap+factsMin {
		return full
	}
	return Mark(short)
}

// logoMax is how many rows a tool's own mark can have: the height of the box font, which the
// smallest terminal the shell draws on still has room for.
const logoMax = 3

// pickLogo is the mark a header w wide draws: the tool's own rows when it gave some (the
// narrow rows when the full ones would crowd the facts out), else the box font.
func pickLogo(own, ownShort []string, word, short string, w int) []string {
	if len(own) == 0 {
		return Logo(word, short, w)
	}
	rows := own
	if len(ownShort) > 0 && w < ui.WordmarkWidth(own)+markGap+factsMin {
		rows = ownShort
	}
	if len(rows) > logoMax {
		rows = rows[:logoMax]
	}
	return rows
}

// Hero is the band at the top of the home page.
type Hero struct {
	// Title is spaced out and shimmered, "M Y T O O L"; Short replaces it when it does not fit.
	Title, Short string
	// Tagline is the dim words after the title.
	Tagline string
	// Verdict is the one-line state of the tool, the first line under the title.
	Verdict string
	// Facts are the lines under the verdict, a few at most.
	Facts []string
	// Meta is the dim last line: "tchess 1a2b3c4  ·  theme lime".
	Meta string
	// Art is the tool's animation, w cells by h rows at elapsed; nil draws none.
	Art func(w, h int, elapsed time.Duration) []string

	// Word puts the tool's box-face wordmark where the spaced title would be, with Header
	// beside it, so the home page is one band: art, mark and facts together, rather than a
	// header above a hero that says the name a second time. ShortWord is the narrow mark.
	Word, ShortWord string
	// Header is the facts beside the wordmark, one per row of it: what the tool is pointed at,
	// what it found, the job. Busy sweeps the mark the way a running job does in the header.
	Header []string
	Busy   bool
	// Logo and ShortLogo are the tool's own mark as rows, in place of Word in the box font.
	// See Spec.Logo.
	Logo, ShortLogo []string
}

// BandRows is how tall the one-band home is on a screen w by h, the whole terminal: 9 or 7
// rows, or 0 when it does not fit and the tool should draw its header and hero apart.
func BandRows(w, h int) int {
	switch {
	case w < 72:
		return 0
	case h >= 34:
		return 9
	case h >= 24:
		return 7
	}
	return 0
}

// bandLines is the hero's text column when it carries the wordmark: the mark with the header
// facts beside it, then the verdict, the facts and the meta line.
func bandLines(p pens, h Hero, room, rows int, t float64) []string {
	logo := pickLogo(h.Logo, h.ShortLogo, h.Word, h.ShortWord, room)
	out := make([]string, 0, rows)
	out = append(out, markRows(logo, h.Header, room, func(row string) string {
		if p.motion {
			return ui.WordmarkSweep(row, time.Duration(t*float64(time.Second)), h.Busy)
		}
		return ui.StyleAccent.Render(row)
	})...)
	meta := ui.StyleDim.Render(h.Meta)
	if h.Tagline != "" && ansi.StringWidth(h.Meta)+len(h.Tagline)+5 <= room {
		meta = ui.StyleDim.Render(h.Tagline + "  ·  " + h.Meta)
	}
	body := append([]string{h.Verdict}, h.Facts...)
	if rows-len(out)-len(body)-1 >= 1 {
		out = append(out, "")
	}
	out = append(out, body...)
	if len(out) >= rows {
		out = out[:rows-1]
	}
	return append(out, meta)
}

// Meta is the hero's last line: "<tool> <version>  ·  theme <name>", then extra.
func Meta(extra ...string) string {
	parts := append([]string{tool.Name() + " " + version.Current(), "theme " + ui.ActiveTheme().Name}, extra...)
	return strings.Join(parts, "  ·  ")
}

// HeroRows is how tall the hero is on a page w by h: 9, 7 or 5 rows, none when it does not fit.
func HeroRows(w, h int) int { return heroRows(w, h) }

// Rows draws the hero w cells by rows tall at clock.
func (h Hero) Rows(w, rows int, clock time.Duration, motion bool) []string {
	return heroBand(newPens(motion), h, w, rows, seconds(clock, motion))
}

// GlowRule is the rule under the hero, a comet running along it.
func GlowRule(w int, clock time.Duration, motion bool) string {
	return glowRule(newPens(motion), w, seconds(clock, motion))
}

// Box draws c as a rounded card w by h, a comet along its top edge. phase staggers the comets
// of cards drawn side by side. A Fill card shows its last lines.
func Box(c Card, w, h int, clock time.Duration, motion bool, phase int) []string {
	lines := c.Lines
	if c.Fill && len(lines) > h-2 {
		lines = lines[len(lines)-max(h-2, 0):]
	}
	return card(newPens(motion), c.Title, c.Tag, lines, w, h, seconds(clock, motion), phase)
}

// Cards lays cards out in rows on a page w by h: all in one row from 120 columns, two from 72,
// one below that, each row as tall as its tallest card. A Fill card takes the full width and
// the rest of the height. Rows that do not fit are dropped; the result is at most h rows.
func Cards(cards []Card, w, h int, clock time.Duration, motion bool) []string {
	return cardRows(newPens(motion), cards, w, h, seconds(clock, motion))
}

// Page is the home page body w by h: the hero when there is room, else the verdict alone, the
// glow rule, then the cards. Exactly h rows of exactly w cells.
func Page(hero Hero, cards []Card, w, h int, clock time.Duration, motion bool) []string {
	p, t := newPens(motion), seconds(clock, motion)
	var rows []string
	if hh := heroRows(w, h); hh > 0 {
		rows = append(rows, heroBand(p, hero, w, hh, t)...)
	} else {
		rows = append(rows, " "+hero.Verdict)
	}
	rows = append(rows, glowRule(p, w, t))
	rows = append(rows, cardRows(p, cards, w, h-len(rows), t)...)
	return fit(rows, w, h)
}

func seconds(clock time.Duration, motion bool) float64 {
	if !motion {
		return 0
	}
	return clock.Seconds()
}

func clipTo(s string, w int) string {
	if ansi.StringWidth(s) <= w {
		return s
	}
	return ansi.Truncate(s, max(w, 0), "")
}

func heroRows(w, h int) int {
	switch {
	case w < 60:
		return 0
	case h >= 30:
		return 9
	case h >= 22:
		return 7
	case h >= 16:
		return 5
	}
	return 0
}

// heroBand is the art on the left, the title, verdict and facts beside it, stars behind.
func heroBand(p pens, h Hero, w, hh int, t float64) []string {
	cw := 0
	if h.Art != nil {
		cw = min(hh*4+2, max(14, w*2/5))
	}
	grid := make([][]cell, hh)
	for y := range grid {
		grid[y] = blank(w)
	}
	starfield(p, grid, t)
	var art []string
	if cw > 0 {
		art = h.Art(cw, hh, time.Duration(t*float64(time.Second)))
	}
	x0 := cw + 4
	if cw == 0 {
		x0 = 2
	}
	facts := heroLines(p, h, w-x0-1, hh, t)
	rows := make([]string, hh)
	for y := 0; y < hh; y++ {
		left := strings.Repeat(" ", x0)
		if cw > 0 {
			a := ""
			if y < len(art) {
				a = art[y]
			}
			left = " " + pad(a, cw) + strings.Repeat(" ", x0-cw-1)
		}
		f := ""
		if y < len(facts) {
			f = ansi.Truncate(facts[y], max(0, w-x0), "")
		}
		fw := ansi.StringWidth(f)
		gap := min(max(0, w-x0-fw), 3)
		from := min(w, x0+fw+gap)
		rows[y] = left + f + strings.Repeat(" ", gap) + paint(grid[y][from:])
	}
	return rows
}

func heroLines(p pens, h Hero, room, rows int, t float64) []string {
	if h.Word != "" {
		return bandLines(p, h, room, rows, t)
	}
	title := shimmer(p, spaced(h.Title), t, true)
	if h.Tagline != "" {
		title += ui.StyleDim.Render("   " + h.Tagline)
	}
	if room < ansi.StringWidth(title) && h.Short != "" {
		title = shimmer(p, spaced(h.Short), t, true)
	}
	meta := ui.StyleDim.Render(h.Meta)
	body := append([]string{h.Verdict}, h.Facts...)
	body = append(body, meta)
	out := []string{title}
	if rows-len(body)-1 >= 3 {
		out = []string{"", title, ""}
	} else if rows-len(body)-1 >= 1 {
		out = []string{title, ""}
	}
	out = append(out, body...)
	if len(out) > rows {
		out = append(out[:rows-1], meta)
	}
	return out
}

func cardRows(p pens, cards []Card, w, h int, t float64) []string {
	if h < 4 {
		return nil
	}
	var row, fill []Card
	for _, c := range cards {
		if c.Fill {
			fill = append(fill, c)
		} else {
			row = append(row, c)
		}
	}
	tallest := 0
	for _, c := range row {
		tallest = max(tallest, len(c.Lines))
	}
	perRow := max(len(row), 1)
	switch {
	case w >= 120:
	case w >= 72:
		perRow = min(2, perRow)
	default:
		perRow = 1
	}
	var rows []string
	for i := 0; i < len(row); i += perRow {
		group := row[i:min(len(row), i+perRow)]
		rest := h - len(rows)
		if rest < 4 {
			break
		}
		height := rest
		if i+perRow < len(row) || len(fill) > 0 || rest-tallest-2 >= 4 {
			height = min(rest, tallest+2)
		}
		if len(fill) > 0 && rest-height < 4 && i+perRow >= len(row) {
			height = rest
		}
		boxes := make([][]string, len(group))
		left := w
		for j, c := range group {
			cw := left / (len(group) - j)
			left -= cw
			boxes[j] = card(p, c.Title, c.Tag, c.Lines, cw, height, t, i+j)
		}
		rows = append(rows, join(boxes...)...)
	}
	for k, c := range fill {
		rest := h - len(rows)
		if rest < 4 {
			break
		}
		height := rest
		if k < len(fill)-1 {
			height = min(rest, len(c.Lines)+2)
		}
		lines := c.Lines
		if len(lines) > height-2 {
			lines = lines[len(lines)-(height-2):]
		}
		rows = append(rows, card(p, c.Title, c.Tag, lines, w, height, t, len(row)+k)...)
	}
	return rows
}
