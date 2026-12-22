// Package platform answers the questions about the machine and the terminal that a CLI must
// get right: is there a terminal on stdout, on stdin, both (can a full-screen program run
// here), are we under CI, how wide is the terminal, what is this OS called for a human, which
// editor and shell to launch, and which container engine (Docker or Podman) actually works.
//
// The terminal gates, and which one to use:
//
//   - IsTTY: stdout is a terminal. Gate colour and decoration on it.
//   - IsStdinTTY: stdin is a terminal. Gate a question on it: output may be redirected while
//     input is still a keyboard.
//   - StdinInteractive: a person is on stdin, honouring the test seams. Gate animation on it
//     as well as on IsTTY: a hook can hand a command a terminal on stdout while stdin carries
//     a JSON payload, and an agent, not a person, reads the output.
//   - CanHostFullscreen: both, for real. Gate every Bubble Tea program on this, never on IsTTY
//     alone.
//   - InCI: a CI runner. Treat as non-interactive even when a pseudo-terminal is attached.
//
// SetTTYForTest and SetStdinTTYForTest are the one test seam for IsTTY and StdinInteractive,
// so terminal-gated drawing can be exercised under `go test`, which has no terminal.
//
//	if !platform.CanHostFullscreen() {
//		return printPlain(rows) // a pipe, a captured child, CI
//	}
//	_, err := tea.NewProgram(model).Run()
package platform

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"golang.org/x/term"
)

// IsMacOS reports whether this is macOS.
func IsMacOS() bool { return runtime.GOOS == "darwin" }

// OS returns a human readable operating system name for banners and doctor.
//
// On Linux this prefers PRETTY_NAME from /etc/os-release, which is what tells
// "Ubuntu 24.04" apart from "Fedora 41" — the distinction that matters when
// someone reports a bug. On macOS it asks sw_vers, the only source of the
// product version.
func OS() string {
	switch runtime.GOOS {
	case "linux":
		if name := osReleasePretty(); name != "" {
			return name
		}
		return "Linux"
	case "darwin":
		if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
			if v := strings.TrimSpace(string(out)); v != "" {
				return "macOS " + v
			}
		}
		return "macOS"
	default:
		return runtime.GOOS
	}
}

func osReleasePretty() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	var name string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, value, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		value = strings.Trim(value, `"'`)
		switch key {
		case "PRETTY_NAME":
			return value
		case "NAME":
			// Remembered but not returned yet: PRETTY_NAME may still appear
			// further down the file and is the better answer.
			name = value
		}
	}
	return name
}

// Arch reports the CPU architecture using the same vocabulary uname -m does, so
// existing notes and bug reports still line up. Go spells them amd64 and arm64;
// uname says x86_64 and arm64.
func Arch() string {
	if runtime.GOARCH == "amd64" {
		return "x86_64"
	}
	return runtime.GOARCH
}

// ReleaseTarget is the "<os>-<arch>" suffix of this machine's build artifact, spelled the
// way build.sh's dist target spells it: dist/<tool>-linux-amd64.
//
// This deliberately does NOT use OS() or Arch(): those two are for humans and return
// "Ubuntu 24.04" and "x86_64", while the build names its output from GOOS and GOARCH.
// Building a filename from the human-readable pair yields a path that never exists, which
// is a silent failure: "no binary for this machine" while one is sitting right there.
func ReleaseTarget() string {
	return runtime.GOOS + "-" + runtime.GOARCH
}

// TermCols is the terminal width, defaulting to 80 when neither stdout nor stderr is a
// terminal (a pipe, a file, CI). Rules, tables and banners are sized from this.
func TermCols() int {
	if w, ok := TermWidth(); ok {
		return w
	}
	return 80
}

// TermWidth is the width of the terminal on stdout or stderr, else $COLUMNS, and false when
// neither says. Separate from TermCols so a caller with a better default for a pipe than 80 can
// tell "the terminal is 80 wide" from "there is no terminal".
func TermWidth() (int, bool) {
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 {
			return w, true
		}
	}
	if v := os.Getenv("COLUMNS"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

// TermRows is the terminal height in lines, defaulting to 24 when there is no terminal. An
// animation that redraws a block in place by moving the cursor back up asks it first: the
// block has to fit on screen, or the cursor cannot get back to its top.
func TermRows() int {
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		if _, h, err := term.GetSize(int(f.Fd())); err == nil && h > 0 {
			return h
		}
	}
	if v := os.Getenv("LINES"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return 24
}

// ttyOverride forces the answer of IsTTY for a test, and is nil in any real run.
//
// Every animation and live table gates on IsTTY, and `go test` has no terminal, so the code
// paths behind that gate are otherwise unreachable from a test and ship unexercised. A test
// seam here, rather than in each package that asks, keeps the single source of truth for "is
// there a terminal" in one place, and it is write-only through SetTTYForTest so nothing in a
// real run can reach it.
var ttyOverride *bool

// SetTTYForTest forces IsTTY to report want, and returns a function that restores the
// previous state. Intended only for tests that need to exercise terminal-gated behaviour
// where there is no terminal; a real invocation never calls it.
func SetTTYForTest(want bool) func() {
	prev := ttyOverride
	ttyOverride = &want
	return func() { ttyOverride = prev }
}

// IsTTY reports whether stdout is an interactive terminal. Colour and decoration key off
// this; anything that also reads keys must use CanHostFullscreen instead.
func IsTTY() bool {
	if ttyOverride != nil {
		return *ttyOverride
	}
	return term.IsTerminal(int(os.Stdout.Fd()))
}

// IsStderrTTY reports whether stderr is an interactive terminal: what anything written to
// stderr as decoration (an escape sequence that changes the terminal) must check, since
// `tchess x 2>log` leaves stdout a terminal and makes stderr a file. It honours the same test
// seam as IsTTY, so a test that pretends to have a terminal has one on both streams.
func IsStderrTTY() bool {
	if stderrOverride != nil {
		return *stderrOverride
	}
	if ttyOverride != nil {
		return *ttyOverride
	}
	return term.IsTerminal(int(os.Stderr.Fd()))
}

// stderrOverride is the stderr twin of ttyOverride, for a test of `tchess x 2>log`: a
// terminal on stdout and a file on stderr.
var stderrOverride *bool

// SetStderrTTYForTest forces IsStderrTTY to report want, and returns a restore function.
func SetStderrTTYForTest(want bool) func() {
	prev := stderrOverride
	stderrOverride = &want
	return func() { stderrOverride = prev }
}

// IsStdinTTY reports whether stdin is a terminal, which is what a prompt needs: output may
// legitimately be redirected while input is a keyboard. It ignores the test seams; use
// StdinInteractive where a test must be able to steer the answer.
func IsStdinTTY() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// stdinOverride is the stdin twin of ttyOverride, for a test that needs a terminal on stdout
// and a pipe on stdin: the shape a hook gives a command.
var stdinOverride *bool

// SetStdinTTYForTest forces StdinInteractive to report want, and returns a restore function.
func SetStdinTTYForTest(want bool) func() {
	prev := stdinOverride
	stdinOverride = &want
	return func() { stdinOverride = prev }
}

// StdinInteractive reports whether a person is on the other end of stdin.
//
// Animation may ask this as well as IsTTY because a hook can hand a command a terminal on
// stdout while stdin is the hook's JSON payload, and an agent reads that output. A stdout
// override set by a test implies an interactive stdin too, so terminal-gated tests need one
// switch, not two.
func StdinInteractive() bool {
	if stdinOverride != nil {
		return *stdinOverride
	}
	if ttyOverride != nil {
		return *ttyOverride
	}
	return IsStdinTTY()
}

// InCI reports whether the process runs under a CI system. CI is set by nearly every runner,
// and CONTINUOUS_INTEGRATION by some older ones. "false" and "0" are honoured as the explicit
// negative some environments set.
func InCI() bool {
	for _, k := range ciVars {
		switch v := os.Getenv(k); v {
		case "", "0", "false":
		default:
			return true
		}
	}
	return false
}

// ciVars are the variables InCI reads.
var ciVars = []string{"CI", "CONTINUOUS_INTEGRATION"}

// CanHostFullscreen reports whether this process can run an interactive full-screen
// program: a bubbletea TUI, a live table, a picker. It needs a terminal to draw on and
// a terminal to read keys from, so it is the conjunction of the two above.
//
// The stdin half is the one that is easy to forget and expensive to get wrong. A child
// of a tool's shell is given a pseudo-terminal on stdout but no stdin at all, so IsTTY is
// true while there is nothing to read; a program gated on IsTTY alone starts, waits for
// input that can never arrive, and hangs with the run apparently stuck. Any command that
// launches a Bubble Tea program with tea.NewProgram must gate on this, not on IsTTY, and
// fall back to plain output when it is false. A command that a full-screen session hands
// the real terminal to (tea.ExecProcess) is only reachable from a session that has one.
//
// The stdin half deliberately ignores the test seams: under `go test` this is always false,
// so a test that forces IsTTY to exercise drawing code can never start a real full-screen
// program that would wait for keys nobody types.
func CanHostFullscreen() bool { return IsTTY() && IsStdinTTY() }

// Editor honours $VISUAL then $EDITOR, then the first of a short list that
// exists. Returns the command and its arguments already split, because $EDITOR
// is allowed to carry flags ("code --wait").
func Editor() ([]string, error) {
	candidates := []string{os.Getenv("VISUAL"), os.Getenv("EDITOR"), "nano", "vim", "vi"}
	for _, c := range candidates {
		if strings.TrimSpace(c) == "" {
			continue
		}
		parts := strings.Fields(c)
		if _, err := exec.LookPath(parts[0]); err == nil {
			return parts, nil
		}
	}
	return nil, fmt.Errorf("no editor found: set $EDITOR")
}

// Shell is the user's login shell, for a command that opens one. $SHELL is the only portable
// source; otherwise the first of zsh, bash and sh that exists.
func Shell() string {
	if s := os.Getenv("SHELL"); s != "" {
		if _, err := exec.LookPath(s); err == nil {
			return s
		}
	}
	for _, s := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(s); err == nil {
			return s
		}
	}
	return "/bin/sh"
}

// OpenURL is best effort and used only for informational links.
func OpenURL(url string) error {
	var cmd string
	if IsMacOS() {
		cmd = "open"
	} else {
		cmd = "xdg-open"
	}
	bin, err := exec.LookPath(cmd)
	if err != nil {
		return err
	}
	return exec.Command(bin, url).Start()
}

// LookPath is exec.LookPath with the error swallowed, for the many places that
// only want to know whether a tool exists.
func LookPath(bin string) (string, bool) {
	p, err := exec.LookPath(bin)
	return p, err == nil
}
