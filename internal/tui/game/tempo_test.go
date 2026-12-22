package game

import (
	"testing"
	"time"

	"tailchess/internal/board"
	"tailchess/internal/match"
)

func TestTempoFollowsTheTimeControl(t *testing.T) {
	want := map[string]board.Tempo{
		match.ModeBullet: 0.45, match.ModeBlitz: 0.6, match.ModeRapid: 0.8, match.ModeClassical: 1, match.ModeUntimed: 1,
	}
	for mode, tempo := range want {
		if got := paceTempo(match.Resolve(mode, "")); got != tempo {
			t.Errorf("%s: tempo %v, want %v", mode, got, tempo)
		}
		for _, clock := range match.Presets(mode) {
			if got := paceTempo(match.Resolve(mode, clock)); got != tempo {
				t.Errorf("%s %s: tempo %v, want %v", mode, clock, got, tempo)
			}
			// A custom time has the tempo of its pace, whatever its name.
			if got := paceTempo(match.Resolve(match.ModeCustom, clock)); got != tempo {
				t.Errorf("custom %s: tempo %v, want %v", clock, got, tempo)
			}
		}
	}
}

// watcher is a spectator of a game from the start with the given time and moves.
func watcher(mode, clock string, left time.Duration, moves ...string) (*Model, *match.Snapshot, *time.Time) {
	s := demoSnapshot(moves)
	s.TC = match.Resolve(mode, clock)
	s.Seats[0].ClockMs, s.Seats[1].ClockMs = left.Milliseconds(), left.Milliseconds()
	s.ClockRunning = false
	now := demoNow
	m := newModel(Options{Animations: true}, func() time.Time { return now })
	m.apply(match.Update{Snap: s, You: match.You{Name: "Kim", Role: match.RoleSpectator}})
	return m, s, &now
}

func with(s *match.Snapshot, moves ...string) match.Update {
	next := *s
	next.Moves = append(append([]string{}, s.Moves...), moves...)
	next.Turn = "white"
	if len(next.Moves)%2 == 1 {
		next.Turn = "black"
	}
	return match.Update{Snap: &next, You: match.You{Name: "Kim", Role: match.RoleSpectator}}
}

// glides are the gliding pieces of the screen.
func glides(m *Model) (out []board.MoveAnim) {
	for _, a := range m.anims {
		if a, ok := a.(board.MoveAnim); ok {
			out = append(out, a)
		}
	}
	return out
}

func TestTempoFollowsTheClock(t *testing.T) {
	for _, c := range []struct {
		mode string
		left time.Duration
		want board.Tempo
	}{
		{match.ModeClassical, 20 * time.Minute, 1},
		{match.ModeClassical, 59 * time.Second, 0.6},
		{match.ModeClassical, 29 * time.Second, 0.45},
		{match.ModeClassical, 9 * time.Second, 0.25},
		{match.ModeBullet, 59 * time.Second, 0.45},
		{match.ModeBullet, 9 * time.Second, 0.25},
		{match.ModeUntimed, 0, 1},
	} {
		m, _, _ := watcher(c.mode, "", c.left)
		if got := m.tempo(); got != c.want {
			t.Errorf("%s with %v left: tempo %v, want %v", c.mode, c.left, got, c.want)
		}
	}
	// A player has the tempo of the clock of that player.
	m, s, _ := watcher(match.ModeClassical, "", time.Hour)
	s.Seats[1].ClockMs = 5000
	m.apply(match.Update{Snap: s, You: match.You{ID: 1, Name: "Ada", Role: match.RolePlayer, Color: "white"}})
	if _, ok := m.side(); !ok {
		t.Fatal("the model does not play")
	}
	if got := m.tempo(); got != 1 {
		t.Errorf("the low clock of the opponent gives tempo %v", got)
	}
}

// How long a move of one square takes on the screen, by the time of the game.
func TestGlideTimes(t *testing.T) {
	for _, c := range []struct {
		mode  string
		left  time.Duration
		limit time.Duration // the glide is over before this
	}{
		{match.ModeClassical, time.Hour, 101 * time.Millisecond},
		{match.ModeRapid, 10 * time.Minute, 81 * time.Millisecond},
		{match.ModeBlitz, 3 * time.Minute, 61 * time.Millisecond},
		{match.ModeBullet, time.Minute, 46 * time.Millisecond},
		{match.ModeBlitz, 5 * time.Second, 26 * time.Millisecond},
	} {
		m, s, _ := watcher(c.mode, "", c.left)
		m.apply(with(s, "e2e3"))
		g := glides(m)
		if len(g) != 1 {
			t.Fatalf("%s: %d pieces glide", c.mode, len(g))
		}
		if g[0].Dur >= c.limit || g[0].Dur < c.limit/2 {
			t.Errorf("%s with %v left: the glide takes %v, the limit is %v", c.mode, c.left, g[0].Dur, c.limit)
		}
		// The first frame is one frame into the glide.
		if at := m.elapsed() - g[0].Start; at != m.pace.interval() {
			t.Errorf("%s: the first frame is %v into the glide", c.mode, at)
		}
	}
}

func TestNewMoveReplacesRunningAnimation(t *testing.T) {
	m, s, now := watcher(match.ModeClassical, "", time.Hour)
	m.apply(with(s, "e2e4"))
	if g := glides(m); len(g) != 1 || g[0].To.String() != "e4" {
		t.Fatalf("after e4: %+v", g)
	}
	// The answer comes in the same instant: the first glide ends, the second runs alone.
	*now = now.Add(time.Millisecond)
	m.now = *now
	m.apply(with(s, "e2e4", "d7d5"))
	g := glides(m)
	if len(g) != 1 || g[0].To.String() != "d5" {
		t.Fatalf("after d5: %+v", g)
	}
	// A capture in the air stays, and the piece that made it stands.
	*now = now.Add(time.Millisecond)
	m.now = *now
	m.apply(with(s, "e2e4", "d7d5", "e4d5"))
	*now = now.Add(100 * time.Millisecond)
	m.now = *now
	m.apply(with(s, "e2e4", "d7d5", "e4d5", "d8d5"))
	if g := glides(m); len(g) != 1 || g[0].To.String() != "d5" || g[0].From.String() != "d8" {
		t.Fatalf("after Qxd5: %+v", g)
	}
	end := m.elapsed()
	for _, a := range m.anims {
		end = max(end, a.End())
	}
	if d := end - m.elapsed(); d > 500*time.Millisecond {
		t.Errorf("the board comes to rest only after %v", d)
	}
}

// A spectator who catches up gets many moves in one update. Only the last one glides.
func TestBurstOfMovesGlidesOnce(t *testing.T) {
	m, s, _ := watcher(match.ModeBlitz, "", 3*time.Minute)
	m.apply(with(s, "e2e4", "e7e5", "g1f3", "b8c6", "f1b5", "a7a6", "b5c6"))
	if g := glides(m); len(g) != 1 || g[0].From.String() != "b5" {
		t.Fatalf("the burst glides as %+v", g)
	}
	if got := m.game.Ply(); got != 7 {
		t.Fatalf("the game has %d moves", got)
	}
	end := time.Duration(0)
	for _, a := range m.anims {
		end = max(end, a.End()-m.elapsed())
	}
	if end > 300*time.Millisecond {
		t.Errorf("the burst takes %v", end)
	}
}

// A player answers while the move of the opponent still glides. The answer counts at once.
func TestMoveWhileTheOpponentGlides(t *testing.T) {
	tb := newTable(t, "", Options{Animations: true})
	tb.ada.typed("e4").keys("enter")
	tb.sync()
	if g := glides(tb.eva.m); len(g) != 1 || !tb.eva.m.scene().Moving() {
		t.Fatalf("the pawn of ada does not glide for eva: %+v", g)
	}
	tb.eva.shows("your move", "10:00")
	tb.eva.typed("e5").keys("enter")
	if g := glides(tb.eva.m); len(g) != 1 || g[0].To.String() != "e5" {
		t.Fatalf("after the answer: %+v", g)
	}
	tb.sync()
	tb.ada.moves("e2e4", "e7e5")
}
