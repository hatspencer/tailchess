package splash

import (
	"flag"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
	"tailchess/internal/kit/ui"
)

// profiles are the colour depths a terminal can have, by the name a parent hands down.
var profiles = []string{"none", "16", "256", "truecolor"}

// colour puts one colour profile in force for the test.
func colour(t testing.TB, profile string, dark bool) {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	t.Setenv(ui.EnvForceColor, map[bool]string{true: "0", false: "1"}[profile == "none"])
	t.Setenv(ui.EnvColorProfile, profile)
	t.Setenv(ui.EnvDarkBackground, map[bool]string{true: "1", false: "0"}[dark])
	ui.InitColorNoQuery(profile == "none")
}

func moments() []time.Duration {
	var out []time.Duration
	for t := -100 * time.Millisecond; t <= Duration+300*time.Millisecond; t += 135 * time.Millisecond {
		out = append(out, t)
	}
	return out
}

func checkRows(t *testing.T, what string, rows []string, w, h int) {
	t.Helper()
	if len(rows) != h {
		t.Fatalf("%s: %d rows, want %d", what, len(rows), h)
	}
	for y, r := range rows {
		if n := ansi.StringWidth(r); n != w {
			t.Fatalf("%s: row %d has %d cells, want %d", what, y, n, w)
		}
		for _, m := range []uv.WidthMethod{ansi.WcWidth, ansi.GraphemeWidth} {
			if !uv.IndependentLine(m, r, false) {
				t.Fatalf("%s: row %d does not stand alone, Bubble Tea would redraw the frame", what, y)
			}
		}
	}
}

func TestFrameIsExactlyTheTerminal(t *testing.T) {
	for _, p := range profiles {
		colour(t, p, true)
		for _, w := range []int{0, 1, markW + 3, markW + 4, 80, 81, 233} {
			for _, h := range []int{0, 15, 16, 17, 24, 25, 71} {
				for _, at := range moments() {
					checkRows(t, fmt.Sprintf("%s %dx%d at %v", p, w, h, at), Frame(w, h, at), w, h)
				}
			}
		}
	}
}

func TestFits(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want bool
	}{
		{80, 24, true}, {markW + 4, MinHeight, true},
		{markW + 3, MinHeight, false}, {markW + 4, MinHeight - 1, false}, {0, 0, false},
	} {
		if got := Fits(c.w, c.h); got != c.want {
			t.Errorf("Fits(%d, %d) = %v", c.w, c.h, got)
		}
	}
	if !MarkFits(80, markMinHeight) || MarkFits(80, markMinHeight-1) || MarkFits(markW+3, 60) {
		t.Error("MarkFits is off at its edges")
	}
	if MarkRows(80, markMinHeight-1) != nil {
		t.Error("a mark that does not fit has rows")
	}
}

func TestFrameIsAFunctionOfTime(t *testing.T) {
	colour(t, "truecolor", true)
	for _, at := range moments() {
		if View(100, 30, at) != View(100, 30, at) {
			t.Fatalf("two different frames at %v", at)
		}
	}
	last := View(100, 30, Duration)
	for _, at := range []time.Duration{Duration + 1, time.Minute, 24 * time.Hour} {
		if View(100, 30, at) != last {
			t.Errorf("the frame at %v is not the last one", at)
		}
	}
	if View(100, 30, Duration-300*time.Millisecond) == View(100, 30, 200*time.Millisecond) {
		t.Error("nothing moves")
	}
	if !strings.Contains(ansi.Strip(last), app.Tagline) {
		t.Error("the last frame has no tagline")
	}
}

// The launcher shows the mark where the splash ends, so the two are the same picture.
func TestSplashEndsInTheMark(t *testing.T) {
	colour(t, "none", true)
	for h := MinHeight; h < 60; h++ {
		w := markW + 20
		frame := Frame(w, h, Duration)
		mark := MarkRows(w, markMinHeight)
		at := slices.IndexFunc(frame, func(r string) bool { return strings.TrimSpace(r) != "" })
		if at < 0 || at+len(mark) > h {
			t.Fatalf("height %d: no mark in the frame", h)
		}
		for i, r := range mark {
			if got := ansi.Cut(frame[at+i], 10, 10+markW); got != r {
				t.Errorf("height %d row %d:\n%q\n%q", h, i, got, r)
			}
		}
	}
}

func TestMark(t *testing.T) {
	for _, p := range profiles {
		colour(t, p, true)
		still := MarkRows(100, 40)
		moved := false
		for at := time.Duration(0); at < 2*idleCycle; at += 50 * time.Millisecond {
			rows := MarkRowsAt(100, 40, at)
			checkRows(t, fmt.Sprintf("%s mark at %v", p, at), rows, MarkWidth(), MarkHeight)
			moved = moved || !slices.Equal(rows, still)
		}
		if !moved {
			t.Errorf("%s: the mark never moves", p)
		}
	}
}

func TestSmallMark(t *testing.T) {
	w := ansi.StringWidth(app.WordmarkArt[0])
	if w > 64 {
		t.Errorf("the small mark is %d cells wide", w)
	}
	for _, p := range profiles {
		colour(t, p, true)
		checkRows(t, p+" small mark", SmallMark(), w, len(app.WordmarkArt))
	}
}

// The banner of a plain command shows app.WordmarkArt, which has no access to this package.
// The art is the small mark without colour, so the letters have one source.
func TestWordmarkArtIsTheSmallMark(t *testing.T) {
	colour(t, "none", true)
	if got := SmallMark(); !slices.Equal(got, app.WordmarkArt) {
		t.Errorf("app.WordmarkArt is not the small mark. Put these rows there:\n%s", strings.Join(got, "\n"))
	}
	// The big mark has the same rank, below the head of the knight.
	big := MarkRows(100, 40)
	for i, r := range app.WordmarkArt {
		if got := ansi.Cut(big[len(big)-len(app.WordmarkArt)+i], rankX0, markW); got != r {
			t.Errorf("row %d of the big mark has another rank:\n%q\n%q", i, got, r)
		}
	}
}

func TestNoColourHasNoEscapes(t *testing.T) {
	colour(t, "none", true)
	for _, at := range moments() {
		if strings.Contains(View(80, 24, at), "\x1b") {
			t.Fatalf("an escape sequence at %v", at)
		}
	}
	if all := strings.Join(append(MarkRows(100, 40), SmallMark()...), ""); strings.Contains(all, "\x1b") {
		t.Error("an escape sequence in the mark")
	}
}

var (
	dump     = flag.String("dump", "", "print frames in this colour profile: none, 16, 256 or truecolor")
	dumpSize = flag.String("dump-size", "80x24", "the size of the printed frames")
	dumpBG   = flag.Bool("dump-light", false, "print for a light background")
)

// TestDump prints the splash for a look at it:
//
//	./build.sh test ./internal/splash/ -run TestDump -v -dump truecolor -dump-size 100x30
func TestDump(t *testing.T) {
	if *dump == "" {
		t.Skip("only with -dump")
	}
	colour(t, *dump, !*dumpBG)
	var w, h int
	if _, err := fmt.Sscanf(*dumpSize, "%dx%d", &w, &h); err != nil {
		t.Fatal(err)
	}
	for _, ms := range []int{150, 400, 600, 800, 1000, 1170, 1320, 1470, 1770, 1950, 2150, 2600} {
		fmt.Printf("@@ %d ms\n%s\n", ms, View(w, h, time.Duration(ms)*time.Millisecond))
	}
	for _, s := range []float64{0, 2.55, 5.8, 6.6} {
		fmt.Printf("@@ mark %.2f s\n%s\n", s, strings.Join(MarkRowsAt(200, 60, time.Duration(s*1e9)), "\n"))
	}
	fmt.Printf("@@ small\n%s\n@@ end\n", strings.Join(SmallMark(), "\n"))
}
