// Package app is the per-invocation context every command is handed: cancellation, the
// output writers, the global flags, the resolved configuration, and resources built on
// first use.
//
// A resource that several commands share gets a lazily built accessor here, guarded by a
// sync.Once like Prompt, so a command pays only for what it touches. Output goes through the
// writers on the Context rather than os.Stdout, so a test can run a command with its output
// captured.
package app

import (
	"context"
	"io"
	"os"
	"sync"

	"tailchess/internal/config"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/ui"
	"tailchess/internal/kit/version"
)

// IO is where a command reads and writes. The dispatcher fills it from the process's own
// descriptors; a test or the shell passes buffers instead.
//
// Explicit writers rather than package-level ones swapped for a capture: swapping a global
// printer is racy the moment two commands run at once, and it makes "where did this line go"
// depend on timing. A command writes to what it was handed.
type IO struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Terminal is true when a person is on both ends: stdin and stdout are terminals and
	// TERM is not dumb. Prompts, confirmations and the interactive shell key off it.
	Terminal bool
	// Ask, when set, is who answers the command's questions: the interactive shell passes
	// its prompt line here. Nil builds a prompt.Reader over Stdin on first use.
	Ask Asker
}

// Asker is how a command asks its user something. *prompt.Reader implements it on the command
// line; the interactive shell implements it on its prompt line. A command that asks through
// Context.Prompt asks the same questions in both, and secrets.ReadSecret accepts it.
type Asker interface {
	// Ask asks for a value; an empty answer is def.
	Ask(question, def string) (string, error)
	// AskSecret asks without echo; an empty answer keeps def, which is never shown.
	AskSecret(question, def string) (string, error)
	// YesNo asks a yes/no question; an empty answer is def.
	YesNo(question string, def bool) (bool, error)
	// Gate asks for word to be typed exactly, for something that cannot be undone.
	Gate(question, word string) (bool, error)
	// Interactive reports whether a person is answering, rather than lines read from a pipe.
	Interactive() bool
}

var _ Asker = (*prompt.Reader)(nil)

// Flags are the global flags, accepted on either side of the command name.
type Flags struct {
	JSON    bool
	Quiet   bool
	Yes     bool
	NoColor bool
	NoAnim  bool
	// Theme and ConfigPath are "" when not given.
	Theme      string
	ConfigPath string
}

// Context is everything a command is handed.
type Context struct {
	IO

	// Ctx is cancelled by the first Ctrl-C (or SIGTERM/SIGHUP). Pass it to anything that
	// blocks, so an interrupt abandons the work rather than waiting it out.
	Ctx context.Context

	// Out is where prose goes: Stdout normally, Stderr under --json so stdout carries only
	// the document. Its failure count belongs to this invocation alone.
	Out *ui.Printer

	Flags Flags

	// Command is the registered name of the command being run, not the word typed: an alias
	// must produce a JSON document naming the command it resolved to.
	Command string

	// Cfg is the resolved configuration. Never nil: a broken or missing file yields the
	// defaults, with the problem recorded for doctor and `config show`.
	Cfg *config.Config

	// Version is the build this binary reports.
	Version string

	promptOnce sync.Once
	prompt     Asker
}

// New builds a context over io. The dispatcher fills in the rest; tests may use it directly.
func New(ctx context.Context, stdio IO, flags Flags, cfg *config.Config) *Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if stdio.Stdin == nil {
		stdio.Stdin = os.Stdin
	}
	if stdio.Stdout == nil {
		stdio.Stdout = os.Stdout
	}
	if stdio.Stderr == nil {
		stdio.Stderr = os.Stderr
	}
	if cfg == nil {
		cfg = config.Load("", nil)
	}
	c := &Context{IO: stdio, Ctx: ctx, Flags: flags, Cfg: cfg, Version: version.Current()}
	prose := stdio.Stdout
	if flags.JSON {
		prose = stdio.Stderr
	}
	c.Out = ui.New(prose)
	return c
}

// JSON reports whether the caller asked for a machine-readable document.
func (c *Context) JSON() bool { return c.Flags.JSON }

// Prompt is who answers questions, built on first use and abandoned by Ctrl-C.
//
// IO.Ask when the caller set one (the interactive shell's prompt line). Otherwise, on a real
// terminal, a prompt.Reader that edits answers in raw mode and reads secrets without echo; off
// a terminal one that reads lines from Stdin, which is what makes a wizard scriptable and
// testable. Questions go to stderr, so a command whose stdout is piped still shows them.
func (c *Context) Prompt() Asker {
	c.promptOnce.Do(func() {
		if c.Ask != nil {
			c.prompt = c.Ask
			return
		}
		if c.Terminal && c.Stdin == io.Reader(os.Stdin) {
			c.prompt = prompt.NewStderr().WithContext(c.Ctx)
			return
		}
		c.prompt = prompt.NewScripted(c.Stdin, c.Stderr).WithContext(c.Ctx)
	})
	return c.prompt
}
