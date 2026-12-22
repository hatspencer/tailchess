// Package lscmd is `tchess ls`: the games that run on the tailnet now.
package lscmd

import (
	"fmt"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/netplay"
	"tailchess/internal/session"
)

var flags = []cli.Flag{session.FlagPort}

// scan is replaced in tests.
var scan = netplay.Scan

// Game is one game that answered.
type Game struct {
	Host       string  `json:"host"`
	Address    string  `json:"address"`
	Self       bool    `json:"self"`
	ID         string  `json:"id,omitempty"`
	Format     string  `json:"format,omitempty"`
	White      string  `json:"white,omitempty"`
	Black      string  `json:"black,omitempty"`
	Players    int     `json:"players"`
	Mode       string  `json:"mode,omitempty"`
	Time       string  `json:"time,omitempty"`
	Phase      string  `json:"phase,omitempty"`
	Ply        int     `json:"ply"`
	Round      int     `json:"round,omitempty"`
	Rounds     int     `json:"rounds,omitempty"`
	Spectators int     `json:"spectators"`
	SeatFree   bool    `json:"seatFree"`
	PingMS     float64 `json:"pingMs"`
	Path       string  `json:"path,omitempty"`
	Error      string  `json:"error,omitempty"`
}

// Result is the --json document.
type Result struct {
	Port int `json:"port"`
	// Warning says why the list can be incomplete.
	Warning string `json:"warning,omitempty"`
	Games   []Game `json:"games"`
}

func init() {
	cli.Register(cli.Command{
		Name:    "ls",
		Summary: "List the games on your tailnet",
		Flags:   flags,
		Details: []string{
			"Asks this machine and each peer that is online. A game on another port than yours",
			"does not show: give its port with --port.",
		},
		Group:  cli.GroupPlay,
		Order:  60,
		JSON:   true,
		Result: Result{},
		Run:    run,
	})
}

func run(ctx *app.Context, args []string) int {
	a, err := app.ParseArgs(args, flags)
	if err != nil || len(a.Pos) > 0 {
		return ctx.Usage("ls takes only --port")
	}
	cfg, err := session.Settings(ctx.Cfg, a)
	if err != nil {
		return ctx.Fail(err)
	}
	port := cfg.Port()
	found, err := scan(ctx.Ctx, port)
	if ctx.Ctx.Err() != nil {
		return app.ExitInterrupted
	}
	res := Result{Port: port, Games: []Game{}}
	if err != nil {
		res.Warning = err.Error()
	}
	for _, f := range found {
		i := f.Info
		res.Games = append(res.Games, Game{Host: f.Host, Address: fmt.Sprintf("%s:%d", f.Addr, f.Port), Self: f.Self, ID: i.ID,
			Format: i.Format, White: i.White, Black: i.Black, Players: i.Players, Mode: i.Mode, Time: i.Time, Phase: string(i.Phase),
			Ply: i.Ply, Round: i.Round, Rounds: i.Rounds, Spectators: i.Spectators, SeatFree: i.SeatFree,
			PingMS: float64(f.Ping.Microseconds()) / 1000, Path: f.Path, Error: f.Err})
	}
	if ctx.JSON() {
		return ctx.EmitJSON(res)
	}
	if res.Warning != "" {
		ctx.Out.Warn("%s", res.Warning)
	}
	if len(found) == 0 {
		ctx.Out.Info("no game on port %d", port)
		ctx.Out.Note("to host one: %s host", app.Identity.Name)
		return app.ExitOK
	}
	var rows [][]string
	for n, f := range found {
		g := res.Games[n]
		host := g.Host
		if g.Self {
			host += ui.StyleDim.Render(" (this machine)")
		}
		what, seat := netplay.Describe(f.Info), "watch"
		switch {
		case f.Err != "":
			what, seat = ui.StyleYellow.Render(f.Err), ""
		case g.SeatFree:
			seat = ui.StyleGreen.Render("seat free")
		case f.Info.Phase == match.PhaseOver:
			seat = "over"
		}
		rows = append(rows, []string{host, g.Address, what, seat, ui.StyleDim.Render(f.Ping.Round(time.Millisecond).String() + " " + f.Path)})
	}
	ctx.Out.Listing(rows)
	ctx.Out.Note("to join one: %s join <address>", app.Identity.Name)
	return app.ExitOK
}
