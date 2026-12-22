// Package keyscmd is `tchess keys`: the keys of the game screen, as text.
package keyscmd

import (
	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/ui"
	"tailchess/internal/tui/menu"
)

// Key is one row of the list.
type Key struct {
	Group string `json:"group"`
	Keys  string `json:"keys"`
	Does  string `json:"does"`
}

// Result is the --json document.
type Result struct {
	Keys []Key `json:"keys"`
}

func init() {
	cli.Register(cli.Command{
		Name:    "keys",
		Summary: "The keys of the game and of the tournament lobby",
		Details: []string{"In a game, ? shows the same list."},
		Group:   cli.GroupPlay,
		Order:   80,
		JSON:    true,
		Result:  Result{},
		Run:     run,
	})
}

func run(ctx *app.Context, args []string) int {
	if len(args) > 0 {
		return ctx.Usage("keys takes no arguments")
	}
	var res Result
	for _, list := range [][]menu.KeyRow{menu.GameKeys, menu.LobbyKeys} {
		for _, k := range list {
			res.Keys = append(res.Keys, Key(k))
		}
	}
	if ctx.JSON() {
		return ctx.EmitJSON(res)
	}
	var rows [][]string
	last := ""
	for _, k := range res.Keys {
		group := ""
		if k.Group != last {
			group, last = k.Group, k.Group
		}
		rows = append(rows, []string{ui.StyleDim.Render(group), ui.StyleBold.Render(k.Keys), k.Does})
	}
	ctx.Out.Listing(rows)
	return app.ExitOK
}
