// Package doctorcmd is `tchess doctor`: every check, one report, a verdict. Only a failed check
// sets a non-zero exit code, so `tchess doctor && next-step` stays usable.
//
// Adapting the template: the checks live in internal/doctor; this file only wires flags.
package doctorcmd

import (
	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/doctor"
	"tailchess/internal/netplay"
)

var flags = []cli.Flag{
	{Long: "offline", Help: "Skip the checks that need the network"},
}

func init() {
	doctor.ProbeGame = netplay.ProbeGame
	cli.Register(cli.Command{
		Name:    "doctor",
		Summary: "Check this machine and explain anything wrong",
		Flags:   flags,
		Details: []string{
			"Runs every check and prints one line per finding:",
			"",
			"  ● pass    ● warn    ● fail    ○ skipped (did not run, which is not a pass)",
			"",
			"Problems carry a hint and, where there is one, the exact command that fixes",
			"them. Only a failed check makes the exit code non-zero; warnings never do.",
			"--quiet prints only what needs attention; --json emits the same findings.",
			"",
			"  " + app.Identity.Name + " doctor",
			"  " + app.Identity.Name + " doctor --quiet --offline",
		},
		Group:  cli.GroupStart,
		Order:  20,
		JSON:   true,
		Result: doctor.Document{},
		Run:    run,
	})
}

func run(ctx *app.Context, args []string) int {
	a, err := app.ParseArgs(args, flags)
	if err != nil || len(a.Pos) > 0 {
		return ctx.Usage("doctor takes only --offline")
	}
	report := doctor.Run(ctx, doctor.Options{Offline: a.Bool("offline")})
	if ctx.JSON() {
		if code := ctx.EmitJSON(doctor.Doc(report)); code != 0 {
			return code
		}
		return report.ExitCode()
	}
	doctor.Render(ctx.Out, report, ctx.Flags.Quiet)
	return report.ExitCode()
}
