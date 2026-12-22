// Package prompt is line-oriented interactive input: a question, an answer typed after it,
// for setup wizards and confirmations.
//
// Deliberately not a Bubble Tea form. A wizard's value is that Ctrl-C halfway through writes
// nothing and that existing values are offered as defaults; neither is a rendering problem,
// and a full-screen form would lose the scrollback that lets you see what you already
// answered.
//
// Rules it encodes:
//
//   - An empty answer takes the default, so pressing Enter through a wizard is a valid run.
//   - An unrecognised yes/no answer is a no; a destructive step can demand a typed word
//     instead (Gate), because a y/n is a reflex and a typed word is a decision.
//   - Ctrl-C is ErrInterrupted and Ctrl-D is ErrAborted; Cancelled matches both, and the
//     caller writes nothing.
//   - Secrets are read without echo, and an existing secret is shown as kept, never as its
//     value. On a non-terminal they are read with echo, with a warning.
//   - The terminal is always restored, even when a read is abandoned on Ctrl-C.
//   - On a terminal, answers are edited in raw mode rather than by the tty driver's canonical
//     mode: see edit for why the driver cannot be trusted with a prompt that has colour in it.
//
// NewScripted is the test seam: a fixed input, never a terminal.
//
//	r := prompt.New().WithContext(ctx)
//	name, err := r.Ask("Widget name?", "alpha")
//	if prompt.Cancelled(err) {
//		return 130 // nothing written
//	}
//	ok, err := r.Gate("Delete every widget? Type the name to confirm:", name)
package prompt

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"tailchess/internal/kit/ui"
)

// Reader reads answers from a terminal.
type Reader struct {
	in  *bufio.Reader
	out io.Writer
	// fd is the terminal for no-echo reads. -1 when stdin is not a terminal, in which
	// case a secret is read with echo and the caller is warned.
	fd int
	// ctx makes a pending question abandonable. Without it Ctrl-C is delivered to a
	// process that is blocked reading stdin and does nothing about it — see readLine.
	ctx context.Context
}

// New returns a Reader over stdin.
func New() *Reader {
	fd := -1
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fd = int(os.Stdin.Fd())
	}
	return &Reader{in: bufio.NewReader(os.Stdin), out: os.Stdout, fd: fd, ctx: context.Background()}
}

// NewStderr is New with the prompts on stderr, for a command whose stdout carries a result
// a script reads, such as `--json` output.
func NewStderr() *Reader {
	r := New()
	r.out = os.Stderr
	return r
}

// NewScripted returns a Reader over a fixed input, for tests: never a terminal, so every
// answer, a secret included, is one line of in.
func NewScripted(in io.Reader, out io.Writer) *Reader {
	return &Reader{in: bufio.NewReader(in), out: out, fd: -1, ctx: context.Background()}
}

// WithContext makes Ctrl-C abandon a pending question.
//
// The dispatcher cancels its context on SIGINT. A wizard is a sequence of blocking
// reads, so without this the cancellation goes to a process that is not looking at it
// and the interrupt appears to be ignored: the question is still on screen, still
// waiting. Passing that context in is what turns Ctrl-C into ErrInterrupted, which the
// caller already treats as "abort and write nothing".
func (r *Reader) WithContext(ctx context.Context) *Reader {
	if ctx != nil {
		r.ctx = ctx
	}
	return r
}

// Interactive reports whether stdin is a terminal.
func (r *Reader) Interactive() bool { return r.fd >= 0 }

// Ask prompts for a value, offering def as the default. An empty answer takes the
// default, so pressing Enter through the whole wizard is a valid way to run it.
func (r *Reader) Ask(question, def string) (string, error) {
	var p string
	if def != "" {
		p = fmt.Sprintf("  %s %s ", ui.StyleWhite.Render(question), ui.StyleDim.Render("["+def+"]"))
	} else {
		p = fmt.Sprintf("  %s ", ui.StyleWhite.Render(question))
	}
	line, err := r.ask(p)
	if err != nil {
		return "", err
	}
	if line == "" {
		return def, nil
	}
	return line, nil
}

// AskSecret prompts without echoing. A non-empty def is shown as kept rather than as
// its value, so re-running the wizard never puts a secret on screen.
func (r *Reader) AskSecret(question, def string) (string, error) {
	shown := ""
	if def != "" {
		shown = "••••••(kept)"
	}
	if shown != "" {
		_, _ = fmt.Fprintf(r.out, "  %s %s ", ui.StyleWhite.Render(question), ui.StyleDim.Render("["+shown+"]"))
	} else {
		_, _ = fmt.Fprintf(r.out, "  %s ", ui.StyleWhite.Render(question))
	}

	if r.fd < 0 {
		// Not a terminal: read with echo rather than failing, but say so, because a
		// secret appearing in a transcript is worth knowing about.
		_, _ = fmt.Fprintf(r.out, "%s ", ui.StyleYellow.Render("(not a terminal: input will be visible)"))
		line, err := r.readLine()
		if err != nil {
			return "", err
		}
		if line == "" {
			return def, nil
		}
		return line, nil
	}

	// The terminal's state is captured before echo is turned off, because the restore
	// that ReadPassword does itself is a deferred call — and a deferred call does not
	// run when the read is abandoned. Leaving the terminal with echo disabled is worse
	// than the interrupt it came from: the shell you land back in stops showing what
	// you type, and nothing on screen explains why.
	state, stateErr := term.GetState(r.fd)

	type result struct {
		raw []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		raw, err := term.ReadPassword(r.fd)
		ch <- result{raw, err}
	}()

	select {
	case <-r.ctx.Done():
		if stateErr == nil {
			_ = term.Restore(r.fd, state)
		}
		_, _ = fmt.Fprintln(r.out)
		return "", ErrInterrupted
	case res := <-ch:
		_, _ = fmt.Fprintln(r.out)
		if res.err != nil {
			return "", res.err
		}
		value := strings.TrimSpace(string(res.raw))
		if value == "" {
			return def, nil
		}
		return value, nil
	}
}

// YesNo asks a yes/no question. def is the answer an empty line means.
func (r *Reader) YesNo(question string, def bool) (bool, error) {
	hint := "[Y/n]"
	if !def {
		hint = "[y/N]"
	}
	line, err := r.ask(fmt.Sprintf("  %s %s ", ui.StyleWhite.Render(question), ui.StyleDim.Render(hint)))
	if err != nil {
		return false, err
	}
	switch strings.ToLower(line) {
	case "":
		return def, nil
	case "y", "yes":
		return true, nil
	case "n", "no":
		return false, nil
	default:
		// An unrecognised answer is not a yes. Guessing here would be how a wizard
		// overwrites something the user did not agree to.
		return false, nil
	}
}

// Gate asks for a word to be typed exactly before something irreversible. Case matters, and
// an empty line is a refusal: there is no default, because the point is that the user typed
// the word, not that they pressed Enter.
func (r *Reader) Gate(question, word string) (bool, error) {
	line, err := r.ask(fmt.Sprintf("  %s %s ", ui.StyleWhite.Render(question), ui.StyleDim.Render("("+word+")")))
	if err != nil {
		return false, err
	}
	return line == word, nil
}

// ErrAborted is returned when the user ends input with Ctrl-D.
var ErrAborted = errors.New("aborted")

// ErrInterrupted is returned when the user presses Ctrl-C.
//
// Distinct from ErrAborted only so a caller can word its message differently; both mean
// "the user does not want this to continue", and callers treat them the same.
var ErrInterrupted = errors.New("interrupted")

// Cancelled reports whether err is either form of the user giving up.
//
// Callers should use this rather than comparing against one of them, since Ctrl-C and
// Ctrl-D differ only in which key was convenient.
func Cancelled(err error) bool {
	return errors.Is(err, ErrAborted) || errors.Is(err, ErrInterrupted)
}

// ask shows a prompt and reads the answer typed after it.
func (r *Reader) ask(prompt string) (string, error) {
	if r.fd < 0 {
		_, _ = fmt.Fprint(r.out, prompt)
		return r.readLine()
	}
	return r.edit(prompt)
}

// edit reads one answer on a terminal, doing the line editing itself.
//
// Left in canonical mode, the tty driver would handle Backspace and the rest, and it
// nearly does. But the driver tracks the cursor by counting every byte it passes to the
// terminal as a column — including the bytes inside the colour sequences the prompt is
// drawn with — so its idea of the column is off by the length of those sequences. That
// is harmless until it has to move the cursor by a computed amount, which is exactly
// what erasing a Tab is: it backs up "8 minus the column mod 8" cells from the wrong
// column, lands inside the prompt, and the next Backspace eats the prompt. A Tab is what
// anyone types at a "folder:" question hoping for completion, so this is not rare.
//
// The terminal is put in raw mode for the duration of the answer and the editing is
// done by x/term, which measures the prompt by what is visible. Tab is ignored (there is
// nothing to complete), the arrow keys and Ctrl-U/Ctrl-W work, and pasted text lands as
// typed. Ctrl-C is a byte rather than a signal in raw mode, so it is recognised here and
// reported as ErrInterrupted, the same thing the signal produces outside raw mode.
func (r *Reader) edit(prompt string) (string, error) {
	state, err := term.MakeRaw(r.fd)
	if err != nil {
		_, _ = fmt.Fprint(r.out, prompt)
		return r.readLine()
	}
	restore := func() { _ = term.Restore(r.fd, state) }

	in := &interruptReader{r: r.in}
	t := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{in, r.out}, prompt)
	// Without the width the editor assumes 80 columns and its cursor arithmetic is
	// wrong on a wider terminal once the line wraps. A zero size, which a terminal
	// that has not been told its size reports, is worse than the assumption.
	if w, h, err := term.GetSize(r.fd); err == nil && w > 0 && h > 0 {
		_ = t.SetSize(w, h)
	}

	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := t.ReadLine()
		ch <- result{line, err}
	}()

	select {
	case <-r.ctx.Done():
		// Restored here for the same reason AskSecret does it: the read that would
		// have restored the terminal has been abandoned, and leaving the shell in raw
		// mode is worse than the interrupt that caused it.
		restore()
		_, _ = fmt.Fprintln(r.out)
		return "", ErrInterrupted
	case res := <-ch:
		restore()
		if res.err != nil {
			if res.err == io.EOF {
				// x/term reports Ctrl-C and Ctrl-D alike as EOF; the reader saw which.
				_, _ = fmt.Fprintln(r.out)
				if in.interrupted {
					return "", ErrInterrupted
				}
				return "", ErrAborted
			}
			return "", res.err
		}
		return strings.TrimSpace(res.line), nil
	}
}

// interruptReader notices a Ctrl-C going past on its way to the line editor.
type interruptReader struct {
	r           io.Reader
	interrupted bool
}

func (i *interruptReader) Read(p []byte) (int, error) {
	n, err := i.r.Read(p)
	for _, b := range p[:n] {
		if b == 0x03 {
			i.interrupted = true
		}
	}
	return n, err
}

// readLine reads one answer from a non-terminal stdin, abandoning it if the context is
// cancelled.
//
// The read runs on its own goroutine because a blocking read on stdin cannot be
// cancelled: there is no portable way to unblock one. So the read is left behind rather
// than interrupted, which is safe here because the only thing that follows an interrupt
// is the process exiting. What matters is that the wizard stops asking questions.
func (r *Reader) readLine() (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := r.in.ReadString('\n')
		ch <- result{line, err}
	}()

	select {
	case <-r.ctx.Done():
		_, _ = fmt.Fprintln(r.out)
		return "", ErrInterrupted
	case res := <-ch:
		line, err := res.line, res.err
		if err != nil {
			if err == io.EOF && strings.TrimSpace(line) != "" {
				return strings.TrimSpace(line), nil
			}
			if err == io.EOF {
				_, _ = fmt.Fprintln(r.out)
				return "", ErrAborted
			}
			return "", err
		}
		return strings.TrimSpace(line), nil
	}
}
