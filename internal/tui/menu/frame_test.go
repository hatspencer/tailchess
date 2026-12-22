package menu

import (
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
	"tailchess/internal/splash"
)

func standAlone(t *testing.T, what, frame string) {
	t.Helper()
	for y, r := range strings.Split(frame, "\n") {
		for _, m := range []uv.WidthMethod{ansi.WcWidth, ansi.GraphemeWidth} {
			if !uv.IndependentLine(m, r, false) {
				t.Fatalf("%s: row %d does not stand alone: %q", what, y, r)
			}
		}
	}
}

// Bubble Tea v2.4.1 draws only the changed rows of a frame, when each row stands alone.
func TestRowsStandAlone(t *testing.T) {
	sizes := [][2]int{{20, 8}, {40, 10}, {80, 24}, {120, 40}, {300, 90}}
	for _, d := range []string{"truecolor", "256", "16", "none"} {
		t.Run(d, func(t *testing.T) {
			r := newRig(t, Options{})
			t.Cleanup(func() { ui.InitColorNoQuery(true) })
			t.Setenv("NO_COLOR", "")
			t.Setenv(ui.EnvForceColor, map[bool]string{true: "0", false: "1"}[d == "none"])
			t.Setenv(ui.EnvColorProfile, d)
			t.Setenv(ui.EnvDarkBackground, "1")
			ui.InitColorNoQuery(d == "none")
			for _, s := range sizes {
				for _, v := range Views {
					for _, at := range []time.Duration{0, 700 * time.Millisecond, 6600 * time.Millisecond} {
						standAlone(t, v, Frame(Options{At: at}, s[0], s[1], v))
					}
				}
			}
			// What Views does not have: the questions, the fields and the notices.
			long := strings.Repeat("a long word ", 30)
			for name, set := range map[string]func(){
				"notice":       func() { r.m.say(true, "%s", long) },
				"ended":        func() { r.m.o.Notice, r.m.o.NoticeBad = long, true },
				"delete":       func() { r.choose(itemGames).keys("x") },
				"are you sure": func() { r.choose(itemUninstall).keys("down", "down", "enter") },
				"address":      func() { r.choose(itemJoin).keys("a").typed(long) },
			} {
				o := r.m.o
				set()
				for _, s := range sizes {
					r.m.w, r.m.h = s[0], s[1]
					standAlone(t, name, r.m.View().Content)
				}
				r.m.o, r.m.w, r.m.h = o, 100, 30
				r.m.editing, r.m.deleting, r.m.notice, r.m.screen = "", nil, "", screenMenu
			}
		})
	}
}

// A tick of an old chain does nothing, and a frame that is needed earlier gets its own tick.
func TestTicksHaveOneChain(t *testing.T) {
	r := newRig(t, Options{})
	m := r.m
	if m.ensureTick() != nil {
		t.Fatal("a tick without a terminal")
	}
	m.splash, m.started = true, time.Now()
	if m.ensureTick() == nil {
		t.Fatal("no tick for the splash")
	}
	if m.ensureTick() != nil {
		t.Fatal("a second chain")
	}
	gen, at := m.tickGen, m.tickAt
	if _, cmd := m.Update(tickMsg{gen - 1, time.Now()}); cmd != nil || m.tickAt != at {
		t.Fatal("an old tick starts a chain")
	}
	m.tickAt = time.Now().Add(time.Hour)
	if m.ensureTick() == nil || m.tickGen != gen+1 {
		t.Fatal("a late tick holds back the splash")
	}
	if _, cmd := m.Update(tickMsg{m.tickGen, time.Now()}); cmd == nil {
		t.Fatal("the chain ends in the splash")
	}
	m.Update(tickMsg{m.tickGen, m.started.Add(splash.Duration)})
	if m.splash {
		t.Fatal("the splash does not end")
	}
}
