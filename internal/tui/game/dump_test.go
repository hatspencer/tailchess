package game

import (
	"flag"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"tailchess/internal/kit/ui"
)

var (
	dumpSize  = flag.String("dump", "", "print each view at WxH, to look at")
	dumpColor = flag.Bool("dump-color", false, "print them in true colour")
	dumpViews = flag.String("dump-views", "", "print these views alone, with commas")
	dumpAt    = flag.Duration("dump-at", -1, "print this moment after the last move, animated")
)

func TestDump(t *testing.T) {
	if *dumpSize == "" {
		t.Skip("no -dump WxH")
	}
	isolate(t)
	var w, h int
	if _, err := fmt.Sscanf(*dumpSize, "%dx%d", &w, &h); err != nil {
		t.Fatal(err)
	}
	if *dumpColor {
		colour(t)
	}
	o := Options{Animations: *dumpAt >= 0, At: max(*dumpAt, time.Duration(0))}
	for _, v := range Views {
		if *dumpViews == "" || slices.Contains(strings.Split(*dumpViews, ","), v) {
			fmt.Printf("=== %s\n%s\n", v, Frame(o, w, h, v))
		}
	}
}

// colour turns true colour on for one test, which has no terminal to detect it from.
func colour(t *testing.T) {
	t.Helper()
	// First, so it runs when the variables are back: a forced colour wins over the flag.
	t.Cleanup(func() { ui.InitColorNoQuery(true) })
	t.Setenv(ui.EnvForceColor, "1")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("COLORTERM", "truecolor")
	ui.InitColorNoQuery(false)
}
