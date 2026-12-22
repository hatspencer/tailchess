package highlightscmd

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/board"
	"tailchess/internal/cli"
	"tailchess/internal/config"
	"tailchess/internal/highlights"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
	"tailchess/internal/reel"
	"tailchess/internal/session"
	"tailchess/internal/store"
	"tailchess/internal/tui/showreel"
)

// Export is the --json document of `highlights export`.
type Export struct {
	ID      string   `json:"id"`
	Out     string   `json:"out"`
	Seconds float64  `json:"seconds"` // how long the reel plays
	Moments []Moment `json:"moments"`
}

// The terminal of a recording: squares of eight by four cells, with the caption beside them.
const (
	defaultCols = 104
	defaultRows = 36
)

var formats = []string{".gif", ".mp4", ".webm"}

var exportFlags = []cli.Flag{
	{Long: "out", Short: "o", Arg: "file", Help: "The file: .gif, .mp4 or .webm; without it, a GIF in this directory"},
	flagTop, flagSpeed,
	{Long: "board-theme", Arg: "theme", Help: "Colours of the board: " + strings.Join(config.BoardThemes, ", ")},
	{Long: "cols", Arg: "n", Help: "Columns of the terminal in the picture; 104 without it"},
	{Long: "rows", Arg: "n", Help: "Rows of the terminal in the picture; 36 without it"},
}

// Recorder is what records a tape. A test replaces it.
var Recorder = struct {
	Available func() (string, bool)
	Export    func(context.Context, reel.TapeOptions, io.Writer, io.Writer) error
}{reel.Available, reel.Export}

func registerExport(id []cli.Arg) {
	name := app.Identity.Name
	cli.Register(cli.Command{
		Name:    "highlights-export",
		Summary: "Save the best moves of a saved game as a GIF",
		Pos:     id,
		Flags:   exportFlags,
		Details: []string{
			"  " + name + " highlights export 0abc --out best.gif",
			"  " + name + " highlights export 0abc --out best.mp4 --speed fast --top 3",
			"",
			"VHS (https://github.com/charmbracelet/vhs) records the reel. " + name + " uses the vhs on",
			"your PATH. On Linux it also works with podman or docker, and then the first export",
			"downloads the VHS container image, about 1.45 GB.",
			"",
			"The recording takes longer than the reel plays. It replaces an existing file only",
			"with --yes.",
		},
		Group:  cli.GroupPlay,
		Order:  75,
		Hidden: true,
		Writes: true,
		JSON:   true,
		Result: Export{},
		Run:    export,
	})
}

func export(ctx *app.Context, args []string) int {
	r, err := read(ctx, args, exportFlags)
	if err != nil {
		return ctx.Fail(err)
	}
	o, err := tapeSize(ctx.Cfg, r)
	if err != nil {
		return ctx.Fail(err)
	}
	if _, err := os.Lstat(o.Out); err == nil && !ctx.Flags.Yes {
		return ctx.Fail(app.Errorf(app.CodeConfirm, app.ExitFailure, "%s exists already", o.Out).
			WithHint("choose another --out, or add --yes to replace it"))
	}
	how, ok := Recorder.Available()
	if !ok {
		return ctx.Fail(noVHS())
	}
	moments, err := session.Highlights(ctx.Ctx, r.snap, r.top)
	if err != nil {
		return ctx.Fail(err)
	}
	if len(moments) == 0 {
		return ctx.Fail(app.Errorf(app.CodeFailed, app.ExitFailure, "%s has no moves yet, so it has no highlights", r.id))
	}
	length, err := showreel.Length(r.snap, moments, r.speed)
	if err != nil {
		return ctx.Fail(err)
	}
	bin, err := os.Executable()
	if err != nil {
		return ctx.Fail(err)
	}
	o = tapeOf(o, bin, ctx.Cfg, r, moments, length)

	if how != "vhs" {
		ctx.Out.Info("VHS runs in a container. The first export downloads its image, about 1.45 GB.")
	}
	p := ui.StartProgressTo(ctx.Stdout, "recording "+strconv.Itoa(int(length.Round(time.Second).Seconds()))+" seconds of highlights")
	err = Recorder.Export(ctx.Ctx, o, io.Discard, nil)
	p.Stop()
	switch {
	case errors.Is(err, reel.ErrNoVHS):
		return ctx.Fail(noVHS())
	case err != nil:
		return ctx.Fail(err)
	case ctx.JSON():
		return ctx.EmitJSON(Export{ID: r.id, Out: o.Out, Seconds: length.Seconds(), Moments: documents(moments)})
	}
	ctx.Out.OK("saved %d highlights in %s", len(moments), o.Out)
	return app.ExitOK
}

func noVHS() error {
	return app.Errorf(app.CodeNotFound, app.ExitFailure, "%v", reel.ErrNoVHS).
		WithHint("install VHS from https://github.com/charmbracelet/vhs; on Linux, podman or docker also works")
}

// tapeSize checks what the command line says about the recording: the file and the size. The
// board theme is in r.args, checked too.
func tapeSize(cfg *config.Config, r request) (o reel.TapeOptions, err error) {
	usage := func(format string, a ...any) error { return app.Errorf(app.CodeUsage, app.ExitUsage, format, a...) }
	out := r.args.String("out", tool.Name()+"-"+r.id+"-highlights.gif")
	if !slices.Contains(formats, filepath.Ext(out)) {
		return o, usage("--out must end in %s", strings.Join(formats, ", "))
	}
	if o.Out, err = filepath.Abs(out); err != nil {
		return o, err
	}
	o.Cols, err = r.args.Int("cols", defaultCols)
	if err != nil || o.Cols < reel.MinCols || o.Cols > reel.MaxCols {
		return o, usage("--cols is a number from %d to %d", reel.MinCols, reel.MaxCols)
	}
	o.Rows, err = r.args.Int("rows", defaultRows)
	if err != nil || o.Rows < reel.MinRows || o.Rows > reel.MaxRows {
		return o, usage("--rows is a number from %d to %d", reel.MinRows, reel.MaxRows)
	}
	if theme := r.args.String("board-theme", cfg.BoardTheme()); !slices.Contains(config.BoardThemes, theme) {
		return o, usage("--board-theme is one of %s", strings.Join(config.BoardThemes, ", "))
	}
	return o, nil
}

// tapeOf completes the recording: the command that plays the moments, and what it has to know.
// In a container the command does not see the settings of the user, so they go along as
// variables. The moments go along too, so that the reel has exactly the given length.
func tapeOf(o reel.TapeOptions, bin string, cfg *config.Config, r request, moments []highlights.Moment, length time.Duration) reel.TapeOptions {
	o.Command = []string{bin, "highlights", "play", r.id, "--speed", string(r.speed), "--moments", showreel.Encode(moments)}
	o.Length = length
	o.Env = map[string]string{tool.Env("DATA_DIR"): filepath.Dir(store.Dir())}
	for _, name := range []string{"board_theme", "pieces", "blocks", "animations", "fps", "theme"} {
		k, _ := config.Lookup(name)
		if v := cfg.Get(name); v != "" {
			o.Env[k.Env()] = v
		}
	}
	// The font of VHS has no octants: the pieces would have holes.
	if board.Blocks(cfg.Blocks()) == board.Octant {
		k, _ := config.Lookup("blocks")
		o.Env[k.Env()] = string(board.Quadrant)
	}
	if r.args.Has("board-theme") {
		k, _ := config.Lookup("board_theme")
		o.Env[k.Env()] = r.args.String("board-theme", "")
	}
	return o
}
