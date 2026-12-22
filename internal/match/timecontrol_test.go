package match

import (
	"testing"
	"time"
)

func TestParseClock(t *testing.T) {
	for _, tc := range []struct {
		in   string
		m, i int
		ok   bool
	}{
		{"10+5", 10, 5, true}, {"1+0", 1, 0, true}, {"180+60", 180, 60, true},
		{"0+5", 0, 0, false}, {"181+0", 0, 0, false}, {"5+61", 0, 0, false}, {"5", 0, 0, false},
		{"05+1", 0, 0, false}, {"+5+1", 0, 0, false}, {"5+-1", 0, 0, false}, {" 5+1", 0, 0, false}, {"", 0, 0, false},
	} {
		m, i, err := ParseClock(tc.in)
		if (err == nil) != tc.ok || m != tc.m || i != tc.i {
			t.Errorf("ParseClock(%q) = %d, %d, %v", tc.in, m, i, err)
		}
	}
}

func TestResolve(t *testing.T) {
	for _, tc := range []struct{ mode, clock, want string }{
		{ModeRapid, "15+10", "rapid 15+10"},
		{ModeRapid, "3+0", "rapid 10+5"},
		{ModeBlitz, "", "blitz 3+2"},
		{ModeCustom, "7+3", "custom 7+3"},
		{ModeCustom, "junk", "custom 10+5"},
		{ModeUntimed, "10+5", "untimed"},
		{"junk", "junk", "rapid 10+5"},
	} {
		if got := Resolve(tc.mode, tc.clock).String(); got != tc.want {
			t.Errorf("Resolve(%q, %q) = %q, want %q", tc.mode, tc.clock, got, tc.want)
		}
	}
	for _, mode := range Modes {
		for _, p := range Presets(mode) {
			tc := Resolve(mode, p)
			if tc.Clock() != p {
				t.Errorf("the preset %s of %s resolves to %s", p, mode, tc)
			}
			if _, err := checkTC(tc); err != nil {
				t.Error(err)
			}
		}
	}
	if !(TimeControl{Initial: time.Minute}).Timed() || (TimeControl{}).Timed() {
		t.Error("Timed is wrong")
	}
}
