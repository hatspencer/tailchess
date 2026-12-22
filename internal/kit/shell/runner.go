package shell

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"

	"tailchess/internal/kit/pty"
	"tailchess/internal/kit/ui"
)

// A job is one command line running: the tool's own binary run as a child with the typed
// words (runner, here), or a command's Run function called in this process (inproc.go). Both
// hand the model the same events through the same three calls, so the tab, the footer and the
// tests do not care which it is.

// event is one thing a job said: a line, the line it is in the middle of, a clipboard write,
// a question, or the end.
type event struct {
	line string
	// live is the unfinished last line, partial marks an event carrying it.
	live    string
	partial bool
	clip    string
	ask     *ask

	done    bool
	code    int
	err     error
	elapsed time.Duration
}

// job is a running command line.
type job interface {
	// next blocks until the job says something, and returns the end only after every line.
	next() event
	// stop asks the job to end. It returns at once; the end arrives through next.
	stop()
	// stopped reports whether stop was called.
	stopped() bool
	// setSize tells the job how wide its pane is.
	setSize(cols int)
}

// stream is the half of a job both kinds share: the event channel and the end.
type stream struct {
	events chan event
	done   chan event
	// quit is closed when the job ends before its output does, so the reader stops sending.
	// events is never closed: a reader still blocked on a terminal a grandchild holds could
	// otherwise send on a closed channel the moment that grandchild writes.
	quit     chan struct{}
	quitOnce sync.Once
	// ended is closed once the end has been handed over.
	ended    chan struct{}
	doneOnce sync.Once
	start    time.Time

	mu     sync.Mutex
	halted bool
}

func newStream() stream {
	return stream{events: make(chan event, 256), done: make(chan event, 1), quit: make(chan struct{}), ended: make(chan struct{}), start: time.Now()}
}

// emit hands an event to the job's reader, or reports false once the job has ended without it.
func (s *stream) emit(ev event) bool {
	select {
	case <-s.quit:
		return false
	default:
	}
	select {
	case s.events <- ev:
		return true
	case <-s.quit:
		return false
	}
}

func (s *stream) abandon() { s.quitOnce.Do(func() { close(s.quit) }) }

func (s *stream) finish(ev event) {
	s.doneOnce.Do(func() {
		ev.done = true
		ev.elapsed = time.Since(s.start)
		s.done <- ev
		close(s.ended)
	})
}

func (s *stream) next() event {
	select {
	case ev := <-s.events:
		return ev
	case d := <-s.done:
		select {
		case ev := <-s.events:
			s.done <- d
			return ev
		default:
			return d
		}
	}
}

func (s *stream) markStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.halted {
		return false
	}
	s.halted = true
	return true
}

func (s *stream) stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.halted
}

// runner is a child process on a pseudo-terminal, so it keeps its colours and its progress
// lines, read in chunks. A child cannot answer a prompt: stdin is closed, so a command that
// would ask fails at once rather than hanging on a question nobody can see. Commands that ask
// run in this process instead, where the shell answers for them (IO.Ask).
type runner struct {
	stream
	cmd    *exec.Cmd
	cancel context.CancelFunc
	pty    bool
	master *os.File
}

// drainGrace is how long output may keep coming after the child has exited, from whatever it
// left running with the terminal open: a daemon, a backgrounded job, an ssh master. Past it the
// job ends anyway, rather than showing as running for as long as the grandchild lives.
const drainGrace = 2 * time.Second

// childRows is the height a child is told it has: enough for a progress frame, never the whole
// terminal, because the pane is smaller than the terminal and a pager that believed it would
// wait for a keypress nobody can send.
const childRows = 24

func startRunner(argv, env []string, cols int) (*runner, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = env
	reader, child, isPTY, err := outputChannel()
	if err != nil {
		cancel()
		return nil, err
	}
	cmd.Stdout, cmd.Stderr, cmd.Stdin = child, child, nil
	setPgid(cmd)
	if err := cmd.Start(); err != nil {
		cancel()
		_ = reader.Close()
		_ = child.Close()
		return nil, err
	}
	_ = child.Close()
	r := &runner{stream: newStream(), cmd: cmd, cancel: cancel, pty: isPTY, master: reader}
	r.setSize(cols)
	readDone := make(chan struct{})
	go func() { defer close(readDone); r.read(reader) }()
	go func() {
		// Reaped as soon as it exits, not after its output ends: a grandchild holding the
		// terminal would otherwise keep the read, and so the job, open for as long as it lives.
		werr := cmd.Wait()
		select {
		case <-readDone:
		case <-time.After(drainGrace):
			r.abandon()
		}
		code := 0
		var exitErr *exec.ExitError
		if errors.As(werr, &exitErr) {
			code, werr = exitErr.ExitCode(), nil
		}
		cancel()
		r.finish(event{code: code, err: werr})
	}()
	return r, nil
}

// outputChannel is a pty when the platform has one, a pipe otherwise: lose the colour, not the
// command.
func outputChannel() (reader, child *os.File, isPTY bool, err error) {
	if m, s, err := pty.Open(); err == nil {
		return m, s, true, nil
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil, false, err
	}
	return pr, pw, false, nil
}

// eofReader turns the EIO a pty master returns once the child has gone into an EOF; left as it
// is, a command that finished perfectly well looks like it failed with "input/output error".
type eofReader struct {
	f   *os.File
	pty bool
}

func (r *eofReader) Read(p []byte) (int, error) {
	n, err := r.f.Read(p)
	if r.pty && err != nil && errors.Is(err, syscall.EIO) {
		return n, io.EOF
	}
	return n, err
}

func (r *runner) setSize(cols int) {
	if !r.pty || r.master == nil || cols <= 0 {
		return
	}
	_ = pty.SetSize(r.master, pty.Size{Rows: childRows, Cols: cols})
}

func (r *runner) read(f *os.File) {
	defer func() { _ = f.Close() }()
	src := &eofReader{f: f, pty: r.pty}
	var sp splitter
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 && !sp.feed(buf[:n], r.emit) {
			return
		}
		if err != nil {
			sp.flush(r.emit)
			return
		}
	}
}

func (r *runner) stop() {
	if !r.markStopped() {
		return
	}
	if r.cmd.Process != nil {
		killGroup(r.cmd.Process.Pid)
	}
	r.cancel()
}

// childEnv is the environment a job runs in: colour forced when the shell has it, the shell
// marker, no banner, no pager.
//
// The resolved colour profile and background are handed down (ui.ColorEnviron) so the child
// never asks the terminal itself: the terminal it would ask is this program, which is not
// listening for the answer, and the child would wait out the query's timeout on every command.
func childEnv(base []string, cols int) []string {
	env := append([]string{}, base...)
	if ui.ColorEnabled() {
		env = append(env, ui.EnvForceColor+"=1")
		env = append(env, ui.ColorEnviron()...)
		env = append(env, "COLORTERM=truecolor", "CLICOLOR_FORCE=1")
		if t := os.Getenv("TERM"); t == "" || t == "dumb" {
			env = append(env, "TERM=xterm-256color")
		}
	} else {
		env = append(env, "NO_COLOR=1")
	}
	return append(env, ui.EnvShell+"=1", ui.EnvNoBanner+"=1",
		"COLUMNS="+strconv.Itoa(max(cols, 20)), "LINES="+strconv.Itoa(childRows),
		"PAGER=cat", "GIT_PAGER=cat")
}

// selfPath is this binary, so a job runs exactly the build the shell is: a developer trying
// ./tchess from a checkout would otherwise get the installed copy.
func selfPath(name string) string {
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return name
}
