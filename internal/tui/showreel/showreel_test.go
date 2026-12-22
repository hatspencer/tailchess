package showreel

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/config"
	"tailchess/internal/highlights"
	"tailchess/internal/kit/shell"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
)

const opera = "e4 e5 Nf3 d6 d4 Bg4 dxe5 Bxf3 Qxf3 dxe5 Bc4 Nf6 Qb3 Qe7 Nc3 c6 Bg5 b5 Nxb5 cxb5 " +
	"Bxb5+ Nbd7 O-O-O Rd8 Rxd7 Rxd7 Rd1 Qe6 Bxd7+ Nxd7 Qb8+ Nxb8 Rd8#"

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "tchess-showreel-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)
	_ = os.Setenv("XDG_CONFIG_HOME", home)
	ui.InitColorNoQuery(true)
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

func snapshot(t testing.TB, sans string) *match.Snapshot {
	t.Helper()
	g := chess.NewGame()
	s := &match.Snapshot{StartedAt: time.Date(2026, 1, 2, 12, 0, 0, 0, time.Local)}
	for _, san := range strings.Fields(sans) {
		if err := g.PushSAN(san); err != nil {
			t.Fatal(err)
		}
		m, _ := g.LastMove()
		s.Moves = append(s.Moves, m.UCI())
	}
	s.Seats[0].Name, s.Seats[1].Name = "Ada", "Grace"
	return s
}

// moments of the opera game: a move with an answer, a move whose answer is the next moment, and
// the mate.
func moments(t testing.TB, snap *match.Snapshot) []highlights.Moment {
	t.Helper()
	out, err := Decode(snap, "18:2:Knight sacrifice;24:0:Rook sacrifice;25:0:Recapture;32:1:Checkmate")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// rig is a reel with a clock that the test moves.
type rig struct {
	*Model
	now time.Time
	cmd tea.Cmd
}

func newRig(t testing.TB, o Options) *rig {
	t.Helper()
	r := &rig{now: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)}
	if o.Snap == nil && o.Load == nil {
		o.Snap = snapshot(t, opera)
		o.Moments = moments(t, o.Snap)
	}
	if o.Cfg == nil {
		o.Cfg = config.Load("", nil)
	}
	r.Model = newModel(o, func() time.Time { return r.now })
	r.cmd = r.Init()
	return r
}

func (r *rig) send(msg tea.Msg) { _, r.cmd = r.Update(msg) }

func (r *rig) press(keys ...string) {
	for _, k := range keys {
		r.send(shell.KeyPress(k))
	}
}

func (r *rig) wait(d time.Duration) {
	r.now = r.now.Add(d)
	r.send(tickMsg{r.gen})
}

func (r *rig) text() string { return ansi.Strip(r.Frame()) }

func TestTimeline(t *testing.T) {
	snap := snapshot(t, opera)
	g, err := snap.Game()
	if err != nil {
		t.Fatal(err)
	}
	line := plan(g, moments(t, snap), Normal)
	var at time.Duration
	for i, s := range line.shots {
		if s.at != at || s.dur <= 0 {
			t.Fatalf("shot %d starts at %v and takes %v, want a start at %v", i, s.at, s.dur, at)
		}
		at = s.end()
	}
	if at != line.total {
		t.Errorf("the shots end at %v, and the reel at %v", at, line.total)
	}
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	for _, c := range []struct {
		at     time.Duration
		kind   kind
		moment int
		ply    int
	}{
		{-1, opening, -1, 0},
		{0, opening, -1, 0},
		{ms(2599), opening, -1, 0},
		// The first moment is ply 18 with two moves before it.
		{ms(2600), rest, 0, 16},
		{ms(4000), lead, 0, 17},
		{ms(4700), lead, 0, 18},
		{ms(5400), aim, 0, 18},
		{ms(6100), star, 0, 19},
		{ms(7600), reply, 0, 20},
		// The answer to the second one is the third one, and does not play twice.
		{ms(9500), rest, 1, 24},
		{ms(10900), aim, 1, 24},
		{ms(11600), star, 1, 25},
		{ms(14000), rest, 2, 25},
		{line.total - ms(3001), star, 3, 33},
		{line.total - ms(3000), closing, -1, 33},
		{line.total + time.Hour, closing, -1, 33},
	} {
		if s := line.shotAt(c.at); s.kind != c.kind || s.moment != c.moment || s.ply != c.ply {
			t.Errorf("at %v: kind %d, moment %d, ply %d; want %d, %d, %d", c.at, s.kind, s.moment, s.ply, c.kind, c.moment, c.ply)
		}
	}
}

func TestLength(t *testing.T) {
	snap := snapshot(t, opera)
	five, err := Decode(snap, "18:2:a;20:1:b;24:3:c;30:2:d;32:1:e")
	if err != nil {
		t.Fatal(err)
	}
	normal, err := Length(snap, five, Normal)
	if err != nil || normal < 30*time.Second || normal > 45*time.Second {
		t.Errorf("five moments take %v (%v), want 30 to 45 s", normal, err)
	}
	zero, _ := Length(snap, five, "")
	slow, _ := Length(snap, five, Slow)
	fast, _ := Length(snap, five, Fast)
	if zero != normal || slow <= normal || fast >= normal {
		t.Errorf("slow %v, normal %v, zero %v, fast %v", slow, normal, zero, fast)
	}
	slices.Reverse(five)
	if other, err := Length(snap, five, Normal); err != nil || other != normal {
		t.Errorf("another sequence of the moments gives %v (%v), want %v", other, err, normal)
	}
	for name, bad := range map[string][]highlights.Moment{
		"no moments":     nil,
		"after the game": {{Ply: 33}},
		"a long lead":    {{Ply: 10, Lead: 4}},
		"two times":      {{Ply: 10}, {Ply: 10}},
		"before move 1":  {{Ply: 1, Lead: 2}},
	} {
		if _, err := Length(snap, bad, Normal); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := Length(nil, five, Normal); err == nil {
		t.Error("no game: no error")
	}
}

func TestEncode(t *testing.T) {
	snap := snapshot(t, opera)
	in := []highlights.Moment{
		{Ply: 32, Lead: 1, Note: "Checkmate: the end"}, {Ply: 18, Lead: 2, Note: "A knight; a pawn"}}
	text := Encode(in)
	if text != "18:2:A knight, a pawn;32:1:Checkmate: the end" {
		t.Errorf("encoded: %s", text)
	}
	got, err := Decode(snap, text)
	if err != nil {
		t.Fatal(err)
	}
	if m := got[0]; m.Ply != 18 || m.Lead != 2 || m.Number != "10." || m.SAN != "Nxb5" || m.By != chess.White {
		t.Errorf("decoded: %+v", m)
	}
	if again := Encode(got); again != text {
		t.Errorf("a second time: %s", again)
	}
	for _, bad := range []string{"", "x", "1:2", "a:0:n", "40:0:n", "-1:0:n", "9:9:n", "12:0:n;10:0:n", "9:0:n;9:0:n",
		strings.Repeat("9:0:n;", 60)} {
		if _, err := Decode(snap, bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
	hostile, err := Decode(snap, "18:0:a\x1b[2Jb\nc")
	if err != nil || strings.ContainsAny(hostile[0].Note, "\x1b\n") {
		t.Errorf("a control character stays: %q (%v)", hostile[0].Note, err)
	}
}

func TestTheReelEndsByItself(t *testing.T) {
	r := newRig(t, Options{Animations: true})
	total := r.pic.total
	r.wait(total - time.Millisecond)
	last := r.Frame()
	r.wait(Linger)
	if r.done || r.Frame() != last {
		t.Error("the last picture does not stay")
	}
	r.wait(time.Millisecond)
	if !r.done || r.cmd == nil || r.cmd() != tea.Quit() {
		t.Error("the reel does not end")
	}
	if out := r.Outcome(); out.Quit || out.Err != nil {
		t.Errorf("outcome %+v", out)
	}

	r = newRig(t, Options{Animations: true, Loop: true})
	r.wait(total + Linger)
	if r.done || r.at() != 0 {
		t.Errorf("a loop is at %v, done %v", r.at(), r.done)
	}
}

func TestPauseAndJump(t *testing.T) {
	r := newRig(t, Options{Hints: true})
	r.wait(3 * time.Second)
	r.press("space")
	if r.cmd != nil || !strings.Contains(r.text(), "paused") {
		t.Error("a pause still ticks, or does not show")
	}
	before := r.Frame()
	r.now = r.now.Add(time.Hour)
	r.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	if r.done || r.at() != 3*time.Second || r.Frame() != before {
		t.Errorf("the reel moved during the pause, to %v", r.at())
	}
	r.press("right")
	if r.at() != r.pic.chapters[2] || !strings.Contains(r.text(), "Rxd7") {
		t.Errorf("right goes to %v, want %v", r.at(), r.pic.chapters[2])
	}
	r.press("space")
	if r.cmd == nil {
		t.Error("no tick after the pause")
	}
	r.wait(time.Second)
	if r.at() != r.pic.chapters[2]+time.Second {
		t.Errorf("after the pause the reel is at %v", r.at())
	}
	r.press("left", "left", "left", "left")
	if r.at() != 0 {
		t.Errorf("left stops at %v", r.at())
	}
	for range 10 {
		r.press("right")
	}
	if r.at() != r.pic.chapters[5] || r.done {
		t.Errorf("right stops at %v", r.at())
	}
}

func TestLeave(t *testing.T) {
	for key, quit := range map[string]bool{"q": false, "esc": false, "ctrl+c": true} {
		r := newRig(t, Options{})
		r.press(key)
		if !r.done || r.Outcome().Quit != quit {
			t.Errorf("%s: done %v, outcome %+v", key, r.done, r.Outcome())
		}
	}
}

// Ticks come only while something changes, and an old one starts no second chain.
func TestTicks(t *testing.T) {
	r := newRig(t, Options{Animations: true, FPS: 25})
	const frame = time.Second / 25
	if d := r.pic.changes(0, frame); d != openTime {
		t.Errorf("the opening card changes after %v", d)
	}
	if d := r.pic.changes(r.pic.chapters[1]+time.Millisecond, frame); d != frame {
		t.Errorf("a wipe changes after %v", d)
	}
	for _, s := range r.pic.shots {
		if s.kind == star {
			if d := r.pic.changes(s.at+50*time.Millisecond, frame); d != frame {
				t.Errorf("a moving piece changes after %v", d)
			}
		}
	}
	r.pic.still = true
	for _, s := range r.pic.shots {
		if d := r.pic.changes(s.at, frame); d != s.dur {
			t.Errorf("without animations, a shot of %v changes after %v", s.dur, d)
		}
	}
	gen := r.gen
	if r.send(tickMsg{gen - 1}); r.cmd != nil || r.gen != gen {
		t.Error("an old tick starts a chain")
	}
}

func TestStillPicturesHaveTheSameInformation(t *testing.T) {
	r := newRig(t, Options{})
	for _, s := range r.pic.shots {
		if a, b := r.pic.rows(s.at, 104, 36), r.pic.rows(s.end()-1, 104, 36); !slices.Equal(a, b) {
			t.Errorf("a still shot at %v changes", s.at)
		}
	}
	mate := ansi.Strip(strings.Join(r.pic.rows(r.pic.total-closeTime-1, 104, 36), "\n"))
	for _, want := range []string{"17. Rd8#", "Checkmate", "4 of 4", "Ada", "Grace"} {
		if !strings.Contains(mate, want) {
			t.Errorf("no %q in\n%s", want, mate)
		}
	}
}

func TestLoading(t *testing.T) {
	snap := snapshot(t, opera)
	found := moments(t, snap)
	load := func(context.Context) (*match.Snapshot, []highlights.Moment, error) { return snap, found, nil }
	r := newRig(t, Options{Load: load, Animations: true})
	if !strings.Contains(r.text(), "finding the best moves") {
		t.Errorf("no word about the search:\n%s", r.text())
	}
	r.press("right", "space") // nothing to move yet
	r.now = r.now.Add(2 * time.Second)
	r.send(loadedMsg{snap, found, nil})
	if r.at() != openTime/2 || !strings.Contains(r.text(), "The 4 best moves") {
		t.Errorf("after the search the reel is at %v:\n%s", r.at(), r.text())
	}

	r = newRig(t, Options{Load: load})
	r.press("esc")
	if !r.done || r.ctx.Err() == nil {
		t.Error("esc does not end the search")
	}
	oops := errors.New("oops")
	r = newRig(t, Options{Load: load})
	r.send(loadedMsg{err: oops})
	if !r.done || !errors.Is(r.Outcome().Err, oops) {
		t.Errorf("an error gives %+v", r.Outcome())
	}
	r = newRig(t, Options{Load: load})
	r.send(loadedMsg{snap: snap})
	if !r.done || r.Outcome().Err == nil {
		t.Error("a game without moments plays")
	}
}

// Each frame is exactly the terminal, and each row stands alone, so that the renderer draws
// only the rows that change.
func TestFrames(t *testing.T) {
	sizes := [][2]int{{1, 1}, {12, 5}, {19, 10}, {MinWidth, MinHeight}, {26, 12}, {40, 12}, {60, 20}, {80, 24}, {100, 30},
		{100, 34}, {104, 36}, {60, 60}, {200, 12}, {250, 80}}
	for _, depth := range []string{"truecolor", "256", "16", "none"} {
		t.Run(depth, func(t *testing.T) {
			t.Cleanup(func() { ui.InitColorNoQuery(true) })
			t.Setenv("NO_COLOR", "")
			t.Setenv(ui.EnvForceColor, map[bool]string{true: "0", false: "1"}[depth == "none"])
			t.Setenv(ui.EnvColorProfile, depth)
			t.Setenv(ui.EnvDarkBackground, "1")
			ui.InitColorNoQuery(depth == "none")
			for _, hints := range []bool{false, true} {
				r := newRig(t, Options{Animations: true, Hints: hints})
				r.pic.snap.Seats[1].Name = strings.Repeat("Grace 将", 8)
				r.pic.moments[0].Note = strings.Repeat("a long note ", 12)
				times := []time.Duration{0, r.pic.total}
				for _, s := range r.pic.shots {
					times = append(times, s.at+100*time.Millisecond, s.at+s.dur/2)
				}
				for _, s := range sizes {
					r.w, r.h = s[0], s[1]
					for _, at := range times {
						r.seek(at)
						checkFrame(t, fmt.Sprintf("%dx%d at %v", s[0], s[1], at), r.Frame(), s[0], s[1])
					}
				}
			}
			r := newRig(t, Options{Load: func(context.Context) (*match.Snapshot, []highlights.Moment, error) { return nil, nil, nil }})
			for _, s := range sizes {
				r.w, r.h = s[0], s[1]
				checkFrame(t, fmt.Sprintf("search, %dx%d", s[0], s[1]), r.Frame(), s[0], s[1])
			}
		})
	}
}

func checkFrame(t *testing.T, what, frame string, w, h int) {
	t.Helper()
	rows := strings.Split(frame, "\n")
	if len(rows) != h {
		t.Fatalf("%s: %d rows", what, len(rows))
	}
	for y, row := range rows {
		if n := ansi.StringWidth(row); n != w {
			t.Fatalf("%s: row %d has %d cells: %q", what, y, n, row)
		}
		for _, m := range []uv.WidthMethod{ansi.WcWidth, ansi.GraphemeWidth} {
			if !uv.IndependentLine(m, row, false) {
				t.Fatalf("%s: row %d does not stand alone: %q", what, y, row)
			}
		}
	}
}

// The smallest terminal still has the caption, and one smaller says what it needs.
func TestSmallTerminals(t *testing.T) {
	r := newRig(t, Options{})
	for _, style := range config.PieceStyles {
		for w := MinWidth; w <= 130; w++ {
			for h := MinHeight; h <= 50; h++ {
				if _, ok := placeFor(w, h, board.Style(style)); !ok {
					t.Fatalf("no board in %dx%d with the pieces %s", w, h, style)
				}
			}
		}
	}
	r.seek(r.pic.chapters[1])
	r.w, r.h = 40, MinHeight
	if !strings.Contains(r.text(), "10. Nxb5") {
		t.Errorf("no caption in\n%s", r.text())
	}
	r.w = MinWidth - 1
	if !strings.Contains(r.text(), "need 20×10") {
		t.Errorf("no word about the size in\n%s", r.text())
	}
}
