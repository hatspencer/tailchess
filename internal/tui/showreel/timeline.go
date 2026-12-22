package showreel

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/highlights"
	"tailchess/internal/match"
	"tailchess/internal/plain"
)

// Speed is how fast a reel plays.
type Speed string

// The speeds. The zero value is Normal.
const (
	Slow   Speed = "slow"
	Normal Speed = "normal"
	Fast   Speed = "fast"
)

// Speeds are the names of the speeds.
func Speeds() []string { return []string{string(Slow), string(Normal), string(Fast)} }

func (s Speed) scale() float64 {
	switch s {
	case Slow:
		return 1.5
	case Fast:
		return 0.6
	}
	return 1
}

// The parts of a reel at the normal speed.
const (
	openTime  = 2600 * time.Millisecond // the card with the players
	restTime  = 1400 * time.Millisecond // the position before the lead, while the user reads the caption
	leadTime  = 700 * time.Millisecond  // one move before THE move
	aimTime   = 700 * time.Millisecond  // the piece and its square are marked
	starTime  = 1500 * time.Millisecond // THE move, with its animation
	replyTime = 1000 * time.Millisecond // the answer
	holdTime  = 900 * time.Millisecond  // the last position of a moment
	mateTime  = 3400 * time.Millisecond // a mate: the king falls and the confetti flies
	closeTime = 3000 * time.Millisecond // the card with the result
)

const (
	// mateLeast is how long the animation of a mate takes. A fast reel does not cut it.
	mateLeast = 2500 * time.Millisecond
	// wipeTime is the cut from one part to the next. It has the same length at each speed.
	wipeTime = 240 * time.Millisecond
	// Linger is how long the last picture stays after the end that Length gives. A recording
	// that starts a little before the reel thus does not end with an empty terminal.
	Linger = 500 * time.Millisecond
)

type kind int

const (
	opening kind = iota
	rest
	lead
	aim
	star
	reply
	closing
)

// shot is a part of the reel in which at most one move plays, at its start.
type shot struct {
	kind    kind
	at, dur time.Duration
	moment  int // the index of the moment, -1 for a card
	ply     int // the number of moves on the board
}

func (s shot) end() time.Duration { return s.at + s.dur }

// moves says that the last move on the board plays in the shot.
func (s shot) moves() bool { return s.kind == lead || s.kind == star || s.kind == reply }

// timeline is the reel in time. It has no clock: a caller asks for a time.
type timeline struct {
	shots    []shot
	chapters []time.Duration // the start of the opening card, of each moment and of the closing card
	total    time.Duration
}

// plan makes the timeline of moments in game order.
func plan(g *chess.Game, moments []highlights.Moment, speed Speed) timeline {
	var t timeline
	scale := speed.scale()
	add := func(k kind, dur time.Duration, moment, ply int) {
		t.shots = append(t.shots, shot{k, t.total, dur, moment, ply})
		t.total += dur
	}
	scaled := func(d time.Duration) time.Duration { return time.Duration(float64(d) * scale) }

	t.chapters = append(t.chapters, 0)
	add(opening, scaled(openTime), -1, 0)
	for i, m := range moments {
		t.chapters = append(t.chapters, t.total)
		from := m.Ply - m.Lead
		add(rest, scaled(restTime), i, from)
		for ply := from + 1; ply <= m.Ply; ply++ {
			add(lead, scaled(leadTime), i, ply)
		}
		add(aim, scaled(aimTime), i, m.Ply)
		// The answer that is the next moment itself has its own part.
		answered := m.Ply+1 < g.Ply() && (i+1 == len(moments) || moments[i+1].Ply != m.Ply+1)
		switch {
		case g.PositionAt(m.Ply + 1).IsCheckmate():
			add(star, max(scaled(mateTime), mateLeast), i, m.Ply+1)
		case answered:
			add(star, scaled(starTime), i, m.Ply+1)
			add(reply, scaled(replyTime+holdTime), i, m.Ply+2)
		default:
			add(star, scaled(starTime+holdTime), i, m.Ply+1)
		}
	}
	t.chapters = append(t.chapters, t.total)
	add(closing, scaled(closeTime), -1, g.Ply())
	return t
}

// shotAt is the shot at a time. Before the start it is the first one, after the end the last.
func (t timeline) shotAt(at time.Duration) shot {
	for _, s := range t.shots {
		if at < s.end() {
			return s
		}
	}
	return t.shots[len(t.shots)-1]
}

// chapter is the index in chapters of the part that plays at a time.
func (t timeline) chapter(at time.Duration) int {
	n := 0
	for i, start := range t.chapters {
		if at >= start {
			n = i
		}
	}
	return n
}

// Length is how long a reel of these moments plays. After it, the last picture stays for Linger.
func Length(snap *match.Snapshot, moments []highlights.Moment, speed Speed) (time.Duration, error) {
	g, moments, err := check(snap, moments)
	if err != nil {
		return 0, err
	}
	return plan(g, moments, speed).total, nil
}

// check gives the game and the moments in game order. It refuses a moment that is not in the
// game.
func check(snap *match.Snapshot, moments []highlights.Moment) (*chess.Game, []highlights.Moment, error) {
	if snap == nil || len(moments) == 0 {
		return nil, nil, errors.New("there are no moves to show")
	}
	g, err := snap.Game()
	if err != nil {
		return nil, nil, err
	}
	moments = highlights.InGameOrder(moments)
	last := -1
	for _, m := range moments {
		if m.Ply <= last || m.Ply >= g.Ply() || m.Lead < 0 || m.Lead > min(maxLead, m.Ply) {
			return nil, nil, fmt.Errorf("the game has no moment %d:%d", m.Ply, m.Lead)
		}
		last = m.Ply
	}
	return g, moments, nil
}

const (
	maxLead    = 3
	maxMoments = 50
)

// Encode writes the moments as one word for a command line: PLY:LEAD:NOTE, with a semicolon
// between two of them. Decode reads it. A recording thus plays the moments that its maker
// found, and does not search again.
func Encode(moments []highlights.Moment) string {
	var parts []string
	for _, m := range highlights.InGameOrder(moments) {
		parts = append(parts, fmt.Sprintf("%d:%d:%s", m.Ply, m.Lead, strings.ReplaceAll(m.Note, ";", ",")))
	}
	return strings.Join(parts, ";")
}

// Decode reads what Encode wrote for the same game. The rest of a moment comes from the game.
func Decode(snap *match.Snapshot, text string) ([]highlights.Moment, error) {
	g, err := snap.Game()
	if err != nil {
		return nil, err
	}
	parts := strings.Split(text, ";")
	if len(parts) > maxMoments {
		return nil, fmt.Errorf("a reel has at most %d moments", maxMoments)
	}
	sans := g.SANs()
	var out []highlights.Moment
	for _, part := range parts {
		f := strings.SplitN(part, ":", 3)
		if len(f) != 3 {
			return nil, fmt.Errorf("%q is not PLY:LEAD:NOTE", part)
		}
		ply, errPly := strconv.Atoi(f[0])
		before, errLead := strconv.Atoi(f[1])
		if errPly != nil || errLead != nil || ply < 0 || ply >= g.Ply() {
			return nil, fmt.Errorf("the game has no moment %q", part)
		}
		pos := g.PositionAt(ply)
		out = append(out, highlights.Moment{Ply: ply, Lead: before, Note: plain.Chat(f[2]), SAN: sans[ply], Number: number(pos), By: pos.Turn})
	}
	if !slices.IsSortedFunc(out, func(a, b highlights.Moment) int { return a.Ply - b.Ply }) {
		return nil, errors.New("the moments are not in the order of the game")
	}
	_, out, err = check(snap, out)
	return out, err
}

// number is the number of the next move in a position: "12." for White, "12..." for Black.
func number(p chess.Position) string {
	if p.Turn == chess.Black {
		return fmt.Sprintf("%d...", p.Fullmove)
	}
	return fmt.Sprintf("%d.", p.Fullmove)
}
