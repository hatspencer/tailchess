package menu

import (
	"flag"
	"fmt"
	"testing"

	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

var (
	dumpSize   = flag.String("dump", "", "print each screen at WxH, to look at")
	dumpColor  = flag.Bool("dump-color", false, "print them in true colour")
	dumpFormat = flag.String("dump-format", "", "the format that the host screen shows")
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
	if *dumpFormat != "" {
		t.Setenv(tool.Env("FORMAT"), *dumpFormat)
	}
	for _, v := range Views {
		fmt.Printf("=== %s\n%s\n", v, Frame(Options{}, w, h, v))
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
