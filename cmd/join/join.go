// Package joincmd is `tchess join`: it joins a game on another machine.
package joincmd

import (
	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/ui"
	"tailchess/internal/session"
)

var flags = []cli.Flag{
	{Long: "watch", Short: "w", Help: "Only watch, also when a seat is free"},
	session.FlagName,
}

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "join",
		Summary: "Join a game on your tailnet",
		Pos:     []cli.Arg{{Name: "address"}},
		Flags:   flags,
		Details: []string{
			"The address is a machine on your tailnet, by name or by IP address. Add the port when",
			"it is not 6464. When no seat is free, you watch.",
			"",
			"  " + name + " join box",
			"  " + name + " join 100.64.0.7:7000 --watch",
			"",
			"When the connection breaks, or you leave by accident, join again: you get your seat",
			"back. To see the games that are open: " + name + " ls",
		},
		Group:       cli.GroupPlay,
		Order:       30,
		Interactive: true,
		Run:         run,
	})
}

func run(ctx *app.Context, args []string) int {
	a, err := app.ParseArgs(args, flags)
	if err != nil || len(a.Pos) != 1 {
		return ctx.Usage("join takes one address, --watch and --name")
	}
	cfg, err := session.Settings(ctx.Cfg, a)
	if err == nil {
		err = session.CheckAddr(a.Pos[0])
	}
	if err == nil {
		err = session.NeedTerminal(ctx, "to see the open games: "+app.Identity.Name+" ls")
	}
	if err != nil {
		return ctx.Fail(err)
	}
	p := ui.StartProgressTo(ctx.Stdout, "joining "+a.Pos[0])
	t, err := session.Join(ctx.Ctx, cfg, a.Pos[0], a.Bool("watch"))
	p.Stop()
	if err != nil {
		return ctx.Fail(err)
	}
	return session.Play(ctx, cfg, t)
}
