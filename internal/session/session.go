// Package session joins the parts of tchess: it opens a game, shows it, saves it, and goes
// back to the launcher. The commands are thin layers over it.
//
// Each way to a game gives a Table: Host, Solo, Join and Review. Show puts a Table on the
// screen and closes it. Launch is the launcher, with the games inside its program.
package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/app"
	"tailchess/internal/chess"
	"tailchess/internal/config"
	"tailchess/internal/engine"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/tui"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/store"
	"tailchess/internal/tailnet"
	"tailchess/internal/tui/game"
)

// Seams for tests: the screen of one game, the program of the launcher, and whether there is a
// terminal for them.
var (
	RunGame    = game.Run
	RunProgram = func(ctx context.Context, m tea.Model) error {
		s := tui.Default()
		s.Ctx = ctx
		_, err := s.Run(m)
		return err
	}
	FullScreen = func() bool { return tui.Default().TTY }
)

// Table is a game or a tournament that is ready for the screen.
type Table struct {
	// Conn is the user's end of the game, nil for a host without a player of its own.
	Conn match.Conn
	// ID names the game in the store. It is "" for a game on another machine.
	ID string
	// Title is where the game is, and Join the command that a friend types.
	Title, Join string
	// Addrs are the addresses that listen, and Notes what the host has to know about them.
	Addrs, Notes []string

	host   match.Host
	saves  *saver
	review bool

	once sync.Once
	stop func()
}

// Info describes the game that this process runs. It is empty for a game on another machine.
func (t *Table) Info() match.Info {
	if t.host == nil {
		return match.Info{}
	}
	return t.host.Info()
}

// Close leaves the game. When this process runs the game, everybody else has to leave too, and
// the game is saved. The error says why it could not be saved.
func (t *Table) Close() error {
	t.once.Do(func() {
		if t.Conn != nil {
			_ = t.Conn.Close()
		}
		if t.stop != nil {
			t.stop()
		}
		if t.host != nil {
			_ = t.host.Close()
		}
	})
	return t.saves.problem()
}

// ResumeHint is the command that continues the game after Close, or "" when nothing was saved.
func (t *Table) ResumeHint() string {
	if t.saves == nil || !t.saves.open() {
		return ""
	}
	verb := "host"
	if len(t.Addrs) == 0 {
		verb = "solo"
	}
	return app.Identity.Name + " " + verb + " --resume " + t.ID
}

// Show puts the table on the screen until the user leaves, and closes it. The error of a user
// who interrupted is one that prompt.Cancelled knows.
func Show(ctx *app.Context, cfg *config.Config, t *Table) (game.Outcome, error) {
	out, err := RunGame(screenOptions(ctx, cfg, t))
	return t.finish(out), err
}

// screenOptions is the table as the screen of a game takes it.
func screenOptions(ctx *app.Context, cfg *config.Config, t *Table) game.Options {
	return game.Options{Ctx: ctx.Ctx, Cfg: cfg, Conn: t.Conn, Title: t.Title, Join: t.Join, FPS: cfg.FPS(),
		Animations: ui.SurfaceMotion() && cfg.Bool(app.AnimationSetting)}
}

// finish closes the table after its screen ended with out. The result also says when the game
// could not be saved.
func (t *Table) finish(out game.Outcome) game.Outcome {
	saveErr := t.Close()
	if t.review {
		out.Notice, out.Bad = "", false
	}
	if saveErr != nil {
		out.Bad = true
		out.Notice = strings.TrimPrefix(out.Notice+"; ", "; ") + "the game could not be saved: " + saveErr.Error()
	}
	return out
}

// Play is Show for a command: it prints how the game ended and gives the exit code.
func Play(ctx *app.Context, cfg *config.Config, t *Table) int {
	for _, n := range t.Notes {
		ctx.Out.Warn("%s", n)
	}
	out, err := Show(ctx, cfg, t)
	if hint := t.ResumeHint(); hint != "" {
		defer func() { ctx.Out.Note("to continue this game: %s", hint) }()
	}
	switch {
	case prompt.Cancelled(err) || err == nil && out.Quit:
		return app.ExitInterrupted
	case err != nil:
		return ctx.Fail(err)
	case out.Bad:
		return ctx.Fail(app.Errorf(app.CodeFailed, app.ExitFailure, "%s", out.Notice))
	case out.Notice != "":
		ctx.Out.OK("%s", out.Notice)
	}
	return app.ExitOK
}

// NeedTerminal refuses a command that is a full screen when there is no terminal. instead is
// the hint: what gives the same without one.
func NeedTerminal(ctx *app.Context, instead string) error {
	if ctx.Terminal && FullScreen() {
		return nil
	}
	return app.Errorf(app.CodeNotTerminal, app.ExitUsage, "%s is a full screen and needs a terminal", ctx.Command).
		WithHint("%s", instead)
}

// playerName is what the others see: the setting, else what tailscale or the system says.
func playerName(cfg *config.Config, self tailnet.Self) string {
	if n := cfg.PlayerName(); n != "" {
		return n
	}
	return tailnet.PlayerName(self)
}

// localSelf asks tailscale who this is, only when the name setting does not say it.
func localSelf(ctx context.Context, cfg *config.Config) tailnet.Self {
	if cfg.PlayerName() != "" {
		return tailnet.Self{}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	self, _, _ := tailnet.Status(ctx)
	return self
}

// think is the computer opponent.
func think(ctx context.Context, g *chess.Game, level int) (chess.Move, error) {
	o := engine.Options{Level: level}
	if end, ok := ctx.Deadline(); ok {
		// A tenth stays for the way back, so that the search ends before its context does.
		o.MaxTime = max(time.Until(end)*9/10, time.Millisecond)
	}
	m, _, err := engine.Best(ctx, g, o)
	return m, err
}

// botDelay is nil for the delay of match. A test makes it short.
var botDelay func(level int) time.Duration

// saver writes the states of one game or tournament to the store.
type saver struct {
	store *store.Store
	on    bool

	mu    sync.Mutex
	saved bool // a file is there that a later run can continue
	err   error
}

func (s *saver) game(state match.State) {
	if !s.on || !state.Begun() {
		return
	}
	// An aborted game has no result and no archive: nothing of it is worth a line in the list.
	if state.Over() && state.Result == chess.InProgress {
		if err := s.store.Delete(state.ID); !errors.Is(err, store.ErrNotFound) {
			s.note(false, err)
		}
		return
	}
	s.note(!state.Over(), s.store.Save(state))
}

// note remembers the newest result only: a later save that works has all that an earlier one
// had.
func (s *saver) note(open bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved, s.err = open && err == nil, err
}

func (s *saver) problem() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *saver) open() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved
}
