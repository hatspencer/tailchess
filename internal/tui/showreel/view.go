package showreel

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/highlights"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/splash"
)

// The smallest terminal of a reel: the smallest board with a caption and the line of the keys.
const (
	MinWidth  = 20
	MinHeight = board.MinHeight + 2
)

// How much longer than in a game the animations take. The user of a reel only looks, and a
// recording has 25 frames a second.
const (
	leadGlide, leadBurst = 2, 1
	starGlide, starBurst = 3, 2
)

// picture draws a reel. It has no clock and no state: each picture is a function of the time.
type picture struct {
	timeline
	game    *chess.Game
	sans    []string
	moments []highlights.Moment
	snap    *match.Snapshot
	theme   board.Theme
	style   board.Style
	blocks  board.Blocks
	still   bool // no animation: each shot is one picture
}

// scene is the board in a shot. White is always at the bottom, so that the board does not turn
// round between two moments.
func (p *picture) scene(s shot, at time.Duration) board.Scene {
	pos := p.game.PositionAt(s.ply)
	sc := board.NewScene(pos.Board)
	sc.Theme, sc.Style, sc.Blocks, sc.Now, sc.Still = p.theme, p.style, p.blocks, at, p.still
	moves := p.game.Moves()
	if s.ply > 0 {
		sc.LastMove = &moves[s.ply-1]
	}
	if s.kind == aim {
		m := moves[s.ply]
		sc.Selected, sc.SelectedAt = m.From, s.at
		sc.Targets = []board.Target{{Square: m.To, Capture: pos.IsCapture(m)}}
	}
	mate := pos.IsCheckmate()
	switch {
	case mate:
		sc.Won, sc.Winner, sc.Mate = true, pos.Turn.Other(), pos.KingSquare(pos.Turn)
	case pos.InCheck():
		sc.Check = pos.KingSquare(pos.Turn)
	}
	if s.moves() {
		glide, burst := leadGlide, leadBurst
		if s.kind == star {
			glide, burst = starGlide, starBurst
		}
		before := p.game.PositionAt(s.ply - 1)
		sc.Anims = stretch(board.Animate(before.Board, pos.Board, moves[s.ply-1], s.at, 1), s.at, glide, burst)
		if mate {
			landed := s.at
			for _, a := range sc.Anims {
				if a, ok := a.(board.MoveAnim); ok {
					landed = max(landed, a.End())
				}
			}
			sc.Anims = append(sc.Anims, board.Celebrate(pos.Board, sc.Winner, landed))
		}
	}
	return sc
}

// stretch makes the way of the pieces glide times as long, and what happens at its end burst
// times.
func stretch(anims []board.Anim, start time.Duration, glide, burst int) []board.Anim {
	later := func(t time.Duration) time.Duration { return start + (t-start)*time.Duration(glide) }
	for i, a := range anims {
		switch a := a.(type) {
		case board.MoveAnim:
			a.Start, a.Dur = later(a.Start), a.Dur*time.Duration(glide)
			anims[i] = a
		case board.CaptureAnim:
			a.Start, a.Dur = later(a.Start), a.Dur*time.Duration(burst)
			anims[i] = a
		case board.PromoteAnim:
			a.Start, a.Dur = later(a.Start), a.Dur*time.Duration(burst)
			anims[i] = a
		}
	}
	return anims
}

// changes is how long the picture at a time stays the same, when a moving picture gets a frame
// each interval.
func (p *picture) changes(at, frame time.Duration) time.Duration {
	s := p.shotAt(at)
	left := s.end() - at
	if left <= 0 {
		return max(p.total+Linger-at, 0)
	}
	if p.still {
		return left
	}
	if at < p.wiped(at) {
		return min(left, frame)
	}
	if s.moment < 0 {
		return left
	}
	switch sc := p.scene(s, at); {
	case sc.Moving():
		return min(left, frame)
	case sc.Breathing():
		return min(left, max(breathTick, frame))
	}
	return left
}

const breathTick = 100 * time.Millisecond

// wiped is the end of the wipe that starts the part at a time.
func (p *picture) wiped(at time.Duration) time.Duration {
	n := p.chapter(at)
	if n == 0 || p.still {
		return 0
	}
	return p.chapters[n] + wipeTime
}

// rows is the picture at a time: exactly h rows of exactly w cells. A wipe draws the new part
// from the top down over the last picture of the part before it.
func (p *picture) rows(at time.Duration, w, h int) []string {
	at = min(max(at, 0), p.total-1)
	rows := p.part(at, w, h)
	if end := p.wiped(at); at < end {
		start := p.chapters[p.chapter(at)]
		done := int(float64(h) * float64(at-start) / float64(wipeTime))
		copy(rows[done:], p.part(start-1, w, h)[done:])
	}
	return rows
}

func (p *picture) part(at time.Duration, w, h int) []string {
	switch s := p.shotAt(at); s.kind {
	case opening:
		return card(p.openingCard(w, h), w, h)
	case closing:
		return card(p.closingCard(w, h), w, h)
	default:
		return p.momentRows(s, at, w, h)
	}
}

// card puts lines in the middle of the screen.
func card(lines []string, w, h int) []string {
	rows := make([]string, h)
	top := max((h-len(lines))/2, 0)
	for y := range rows {
		text := ""
		if i := y - top; i >= 0 && i < len(lines) {
			text = lines[i]
			text = strings.Repeat(" ", max((w-ansi.StringWidth(text))/2, 0)) + text
		}
		rows[y] = fit(text, w)
	}
	return rows
}

// mark is the name of the tool, drawn when there is room for it.
func mark(w, h int) []string {
	if m := splash.SmallMark(); h >= 16 && w >= ansi.StringWidth(m[0])+4 {
		return m
	}
	return []string{ui.StyleBrand.Render(app.DisplayName)}
}

func (p *picture) openingCard(w, h int) []string {
	facts := []string{p.result()}
	if n := p.game.Ply(); n > 0 {
		facts = append(facts, plural((n+1)/2, "move"))
	}
	if !p.snap.StartedAt.IsZero() {
		facts = append(facts, p.snap.StartedAt.Local().Format("2006-01-02"))
	}
	best := "The best move"
	if n := len(p.moments); n > 1 {
		best = fmt.Sprintf("The %d best moves", n)
	}
	lines := append(mark(w, h), "", ui.StyleBadge.Render(" HIGHLIGHTS "), "",
		ui.StyleBold.Render(p.name(chess.White))+ui.StyleDim.Render("  vs  ")+ui.StyleBold.Render(p.name(chess.Black)),
		ui.StyleDim.Render(strings.Join(facts, " · ")), "", ui.StyleAccent.Render(best))
	return tight(lines, h)
}

func (p *picture) closingCard(w, h int) []string {
	text := p.snap.Outcome
	if text == "" {
		text = "The game goes on"
	}
	lines := []string{ui.StyleBold.Render(p.name(chess.White)) + "  " + ui.StyleBadge.Render(" "+p.score()+" ") + "  " +
		ui.StyleBold.Render(p.name(chess.Black)), "", ui.StyleAccentBold.Render(text), "", ""}
	lines = append(lines, mark(w, h)...)
	return tight(append(lines, "", ui.StyleDim.Render(app.Tagline)), h)
}

// tight drops the empty lines when the card is higher than the screen.
func tight(lines []string, h int) []string {
	if len(lines) <= h {
		return lines
	}
	var out []string
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return out[:min(len(out), h)]
}

func (p *picture) name(c chess.Color) string {
	if n := p.snap.Seats[c].Name; n != "" {
		return n
	}
	return "nobody"
}

func (p *picture) score() string {
	if p.snap.Result == chess.InProgress {
		return "–"
	}
	return p.snap.Result.String()
}

func (p *picture) result() string {
	if p.snap.Result == chess.InProgress {
		return "not over"
	}
	if r := p.snap.Reason.String(); r != "" {
		return p.snap.Result.String() + " · " + r
	}
	return p.snap.Result.String()
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// place is where the parts of a moment are. With side 0, the caption is a line above the board
// and the players are below it.
type place struct {
	x, y, w, h int // the board
	side, wide int // the column of the caption and its width
	players    bool
}

const (
	gap     = 3
	sideMin = 26
	sideMax = 38
)

// placeFor finds the largest board that leaves room for the caption, beside it or above it.
func placeFor(w, h int, style board.Style) (place, bool) {
	room := h - 1 // the last row is for the keys
	for n := 8; n >= 1; n-- {
		for _, coords := range []bool{true, false} {
			bw, bh := board.MinSize(n, coords)
			if bw > w || bh > room {
				continue
			}
			if l := board.Fit(bw, bh, style, true); l.TooSmall || l.SqH != n {
				continue
			}
			// The frame of the board takes only room that nothing else needs.
			if fw, fh := board.FrameSize(n); fw+gap+1+sideMin <= w && fh <= room && board.Fit(fw, fh, style, true).Frame {
				bw, bh = fw, fh
			}
			if side := min(w-bw-gap-1, sideMax); side >= sideMin {
				x := (w - bw - gap - side) / 2
				return place{x: x, y: (room - bh + 1) / 2, w: bw, h: bh, side: x + bw + gap, wide: side}, true
			}
			if bh+1 <= room {
				players := bh+2 <= room
				y := 1
				if players {
					y += (room - bh - 2) / 2
				}
				return place{x: (w - bw) / 2, y: y, w: bw, h: bh, players: players}, true
			}
		}
	}
	return place{}, false
}

func (p *picture) momentRows(s shot, at time.Duration, w, h int) []string {
	rows := make([]string, h)
	pl, ok := placeFor(w, h, p.style)
	if !ok {
		return tooSmall(w, h)
	}
	squares := board.Render(p.scene(s, at), pl.w, pl.h)
	left := strings.Repeat(" ", pl.x)
	if pl.side == 0 {
		right := strings.Repeat(" ", w-pl.x-pl.w)
		for i, r := range squares {
			rows[pl.y+i] = left + r + right
		}
		m := p.moments[s.moment]
		rows[pl.y-1] = " " + ui.StyleDim.Render(fmt.Sprintf("%d/%d ", s.moment+1, len(p.moments))) +
			ui.StyleBold.Render(m.Number+" "+m.SAN) + "  " + ui.StyleAccent.Render(m.Note)
		if pl.players {
			rows[pl.y+pl.h] = " " + p.player(chess.White, m.By) + ui.StyleDim.Render("  vs  ") + p.player(chess.Black, m.By)
		}
	} else {
		side := p.side(s, pl.wide)
		top := max((pl.h-len(side))/2, 0)
		for i, r := range squares {
			text := ""
			if j := i - top; j >= 0 && j < len(side) {
				text = side[j]
			}
			rows[pl.y+i] = left + r + strings.Repeat(" ", gap) + fit(text, w-pl.side)
		}
	}
	for y := range rows {
		if y < pl.y || y >= pl.y+pl.h {
			rows[y] = fit(rows[y], w)
		}
	}
	return rows
}

// side is the caption beside the board. It has the same height during the moment, so that no
// line of it jumps.
func (p *picture) side(s shot, w int) []string {
	m := p.moments[s.moment]
	var out []string
	if n := len(p.moments); 2*n+8 <= w {
		dots := strings.Repeat("● ", s.moment+1)
		out = append(out, ui.StyleAccent.Render(dots)+ui.StyleDim.Render(strings.Repeat("○ ", n-s.moment-1)+
			fmt.Sprintf(" %d of %d", s.moment+1, n)))
	} else {
		out = append(out, ui.StyleDim.Render(fmt.Sprintf("%d of %d", s.moment+1, n)))
	}
	out = append(out, "", ui.StyleBadge.Render(" "+m.Number+" "+m.SAN+" "), "")
	for _, l := range ui.WrapWords(m.Note, w) {
		out = append(out, ui.StyleAccentBold.Render(l))
	}
	out = append(out, "", p.player(chess.White, m.By), p.player(chess.Black, m.By), "")

	// The moves of the moment, as they come on the board.
	for ply := m.Ply - m.Lead; ply <= m.Ply+1; ply++ {
		line := ""
		if ply < s.ply {
			text := number(p.game.PositionAt(ply)) + " " + p.sans[ply]
			if line = ui.StyleDim.Render("  " + text); ply == s.ply-1 {
				line = ui.StyleBold.Render("› " + text)
			}
		}
		out = append(out, line)
	}
	return out
}

// player is a name with its side. The one who makes the move has a mark.
func (p *picture) player(c, by chess.Color) string {
	point := "  "
	if c == by {
		point = ui.StyleAccent.Render("▸ ")
	}
	return point + ui.StyleBold.Render(p.name(c)) + ui.StyleDim.Render(" "+c.String())
}

func tooSmall(w, h int) []string {
	text := fmt.Sprintf("too small, need %d×%d", MinWidth, MinHeight)
	if w < ansi.StringWidth(text) {
		text = fmt.Sprintf("need %d×%d", MinWidth, MinHeight)
	}
	return card([]string{ui.StyleYellow.Render(text)}, w, h)
}

// fit is s in exactly w cells.
func fit(s string, w int) string {
	n := ansi.StringWidth(s)
	if n > w {
		s = ansi.Truncate(s, max(w, 0), "…")
		n = ansi.StringWidth(s)
	}
	return s + strings.Repeat(" ", max(w-n, 0))
}
