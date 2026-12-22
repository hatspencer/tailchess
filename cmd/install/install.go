// Package installcmd is `tchess install`: copy this binary into the per-user prefix, link it
// into PATH and wire shell completion. The work is done by internal/kit/install.
//
// Adapting the template: nothing to change here; the prefix and the notes printed afterwards
// are set in internal/app/identity.go.
package installcmd

import (
	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/install"
)

func init() {
	cli.Register(cli.Command{
		Name:    "install",
		Summary: "Install this binary for your user and put it on PATH",
		Flags: []cli.Flag{
			{Long: "force", Short: "f", Help: "Reinstall even when the version is unchanged"},
			{Long: "no-rc", Help: "Do not touch any shell rc file"},
		},
		Details: install.InstallDetails(),
		Group:   cli.GroupMaintenance,
		Order:   20,
		Run: func(ctx *app.Context, args []string) int {
			o, err := install.ParseInstallArgs(args)
			if err != nil {
				return ctx.Usage("%v", err)
			}
			return install.Install(ctx.Out, o)
		},
	})
}
