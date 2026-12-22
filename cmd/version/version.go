// Package versioncmd is `tchess version`: the build stamp, where it runs from, and whether the
// source it follows has moved on.
//
// Adapting the template: nothing to change. The stamp comes from build.sh's -ldflags, the
// update check from the source repository recorded at install time.
package versioncmd

import (
	"runtime"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/doctor"
	"tailchess/internal/kit/install"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/ui"
	"tailchess/internal/kit/version"
)

var flags = []cli.Flag{
	{Long: "offline", Help: "Do not ask the source repository about updates"},
}

// Result is `version --json`.
type Result struct {
	Name string `json:"name"`
	// Version is the commit the install records (else the stamped one): what updates compare.
	Version string `json:"version"`
	// Release is the newest release tag the build contains, "" for a build with none.
	Release string `json:"release"`
	// Date is the commit's date in UTC (RFC 3339), the same for every build of the commit.
	Date string `json:"date"`
	// Stamped is the commit compiled into the binary, which can differ from Version when the
	// installer recorded the commit it was given.
	Stamped   string            `json:"stamped"`
	GoVersion string            `json:"goVersion"`
	OS        string            `json:"os"`
	Arch      string            `json:"arch"`
	Installed bool              `json:"installed"`
	Root      string            `json:"root"`
	Update    doctor.UpdateInfo `json:"update"`
}

func init() {
	cli.Register(cli.Command{
		Name:    "version",
		Summary: "Show the build and whether an update is available",
		Flags:   flags,
		Details: []string{
			"Prints the commit this binary was built from, where it runs from, and whether",
			"the branch it follows has moved on. The check asks the source repository with",
			"git, at most a few seconds; --offline skips it.",
			"",
			"The version is stamped into the binary at build time, so a copied binary still",
			"knows what it is: the commit, the newest release tag it contains and the commit's",
			"date (not the build's, so two builds of one commit are identical). A build",
			"without the stamp reports \"dev\".",
			"",
			"  " + app.Identity.Name + " version",
			"  " + app.Identity.Name + " version --json --offline",
		},
		Group:  cli.GroupMaintenance,
		Order:  10,
		JSON:   true,
		Result: Result{},
		Run:    run,
	})
}

func run(ctx *app.Context, args []string) int {
	a, err := app.ParseArgs(args, flags)
	if err != nil || len(a.Pos) > 0 {
		return ctx.Usage("version takes only --offline")
	}
	if !ctx.JSON() {
		// The banner first, so the wait for the remote is behind something to read.
		ctx.Out.Banner("")
	}
	res := Result{
		Name:      app.Identity.Name,
		Version:   version.Current(),
		Release:   version.Release(),
		Date:      version.BuildDate(),
		Stamped:   version.Stamped(),
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Installed: install.IsInstalled(),
		Root:      install.Root(),
	}
	res.Update = doctor.CheckUpdate(ctx.Ctx, ctx.Cfg, a.Bool("offline"))
	if ctx.JSON() {
		return ctx.EmitJSON(res)
	}

	out := ctx.Out
	where := res.Root
	if !res.Installed {
		where += ui.StyleDim.Render("  (not the installed copy)")
	}
	rows := [][2]string{
		{"version", ui.StyleBold.Render(res.Version)},
	}
	if res.Release != "" {
		rows = append(rows, [2]string{"release", res.Release})
	}
	if res.Date != "" {
		rows = append(rows, [2]string{"committed", res.Date})
	}
	if res.Stamped != res.Version {
		rows = append(rows, [2]string{"stamped", res.Stamped})
	}
	rows = append(rows,
		[2]string{"platform", res.OS + "/" + res.Arch + "  " + res.GoVersion},
		[2]string{"runs from", where},
	)
	if res.Update.Repo != "" {
		rows = append(rows, [2]string{"source", res.Update.Repo})
	}
	branch := install.SourceName(res.Update.Branch)
	if res.Update.Branch != "" {
		// A branch is the one fact here that explains why this build differs from a
		// colleague's, so it is the one coloured.
		branch = ui.StyleYellow.Render(branch)
	}
	if res.Update.Release {
		branch = "the latest release"
	}
	rows = append(rows, [2]string{"follows", branch})
	if res.Update.Pin != "" {
		rows = append(rows, [2]string{"pinned", ui.StyleYellow.Render(selfcheck.Short(res.Update.Pin))})
	}
	out.Fields(rows)
	out.Plain("")

	u := res.Update
	name := app.Identity.Name
	switch {
	case u.State == string(selfcheck.Pinned):
		out.Note("pinned to %s: no update moves it   back to the default: %s update -f", selfcheck.Short(u.Pin), name)
	case !u.Checked:
		out.Note("update check skipped: %s", u.Reason)
	case u.State == string(selfcheck.Current) && u.Release:
		out.OK("up to date with the latest release")
	case u.State == string(selfcheck.Current):
		out.OK("up to date with %s", install.SourceName(u.Branch))
	case u.State == string(selfcheck.Behind):
		out.Warn("update available: %s → %s   run: %s update", res.Version, selfcheck.Short(u.Remote), name)
	case u.State == string(selfcheck.BranchGone):
		out.Warn("branch %s no longer exists on the remote   back to the default: %s update -f", u.Branch, name)
	default:
		out.Warn("could not check for updates: %s", u.Error)
	}
	return app.ExitOK
}
