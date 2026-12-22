package board

import (
	"math"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/kit/fx"
)

// Anim is one running animation: a MoveAnim, CaptureAnim, PromoteAnim or OverAnim. All of them
// are values that say what happens and when it starts on the clock of the scene.
type Anim interface {
	// End is when the animation is over and its result is the plain board.
	End() time.Duration
	anim()
}

// MoveAnim carries a piece from one square to another. Until it ends, the piece is not drawn on
// To, although Scene.Squares already has it there.
type MoveAnim struct {
	Piece      chess.Piece
	From, To   chess.Square
	Start, Dur time.Duration
}

// CaptureAnim breaks a piece into its own pixels at Start. Until Start the piece is still drawn
// on At, although Scene.Squares no longer has it.
type CaptureAnim struct {
	Piece chess.Piece
	At    chess.Square
	// From is where the blow comes from, so the pieces fly on in its direction.
	// chess.NoSquare scatters them evenly.
	From       chess.Square
	Start, Dur time.Duration
}

// PromoteAnim turns the pawn on At into To in a flash.
type PromoteAnim struct {
	From, To   chess.Piece
	At         chess.Square
	Start, Dur time.Duration
}

// OverAnim is the end of a game that somebody won: the king on Scene.Mate falls over, if there
// is one, and confetti rises from the king of the winner.
type OverAnim struct {
	// King is where the confetti comes from, the middle of the board for chess.NoSquare.
	King  chess.Square
	Start time.Duration
}

// Tempo scales the time of an animation: 1 is the full time and 0.5 is half of it. A fast game
// has a small tempo. The zero value is the full time.
type Tempo float64

// of is d at this tempo.
func (t Tempo) of(d time.Duration) time.Duration {
	if t <= 0 || t >= 1 {
		return d
	}
	return time.Duration(float64(d) * float64(t))
}

// The times at the full tempo. No player waits for an animation, and thus all of them are short.
// The end of a game is longer: nobody has a clock then.
const (
	moveTime     = 90 * time.Millisecond
	moveStep     = 10 * time.Millisecond // more for each square of the way
	captureTime  = 320 * time.Millisecond
	promoteTime  = 200 * time.Millisecond
	toppleTime   = 450 * time.Millisecond
	confettiTime = 1800 * time.Millisecond
	// shardSpan is the flight of the shards of a capture on their own clock. A shorter capture
	// shows the same flight faster.
	shardSpan = 500 * time.Millisecond
	// flashPart is the part of a capture in which its square flashes.
	flashPart = 0.3
	// impact is where in the glide of a piece the captured one breaks: just before the piece
	// stands on the square, when the two already overlap.
	impact = 0.8
)

// End implements Anim.
func (a MoveAnim) End() time.Duration { return a.Start + a.Dur }

// End implements Anim.
func (a CaptureAnim) End() time.Duration { return a.Start + a.Dur }

// End implements Anim.
func (a PromoteAnim) End() time.Duration { return a.Start + a.Dur }

// End implements Anim.
func (a OverAnim) End() time.Duration { return a.Start + confettiTime }

func (MoveAnim) anim()    {}
func (CaptureAnim) anim() {}
func (PromoteAnim) anim() {}
func (OverAnim) anim()    {}

// Active reports whether an animation has not ended by now, also one that has yet to start.
func Active(anims []Anim, now time.Duration) bool {
	for _, a := range anims {
		if now < a.End() {
			return true
		}
	}
	return false
}

// Prune is the animations that have not ended by now, in a new slice when any has.
func Prune(anims []Anim, now time.Duration) []Anim {
	if len(anims) == 0 {
		return nil
	}
	var out []Anim
	for _, a := range anims {
		if now < a.End() {
			out = append(out, a)
		}
	}
	return out
}

// Then is the animations to run when a new move comes while old ones run: the new ones, and of
// the old ones only the particles already in the air. A piece still gliding from the move
// before is put down at once, since it may be the one that moves or is taken next.
func Then(old, next []Anim, now time.Duration) []Anim {
	var out []Anim
	for _, a := range old {
		if c, ok := a.(CaptureAnim); ok && now >= c.Start && now < c.End() {
			out = append(out, a)
		}
	}
	return append(out, next...)
}

// glideTime is longer for a longer way, but not in proportion: a rook across the board should
// not keep a bullet player waiting.
func glideTime(from, to chess.Square, tempo Tempo) time.Duration {
	return tempo.of(moveTime + moveStep*time.Duration(distance(from, to)))
}

// distance is in king's moves.
func distance(a, b chess.Square) int {
	return max(abs(a.File()-b.File()), abs(a.Rank()-b.Rank()))
}

func abs(n int) int { return max(n, -n) }

// Animate derives the animations of a move from the boards before and after it: the glide, the
// rook of a castling, the captured piece (an en passant pawn does not stand on m.To) and the
// promotion. It is nil when prev has no piece on m.From. The tempo scales each time.
func Animate(prev, next [64]chess.Piece, m chess.Move, now time.Duration, tempo Tempo) []Anim {
	if m.From >= chess.NoSquare || m.To >= chess.NoSquare || prev[m.From] == chess.NoPiece {
		return nil
	}
	p, dur := prev[m.From], glideTime(m.From, m.To, tempo)
	out := []Anim{MoveAnim{Piece: p, From: m.From, To: m.To, Start: now, Dur: dur}}
	if from, to, ok := castlingRook(p, m); ok && prev[from] == chess.NewPiece(p.Color(), chess.Rook) {
		// The rook sets off a little later, as a hand would do it.
		return append(out, MoveAnim{Piece: prev[from], From: from, To: to, Start: now + dur/4, Dur: dur})
	}
	taken := m.To
	if p.Type() == chess.Pawn && m.From.File() != m.To.File() && prev[m.To] == chess.NoPiece {
		taken = chess.Sq(m.To.File(), m.From.Rank())
	}
	if v := prev[taken]; v != chess.NoPiece && v.Color() != p.Color() {
		hit := now + time.Duration(impact*float64(dur))
		out = append(out, CaptureAnim{Piece: v, At: taken, From: m.From, Start: hit, Dur: tempo.of(captureTime)})
	}
	if q := next[m.To]; p.Type() == chess.Pawn && q != chess.NoPiece && q.Type() != chess.Pawn {
		out = append(out, PromoteAnim{From: p, To: q, At: m.To, Start: now + dur, Dur: tempo.of(promoteTime)})
	}
	return out
}

// AnimateBack is Animate for a move that is taken back: prev has the move on the board, next
// does not. The pieces glide home; a captured one is simply there again.
func AnimateBack(prev, next [64]chess.Piece, m chess.Move, now time.Duration, tempo Tempo) []Anim {
	if m.From >= chess.NoSquare || m.To >= chess.NoSquare || next[m.From] == chess.NoPiece {
		return nil
	}
	p, dur := next[m.From], glideTime(m.From, m.To, tempo)
	out := []Anim{MoveAnim{Piece: p, From: m.To, To: m.From, Start: now, Dur: dur}}
	if from, to, ok := castlingRook(p, m); ok && prev[to] == chess.NewPiece(p.Color(), chess.Rook) {
		out = append(out, MoveAnim{Piece: prev[to], From: to, To: from, Start: now, Dur: dur})
	}
	return out
}

// castlingRook is the way of the rook when m is a castling of the king p.
func castlingRook(p chess.Piece, m chess.Move) (from, to chess.Square, ok bool) {
	df := m.To.File() - m.From.File()
	if p.Type() != chess.King || m.From.Rank() != m.To.Rank() || abs(df) != 2 {
		return 0, 0, false
	}
	r := m.From.Rank()
	if df > 0 {
		return chess.Sq(7, r), chess.Sq(5, r), true
	}
	return chess.Sq(0, r), chess.Sq(3, r), true
}

// Celebrate is the OverAnim of a game that winner won, from the board at its end.
func Celebrate(squares [64]chess.Piece, winner chess.Color, start time.Duration) OverAnim {
	a := OverAnim{King: chess.NoSquare, Start: start}
	for sq, p := range squares {
		if p == chess.NewPiece(winner, chess.King) {
			a.King = chess.Square(sq)
		}
	}
	return a
}

// span is how far now is through dur from start, 0 to 1.
func span(now, start, dur time.Duration) float64 {
	if dur <= 0 {
		if now >= start {
			return 1
		}
		return 0
	}
	return fx.Clamp01(float64(now-start) / float64(dur))
}

func (a MoveAnim) flight(now time.Duration) flight {
	// The piece sets off at full speed and slows down only a little: the eye sees the move in
	// the first frame.
	u := 1 - span(now, a.Start, a.Dur)
	e := 1 - u*u
	lift := 0.1
	if a.Piece.Type() == chess.Knight {
		// It jumps, so it is seen to jump.
		lift = 0.5
	}
	x0, y0 := float64(a.From.File()), float64(a.From.Rank())
	x1, y1 := float64(a.To.File()), float64(a.To.Rank())
	return flight{piece: a.Piece, x: x0 + (x1-x0)*e, y: y0 + (y1-y0)*e, lift: lift * math.Sin(math.Pi*e)}
}

// topple is how far a king has fallen after d, 0 upright to 1 on its side: slowly at first,
// then it hits the board and rocks once.
func topple(d time.Duration) float64 {
	t := span(d, 0, toppleTime)
	const hit = 0.7
	if t < hit {
		return (t / hit) * (t / hit)
	}
	u := (t - hit) / (1 - hit)
	return 1 - 0.12*math.Sin(math.Pi*u)*(1-u)
}

// mote is a particle at one instant, in squares from the middle of where it began, y down.
type mote struct {
	x, y  float64
	alpha float64
}

// shard is where a pixel of a broken piece is after t (0 to 1). ox, oy is where it sat in the
// piece, -0.5 to 0.5; dx, dy the direction of the blow, y down.
func shard(seed uint64, ox, oy, dx, dy, t float64) mote {
	r1, r2, r3 := fx.HashFrac(seed, 1), fx.HashFrac(seed, 2), fx.HashFrac(seed, 3)
	sec := t * shardSpan.Seconds()
	// Out from the middle, along with the blow, up a little, then gravity.
	speed := 1.2 + 2.6*r1
	vx := ox*2*speed + (r2-0.5)*1.4 + dx*(0.6+1.2*r3)
	vy := oy*2*speed + (r3-0.5)*1.4 + dy*(0.6+1.2*r1) - 1.3
	return mote{
		x:     ox + vx*sec,
		y:     oy + vy*sec + 0.5*7*sec*sec,
		alpha: fx.Clamp01((1 - t) * (1.3 - 0.5*r2) * 1.3),
	}
}

// blow is the direction of a capture, y down as on a board that is not flipped.
func (a CaptureAnim) blow() (dx, dy float64) {
	if a.From >= chess.NoSquare || a.From == a.At {
		return 0, 0
	}
	dx, dy = float64(a.At.File()-a.From.File()), float64(a.From.Rank()-a.At.Rank())
	l := math.Hypot(dx, dy)
	return dx / l, dy / l
}

// place is where the confetti begins, in files and ranks, and its headroom.
func (a OverAnim) place(flip bool) (file, rank, headroom float64) {
	file, rank = 3.5, 3.5
	if a.King < chess.NoSquare {
		file, rank = float64(a.King.File()), float64(a.King.Rank())
	}
	if flip {
		return file, rank, rank
	}
	return file, rank, 7 - rank
}

const confettiCount = 90

// confetto is particle i of the celebration after d. headroom is how many squares there are
// above the king: at the top of the board the burst goes sideways and rains down, so that it
// stays in the picture.
func confetto(i int, d time.Duration, headroom float64) mote {
	s := uint64(i) + 7001
	r1, r2, r3 := fx.HashFrac(s, 1), fx.HashFrac(s, 2), fx.HashFrac(s, 3)
	delay := time.Duration(r3 * float64(500*time.Millisecond))
	life := confettiTime - delay
	if d < delay || d >= confettiTime {
		return mote{}
	}
	t := float64(d-delay) / float64(life)
	sec := (d - delay).Seconds()
	angle := (r1 - 0.5) * 2.2
	speed := 4.5 + 5.5*r2
	// Paper: the air stops it quickly, then it drifts down.
	drag := (1 - math.Exp(-2.4*sec)) / 2.4
	rise := min(1, (headroom+0.3)/3.5)
	m := mote{
		x: math.Sin(angle)*speed*drag*(1.8-0.8*rise) + 0.12*math.Sin(sec*7+r2*6),
		y: -math.Cos(angle)*speed*drag*rise + (1-rise)*7*(fx.HashFrac(s, 4)-0.12)*drag + 0.75*sec*sec,
	}
	m.alpha = fx.Clamp01((1 - t) * 3)
	// It turns, and seen on its edge it is dim.
	m.alpha *= 0.65 + 0.35*math.Sin(sec*(8+5*r1)+r3*6)
	return m
}
