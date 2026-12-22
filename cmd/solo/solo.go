// Package solocmd is `tchess solo`: a game against the computer, in this process.
package solocmd

import (
	"strings"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/config"
	"tailchess/internal/session"
)

// Without another player, the host's side is the user's.
var colorFlag = cli.Flag{Long: session.FlagColor.Long, Arg: session.FlagColor.Arg, Help: "Your side: " + strings.Join(config.Colors, ", ")}

var flags = []cli.Flag{session.FlagLevel, colorFlag, session.FlagMode, session.FlagTime, session.FlagName, session.FlagResume}

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "solo",
		Summary: "Play against the computer",
		Flags:   flags,
		Details: []string{
			"The computer has eight levels. The game needs no network, and nobody can join it. For",
			"a game against the computer that friends can watch, use: " + name + " host --bot",
			"",
			"  " + name + " solo --level 5 --color black",
			"  " + name + " solo --mode untimed",
			"",
			"The game is saved after each move, and --resume continues it.",
		},
		Group:       cli.GroupPlay,
		Order:       40,
		Interactive: true,
		Run:         run,
	})
}

func run(ctx *app.Context, args []string) int {
	cfg, resume, err := session.SoloFlags(ctx, args, flags)
	if err == nil {
		err = session.NeedTerminal(ctx, "the saved games print without one: "+app.Identity.Name+" games")
	}
	if err != nil {
		return ctx.Fail(err)
	}
	t, err := session.Solo(ctx.Ctx, cfg, resume)
	if err != nil {
		return ctx.Fail(err)
	}
	return session.Play(ctx, cfg, t)
}
