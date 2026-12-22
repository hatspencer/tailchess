// Package purgecmd is `tchess purge`: remove the install, the PATH link and the completion
// lines. Configuration is kept unless --all asks for it to go too.
//
// Adapting the template: nothing to change. It is declared Writes, so the
// dispatcher asks before it runs on a terminal and refuses without --yes anywhere else.
package purgecmd

import (
	"io"
	"os"
	"strings"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/install"
	"tailchess/internal/session"
	"tailchess/internal/store"
)

var flags = []cli.Flag{
	{Long: "all", Help: "Also remove your configuration, cache and saved games", NoComplete: true},
}

func init() {
	cli.Register(cli.Command{
		Name:    "purge",
		Summary: "Uninstall, keeping your configuration unless asked",
		Flags:   flags,
		Details: append(install.PurgeDetails(),
			"",
			"It keeps your saved games too, unless --all is given or you say so when it asks.",
			"",
			"Off a terminal it needs --yes, and then keeps the configuration and the games unless",
			"--all is given too: a script cannot delete your settings by answering a question it",
			"never saw.",
		),
		Group:  cli.GroupMaintenance,
		Order:  40,
		Writes: true,
		Run:    run,
	})
}

func run(ctx *app.Context, args []string) int {
	a, err := app.ParseArgs(args, flags)
	if err != nil || len(a.Pos) > 0 {
		return ctx.Usage("purge takes only --all")
	}
	// The dispatcher has already confirmed (or --yes was given), which answers purge's own
	// "Are you sure?". The second question, about the configuration, is answered by --all,
	// or asked for real on a terminal.
	keepConfig := "n\n"
	if a.Bool("all") {
		keepConfig = "y\n"
	}
	var in io.Reader = strings.NewReader("y\n" + keepConfig)
	if ctx.Terminal && !ctx.Flags.Yes && !a.Bool("all") && ctx.Stdin == io.Reader(os.Stdin) {
		in = io.MultiReader(strings.NewReader("y\n"), os.Stdin)
	}
	if code := install.Purge(ctx.Out, in); code != app.ExitOK {
		return code
	}
	games := a.Bool("all")
	if _, err := os.Stat(store.Dir()); !games && ctx.Terminal && !ctx.Flags.Yes && err == nil {
		// An answer that does not come keeps the games.
		games, _ = ctx.Prompt().YesNo("Remove your saved games in "+store.Dir()+" too?", false)
	}
	if !games {
		return app.ExitOK
	}
	if err := session.RemoveData(ctx.Out); err != nil {
		return ctx.Fail(err)
	}
	return app.ExitOK
}
