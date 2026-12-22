package game

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/chess"
	"tailchess/internal/match"
)

// states are the views with the words that say how the game stands.
var states = []struct{ view, head, says string }{
	{"start", "WHITE TO MOVE", "your move"},
	{"game", "BLACK TO MOVE", "Grace is to move"},
	{"check", "BLACK IS IN CHECK", "your move · 3 legal moves"},
	{"blocks", "WHITE IS IN CHECK", "your move · 1 legal move"},
	{"over", "CHECKMATE", "Ada wins by checkmate"},
	{"mated", "CHECKMATE", "Grace wins by checkmate"},
	{"stalemate", "STALEMATE", "draw by stalemate"},
	{"resigned", "WHITE WINS", "Grace resigned, Ada wins"},
	{"draw", "DRAW", "draw by agreement"},
}

// The state has one place in the panel, whatever it is, and the line below the board does not
// say it again.
func TestStateInThePanel(t *testing.T) {
	isolate(t)
	for _, size := range [][2]int{{160, 70}, {120, 40}, {100, 30}, {80, 24}} {
		p := planFor(size[0], size[1], "auto")
		for _, s := range append(slices.Clone(states), []struct{ view, head, says string }{
			{"waiting", "WAITING", "for an opponent"},
			{"history", "PAST POSITION", "white was to move"},
			{"lost", "DISCONNECTED", "black was to move"},
		}...) {
			rows := strings.Split(ansi.Strip(Frame(Options{}, size[0], size[1], s.view)), "\n")
			y := p.panel.Y + 3
			head, says := ansi.Cut(rows[y], p.panel.X, size[0]), ansi.Cut(rows[y+1], p.panel.X, size[0])
			if !strings.HasPrefix(head, s.head) || !strings.HasPrefix(says, s.says) {
				t.Errorf("%s at %v says %q and %q, want %q and %q", s.view, size, head, says, s.head, s.says)
			}
			if low := rows[p.status]; strings.Contains(low, s.head) || strings.Contains(low, s.says) {
				t.Errorf("%s at %v says it twice: %q", s.view, size, low)
			}
		}
	}
}

// Without a panel the status line says it, in the same words.
func TestStateWithoutPanel(t *testing.T) {
	isolate(t)
	for _, size := range [][2]int{{60, 40}, {36, 12}, {36, 9}} {
		p := planFor(size[0], size[1], "auto")
		if p.panel.W > 0 || p.status < 0 {
			t.Fatalf("%v has the plan %+v", size, p)
		}
		for _, s := range states {
			m := demo(Options{}, size[0], size[1], s.view)
			tc := *m.snap
			tc.TC = match.Resolve("untimed", "")
			m.snap = &tc
			low := strings.Split(ansi.Strip(m.Frame()), "\n")[p.status]
			says := s.says
			if size[0] < 60 { // the line is cut, or has a shorter form
				says = ""
			}
			if !strings.HasPrefix(strings.TrimSpace(low), s.head+" · "+says) {
				t.Errorf("%s at %v: the line is %q", s.view, size, low)
			}
		}
		// A clock takes the line, but a check comes before the names.
		low := strings.Split(ansi.Strip(Frame(Options{}, size[0], size[1], "blocks")), "\n")[p.status]
		if !strings.Contains(low, "WHITE IS IN CHECK") || size[0] < 60 && !strings.Contains(low, "▸  6:42") {
			t.Errorf("%v with a clock: the line is %q", size, low)
		}
	}
}

// Each size with a place for words says that it is a check or a mate, with and without colours.
func TestStateAtEachSize(t *testing.T) {
	isolate(t)
	check := func(t *testing.T) {
		for w := 17; w < 180; w += 6 {
			for h := 9; h < 75; h++ {
				for view, want := range map[string]string{"blocks": " IN CHECK", "mated": "CHECKMATE", "start": "▸"} {
					if f := ansi.Strip(Frame(Options{}, w, h, view)); !strings.Contains(f, want) {
						t.Fatalf("%s at %dx%d does not say %q:\n%s", view, w, h, want, f)
					}
				}
			}
		}
	}
	t.Run("plain", check)
	t.Run("colour", func(t *testing.T) { colour(t); check(t) })
}

// The parts of the panel fill it, and the moves keep their place.
func TestPanelFillsItsRows(t *testing.T) {
	isolate(t)
	for h := 8; h < 90; h++ {
		if c := columnFor(h); c.moves < 2 {
			t.Errorf("a panel of %d rows has %d rows of moves", h, c.moves)
		}
		for _, s := range states {
			for _, w := range []int{panelTiny, panelMin, panelMax} {
				if n := len(demo(Options{}, 100, 30, s.view).panel(w, h)); n != h {
					t.Errorf("%s: a panel of %d by %d has %d rows", s.view, w, h, n)
				}
			}
		}
	}
}

// An ending that is too long for its row goes on in the next one, or below the board.
func TestLongEndingIsWhole(t *testing.T) {
	isolate(t)
	for _, size := range [][2]int{{60, 20}, {40, 12}} {
		m := demo(Options{}, size[0], size[1], "resigned")
		s := *m.snap
		s.Outcome = "Grace ran out of time, Ada wins"
		m.snap = &s
		p := planFor(size[0], size[1], m.style())
		text := strings.Split(ansi.Strip(m.Frame()), "\n")[p.status]
		for _, r := range m.panel(p.panel.W, p.panel.H) {
			text += " " + r
		}
		if text = strings.Join(strings.Fields(ansi.Strip(text)), " "); !strings.Contains(text, s.Outcome) {
			t.Errorf("%v cuts the ending: %q", size, text)
		}
	}
}

// A check that looks like a mate: one move of the bishop stops it.
func TestStuckInCheck(t *testing.T) {
	tb := newTable(t, demoBlock, Options{})
	colour(t)
	a := tb.ada
	a.shows("WHITE IS IN CHECK", "your move · 1 legal move")
	tb.eva.shows("WHITE IS IN CHECK", "ada is to move · 1 legal move")
	marked := func(m *Model) (out []string) {
		for _, x := range m.scene().Targets {
			out = append(out, x.Square.String())
		}
		return out
	}
	if got := marked(a.m); !slices.Equal(got, []string{"e3"}) {
		t.Fatalf("the marks are on %v", got)
	}
	if got := marked(tb.eva.m); got != nil {
		t.Fatalf("the opponent has marks on %v", got)
	}
	a.click("d1").shows("the king has no safe square: block the check")
	a.click("h1").shows("that piece cannot stop the check")
	a.click("e3").click("d4").shows("that does not stop the check")
	if got := marked(a.m); !slices.Equal(got, []string{"c1"}) {
		t.Fatalf("the picked bishop can go to %v", got)
	}
	a.keys("esc").typed("Nd4").keys("enter").shows("Nd4 is not legal: your king is in check").keys("esc")
	a.typed("Bc1").keys("enter")
	tb.sync()
	a.shows("BLACK TO MOVE", "eva is to move")
}

// The advice names only what works in the position.
func TestWhatHelpsInCheck(t *testing.T) {
	for fen, want := range map[string]string{
		demoBlock: "block the check",
		"4k3/4r3/8/8/1B6/8/3P1P2/3QKB2 w - - 0 1": "block or take the attacker",
		"6k1/8/8/8/8/8/5nPP/5RRK w - - 0 1":       "take the attacker",
	} {
		tb := newTable(t, fen, Options{})
		king := tb.ada.m.position().KingSquare(chess.White).String()
		tb.ada.click(king).shows("the king has no safe square: " + want)
	}
}

// The board decides a mate before the host says so. The screen never shows a check without a
// legal move.
func TestMateBeforeTheAnswer(t *testing.T) {
	isolate(t)
	c := &fakeConn{ch: make(chan match.Update, 1)}
	s := demoSnapshot(demoFool[:3])
	c.ch <- match.Update{Snap: s, You: match.You{Name: "Grace", Role: match.RolePlayer, Color: "black"}}
	now := demoNow
	r := newRig(t, c, &now, Options{})
	r.typed("Qh4").keys("enter").shows("CHECKMATE · BLACK WINS", "Grace wins by checkmate")
	r.send(tea.WindowSizeMsg{Width: 36, Height: 12})
	r.shows("CHECKMATE · Grace wins")
}

// The flash of a check changes no letter and stops on the banner.
func TestCheckFlashes(t *testing.T) {
	isolate(t)
	colour(t)
	at := func(d time.Duration) string {
		return demo(Options{Animations: true, At: d}, 100, 30, "check").statusRows(40, true)[0]
	}
	a, b, end := at(50*time.Millisecond), at(200*time.Millisecond), at(5*time.Second)
	if a == b || b != end || ansi.Strip(a) != ansi.Strip(b) {
		t.Errorf("the flash is %q, %q, %q", a, b, end)
	}
	if still := demo(Options{}, 100, 30, "check").statusRows(40, true)[0]; still != end {
		t.Errorf("without animations it is %q, want %q", still, end)
	}
	if want := fmt.Sprintf("%-40s", " BLACK IS IN CHECK"); ansi.Strip(end) != want {
		t.Errorf("the banner is %q", ansi.Strip(end))
	}
}
