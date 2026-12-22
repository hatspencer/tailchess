package ui

import "testing"

// midnight is measured on its own as well as by the loop over every full theme, so a change to
// that loop's thresholds cannot quietly relax the kit's painted look.
func TestMidnightContrast(t *testing.T) {
	th, ok := LookupTheme("midnight")
	if !ok {
		t.Fatal("midnight is not registered")
	}
	if !th.Full() || !th.Dark {
		t.Fatal("midnight must own a dark background")
	}
	bg := th.Bg.Dark
	for _, c := range []struct {
		name, hex string
		want      float64
	}{
		{"Fg", th.Fg.Dark, 4.5},
		{"Dim", th.Dim.Dark, 3},
		{"Accent", th.Accent.Dark, 3},
		{"Link", th.Link.Dark, 3},
		{"Pass", th.Pass.Dark, 3},
		{"Fail", th.Fail.Dark, 3},
		{"Warn", th.Warn.Dark, 3},
		{"Info", th.Info.Dark, 3},
		{"Step", th.Step.Dark, 3},
	} {
		if got := contrast(c.hex, bg); got < c.want {
			t.Errorf("%s %s on %s is %.2f:1, want %.1f:1", c.name, c.hex, bg, got, c.want)
		}
	}
	if got := contrast(th.OnAccent.Dark, th.Accent.Dark); got < 4.5 {
		t.Errorf("OnAccent on Accent is %.2f:1, want 4.5:1", got)
	}
	if got := contrast(th.Surface.Dark, bg); got < 1.05 || got > 3 {
		t.Errorf("Surface against Bg is %.2f:1", got)
	}
	slots := []string{th.Pass.Dark, th.Fail.Dark, th.Warn.Dark, th.Info.Dark, th.Step.Dark}
	for i := range slots {
		for j := i + 1; j < len(slots); j++ {
			if d := hueGap(slots[i], slots[j]); d < 20 {
				t.Errorf("status %s and %s are %.0f degrees apart, want 20", slots[i], slots[j], d)
			}
		}
	}
	if th.Ramp[rampIdx(fracRest)].Dark != th.Accent.Dark {
		t.Errorf("the resting ramp stop is %s, want the accent", th.Ramp[rampIdx(fracRest)].Dark)
	}
}

// The default paints nothing, and its ramp rests on the accent on both backgrounds.
func TestLimeFollowsTheTerminal(t *testing.T) {
	th, _ := LookupTheme("lime")
	if th.Full() || !th.Fg.IsZero() || !th.Pass.IsZero() {
		t.Fatalf("lime sets more than an accent: %+v", th)
	}
	rest := th.Ramp[rampIdx(fracRest)]
	if rest != th.Accent {
		t.Errorf("the resting ramp stop is %+v, want the accent %+v", rest, th.Accent)
	}
}
