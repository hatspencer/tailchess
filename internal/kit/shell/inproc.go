package shell

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/ui"
)

// inproc is a command's Run function called on a goroutine of this process, its output
// streamed into the tab line by line and its questions asked on the shell's prompt line.
//
// What it gives up against a child: isolation. It shares the process's globals, so a command
// that writes to os.Stdout directly lands on the alt screen, and one that ignores its context
// cannot be killed, only abandoned. What it gains: a command can ask (IO.Ask), and it starts in
// microseconds. Commands that only report are fine either way.
type inproc struct {
	stream
	ctx    context.Context
	cancel context.CancelFunc
	cols   atomic.Int64
}

// capturedJobs counts the in-process jobs running, so ui's captured mode (animations draw
// their still frame, nothing moves the cursor) is on exactly while at least one is.
var capturedJobs atomic.Int64

func startInproc(run func(context.Context, IO, []string) int, args []string, cols int, confirmed bool) *inproc {
	ctx, cancel := context.WithCancel(context.Background())
	j := &inproc{stream: newStream(), ctx: ctx, cancel: cancel}
	j.cols.Store(int64(cols))
	out := &lineWriter{emit: j.emit}
	stdio := IO{Stdout: out, Stderr: out, Ask: &asker{j: j}, Cols: cols, Confirmed: confirmed}
	if capturedJobs.Add(1) == 1 {
		ui.SetCaptured(true)
	}
	go func() {
		var code int
		var err error
		func() {
			// A panic in a command must not take the shell down with it: the terminal would be
			// left in the alternate screen with the mouse reporting on, which reads as a hung
			// terminal. It is reported as the command's failure instead.
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("panic: %v", r)
				}
			}()
			code = run(ctx, stdio, args)
		}()
		out.close()
		if capturedJobs.Add(-1) == 0 {
			ui.SetCaptured(false)
		}
		cancel()
		j.finish(event{code: code, err: err})
	}()
	return j
}

// stop cancels the command's context. A command that watches it ends; one that does not is
// abandoned after drainGrace: the tab says it stopped, and whatever it still writes is dropped.
func (j *inproc) stop() {
	if !j.markStopped() {
		return
	}
	j.cancel()
	go func() {
		t := time.NewTimer(drainGrace)
		defer t.Stop()
		select {
		case <-t.C:
			j.abandon()
			j.finish(event{err: fmt.Errorf("still running after it was stopped; its output is dropped")})
		case <-j.ended:
		}
	}()
}

func (j *inproc) setSize(cols int) { j.cols.Store(int64(cols)) }

// lineWriter is the Stdout and Stderr an in-process command writes to. Both are one writer, so
// the two streams interleave in the order they were written, as they do on a terminal.
type lineWriter struct {
	mu     sync.Mutex
	sp     splitter
	emit   func(event) bool
	closed bool
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || !w.sp.feed(p, w.emit) {
		w.closed = true
		return 0, io.ErrClosedPipe
	}
	return len(p), nil
}

func (w *lineWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		w.sp.flush(w.emit)
		w.closed = true
	}
}

// asker asks an in-process command's questions on the shell's prompt line. Each question is
// an event in the same stream as the output, so it appears after everything the command
// printed before asking, and the command's goroutine waits for the answer.
type asker struct{ j *inproc }

type askReply struct {
	text string
	err  error
}

func (a *asker) ask(q *ask) (string, error) {
	reply := make(chan askReply, 1)
	q.answer = func(text string, err error) {
		reply <- askReply{text, err}
	}
	if !a.j.emit(event{ask: q}) {
		return "", prompt.ErrInterrupted
	}
	select {
	case r := <-reply:
		return r.text, r.err
	case <-a.j.ctx.Done():
		return "", prompt.ErrInterrupted
	}
}

// Ask asks for a value; an empty answer is def.
func (a *asker) Ask(question, def string) (string, error) {
	v, err := a.ask(&ask{kind: askText, question: question, def: def})
	if err == nil && v == "" {
		v = def
	}
	return v, err
}

// AskSecret asks without echo; an empty answer keeps def, which is never shown.
func (a *asker) AskSecret(question, def string) (string, error) {
	v, err := a.ask(&ask{kind: askSecret, question: question, def: def})
	if err == nil && v == "" {
		v = def
	}
	return v, err
}

// YesNo asks a yes/no question; an empty answer is def, anything unrecognised is no.
func (a *asker) YesNo(question string, def bool) (bool, error) {
	v, err := a.ask(&ask{kind: askYesNo, question: question, yes: def})
	if err != nil {
		return false, err
	}
	return yesNo(v, def), nil
}

// Gate asks for word to be typed exactly.
func (a *asker) Gate(question, word string) (bool, error) {
	v, err := a.ask(&ask{kind: askGate, question: question, word: word})
	if err != nil {
		return false, err
	}
	return v == word, nil
}

// yesNo reads an answer the way prompt.YesNo does: empty is the default, y or yes is yes, and
// anything else is a no, because guessing here is how something gets overwritten that the
// user did not agree to.
func yesNo(answer string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "":
		return def
	case "y", "yes":
		return true
	}
	return false
}

// screenExec runs an in-process command that takes the whole terminal, through tea.Exec: the
// shell steps aside, the command gets the real terminal and a real prompt, and the shell comes
// back when it returns.
type screenExec struct {
	run       func(context.Context, IO, []string) int
	args      []string
	confirmed bool
	stdin     io.Reader
	stdout    io.Writer
	stderr    io.Writer
	code      int
}

func (s *screenExec) SetStdin(r io.Reader)  { s.stdin = r }
func (s *screenExec) SetStdout(w io.Writer) { s.stdout = w }
func (s *screenExec) SetStderr(w io.Writer) { s.stderr = w }

func (s *screenExec) Run() (err error) {
	if s.stdout == nil {
		s.stdout = os.Stdout
	}
	if s.stderr == nil {
		s.stderr = os.Stderr
	}
	// The shell's renderer has stepped aside and reset the terminal's colours with it; the
	// command paints them itself while it has the terminal, as it would run on its own.
	ui.SetViewPaints(false)
	ui.PaintTerminal()
	defer ui.SetViewPaints(true)
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	cols := platform.TermCols()
	s.code = s.run(context.Background(), IO{Stdout: s.stdout, Stderr: s.stderr, Ask: prompt.New(), Cols: cols, Confirmed: s.confirmed}, s.args)
	if s.code != 0 {
		return fmt.Errorf("exited %d", s.code)
	}
	return nil
}
