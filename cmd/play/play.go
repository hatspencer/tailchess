// Package playcmd is `tchess play`, the launcher: what a bare `tchess` opens at a
// terminal. The screens are in internal/tui, and internal/session joins them.
package playcmd

import (
	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/session"
)

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "play",
		Summary: "Open the launcher: host, join, continue, or play solo",
		Details: []string{
			"A bare " + name + " does the same. The launcher hosts and joins games, continues a saved",
			"one, plays against the computer, and changes the settings. After a game it comes back.",
			"",
			"Without a terminal, use the commands: host, join, solo and serve open a game, ls and",
			"games print the lists.",
		},
		Group:       cli.GroupPlay,
		Order:       10,
		Interactive: true,
		Run:         run,
	})
}

func run(ctx *app.Context, args []string) int {
	if len(args) > 0 {
		return ctx.Usage("play takes no arguments")
	}
	if err := session.NeedTerminal(ctx, "the commands do the same one at a time: "+app.Identity.Name+" help"); err != nil {
		return ctx.Fail(err)
	}
	return session.Launch(ctx)
}
