// The command table. Commands register themselves from init, so the dispatcher, the help
// listing, the completion scripts and the interactive shell's command list all derive from one
// table and cannot drift apart.
//
// Adapting the template: rename or add groups below (their order is the help's reading order),
// and add aliases for names you retire so muscle memory and old scripts keep working.
package cli

import (
	"sync"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/registry"
)

// Command, Arg, Flag and Group are the kit's registry types bound to this tool's context.
type (
	Command = registry.Command[*app.Context]
	Arg     = registry.Arg
	Flag    = registry.Flag
	Group   = registry.Group
)

// Table is the tool's one command table.
var Table = registry.New[*app.Context]()

// The help groups, in print order. A reading order rather than alphabetical: what a newcomer
// runs first comes first.
const (
	GroupPlay        Group = "Playing"
	GroupStart       Group = "Getting started"
	GroupSettings    Group = "Settings"
	GroupMaintenance Group = "Maintenance"
)

func init() {
	// A tool with no animation (the layout decision) has no setting for it. This runs before
	// the init of each command package, because each of them imports this package.
	if app.Layout.Animation == app.AnimationNone {
		config.Remove(app.AnimationSetting)
	}
	Table.SetGroups(GroupPlay, GroupStart, GroupSettings, GroupMaintenance)
	Table.SetAliases(map[string]string{
		"settings":  "config",
		"uninstall": "purge",
		"check":     "doctor",
	})
	// The installer writes the bash completion script beside the binary; the script is
	// generated from this table, so the hook is set here rather than in main.
	app.SetCompletion(BashCompletion)
}

// Register adds a command. Call it from the command package's init.
func Register(c Command) { Table.Register(c) }

var (
	bareMu   sync.Mutex
	bareName = app.Layout.Bare
)

// ClaimBare names the command a bare `tchess` runs when a person is at a terminal. The
// layout decision (app.Layout.Bare) is the value at start-up, so a command does not claim it
// for itself. Empty prints the usage. Piped or in CI a bare invocation always prints the
// usage, which is what scripts and `tchess | grep` rely on.
func ClaimBare(name string) {
	bareMu.Lock()
	bareName = name
	bareMu.Unlock()
}

// Bare is the command a bare `tchess` runs at a terminal, "" for the usage.
func Bare() string { return bareCommand() }

func bareCommand() string {
	bareMu.Lock()
	defer bareMu.Unlock()
	return bareName
}
