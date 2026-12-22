// Package framecmd is `tchess frame`: one still frame of a full screen, from invented data.
// It is for documents, for bug reports, and for a look at a theme or a terminal size.
package framecmd

import (
	"slices"
	"strings"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/platform"
	"tailchess/internal/tui/game"
	"tailchess/internal/tui/menu"
)

var flags = []cli.Flag{
	{Long: "width", Arg: "n", Help: "Columns; the terminal's, else 100"},
	{Long: "height", Arg: "n", Help: "Rows; the terminal's, else 30"},
	{Long: "at", Arg: "ms", Help: "The moment of the animation, after the last move"},
}

const menuPrefix = "menu-"

// views are the frames: those of the game, then those of the launcher.
func views() []string {
	out := slices.Clone(game.Views)
	for _, v := range menu.Views {
		if v != "menu" {
			v = menuPrefix + v
		}
		out = append(out, v)
	}
	return out
}

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "frame",
		Summary: "Print one still frame of a screen, with example data",
		Pos:     []cli.Arg{{Name: "view", Optional: true, Closed: true, Values: views}},
		Flags:   flags,
		Details: []string{
			"Without a view, it prints the names of the views.",
			"",
			"  " + name + " frame game --width 120 --height 40",
			"  " + name + " frame menu-host --theme midnight",
		},
		Group: cli.GroupPlay,
		Order: 90,
		Run:   run,
	})
}

func run(ctx *app.Context, args []string) int {
	a, err := app.ParseArgs(args, flags)
	if err != nil || len(a.Pos) > 1 {
		return ctx.Usage("frame takes one view, --width, --height and --at")
	}
	if len(a.Pos) == 0 {
		for _, v := range views() {
			ctx.Out.Plain("%s", v)
		}
		return app.ExitOK
	}
	view := a.Pos[0]
	if !slices.Contains(views(), view) {
		return ctx.Fail(app.Errorf(app.CodeUsage, app.ExitUsage, "there is no view %q", view).
			WithHint("the views: %s frame", app.Identity.Name))
	}
	w, h := 100, 30
	if tw, ok := platform.TermWidth(); ok && ctx.Terminal {
		w, h = tw, platform.TermRows()
	}
	w, errW := a.Int("width", w)
	h, errH := a.Int("height", h)
	at, errAt := a.Int("at", 0)
	if errW != nil || errH != nil || errAt != nil || w < 1 || w > 500 || h < 1 || h > 200 || at < 0 {
		return ctx.Usage("--width is 1 to 500, --height is 1 to 200, --at is in milliseconds")
	}
	var frame string
	if view == "menu" || strings.HasPrefix(view, menuPrefix) {
		frame = menu.Frame(menu.Options{Cfg: ctx.Cfg}, w, h, strings.TrimPrefix(view, menuPrefix))
	} else {
		frame = game.Frame(game.Options{Ctx: ctx.Ctx, Cfg: ctx.Cfg, Animations: a.Has("at"), At: time.Duration(at) * time.Millisecond}, w, h, view)
	}
	ctx.Out.Raw(strings.TrimSuffix(frame, "\n") + "\n")
	return app.ExitOK
}
