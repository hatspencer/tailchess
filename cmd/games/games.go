// Package gamescmd is `tchess games`: the saved games and tournaments. `games export` prints
// the moves of one, and `games delete` removes one.
package gamescmd

import (
	"fmt"
	"strings"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/ui"
	"tailchess/internal/session"
	"tailchess/internal/store"
)

// Game is one saved game.
type Game struct {
	ID       string    `json:"id"`
	White    string    `json:"white,omitempty"`
	Black    string    `json:"black,omitempty"`
	Mode     string    `json:"mode,omitempty"`
	Ply      int       `json:"ply"`
	Turn     string    `json:"turn,omitempty"`
	InCheck  bool      `json:"inCheck"` // the side to move is in check; false in a finished game
	Result   string    `json:"result,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Finished bool      `json:"finished"`
	VsBot    bool      `json:"vsBot"`
	Updated  time.Time `json:"updated"`
	Error    string    `json:"error,omitempty"`
}

// Tournament is one saved tournament.
type Tournament struct {
	ID       string    `json:"id"`
	Format   string    `json:"format,omitempty"`
	Mode     string    `json:"mode,omitempty"`
	Players  int       `json:"players"`
	Round    int       `json:"round"`
	Rounds   int       `json:"rounds"`
	Winner   string    `json:"winner,omitempty"`
	Finished bool      `json:"finished"`
	Updated  time.Time `json:"updated"`
	Error    string    `json:"error,omitempty"`
}

// Result is the --json document.
type Result struct {
	Dir         string       `json:"dir"`
	Games       []Game       `json:"games"`
	Tournaments []Tournament `json:"tournaments"`
}

func init() {
	name := app.Identity.Name
	id := []cli.Arg{{Name: "id", Values: ids}}
	cli.Register(cli.Command{
		Name:    "games",
		Summary: "List your saved games and tournaments",
		Details: []string{
			"  " + name + " games                 the list, the newest first",
			"  " + name + " games export <id>     the moves as PGN, on stdout",
			"  " + name + " games delete <id>     remove one",
			"",
			"The start of an id is enough. To continue an unfinished one: " + name + " host --resume <id>,",
			"or " + name + " solo --resume <id> against the computer.",
		},
		Subcommands: map[string]string{"export": "games-export", "delete": "games-delete"},
		Group:       cli.GroupPlay,
		Order:       70,
		JSON:        true,
		Result:      Result{},
		Run:         list,
	})
	cli.Register(cli.Command{
		Name:    "games-export",
		Summary: "Print a saved game as PGN",
		Pos:     id,
		Details: []string{
			"PGN is what other chess programs read:",
			"",
			"  " + name + " games export 0abc > game.pgn",
			"",
			"For a tournament, it prints each finished game.",
		},
		Group:  cli.GroupPlay,
		Order:  71,
		Hidden: true,
		Run:    export,
	})
	cli.Register(cli.Command{
		Name:    "games-delete",
		Summary: "Delete a saved game or tournament",
		Pos:     id,
		Details: []string{"The finished games of a tournament stay when you delete the tournament."},
		Group:   cli.GroupPlay,
		Order:   72,
		Hidden:  true,
		Writes:  true,
		Run:     remove,
	})
}

// ids completes the id of a saved game.
func ids() []string {
	var out []string
	s := store.Default()
	tournaments, _ := s.ListTournaments()
	for _, t := range tournaments {
		out = append(out, t.ID)
	}
	games, _ := s.List()
	for _, g := range games {
		out = append(out, g.ID)
	}
	return out
}

func message(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func list(ctx *app.Context, args []string) int {
	if len(args) > 0 {
		return ctx.Usage("games takes no arguments, or: export <id>, delete <id>")
	}
	s := store.Default()
	games, err := s.List()
	if err != nil {
		return ctx.Fail(err)
	}
	tournaments, err := s.ListTournaments()
	if err != nil {
		return ctx.Fail(err)
	}
	res := Result{Dir: store.Dir(), Games: []Game{}, Tournaments: []Tournament{}}
	for _, g := range games {
		res.Games = append(res.Games, Game{ID: g.ID, White: g.White, Black: g.Black, Mode: g.Mode, Ply: g.Ply, Turn: g.Turn, InCheck: g.InCheck,
			Result: g.Result, Reason: g.Reason, Finished: g.Finished, VsBot: g.VsBot, Updated: g.Updated, Error: message(g.Err)})
	}
	for _, t := range tournaments {
		res.Tournaments = append(res.Tournaments, Tournament{ID: t.ID, Format: t.Format, Mode: t.Mode, Players: t.Players,
			Round: t.Round, Rounds: t.Rounds, Winner: t.Winner, Finished: t.Finished, Updated: t.Updated, Error: message(t.Err)})
	}
	if ctx.JSON() {
		return ctx.EmitJSON(res)
	}
	if len(res.Games)+len(res.Tournaments) == 0 {
		ctx.Out.Info("no saved games yet")
		return app.ExitOK
	}
	date := func(t time.Time) string { return ui.StyleDim.Render(t.Local().Format("2006-01-02 15:04")) }
	var rows [][]string
	for _, t := range res.Tournaments {
		state := fmt.Sprintf("round %d of %d", t.Round, t.Rounds)
		switch {
		case t.Error != "":
			rows = append(rows, []string{t.ID, ui.StyleRed.Render(t.Error), "", "", date(t.Updated)})
			continue
		case t.Winner != "":
			state = t.Winner + " won"
		case t.Finished:
			state = "over"
		}
		rows = append(rows, []string{t.ID, fmt.Sprintf("%s, %d players", t.Format, t.Players), t.Mode, state, date(t.Updated)})
	}
	for _, g := range res.Games {
		if g.Error != "" {
			rows = append(rows, []string{g.ID, ui.StyleRed.Render(g.Error), "", "", date(g.Updated)})
			continue
		}
		state := fmt.Sprintf("move %d, %s to move", g.Ply/2+1, g.Turn)
		if g.InCheck {
			state += ", " + g.Turn + " is in check"
		}
		state = ui.StyleGreen.Render(state)
		if g.Finished {
			state = strings.TrimSpace(g.Result + " " + g.Reason)
		}
		rows = append(rows, []string{g.ID, g.White + " vs " + g.Black, g.Mode, state, date(g.Updated)})
	}
	ctx.Out.Listing(rows)
	return app.ExitOK
}

// one is the saved game that the arguments name.
func one(ctx *app.Context, args []string) (saved session.Saved, code int) {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return saved, ctx.Usage("%s takes the id of one saved game", strings.Replace(ctx.Command, "-", " ", 1))
	}
	saved, err := session.Find(store.Default(), args[0])
	if err != nil {
		return saved, ctx.Fail(err)
	}
	return saved, app.ExitOK
}

func export(ctx *app.Context, args []string) int {
	saved, code := one(ctx, args)
	if code != app.ExitOK {
		return code
	}
	s := store.Default()
	want := []string{saved.ID}
	if saved.Tournament {
		want = nil
		games, err := s.List()
		if err != nil {
			return ctx.Fail(err)
		}
		// The list has the newest first, and a file of games reads from the first one on.
		for i := len(games) - 1; i >= 0; i-- {
			if strings.HasPrefix(games[i].ID, saved.ID) {
				want = append(want, games[i].ID)
			}
		}
		if len(want) == 0 {
			return ctx.Fail(app.Errorf(app.CodeNotFound, app.ExitFailure, "no game of %s is finished yet", saved.ID))
		}
	}
	for i, id := range want {
		text, err := s.PGN(id)
		if err != nil {
			return ctx.Fail(err)
		}
		if i > 0 {
			text = "\n" + text
		}
		ctx.Out.Raw(strings.TrimSuffix(text, "\n") + "\n")
	}
	return app.ExitOK
}

func remove(ctx *app.Context, args []string) int {
	saved, code := one(ctx, args)
	if code != app.ExitOK {
		return code
	}
	if err := session.Delete(saved.ID); err != nil {
		return ctx.Fail(err)
	}
	ctx.Out.OK("deleted %s", saved.ID)
	return app.ExitOK
}
