// Completion: the scripts generated from the command table, and where each shell looks for
// them.
//
// Adapting the template: nothing to change; the scripts follow the table and the globals.
package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"tailchess/internal/app"
	"tailchess/internal/kit/completion"
)

// CompletionSpec is what the scripts are generated from: the table and the global flags.
func CompletionSpec() completion.Spec[*app.Context] {
	var gs []completion.Global
	for _, g := range globals {
		cg := completion.Global{Long: g.Long, Short: g.Short, Help: g.Help, Directory: g.Path}
		if g.Arg != "" && !g.Path {
			cg.Values = g.Values
			if cg.Values == nil {
				cg.Values = func() []string { return nil }
			}
		}
		gs = append(gs, cg)
	}
	return completion.Spec[*app.Context]{Name: app.Identity.Name, Table: Table, Globals: gs}
}

// BashCompletion is the bash script, which zsh also loads through bashcompinit.
func BashCompletion() string { return completion.Bash(CompletionSpec()) }

// FishCompletion is the fish script.
func FishCompletion() string { return completion.Fish(CompletionSpec()) }

// Shells are the shells a script can be generated for.
var Shells = []string{"bash", "zsh", "fish"}

// CompletionScript is the script for one shell.
func CompletionScript(shell string) (string, error) {
	switch shell {
	case "bash", "zsh":
		return BashCompletion(), nil
	case "fish":
		return FishCompletion(), nil
	}
	return "", fmt.Errorf("no completion for %q: choose bash, zsh or fish", shell)
}

// CompletionTarget is where a shell picks a completion script up, and what else, if anything,
// the user has to do.
type CompletionTarget struct {
	Shell string
	Path  string
	// Note is the one manual step left, "" when the shell finds the file on its own.
	Note string
}

// CompletionPath is the conventional per-user location for shell's script:
//
//	bash  $XDG_DATA_HOME/bash-completion/completions/<tool>   loaded on demand by bash-completion
//	zsh   $XDG_DATA_HOME/<tool>/completion.zsh                 sourced from ~/.zshrc
//	fish  $XDG_CONFIG_HOME/fish/completions/<tool>.fish        loaded on demand by fish
//
// zsh gets a sourced file rather than one on $fpath, because the script is the bash one run
// through bashcompinit, and an $fpath entry must be a native #compdef function.
func CompletionPath(shell string) (CompletionTarget, error) {
	name := app.Identity.Name
	data := xdgDir("XDG_DATA_HOME", ".local", "share")
	conf := xdgDir("XDG_CONFIG_HOME", ".config")
	switch shell {
	case "bash":
		p := filepath.Join(data, "bash-completion", "completions", name)
		return CompletionTarget{Shell: shell, Path: p,
			Note: "loaded by the bash-completion package; without it, add to ~/.bashrc: source " + p}, nil
	case "zsh":
		p := filepath.Join(data, name, "completion.zsh")
		return CompletionTarget{Shell: shell, Path: p, Note: "add to ~/.zshrc: source " + p}, nil
	case "fish":
		return CompletionTarget{Shell: shell, Path: filepath.Join(conf, "fish", "completions", name+".fish")}, nil
	}
	return CompletionTarget{}, fmt.Errorf("no completion for %q: choose bash, zsh or fish", shell)
}

func xdgDir(env string, fallback ...string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(append([]string{home}, fallback...)...)
}
