package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/config"
	"tailchess/internal/kit/install"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
	"tailchess/internal/kit/version"
	"tailchess/internal/store"
	"tailchess/internal/tui/menu"
)

// Seams for tests: what replaces this process, and what changes the installed tool.
var (
	execBinary = syscall.Exec
	runUpdate  = func(ctx *app.Context) int { return cli.Table.Lookup("update").Run(ctx, nil) }
	purge      = install.Purge
	installed  = func() string {
		p, err := install.Resolve()
		if err != nil {
			return ""
		}
		return version.ReadRecord(p.Prefix)
	}
)

// Launch shows the launcher and the games that the user opens from it, in one program (desk),
// until the user leaves. It gives the exit code. An update, a restart and an uninstall need the
// plain terminal, so the program closes for them.
func Launch(ctx *app.Context) int {
	l := &launch{ctx: ctx, cfg: ctx.Cfg, sess: menu.NewSession(ctx.Cfg.Bool("autoupdate"))}
	for {
		d := newDesk(l)
		err := RunProgram(ctx.Ctx, d)
		d.close()
		if prompt.Cancelled(err) || err == nil && d.interrupted {
			return app.ExitInterrupted
		}
		if err != nil {
			return ctx.Fail(err)
		}
		if code, leave := l.do(d.act); leave {
			return code
		}
	}
}

type launch struct {
	ctx    *app.Context
	cfg    *config.Config
	sess   *menu.Session
	notice string
	bad    bool
}

// say is the line that the launcher shows next.
func (l *launch) say(err error) {
	l.notice, l.bad = err.Error(), true
	var e *app.Error
	if errors.As(err, &e) && e.Hint != "" {
		l.notice += " · " + e.Hint
	}
}

// do is one action that needs the plain terminal. leave says that the tool ends with the code.
func (l *launch) do(act menu.Action) (code int, leave bool) {
	switch act.Kind {
	case menu.Update:
		return l.update()
	case menu.Restart:
		l.say(restart())
		return 0, false
	case menu.Uninstall:
		return Uninstall(l.ctx, act.Purge), true
	}
	return app.ExitOK, true
}

// Resume continues a saved game: one against the computer in this process, another one as its
// host.
func Resume(ctx context.Context, cfg *config.Config, id string) (*Table, error) {
	s := store.Default()
	saved, err := Find(s, id)
	if err != nil {
		return nil, err
	}
	if !saved.Tournament {
		if state, err := s.Load(saved.ID); err == nil {
			for _, seat := range state.Seats {
				if seat.Bot > 0 {
					return Solo(ctx, cfg, saved.ID)
				}
			}
		}
	}
	return Host(ctx, HostOptions{Cfg: cfg, Resume: saved.ID})
}

// update runs the update on the plain terminal. A new build replaces this process, because the
// launcher that runs is still the old one.
func (l *launch) update() (code int, leave bool) {
	before := installed()
	uctx := app.New(l.ctx.Ctx, l.ctx.IO, l.ctx.Flags, l.cfg)
	uctx.Command = "update"
	failed := runUpdate(uctx) != app.ExitOK
	if l.ctx.Ctx.Err() != nil {
		return app.ExitInterrupted, true
	}
	if after := installed(); !failed && after != "" && after != before {
		l.say(restart())
		return 0, false
	}
	if _, err := l.ctx.Prompt().Ask("Press enter to go back to the menu", ""); prompt.Cancelled(err) {
		return app.ExitInterrupted, true
	}
	if failed {
		l.notice, l.bad = "the update failed · "+app.Identity.Name+" update shows why", true
	}
	return 0, false
}

// restart puts the installed binary in place of this process, with the same arguments. It
// returns only when that fails.
func restart() error {
	p, err := install.Resolve()
	if err != nil {
		return err
	}
	bin := p.BinaryPath()
	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("there is no installed %s at %s", app.Identity.Name, bin)
	}
	ui.ResetTerminal()
	if err := execBinary(bin, append([]string{app.Identity.Name}, os.Args[1:]...), os.Environ()); err != nil {
		return fmt.Errorf("the new %s does not start: %w", app.Identity.Name, err)
	}
	return nil
}

// Uninstall removes the installed tool, which the user has confirmed. With everything, the
// settings and the saved games go too.
func Uninstall(ctx *app.Context, everything bool) int {
	answers := "y\nn\n"
	if everything {
		answers = "y\ny\n"
	}
	if code := purge(ctx.Out, strings.NewReader(answers)); code != app.ExitOK {
		return code
	}
	if !everything {
		ctx.Out.Info("keeping the saved games in %s", store.Dir())
		return app.ExitOK
	}
	if err := RemoveData(ctx.Out); err != nil {
		return ctx.Fail(err)
	}
	return app.ExitOK
}

// RemoveData removes the saved games and the seats at other hosts.
func RemoveData(out *ui.Printer) error {
	dir := store.Dir()
	_ = os.Remove(seatsFile())
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	out.OK("removed the saved games in %s", dir)
	// The directory above is only ours when it has our name: TCHESS_DATA_DIR can name any
	// directory. Remove refuses one that is not empty.
	if up := filepath.Dir(dir); filepath.Base(up) == tool.Name() {
		_ = os.Remove(up)
	}
	return nil
}
