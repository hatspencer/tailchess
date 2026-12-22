// Package cli is the dispatcher and nothing else: global flags, help, routing to a registered
// command, the --json and confirmation guards, signals and exit codes.
//
// Adapting the template: add a global flag to the globals table (and to app.Flags); every
// other rule here is generic. Commands never call os.Exit and never parse global flags; the
// dispatcher owns both, which is what makes every command testable in-process.
//
// Exit codes: 0 ok, 1 failure, 2 usage error (including --json on a command without a JSON
// document and a mutating command refused off a terminal), 130 interrupted.
package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/ui"
)

// globalFlag is one flag accepted on either side of the command name. The one table drives
// parsing, the "Global flags" block of the help and the completion scripts.
type globalFlag struct {
	Long, Short string
	// Arg names the value the flag takes; empty for a switch.
	Arg  string
	Help string
	// Values completes the value.
	Values func() []string
	// Path completes the value from the filesystem.
	Path bool
}

var globals = []globalFlag{
	{Long: "json", Help: "One JSON document on stdout, for scripts and agents"},
	{Long: "quiet", Short: "q", Help: "Findings only: drop the supporting detail"},
	{Long: "yes", Short: "y", Help: "Confirm a command that changes things, without asking"},
	{Long: "no-color", Help: "Plain output, no ANSI escapes (NO_COLOR works too)"},
	{Long: "no-anim", Help: "No animations in this run"},
	{Long: "theme", Arg: "name", Help: "Colour theme for this run", Values: ui.ThemeNames},
	{Long: "config", Arg: "file", Help: "Read and write settings in this file", Path: true},
	{Long: "help", Short: "h", Help: "Help for " + app.Identity.Name + ", or for a command"},
	{Long: "version", Help: "Print the version and exit"},
}

// match reports whether tok names g, and the value when it was given as --flag=value.
func (g globalFlag) match(tok string) (inline string, hasInline, ok bool) {
	if g.Short != "" && tok == "-"+g.Short {
		return "", false, true
	}
	if tok == "--"+g.Long {
		return "", false, true
	}
	if g.Arg != "" && strings.HasPrefix(tok, "--"+g.Long+"=") {
		return strings.TrimPrefix(tok, "--"+g.Long+"="), true, true
	}
	return "", false, false
}

func lookupGlobal(tok string) (globalFlag, string, bool, bool) {
	for _, g := range globals {
		if v, has, ok := g.match(tok); ok {
			return g, v, has, true
		}
	}
	return globalFlag{}, "", false, false
}

// parsed is the global flags plus the two that are actions rather than settings.
type parsed struct {
	app.Flags
	help    bool
	version bool
}

func (p *parsed) set(g globalFlag, value string) {
	switch g.Long {
	case "json":
		p.JSON = true
	case "quiet":
		p.Quiet = true
	case "yes":
		p.Yes = true
	case "no-color":
		p.NoColor = true
	case "no-anim":
		p.NoAnim = true
	case "theme":
		p.Theme = value
	case "config":
		p.ConfigPath = value
	case "help":
		p.help = true
	case "version":
		p.version = true
	}
}

// splitArgs separates the global flags from everything else, wherever they appear, and returns
// the command words in order.
//
// Hand-rolled rather than the flag package, which stops at the first non-flag argument and
// would swallow a command's own flags. Accepting the globals after the command name as well
// matters because people type both `tchess --json hello` and `tchess hello --json`, and a
// trailing flag that is silently ignored is worse than an error. Words after `--` are the
// command's, untouched. Before the command name an unknown flag is an error; after it, any
// other flag belongs to the command. A value flag at the very end with no value is left in
// place so the command reports it rather than it vanishing.
func splitArgs(args []string) (parsed, []string, error) { return splitFrom(args, false) }

// splitFrom is splitArgs, told whether the command name has been seen already: an embedding
// surface hands over the words after it.
func splitFrom(args []string, seenCommand bool) (parsed, []string, error) {
	var p parsed
	var words []string
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			if !seenCommand {
				words = append(words, args[i+1:]...)
			} else {
				words = append(words, args[i:]...)
			}
			break
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			seenCommand = true
			words = append(words, tok)
			continue
		}
		g, inline, hasInline, ok := lookupGlobal(tok)
		if !ok {
			if !seenCommand {
				return p, nil, fmt.Errorf("unknown global flag: %s", tok)
			}
			words = append(words, tok)
			continue
		}
		value := inline
		if g.Arg != "" && !hasInline {
			if i+1 >= len(args) {
				if seenCommand {
					words = append(words, tok)
					continue
				}
				return p, nil, fmt.Errorf("%s needs a value <%s>", tok, g.Arg)
			}
			i++
			value = args[i]
		}
		p.set(g, value)
	}
	return p, words, nil
}

// Main runs the dispatcher on the process's own terminal and returns the exit code.
func Main(args []string) int {
	return Run(args, app.IO{
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Terminal: platform.IsTTY() && platform.IsStdinTTY() && os.Getenv("TERM") != "dumb",
	})
}

// forceExit is the second Ctrl-C: os.Exit runs no deferred function, so the terminal is handed
// back first. A variable so a test can watch it instead of dying.
var forceExit = func() {
	ui.ResetTerminal()
	os.Exit(app.ExitInterrupted)
}

// Run is the dispatcher. It returns the process exit code rather than calling os.Exit, so the
// whole of it is testable in-process.
func Run(args []string, stdio app.IO) (code int) {
	// A full theme may repaint the terminal, and the terminal has to be handed back however
	// this function ends: a normal return, an early usage error, or a panic. The second
	// Ctrl-C, which exits without running defers, resets in the signal goroutine instead.
	defer ui.ResetTerminal()
	// The ui modes are process state; handed back so an in-process caller (a test, the
	// shell) starts the next command clean.
	defer func() {
		ui.SetJSON(false)
		ui.SetQuiet(false)
	}()

	p, words, err := splitArgs(args)
	if err != nil {
		c := app.New(context.Background(), stdio, p.Flags, config.Load(p.ConfigPath, nil))
		return c.Fail(app.Errorf(app.CodeUsage, app.ExitUsage, "%v", err).WithHint("try: %s --help", app.Identity.Name))
	}

	settings := map[string]string{"theme": p.Theme}
	if p.NoAnim {
		// It stands for the setting, so everything that reads the setting obeys the flag.
		settings[app.AnimationSetting] = "off"
	}
	cfg := config.Load(p.ConfigPath, settings)
	lean := false
	if len(words) > 0 {
		if c := Table.Lookup(words[0]); c != nil {
			c, _ = Table.Route(c, words[1:])
			lean = c.Lean
		}
	}
	applyAppearance(cfg, p.Flags, stdio, !lean)

	switch {
	case p.version:
		words = []string{"version"}
	case p.help:
		// -h/--help anywhere is `help <words>`: a command's own --help never reaches the
		// command, because its help is the registry entry and cannot drift from it.
		ctx := app.New(context.Background(), stdio, p.Flags, cfg)
		ctx.Command = "help"
		return Help(ctx, words)
	}

	if len(words) == 0 {
		name := bareCommand()
		if !stdio.Terminal || p.JSON || name == "" || Table.Lookup(name) == nil {
			ctx := app.New(context.Background(), stdio, p.Flags, cfg)
			if p.JSON {
				return ctx.Fail(app.Errorf(app.CodeUsage, app.ExitUsage, "no command given").
					WithHint("try: %s help", app.Identity.Name))
			}
			Usage(ctx)
			return app.ExitOK
		}
		// Re-enter with the name, so the bare invocation takes exactly the path the
		// command would take when typed.
		words = []string{name}
	}

	name, rest := words[0], words[1:]
	cmd := Table.Lookup(name)
	if cmd == nil {
		ctx := app.New(context.Background(), stdio, p.Flags, cfg)
		e := app.Errorf(app.CodeUnknownCommand, app.ExitUsage, "unknown command: %s", name)
		if guess := nearest(name); guess != "" {
			e = e.WithHint("did you mean: %s %s?   (all commands: %s help)", app.Identity.Name, guess, app.Identity.Name)
		} else {
			e = e.WithHint("try: %s help", app.Identity.Name)
		}
		return ctx.Fail(e)
	}
	cmd, rest = Table.Route(cmd, rest)

	ctx := app.New(context.Background(), stdio, p.Flags, cfg)
	ctx.Command = cmd.Name

	// --json on a command that has no document must not fall through to prose on stdout:
	// with --json, stdout is always parseable, even when the answer is "there is no
	// document". Exit 2 so a script sees a usage failure rather than a result.
	if p.JSON && !cmd.JSON {
		return ctx.Fail(app.Errorf(app.CodeNoJSON, app.ExitUsage, "%s has no --json output", cmd.Name).
			WithHint("commands with --json: %s", strings.Join(Table.JSONCommands(), ", ")))
	}

	if cmd.NeedsConfig && !cfg.Exists() {
		return ctx.Fail(app.Errorf(app.CodeNotConfigured, app.ExitFailure, "%s is not set up yet", app.Identity.Name).
			WithHint("run: %s setup", app.Identity.Name))
	}

	sigCtx, stop := withSignals(stdio)
	defer stop()
	ctx.Ctx = sigCtx
	// A running effect (the animated banner) ends on the first Ctrl-C too, rather than
	// playing out while the command it introduces has already been told to stop.
	ui.SetFxCancel(sigCtx.Done())
	defer ui.SetFxCancel(nil)

	if cmd.Writes {
		if code, ok := confirm(ctx, cmd, rest); !ok {
			return code
		}
	}

	code = cmd.Run(ctx, rest)

	// A cancelled context is the user's own Ctrl-C, not a failure worth a stack of error
	// output. Report it once, plainly.
	if sigCtx.Err() != nil && code != app.ExitOK {
		_, _ = fmt.Fprintf(stdio.Stderr, "\n%s\n", ui.StyleYellow.Render("interrupted"))
		return app.ExitInterrupted
	}
	return code
}

// applyAppearance puts the theme, the animation switch and the colour decision in force
// before anything prints: they apply to the help and to `version` as much as to anything else.
// An unknown theme is a hint, never fatal, because the file is hand-editable and a typo there
// must not stop every command.
//
// mayQuery is false for a Lean command, which must not wait on the terminal's answer.
func applyAppearance(cfg *config.Config, f app.Flags, stdio app.IO, mayQuery bool) {
	// The layout decision says which parts move and whether the tool has animation at all.
	// A tool with no animation has no setting for it, and Bool of an absent key is false.
	ui.SetAnimatedParts(app.Layout.Animated...)
	ui.SetAnimate(app.Layout.Animation != app.AnimationNone && cfg.Bool(app.AnimationSetting))
	if t := cfg.Get("theme"); t != "" {
		if err := ui.SetTheme(t); err != nil && !f.JSON {
			_, _ = fmt.Fprintf(stdio.Stderr, "  %s\n", ui.StyleDim.Render(err.Error()+"; using the default theme"))
		}
	}
	// --json implies plain output: a machine reading stdout wants no escapes, and prose is
	// moving to stderr where nobody may be looking.
	if mayQuery {
		ui.InitColor(f.NoColor || f.JSON)
	} else {
		ui.InitColorNoQuery(f.NoColor || f.JSON)
	}
	ui.SetJSON(f.JSON)
	ui.SetQuiet(f.Quiet)
}

// withSignals returns a context the first Ctrl-C cancels; the second one exits.
//
// The first SIGINT, SIGTERM or SIGHUP cancels the context: a command that watches it unwinds
// through its deferred cleanup and the run reports "interrupted". The second signal does not
// wait for that, it exits outright with 130. Relying on signal.Stop to restore the default
// for the second press gave no feedback and assumed nothing else had a handler; a read that
// ignores its context would then survive any number of presses.
//
// A hangup (terminal closed, SSH dropped) is caught too, because its default action kills the
// process without running any deferred function: lock files and half-written records stay
// behind. Nothing is printed for it, since there is no terminal left to read it.
func withSignals(stdio app.IO) (context.Context, func()) {
	sigCtx, cancel := context.WithCancel(context.Background())
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		var first os.Signal
		select {
		case first = <-sigs:
		case <-done:
			return
		}
		// The notice is written before the cancel, so it is on stderr before the command can
		// see the cancellation and write its own last words: the two never interleave.
		if first != syscall.SIGHUP {
			_, _ = fmt.Fprintf(stdio.Stderr, "\n%s\n", ui.StyleYellow.Render("interrupting, press Ctrl-C again to force quit"))
		}
		cancel()
		select {
		case <-sigs:
			forceExit()
		case <-done:
		}
	}()
	// stop waits for the goroutine, so nothing it does outlives the run that installed it.
	return sigCtx, func() {
		signal.Stop(sigs)
		close(done)
		cancel()
		<-exited
	}
}

// confirm is the gate in front of a command declared as changing things (Writes). It is here,
// before the command runs, so no command can forget it.
//
// With --yes it passes. Under --json it never prompts (a script cannot answer) and refuses
// with a JSON error instead. On a terminal it asks. Off a terminal it refuses: a confirmation
// that a pipe answers is no confirmation. ok is false when the command must not run.
func confirm(ctx *app.Context, cmd *Command, args []string) (code int, ok bool) {
	if ctx.Flags.Yes {
		return 0, true
	}
	line := strings.TrimSpace(app.Identity.Name + " " + cmd.Name + " " + strings.Join(args, " "))
	if ctx.JSON() || !ctx.Terminal {
		why := "not a terminal, so nothing can ask"
		if ctx.JSON() {
			why = "--json never prompts"
		}
		return ctx.Fail(app.Errorf(app.CodeConfirm, app.ExitUsage, "%s changes things and needs confirmation", cmd.Name).
			WithHint("%s; to go ahead, run: %s --yes", why, line)), false
	}
	yes, err := ctx.Prompt().YesNo(fmt.Sprintf("%s: %s. Continue?", cmd.Name, strings.ToLower(strings.TrimSuffix(cmd.Summary, "."))), false)
	if err != nil || !yes {
		_, _ = fmt.Fprintf(ctx.Stderr, "  %s\n", ui.StyleDim.Render("nothing changed"))
		return app.ExitFailure, false
	}
	return 0, true
}

// RunRouted runs one command, already looked up and routed, for a surface that hosts commands
// in this process: the interactive shell. It applies the per-command half of Run: the global
// flags among args (`hello --json` works in the shell as on the command line), the --json and
// setup guards, and the confirmation for a command that changes things, which confirmed (the
// surface asked already) or --yes passes.
//
// It leaves the process-wide state alone. The terminal, its colours, the theme and the signal
// handling belong to the surface, which is drawing while the command runs and may be running
// others at the same time; so --theme and --no-color are accepted and have no effect here.
// ctx is the surface's cancellation for this one command.
func RunRouted(ctx context.Context, cmd *Command, args []string, stdio app.IO, confirmed bool) int {
	p, rest, err := splitFrom(args, true)
	cfg := config.Load(p.ConfigPath, nil)
	c := app.New(ctx, stdio, p.Flags, cfg)
	c.Command = cmd.Name
	switch {
	case err != nil:
		return c.Fail(app.Errorf(app.CodeUsage, app.ExitUsage, "%v", err))
	case p.help:
		c.Command = "help"
		return Help(c, []string{cmd.Name})
	case p.JSON && !cmd.JSON:
		return c.Fail(app.Errorf(app.CodeNoJSON, app.ExitUsage, "%s has no --json output", cmd.Name).
			WithHint("commands with --json: %s", strings.Join(Table.JSONCommands(), ", ")))
	case cmd.NeedsConfig && !cfg.Exists():
		return c.Fail(app.Errorf(app.CodeNotConfigured, app.ExitFailure, "%s is not set up yet", app.Identity.Name).
			WithHint("run: %s setup", app.Identity.Name))
	}
	if cmd.Writes && !confirmed {
		if code, ok := confirm(c, cmd, rest); !ok {
			return code
		}
	}
	return cmd.Run(c, rest)
}
