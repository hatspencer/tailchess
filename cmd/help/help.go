// Package helpcmd is `tchess help [command]`: the grouped listing, or one command in detail.
//
// Adapting the template: nothing to change; the text comes from the command table.
package helpcmd

import (
	"tailchess/internal/app"
	"tailchess/internal/cli"
)

func init() {
	cli.Register(cli.Command{
		Name:    "help",
		Summary: "List the commands, or explain one",
		Pos:     []cli.Arg{{Name: "command", Optional: true, Values: func() []string { return cli.Table.Names() }}},
		Details: []string{
			"With no argument, lists every command by group with the global flags.",
			"With a command name, prints its usage, options and the values it accepts.",
			"",
			"  " + app.Identity.Name + " help config",
			"  " + app.Identity.Name + " config --help      the same",
		},
		Group: cli.GroupStart,
		Order: 90,
		Run:   func(ctx *app.Context, args []string) int { return cli.Help(ctx, args) },
	})
}
