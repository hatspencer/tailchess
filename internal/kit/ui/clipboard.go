package ui

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
)

// The clipboard.
//
// Two kinds of thing put text on it. A user action, a mouse selection in an interactive
// session or an explicit "copy" key, which is the request itself and is not gated. And an
// automatic copy of a value a command just produced (an identifier, a token-free URL, a
// command line to run next): the next thing that value does is get pasted somewhere, and
// retyping it off a screen is how a mistake starts. CopyValue is that one, and it is gated.
//
// It is done two ways at once. OSC 52 asks the terminal itself, which is the only way that
// works over SSH and inside tmux. A clipboard tool on the machine is asked as well, because a
// terminal that ignores OSC 52 ignores it silently, and "copied" followed by an empty paste is
// the worst outcome. Whichever of the two works, works; both working puts the same text there
// twice, which is invisible. Over SSH the tool is skipped: it would talk to the remote
// machine's display, if it has one, and never reach the clipboard the person pastes from.
//
// Inside a Bubble Tea program the sequence goes through the renderer instead (tea.SetClipboard)
// and only the tool half comes from here (RunClipboardTool), so both surfaces share one tool
// path and one SSH rule.
//
// The sequence is written straight to stdout as one write of one complete sequence, so it
// cannot land inside a frame. Inside a pane of the tool's own shell the child's stdout is a
// pseudo-terminal and a pane sanitiser would drop the sequence with every other OSC, so
// IsClipboardSequence lets the session pick it out first and forward it to the real terminal,
// exactly as it does a desktop notification.
//
// The automatic copy is gated the way the notification is: it needs a terminal, because an
// escape sequence in a redirected transcript is garbage; <PREFIX>_NO_CLIPBOARD=1 turns it off
// for one command, and a remembered preference (SetClipboard) for every command. Someone who
// keeps something on their clipboard while running a batch should not have it replaced.

// clipboardPref is the remembered choice for automatic copies.
var clipboardPref = true

// SetClipboard records whether automatic copies are wanted. The dispatcher calls it from the
// preferences file at startup; an interactive session calls it again when a command run
// inside it changes the preference.
func SetClipboard(on bool) { clipboardPref = on }

// ClipboardEnabled reports whether an automatic copy may be made from this process.
func ClipboardEnabled() bool {
	if !clipboardPref || os.Getenv(EnvNoClipboard) != "" {
		return false
	}
	return platform.IsTTY()
}

// CopyValue puts a value a command just produced on the clipboard, when automatic copies are
// wanted, and reports whether it did so the caller can say so. Best-effort: nothing a command
// does may depend on the clipboard, so nothing here can fail it.
func CopyValue(v string) bool {
	if v == "" || !ClipboardEnabled() {
		return false
	}
	CopyToClipboard(v)
	return true
}

// CopyToClipboard puts text on the clipboard, both ways, unconditionally.
func CopyToClipboard(text string) {
	_, _ = os.Stdout.WriteString(ClipboardSequence(text))
	RunClipboardTool(text)
}

// ClipboardSequence is the OSC 52 write: ESC ] 52 ; c ; base64 BEL.
func ClipboardSequence(text string) string { return ansi.SetSystemClipboard(text) }

// IsClipboardSequence reports whether s begins with an OSC 52 sequence, and how long it
// is. A host shell uses it to find a child's clipboard writes in the output it is about to
// sanitise.
func IsClipboardSequence(s string) (n int, ok bool) {
	if !strings.HasPrefix(s, "\x1b]52;") {
		return 0, false
	}
	return oscEnd(s)
}

// RunClipboardTool hands the text to the first clipboard program that takes it, the half of
// a copy that does not depend on the terminal honouring OSC 52. It blocks for at most a few
// seconds; call it off a program's update loop.
//
// Wayland first, since on a Wayland session xclip talks to XWayland's clipboard, which
// is not the one the rest of the desktop pastes from. Bounded by a timeout: a tool with
// no display to talk to should fail at once, and one that hangs instead must not hold a
// goroutine forever. Over SSH no tool is tried (see above).
func RunClipboardTool(text string) {
	if overSSH() {
		return
	}
	for _, tool := range clipboardTools() {
		path, err := exec.LookPath(tool[0])
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cmd := exec.CommandContext(ctx, path, tool[1:]...)
		cmd.Stdin = strings.NewReader(text)
		err = cmd.Run()
		cancel()
		if err == nil {
			return
		}
	}
}

// clipboardTools is the candidates for this platform, in the order to try them.
func clipboardTools() [][]string {
	switch runtime.GOOS {
	case "darwin":
		return [][]string{{"pbcopy"}}
	case "windows":
		return [][]string{{"clip.exe"}}
	}
	tools := [][]string{
		{"xclip", "-selection", "clipboard", "-in"},
		{"xsel", "--clipboard", "--input"},
		{"clip.exe"}, // WSL
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		tools = append([][]string{{"wl-copy"}}, tools...)
	}
	return tools
}

// overSSH reports whether the process runs in an SSH session: SSH_CONNECTION is set by every
// sshd, SSH_TTY for interactive sessions, and some environments keep only the second.
func overSSH() bool { return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" }
