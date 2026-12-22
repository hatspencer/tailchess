// Command tchess is chess for two people over a tailnet, played in the terminal. This file
// only wires things together: it sets the tool's identity, pulls in every command package for
// its init-time registration, and hands the arguments to the dispatcher.
//
// Each command package needs a blank import here: a command that is not imported does not
// exist.
package main

import (
	"os"

	"tailchess/internal/app"
	"tailchess/internal/cli"

	// Every command registers itself from its package's init. The order here does not
	// matter; the help listing orders by group and each command's Order.
	_ "tailchess/cmd/completion"
	_ "tailchess/cmd/config"
	_ "tailchess/cmd/doctor"
	_ "tailchess/cmd/frame"
	_ "tailchess/cmd/games"
	_ "tailchess/cmd/guide"
	_ "tailchess/cmd/help"
	_ "tailchess/cmd/highlights"
	_ "tailchess/cmd/host"
	_ "tailchess/cmd/install"
	_ "tailchess/cmd/join"
	_ "tailchess/cmd/keys"
	_ "tailchess/cmd/ls"
	_ "tailchess/cmd/play"
	_ "tailchess/cmd/prompt"
	_ "tailchess/cmd/purge"
	_ "tailchess/cmd/schema"
	_ "tailchess/cmd/serve"
	_ "tailchess/cmd/setup"
	_ "tailchess/cmd/solo"
	_ "tailchess/cmd/update"
	_ "tailchess/cmd/version"
)

func main() {
	// The identity is already applied by internal/app's init, which runs before any command
	// package's init; calling it again here is a no-op that keeps the order visible.
	app.ApplyIdentity()
	os.Exit(cli.Main(os.Args[1:]))
}
