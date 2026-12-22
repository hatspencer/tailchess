// Package completioncmd is `tchess completion`: print the script for a shell, or install it
// where that shell looks.
//
// Adapting the template: nothing to change; the scripts are generated from the command table.
package completioncmd

import (
	"fmt"
	"os"
	"path/filepath"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/fsx"
)

func init() {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:        "completion",
		Summary:     "Print or install shell completion",
		Pos:         []cli.Arg{{Name: "shell", Values: shells, Closed: true}},
		Subcommands: map[string]string{"install": "completion-install"},
		Details: []string{
			name + " completion bash            print the bash script",
			name + " completion zsh             the same script, loaded through bashcompinit",
			name + " completion fish            print the fish script",
			name + " completion install <shell> write it where that shell looks",
			"",
			"`" + name + " install` already wires bash and zsh completion; this is for",
			"running from a checkout, for fish, or for putting it somewhere else:",
			"",
			"  " + name + " completion bash > /etc/bash_completion.d/" + name,
		},
		Group: cli.GroupSettings,
		Order: 20,
		Run:   run,
	})
	cli.Register(cli.Command{
		Name:    "completion-install",
		Summary: "Install shell completion where the shell looks",
		Hidden:  true,
		Pos:     []cli.Arg{{Name: "shell", Values: shells, Closed: true}},
		Details: []string{
			"Writes the script to the per-user location the shell loads completions from,",
			"and says what, if anything, is left to do (zsh needs one line in ~/.zshrc).",
		},
		Group: cli.GroupSettings,
		Run: func(ctx *app.Context, args []string) int {
			if len(args) != 1 {
				return ctx.Usage("usage: %s completion install <bash|zsh|fish>", app.Identity.Name)
			}
			return install(ctx, args[0])
		},
	})
}

func shells() []string { return cli.Shells }

func run(ctx *app.Context, args []string) int {
	if len(args) == 0 {
		return ctx.Usage("which shell? choose bash, zsh or fish")
	}
	if len(args) != 1 {
		return ctx.Usage("usage: %s completion <bash|zsh|fish>", app.Identity.Name)
	}
	script, err := cli.CompletionScript(args[0])
	if err != nil {
		return ctx.Usage("%v", err)
	}
	_, _ = fmt.Fprint(ctx.Stdout, script)
	return app.ExitOK
}

func install(ctx *app.Context, shell string) int {
	target, err := cli.CompletionPath(shell)
	if err != nil {
		return ctx.Usage("%v", err)
	}
	script, _ := cli.CompletionScript(shell)
	if err := os.MkdirAll(filepath.Dir(target.Path), 0o755); err != nil {
		return ctx.Fail(err)
	}
	if err := fsx.WriteFile(target.Path, []byte(script), 0o644); err != nil {
		return ctx.Fail(err)
	}
	ctx.Out.OK("wrote %s", target.Path)
	if target.Note != "" {
		ctx.Out.Note("%s", target.Note)
	}
	ctx.Out.Note("open a new shell to pick it up")
	return app.ExitOK
}
