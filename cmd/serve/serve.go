// Package servecmd is `tchess serve`: a host without a screen and without a player, for a
// machine that is always on.
package servecmd

import (
	"sync"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/ui"
	"tailchess/internal/session"
)

var flags = []cli.Flag{session.FlagMode, session.FlagTime, session.FlagColor, session.FlagPort, session.FlagFormat,
	session.FlagRounds, session.FlagBots, session.FlagBot, session.FlagLevel, session.FlagResume}

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "serve",
		Summary: "Host a game without a screen, for others to play",
		Flags:   flags,
		Details: []string{
			"Runs the game for players who join from other machines, and prints one line for each",
			"event. The first player who joins is the host: --color is the side of that player, and",
			"that player starts a tournament.",
			"",
			"  " + name + " serve --time 5+3",
			"  " + name + " serve --format knockout --bots 2",
			"",
			"Ctrl-C or SIGTERM stops it. The game is saved, and --resume continues it.",
		},
		Group: cli.GroupPlay,
		Order: 50,
		Run:   run,
	})
}

func run(ctx *app.Context, args []string) int {
	o, err := session.HostFlags(ctx, args, flags)
	if err != nil {
		return ctx.Fail(err)
	}
	var mu sync.Mutex
	o.Headless = true
	o.Log = func(line string) {
		mu.Lock()
		defer mu.Unlock()
		ctx.Out.Plain("%s  %s", ui.StyleDim.Render(time.Now().Format("15:04:05")), line)
	}
	t, err := session.Host(ctx.Ctx, o)
	if err != nil {
		return ctx.Fail(err)
	}
	for _, n := range t.Notes {
		o.Log(n)
	}
	for _, a := range t.Addrs {
		o.Log("listening on " + a)
	}
	o.Log("game " + t.ID + ", " + session.ModeText(t.Info()) + "; to join: " + t.Join)
	<-ctx.Ctx.Done()
	if err := t.Close(); err != nil {
		return ctx.Fail(app.Errorf(app.CodeFailed, app.ExitFailure, "the game could not be saved: %v", err))
	}
	o.Log("stopped")
	if hint := t.ResumeHint(); hint != "" {
		o.Log("to continue: " + app.Identity.Name + " serve --resume " + t.ID)
	}
	// The signal is how this command ends, so it is not a failure.
	return app.ExitOK
}
