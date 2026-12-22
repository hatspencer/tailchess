package game

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/chess"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
)

var depths = []string{"truecolor", "256", "16", "none"}

// depth puts the process on a terminal of a colour depth. The depths are the names in depths.
func depth(t testing.TB, name string) {
	t.Helper()
	// First, so it runs when the variables are back: a forced colour wins over the flag.
	t.Cleanup(func() { ui.InitColorNoQuery(true) })
	t.Setenv("NO_COLOR", "")
	t.Setenv(ui.EnvForceColor, map[bool]string{true: "0", false: "1"}[name == "none"])
	t.Setenv(ui.EnvColorProfile, name)
	t.Setenv(ui.EnvDarkBackground, "1")
	ui.InitColorNoQuery(name == "none")
	if ui.ColorEnabled() == (name == "none") {
		t.Fatalf("colour depth %s did not take", name)
	}
}

// Bubble Tea v2.4.1 draws only the changed rows of a frame, when each row stands alone. One
// bad row makes each frame a whole draw, and nothing on the screen shows that.
func TestRowsStandAlone(t *testing.T) {
	isolate(t)
	check := func(what, frame string) {
		t.Helper()
		rows := strings.Split(frame, "\n")
		for y, r := range rows {
			for _, m := range []uv.WidthMethod{ansi.WcWidth, ansi.GraphemeWidth} {
				// No row is the last one here: a dialog or a resize can put it anywhere.
				if !uv.IndependentLine(m, r, false) {
					t.Fatalf("%s: row %d does not stand alone: %q", what, y, r)
				}
			}
		}
	}
	for _, d := range depths {
		t.Run(d, func(t *testing.T) {
			depth(t, d)
			for _, s := range [][2]int{{20, 9}, {40, 12}, {80, 24}, {130, 65}, {300, 90}} {
				for _, v := range Views {
					for _, at := range []time.Duration{0, 330 * time.Millisecond, 1700 * time.Millisecond} {
						o := Options{Animations: true, At: at}
						check(fmt.Sprintf("%s %v at %v", v, s, at), Frame(o, s[0], s[1], v))
						m := demo(o, s[0], s[1], v)
						check(fmt.Sprintf("%s %v live at %v", v, s, at), m.View().Content)
					}
				}
			}
		})
	}
}

// film is consecutive frames of one situation, at the ticks that the screen asks for.
type film struct {
	name string
	view string
	from time.Duration // after the last move
	for_ time.Duration
	set  func(*Model)
}

var films = []film{
	// Nothing moves: the cursor breathes and a clock runs.
	{"idle", "game", 5 * time.Second, 3 * time.Second, func(m *Model) { m.cursor = chess.Sq(4, 3) }},
	// The last seconds of a clock, with tenths.
	{"urgent", "low", 2 * time.Second, 3 * time.Second, nil},
	// The rook goes from f1 to f2 and takes, so this is a move with the capture.
	{"capture", "game", 0, 1200 * time.Millisecond, nil},
	// A pawn goes from b7 to b5 and takes nothing.
	{"move", "move", 0, 300 * time.Millisecond, nil},
	// The king falls and the confetti flies.
	{"over", "over", 0, 3 * time.Second, nil},
	{"party", "winner", 0, 3 * time.Second, nil},
}

// roll gives show each frame of the film. It moves the clock as the ticks of the screen do.
func (f film) roll(w, h int, show func(m *Model, now time.Time)) {
	view := f.view
	if view == "move" {
		view = "pick"
	}
	m := demo(Options{Animations: true}, w, h, view)
	if f.view == "move" {
		m.letGo()
		m.anims = nil
		s := *m.snap
		s.Moves = append(append([]string{}, s.Moves...), "a4b3")
		s.Turn = "black"
		m.apply(match.Update{Snap: &s, You: m.you})
	}
	m.keyboard = true
	if f.set != nil {
		f.set(m)
	}
	now := demoNow.Add(f.from)
	end := now.Add(f.for_)
	m.clock = func() time.Time { return now }
	for !now.After(end) {
		m.now = now
		show(m, now)
		every := m.interval()
		if every == 0 {
			return
		}
		now = now.Add(every)
	}
}

// changed is the number of rows and of cells that differ between two frames.
func changed(a, b []string) (rows int) {
	for y := range a {
		if a[y] != b[y] {
			rows++
		}
	}
	return rows
}

// TestChurn holds down what changes from one frame to the next. Bubble Tea draws a frame whole
// when more than 90 % of its rows changed.
func TestChurn(t *testing.T) {
	isolate(t)
	limits := map[string]int{"idle": 25, "urgent": 35, "move": 60, "capture": 90, "over": 90, "party": 20}
	for _, d := range []string{"truecolor", "256"} {
		depth(t, d)
		profile := colorprofile.TrueColor
		if d == "256" {
			profile = colorprofile.ANSI256
		}
		for _, s := range [][2]int{{80, 24}, {200, 60}, {400, 120}} {
			for _, f := range films {
				var last []string
				tea := newTeaPath(s[0], s[1], profile)
				n, most, sum, bytes := 0, 0, 0, 0
				f.roll(s[0], s[1], func(m *Model, _ time.Time) {
					frame := m.View().Content
					rows := strings.Split(frame, "\n")
					_, _, b := tea.frame(frame)
					if last != nil {
						c := changed(last, rows)
						n, most, sum, bytes = n+1, max(most, c), sum+c, bytes+b
					}
					last = rows
				})
				if n == 0 {
					t.Fatalf("%s has one frame", f.name)
				}
				t.Logf("%-9s %3dx%-3d %-8s frames %3d  rows mean %5.1f max %3d of %3d  bytes mean %6d",
					d, s[0], s[1], f.name, n, float64(sum)/float64(n), most, s[1], bytes/n)
				if most*100 > limits[f.name]*s[1] {
					t.Errorf("%s %v %s: %d of %d rows changed in one frame, over %d %%", d, s, f.name, most, s[1], limits[f.name])
				}
			}
		}
	}
}

// Equal rows are equal strings: a row that shows the same cells in the next frame must not
// have another spelling, or Bubble Tea parses it again.
func TestEqualRowsAreEqualStrings(t *testing.T) {
	isolate(t)
	const w, h = 100, 40
	for _, d := range depths {
		depth(t, d)
		for _, f := range films {
			var rows []string
			var shown []string
			f.roll(w, h, func(m *Model, _ time.Time) {
				next := strings.Split(m.View().Content, "\n")
				see := make([]string, len(next))
				for y, r := range next {
					if rows != nil && rows[y] == r {
						see[y] = shown[y]
						continue
					}
					b := uv.NewScreenBuffer(w, 1)
					uv.NewStyledString(r).Draw(b, b.Bounds())
					var s strings.Builder
					for _, c := range b.Line(0) {
						st := c.Style
						if c.Content == " " {
							st.Fg = nil
						}
						s.WriteString(st.String() + c.Content)
					}
					see[y] = s.String()
					if rows != nil && shown[y] == see[y] {
						t.Errorf("%s %s: row %d has two spellings:\n%q\n%q", d, f.name, y, rows[y], r)
					}
				}
				rows, shown = next, see
			})
		}
	}
}

func TestPace(t *testing.T) {
	var p pacer
	for _, c := range []struct {
		w, h int
		want time.Duration
	}{{80, 24, 33}, {400, 120, 33}, {500, 150, 50}, {640, 200, 66}} {
		if p.resize(c.w, c.h); p.interval() != c.want*time.Millisecond {
			t.Errorf("%dx%d draws every %v", c.w, c.h, p.interval())
		}
	}
	feed := func(n int, d time.Duration) time.Duration {
		for range n {
			p.drawn(d)
		}
		return p.interval()
	}
	p.resize(80, 24)
	if d := feed(500, time.Millisecond); d != 33*time.Millisecond {
		t.Errorf("a fast frame gives %v", d)
	}
	if d := feed(slowAfter-1, 7*time.Millisecond); d != 33*time.Millisecond {
		t.Errorf("a short slow time gives %v", d)
	}
	if d := feed(60, 7*time.Millisecond); d != 50*time.Millisecond {
		t.Errorf("a slow frame gives %v", d)
	}
	// Between the limits the rate stays.
	if d := feed(1000, 4*time.Millisecond); d != 50*time.Millisecond {
		t.Errorf("a frame between the limits gives %v", d)
	}
	if d := feed(fastAfter+60, time.Millisecond); d != 33*time.Millisecond {
		t.Errorf("a frame that is fast again gives %v", d)
	}
	if d := feed(1000, time.Second); d != 100*time.Millisecond {
		t.Errorf("a very slow frame gives %v", d)
	}
	p.fps = 15
	if d := feed(1000, time.Second); d != 66*time.Millisecond {
		t.Errorf("15 frames a second give %v", d)
	}
}

// The option reaches the ticks, and the picture of the lobby is drawn once for each step.
func TestPaceOfTheScreen(t *testing.T) {
	isolate(t)
	m := demo(Options{Animations: true, FPS: 20}, 100, 30, "game")
	if d := m.interval(); d != 50*time.Millisecond || !m.paced {
		t.Errorf("a move at 20 frames a second ticks every %v", d)
	}
	m = demo(Options{Animations: true}, 100, 30, "winner")
	if d := m.interval(); d != partyStep || m.paced {
		t.Errorf("the confetti of the lobby ticks every %v", d)
	}
	m = demo(Options{Animations: true, At: partyTime}, 100, 30, "winner")
	if d := m.interval(); d != 0 {
		t.Errorf("the end of the confetti ticks every %v", d)
	}
}
