// Registry invariants: the rules every command entry keeps, so the help listing stays
// readable and no command can quietly skip the confirmation gate.
//
// Adapting the template: when you add a command, add it to commands below, and to writers if
// it changes or deletes anything. The test failing on a new command is the point: it makes
// "does this need confirmation?" a decision rather than a default.
package main

import (
	"slices"
	"strings"
	"testing"

	"tailchess/internal/cli"
)

// commands is every registered command. Pinned so a command lost from main.go's imports
// fails here rather than vanishing.
var commands = []string{
	"completion",
	"config",
	"doctor",
	"frame",
	"games",
	"guide",
	"help",
	"highlights",
	"host",
	"install",
	"join",
	"keys",
	"ls",
	"play",
	"prompt",
	"purge",
	"schema",
	"serve",
	"setup",
	"solo",
	"update",
	"version",
}

// writers are the commands declared Writes: the dispatcher confirms before running them.
var writers = []string{"games-delete", "highlights-export", "purge"}

const (
	summaryBudget = 60
	sketchBudget  = 24
)

func TestTheCommandSetIsPinned(t *testing.T) {
	if got := cli.Table.Names(); !slices.Equal(got, commands) {
		t.Errorf("registered %v\nwant       %v", got, commands)
	}
	if got := cli.Table.Writers(); !slices.Equal(got, writers) {
		t.Errorf("Writes declared by %v, want %v", got, writers)
	}
}

func TestEveryEntryIsWellFormed(t *testing.T) {
	groups := cli.Table.Groups()
	for _, c := range cli.Table.All() {
		if c.Summary == "" || len(c.Summary) > summaryBudget || strings.Contains(c.Summary, "\n") {
			t.Errorf("%s: summary must be one line of at most %d chars: %q", c.Name, summaryBudget, c.Summary)
		}
		if strings.HasSuffix(c.Summary, ".") {
			t.Errorf("%s: summary ends with a full stop", c.Name)
		}
		if s := c.Sketch(); len(s) > sketchBudget {
			t.Errorf("%s: args sketch %q is longer than %d", c.Name, s, sketchBudget)
		}
		if !c.Hidden && !slices.Contains(groups, c.Group) {
			t.Errorf("%s: group %q is not one of %v", c.Name, c.Group, groups)
		}
		if c.JSON && c.Result == nil {
			t.Errorf("%s: supports --json but declares no Result type for its schema", c.Name)
		}
		if len(c.HelpLines()) == 0 {
			t.Errorf("%s: no help text", c.Name)
		}
		if c.Run == nil {
			t.Errorf("%s: no Run", c.Name)
		}
	}
}

func TestNamesAndAliasesAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, n := range append(cli.Table.Names(), cli.Table.Aliases()...) {
		if seen[n] {
			t.Errorf("%q is both a name and an alias, or two aliases", n)
		}
		seen[n] = true
	}
	for _, a := range cli.Table.Aliases() {
		if cli.Table.Lookup(a) == nil {
			t.Errorf("alias %q resolves to nothing", a)
		}
	}
}

// A command's own flag must not share a spelling with a global flag: the dispatcher takes
// the global wherever it appears, so the command's would silently never arrive.
func TestNoCommandFlagShadowsAGlobal(t *testing.T) {
	globals := map[string]bool{"json": true, "quiet": true, "q": true, "yes": true, "y": true,
		"no-color": true, "no-anim": true, "theme": true, "config": true, "help": true, "h": true, "version": true}
	for _, c := range cli.Table.All() {
		for _, f := range c.Flags {
			if globals[f.Long] || globals[f.Short] {
				t.Errorf("%s: flag --%s/-%s collides with a global flag", c.Name, f.Long, f.Short)
			}
		}
	}
}
