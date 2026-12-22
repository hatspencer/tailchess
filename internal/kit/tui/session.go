package tui

import (
	"context"
	"errors"
	"io"
	"os"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/ui"
)

// Session is where a one-off screen reads keys and draws: the terminal by default, a fixed
// input and a buffer in a test.
type Session struct {
	// In and Out are the program's input and output. Nil means os.Stdin and os.Stdout.
	In  io.Reader
	Out io.Writer
	// TTY says a Bubble Tea program may run. False asks every question in line mode instead,
	// through Lines.
	TTY bool
	// Lines answers in line mode. Nil means prompt.New() over the real stdin, or a scripted
	// reader over In and Out when In was set.
	Lines *prompt.Reader
	// Ctx abandons a running screen when cancelled (the dispatcher cancels on SIGINT). Nil
	// means context.Background().
	Ctx context.Context
	// Width and Height are the window size a program starts with when Out is not a terminal
	// (a test). Zero means 80x24. On a terminal the real size is read and tracked.
	Width, Height int
}

// Default is the session over the real terminal: a Bubble Tea program when stdin and stdout
// are both a terminal, line mode otherwise. Line mode also while output is captured: the
// terminal is then already owned by another program (the interactive shell running this
// command in a tab), and a second full-screen program would draw over it and fight for keys.
func Default() Session {
	return Session{TTY: platform.CanHostFullscreen() && !ui.Captured()}
}

func (s Session) in() io.Reader {
	if s.In == nil {
		return os.Stdin
	}
	return s.In
}

func (s Session) out() io.Writer {
	if s.Out == nil {
		return os.Stdout
	}
	return s.Out
}

func (s Session) ctx() context.Context {
	if s.Ctx == nil {
		return context.Background()
	}
	return s.Ctx
}

func (s Session) lines() *prompt.Reader {
	r := s.Lines
	if r == nil {
		if s.In == nil && s.Out == nil {
			r = prompt.New()
		} else {
			r = prompt.NewScripted(s.in(), s.out())
		}
	}
	return r.WithContext(s.ctx())
}

// Run runs any model as an inline program on the session's input and output and returns the
// final model. A cancelled context or a SIGINT the program did not see as a key comes back as
// prompt.ErrInterrupted, so callers test prompt.Cancelled(err) whichever way the user left.
//
// Run does not check TTY: deciding what a non-terminal gets instead is the caller's job, as
// Choose and Confirm show.
func (s Session) Run(m tea.Model) (tea.Model, error) {
	opts := []tea.ProgramOption{
		tea.WithInput(s.in()),
		tea.WithOutput(s.out()),
		tea.WithContext(s.ctx()),
		// The ui package already decided how much colour this run gets (NO_COLOR, --no-color,
		// TCHESS_FORCE_COLOR, a parent's profile); the program must not decide differently, or
		// the screen and the lines printed around it would disagree. Floored at ASCII, as the
		// shell's is, so reverse video and bold survive with colour off.
		tea.WithColorProfile(ui.ProgramProfile()),
	}
	if !isTerminal(s.out()) {
		w, h := s.Width, s.Height
		if w <= 0 {
			w = 80
		}
		if h <= 0 {
			h = 24
		}
		opts = append(opts, tea.WithWindowSize(w, h), tea.WithoutSignalHandler())
	}
	// While the program runs the theme travels in its View (themed), and nothing else may
	// write OSC 11 behind its renderer.
	ui.SetViewPaints(true)
	final, err := tea.NewProgram(themed{m}, opts...).Run()
	ui.SetViewPaints(false)
	if t, ok := final.(themed); ok {
		final = t.Model
	}
	// The program reset the terminal's colours on its way out; a full theme paints them back
	// for the lines the command prints after it (a no-op when none is in force).
	ui.PaintTerminal()
	if errors.Is(err, tea.ErrProgramPanic) {
		return final, err
	}
	if errors.Is(err, tea.ErrInterrupted) || errors.Is(err, tea.ErrProgramKilled) {
		return final, prompt.ErrInterrupted
	}
	return final, err
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// themed carries a full theme's background and text colour in every View of the model it
// wraps, so the program's renderer, not a sequence written behind its back, paints the
// terminal while it runs. A View that set its own colours keeps them.
type themed struct{ tea.Model }

func (t themed) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m, cmd := t.Model.Update(msg)
	return themed{m}, cmd
}

func (t themed) View() tea.View {
	v := t.Model.View()
	if bg, fg, ok := ui.ThemeColors(); ok && v.BackgroundColor == nil && v.ForegroundColor == nil {
		v.BackgroundColor, v.ForegroundColor = bg, fg
	}
	return v
}
