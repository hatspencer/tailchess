// Package updatecmd is `tchess update`: rebuild from the recorded source and reinstall, if the
// branch this install follows has moved on. The work is done by internal/kit/install.
//
// Adapting the template: nothing to change. The `branch` setting is honoured here, so a team
// can name a branch in the config file instead of on every command line; a commit pinned with
// -c outranks it until -f or -b.
package updatecmd

import (
	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/install"
)

func init() {
	cli.Register(cli.Command{
		Name:    "update",
		Summary: "Update to the latest build of the branch you follow",
		Flags: []cli.Flag{
			{Long: "force", Short: "f", Help: "Rebuild from the default branch even if up to date"},
			{Long: "branch", Short: "b", Arg: "branch", Help: "Install that branch, and keep following it"},
			{Long: "commit", Short: "c", Arg: "commit", Help: "Install that commit of the default branch, and stay pinned to it"},
		},
		Details: install.UpdateDetails(),
		Group:   cli.GroupMaintenance,
		Order:   30,
		Run:     run,
	})
}

func run(ctx *app.Context, args []string) int {
	o, err := install.ParseUpdateArgs(args)
	if err != nil {
		return ctx.Usage("%v", err)
	}
	// The `branch` setting stands in for -b when no flag says otherwise, and only when it
	// differs from what the install already follows, so an update that would change nothing
	// does not force a rebuild. Neither -c nor a recorded pin is overridden by it.
	if v := ctx.Cfg.Value("branch"); !o.BranchSet && !o.Force && o.Commit == "" && v.Value != "" {
		recorded, pinned := "", ""
		if paths, err := install.Resolve(); err == nil {
			recorded, pinned = paths.Branch(), paths.Pin()
		}
		if pinned == "" && v.Value != recorded {
			o.Branch, o.BranchSet = v.Value, true
			ctx.Out.Note("following branch %s from the branch setting (%s)", v.Value, v.Source)
		}
	}
	return install.Update(ctx.Out, o)
}
