// Package highlightscmd is `tchess highlights`: the best moves of a saved game. `highlights
// play` shows them on the board, and `highlights export` records that as a GIF.
package highlightscmd

import (
	"slices"
	"strings"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/highlights"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/session"
	"tailchess/internal/store"
	"tailchess/internal/tui/showreel"
)

// Moment is one of the best moves.
type Moment struct {
	// Ply is the place of the move in the game, 1 for the first move of White.
	Ply    int     `json:"ply"`
	Number string  `json:"number"`
	SAN    string  `json:"san"`
	By     string  `json:"by"`
	Kind   string  `json:"kind"`
	Note   string  `json:"note"`
	Score  float64 `json:"score"`
}

// Result is the --json document.
type Result struct {
	ID      string   `json:"id"`
	White   string   `json:"white"`
	Black   string   `json:"black"`
	Result  string   `json:"result"`
	Moments []Moment `json:"moments"`
}

const maxTop = 20

var (
	flagTop   = cli.Flag{Long: "top", Arg: "n", Help: "The number of moves, 1 to 20; 5 without it"}
	flagSpeed = cli.Flag{Long: "speed", Arg: "speed", Help: "How fast the reel plays: " + strings.Join(showreel.Speeds(), ", ")}

	listFlags = []cli.Flag{flagTop}
	playFlags = []cli.Flag{flagTop, flagSpeed,
		{Long: "loop", Help: "Play again until a key ends it"},
		{Long: "moments", Arg: "list", Help: "Play these moves and do not search: PLY:LEAD:NOTE;..."}}
)

func init() {
	name := app.Identity.Name
	id := []cli.Arg{{Name: "id", Values: ids}}
	cli.Register(cli.Command{
		Name:    "highlights",
		Summary: "Show the best moves of a saved game",
		Pos:     id,
		Flags:   listFlags,
		Details: []string{
			"  " + name + " highlights <id>          the list",
			"  " + name + " highlights play <id>     the moves on the board, one after the other",
			"  " + name + " highlights export <id>   the same as a GIF, recorded with VHS",
			"",
			"The computer looks for sacrifices, mates, tactics and comebacks. This takes about two",
			"seconds. The start of an id is enough: " + name + " games shows the ids.",
		},
		Subcommands: map[string]string{"play": "highlights-play", "export": "highlights-export"},
		Group:       cli.GroupPlay,
		Order:       73,
		JSON:        true,
		Result:      Result{},
		Run:         list,
	})
	cli.Register(cli.Command{
		Name:    "highlights-play",
		Summary: "Play the best moves of a saved game on the board",
		Pos:     id,
		Flags:   playFlags,
		Details: []string{
			"The reel plays one time and then ends. space stops and continues it, the left and right",
			"arrows go to another move, and q leaves.",
			"",
			"--moments is for a recording, and also hides the line of the keys.",
		},
		Group:       cli.GroupPlay,
		Order:       74,
		Hidden:      true,
		Interactive: true,
		Run:         play,
	})
	registerExport(id)
}

// ids completes the ID of a saved game that has a move.
func ids() []string {
	var out []string
	games, _ := store.Default().List()
	for _, g := range games {
		if g.Err == nil && g.Ply > 0 {
			out = append(out, g.ID)
		}
	}
	return out
}

// request is what the command line asks for.
type request struct {
	args  app.Args
	id    string
	snap  *match.Snapshot
	top   int
	speed showreel.Speed
}

// read parses the arguments and reads the saved game.
func read(ctx *app.Context, args []string, flags []cli.Flag) (r request, err error) {
	usage := func(format string, a ...any) *app.Error {
		return app.Errorf(app.CodeUsage, app.ExitUsage, format, a...)
	}
	a, err := app.ParseArgs(args, flags)
	if err != nil {
		return r, usage("%v", err)
	}
	if len(a.Pos) != 1 {
		return r, usage("%s takes the id of one saved game", strings.Replace(ctx.Command, "-", " ", 1)).
			WithHint("the saved games: %s games", app.Identity.Name)
	}
	r = request{args: a, speed: showreel.Speed(a.String(flagSpeed.Long, string(showreel.Normal)))}
	if r.top, err = a.Int(flagTop.Long, highlights.DefaultTop); err != nil || r.top < 1 || r.top > maxTop {
		return r, usage("--top is a number from 1 to %d", maxTop)
	}
	if !slices.Contains(showreel.Speeds(), string(r.speed)) {
		return r, usage("--speed is one of %s", strings.Join(showreel.Speeds(), ", "))
	}
	r.id, r.snap, err = session.SavedGame(a.Pos[0])
	return r, err
}

func documents(found []highlights.Moment) []Moment {
	out := make([]Moment, len(found))
	for i, m := range found {
		out[i] = Moment{Ply: m.Ply + 1, Number: m.Number, SAN: m.SAN, By: m.By.String(), Kind: string(m.Kind), Note: m.Note, Score: m.Score}
	}
	return out
}

func list(ctx *app.Context, args []string) int {
	r, err := read(ctx, args, listFlags)
	if err != nil {
		return ctx.Fail(err)
	}
	found, err := session.Highlights(ctx.Ctx, r.snap, r.top)
	if err != nil {
		return ctx.Fail(err)
	}
	res := Result{ID: r.id, White: r.snap.Seats[0].Name, Black: r.snap.Seats[1].Name, Result: r.snap.Result.String(), Moments: documents(found)}
	if ctx.JSON() {
		return ctx.EmitJSON(res)
	}
	if len(found) == 0 {
		ctx.Out.Info("%s has no moves yet, so it has no highlights", r.id)
		return app.ExitOK
	}
	rows := make([][]string, len(res.Moments))
	for i, m := range res.Moments {
		rows[i] = []string{ui.StyleBold.Render(m.Number + " " + m.SAN), ui.StyleDim.Render(m.Kind), m.Note}
	}
	ctx.Out.Listing(rows)
	return app.ExitOK
}

func play(ctx *app.Context, args []string) int {
	r, err := read(ctx, args, playFlags)
	if err != nil {
		return ctx.Fail(err)
	}
	if len(r.snap.Moves) == 0 {
		ctx.Out.Info("%s has no moves yet, so it has no highlights", r.id)
		return app.ExitOK
	}
	o := session.ReelOptions(ctx.Ctx, ctx.Cfg)
	o.Snap, o.Speed, o.Loop, o.Hints = r.snap, r.speed, r.args.Bool("loop"), !r.args.Has("moments")
	if r.args.Has("moments") {
		if o.Moments, err = showreel.Decode(r.snap, r.args.String("moments", "")); err != nil {
			return ctx.Fail(app.Errorf(app.CodeUsage, app.ExitUsage, "--moments: %v", err))
		}
	} else {
		o.Load = session.LoadMoments(r.snap, r.top)
	}
	if err := session.NeedTerminal(ctx, "the list prints without one: "+app.Identity.Name+" highlights "+r.id); err != nil {
		return ctx.Fail(err)
	}
	m := showreel.New(o)
	err = session.RunProgram(ctx.Ctx, m)
	switch out := m.Outcome(); {
	case prompt.Cancelled(err) || err == nil && out.Quit:
		return app.ExitInterrupted
	case err != nil:
		return ctx.Fail(err)
	case out.Err != nil:
		return ctx.Fail(out.Err)
	}
	return app.ExitOK
}
