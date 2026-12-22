// Package hostcmd is `tchess host`: it opens a game or a tournament to the tailnet and
// plays in it.
package hostcmd

import (
	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/session"
)

var flags = []cli.Flag{session.FlagMode, session.FlagTime, session.FlagColor, session.FlagName, session.FlagPort,
	session.FlagFormat, session.FlagRounds, session.FlagBots, session.FlagBot, session.FlagLevel, session.FlagResume}

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "host",
		Summary: "Host a game or a tournament on your tailnet",
		Flags:   flags,
		Details: []string{
			"Opens the game and waits. The screen shows the command that a friend types to join.",
			"Only machines on your tailnet can reach it. Each flag overrides a setting for this",
			"game; without flags, the settings count.",
			"",
			"  " + name + " host                          with your settings",
			"  " + name + " host --time 3+2 --color white",
			"  " + name + " host --format swiss --bots 3",
			"  " + name + " host --resume 0abc            continue a saved game or tournament",
			"",
			"The game is saved after each move. When you leave, it ends for everybody, and",
			"--resume continues it. For a host without a player, use: " + name + " serve",
		},
		Group:       cli.GroupPlay,
		Order:       20,
		Interactive: true,
		Run:         run,
	})
}

func run(ctx *app.Context, args []string) int {
	o, err := session.HostFlags(ctx, args, flags)
	if err != nil {
		return ctx.Fail(err)
	}
	if err := session.NeedTerminal(ctx, "to host without a screen: "+app.Identity.Name+" serve"); err != nil {
		return ctx.Fail(err)
	}
	t, err := session.Host(ctx.Ctx, o)
	if err != nil {
		return ctx.Fail(err)
	}
	return session.Play(ctx, o.Cfg, t)
}
