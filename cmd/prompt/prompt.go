// Package promptcmd is `tchess prompt`: a short segment for a shell prompt (PS1), saying only
// what is worth a glance on every line. It prints the tool's name with a mark when an update
// is waiting or the followed branch is gone, and nothing at all otherwise.
//
// Adapting the template: change segment to show your tool's own state (a selected profile, a
// login about to expire), from files only.
//
// The rules, because it runs before every prompt: it never touches the network (it reads the
// answer the last update check cached), never asks the terminal anything (the command is Lean,
// so the dispatcher skips its colour query), finishes in a few milliseconds, and prints
// nothing on error: a prompt that shows an error on every line is worse than one that shows
// nothing. Colour is written only for a named shell, wrapped in that shell's zero-width
// markers so line editing still knows where the cursor is.
package promptcmd

import (
	"fmt"
	"os"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/install"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/version"
)

var flags = []cli.Flag{
	{Long: "shell", Arg: "name", Help: "Colour for this shell's prompt: bash, zsh, fish (default plain, no colour)"},
}

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "prompt",
		Summary: "A segment for your shell prompt",
		Flags:   flags,
		Details: []string{
			"Prints \"" + name + " ↑\" when an update is waiting, \"" + name + " !\" when the branch it",
			"follows is gone, and nothing otherwise. It reads the answer the last update check",
			"cached: no network, no terminal queries, nothing printed on error.",
			"",
			"bash (~/.bashrc):",
			"  PS1='$(" + name + " prompt --shell bash)'\"$PS1\"",
			"zsh (~/.zshrc):",
			"  setopt prompt_subst; PROMPT='$(" + name + " prompt --shell zsh)'\"$PROMPT\"",
			"fish (~/.config/fish/functions/fish_prompt.fish, inside fish_prompt):",
			"  " + name + " prompt --shell fish",
			"",
			"The segment ends with a space when it is not empty, so it can go in front of",
			"the rest of the prompt as is. NO_COLOR or --no-color drops the colour.",
		},
		Group: cli.GroupSettings,
		Order: 40,
		Lean:  true,
		Run:   run,
	})
}

func run(ctx *app.Context, args []string) int {
	a, err := app.ParseArgs(args, flags)
	if err != nil || len(a.Pos) > 0 {
		return app.ExitOK
	}
	sh := a.String("shell", "plain")
	colour := sh != "plain" && !ctx.Flags.NoColor && os.Getenv("NO_COLOR") == ""
	text, sgr := segment()
	if text == "" {
		return app.ExitOK
	}
	if colour {
		text = wrap(sh, "\x1b["+sgr+"m") + text + wrap(sh, "\x1b[0m")
	}
	_, _ = fmt.Fprint(ctx.Stdout, text+" ")
	return app.ExitOK
}

// segment is the text and its SGR colour, "" when there is nothing to say.
func segment() (text, sgr string) {
	p, err := install.Resolve()
	if err != nil {
		return "", ""
	}
	if p.Pin() != "" {
		// Pinned by `update -c`: being behind is the point, and a cached answer from before
		// the pin would still say so.
		return "", ""
	}
	snap := selfcheck.Load(p.CacheDir)
	installed := version.ReadRecord(p.Prefix)
	if installed == "" || !selfcheck.Same(snap.Status.Version, installed) {
		// No install, or the cached answer is about another version: say nothing rather
		// than something stale.
		return "", ""
	}
	name := app.Identity.Name
	switch snap.Status.State {
	case selfcheck.Behind:
		return name + " ↑", "33"
	case selfcheck.BranchGone:
		return name + " !", "31"
	}
	return "", ""
}

// wrap marks an escape sequence as taking no width, the way each shell's line editor needs
// to be told: without it the cursor lands in the wrong column once the line is edited. bash
// gets readline's own markers (\001 and \002), not \[ and \]: those are decoded before command
// substitution runs, so in a command's output they would be printed literally.
func wrap(sh, esc string) string {
	switch sh {
	case "bash":
		return "\x01" + esc + "\x02"
	case "zsh":
		return "%{" + esc + "%}"
	}
	return esc
}
