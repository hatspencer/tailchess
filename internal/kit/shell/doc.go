// Package shell is a tool's interactive surface: a full-screen session with a home page, one
// tab per command that ran, a line editor with completion and history, questions answered on
// the prompt line, and mouse selection that copies. A tool opens it with no arguments on a
// terminal, or with an explicit `tchess shell`.
//
// # Using it
//
// A tool hands Run a Spec: its name, its commands, and what its home page shows. The commands
// usually come from the tool's registry table, so the shell offers exactly what the command
// line does:
//
//	func shellCmd(t *registry.Table[*app.Context]) int {
//		spec := shell.Spec{
//			Word: "TAILCHESS", Tagline: "does one thing well", // Short derives: "MY"
//			Commands: shell.FromTable(t, runInShell, "shell"),
//			Quick:    []string{"status", "widgets"},
//			Status:   func() shell.Status { return shell.Status{Verdict: "● ready"} },
//		}
//		if err := shell.Run(spec); err != nil {
//			fmt.Fprintln(os.Stderr, "tchess:", err)
//			return 1
//		}
//		return 0
//	}
//
//	// runInShell runs one command in this process with the shell's IO; newContext is the
//	// tool's own: a command context writing to io.Stdout and io.Stderr, asking through io.Ask.
//	func runInShell(ctx context.Context, c *registry.Command[*app.Context], args []string, io shell.IO) int {
//		return c.Run(newContext(ctx, io), args)
//	}
//
// The home page is the tool's: Status gives its header facts, its verdict, its facts and its
// cards, Art its animation, OneBand one dense band, Refresh the interval of Status. Logo
// replaces the box-font wordmark with the tool's own rows: its art, one row with the plain
// name, or one empty row for no mark.
//
// Run returns ErrNoTerminal (wrapped) when it cannot host a full screen: no terminal on
// stdin and stdout (platform.CanHostFullscreen), TERM=dumb, or already inside a shell's tab.
// The caller prints the error and points at the plain commands; nothing is drawn.
//
// # Rules
//
// The shell keeps a few rules so a tool can rely on it:
//
//   - The frame is exactly the terminal, never a row taller or a cell wider, at every size
//     down to a "too small" notice. Every row is cut to the width, styled or not.
//   - Only the tool's commands and the Builtins run. An unknown word is refused with a hint,
//     never passed to a system shell. Lines are split with shell-style quoting (Split), but
//     there is no globbing, piping, redirection or variable expansion.
//   - A command the registry marks as writing (Command.Writes) asks yes or no on the prompt
//     line before it runs, unless the line already carries ConfirmFlag. A yes runs it with
//     IO.Confirmed set, and a child gets ConfirmFlag appended, so the command's own guard
//     does not ask again.
//   - A command's output is kept as it was written, colour and links included; cursor
//     movement, screen clears and other control sequences are dropped, so a command cannot
//     redraw the shell. A clipboard write (OSC 52) from a command is forwarded to the
//     terminal rather than printed.
//   - Answers are never recorded in the history, and a secret is never drawn.
//   - The shell never blocks its screen: commands run off the screen's goroutine, and Status
//     is called off it too.
//
// # Commands: in process or as a child
//
// A Command with Run set runs in this process, on its own goroutine, with an IO: writers that
// stream into its tab line by line, the width of the tab, an Asker for questions, and whether
// the user confirmed. Its context is cancelled when the user stops it. In-process commands are
// fast and can ask questions; they must write through IO, never to os.Stdout.
//
// A Command with Run nil runs as a child process: Argv (default this binary with the command's
// name) plus the line's arguments, under a pseudo-terminal where the platform has one so its
// output keeps its colour, with no stdin, COLUMNS set to the tab's width, and pagers turned
// off. A child cannot ask questions; it is stopped with its whole process group. A child that
// leaves a grandchild holding the terminal still ends its job when it exits.
//
// A Screen command (an Interactive one in the registry) takes the whole terminal: the shell
// steps aside, runs it, and comes back with its last lines of error output in the tab.
//
// # Questions
//
// An in-process command asks through IO.Ask, which has the methods of prompt.Reader: Ask
// (free text with a default), AskSecret (no echo), YesNo, and Gate (type a word to go on).
// The question takes the prompt line, the command's tab comes to the front, and the line being
// typed is set aside until the answer. Enter answers; esc or ctrl+c refuses
// (prompt.ErrInterrupted); ctrl+d on an empty answer is prompt.ErrAborted. The question and
// its answer stay in the transcript, a secret as dots.
//
// # Keys
//
//	enter            run the line, or answer the question
//	tab, shift+tab   complete, walk the menu; on an empty line, the next or previous tab
//	up, down         history, only lines that start with what is typed (ctrl+p, ctrl+n too)
//	ctrl+r           search the history; again for an older match; enter runs it
//	right, end       take the dim suggestion from history
//	ctrl+c           stop the command in front; on an idle line, clear it; twice to leave
//	ctrl+d           on an empty line, leave (twice when something is running)
//	pgup, pgdown     scroll the transcript (shift+up, shift+down by a line; the wheel too)
//	ctrl+l           clear the tab;  alt+w close it;  alt+1..9 go to a tab
//	alt+m            mouse reporting on or off
//
// The line editor has the usual emacs keys: ctrl+a, ctrl+e, ctrl+b, ctrl+f, alt+b, alt+f,
// ctrl+w, ctrl+u, ctrl+k, ctrl+h, and alt or ctrl with the arrows to move by words.
//
// # Completion
//
// Tab completes the word under the cursor: the first word from the commands, their aliases
// and the Builtins; later words from Command.Complete, which FromTable builds from the
// registry (subcommands, flags after a dash, nothing after a flag that takes a value, and the
// positional argument's values, static or computed). One candidate is applied with a space
// after it; several are extended to what they share and shown in a menu above the prompt,
// which tab and shift+tab walk.
//
// # Selection and the clipboard
//
// With mouse reporting on (the default) the shell draws its own selection: drag to select,
// double-click for a word, triple-click for the line, and release to copy. Selection works in
// cells, so wide runes are taken whole and styling never splits a character; a selection that
// runs to the right edge takes the rest of a line the tab cut off. A copy goes to the terminal
// as OSC 52, and to a local clipboard tool too (wl-copy, xclip, xsel, pbcopy, clip.exe), unless
// the session is over SSH, where the local tool would be the wrong machine's. Alt+m hands the
// mouse back to the terminal, for terminals that do not take OSC 52.
//
// # History
//
// Lines that ran are kept, newest last, HistoryMax of them, in HistoryPath: the tool's state
// directory (TCHESS_STATE_DIR, else $XDG_STATE_HOME or ~/.local/state, under the tool's
// name), written 0600. A line that repeats the one before it is kept once. Spec.History "-"
// keeps none on disk.
//
// # Testing a shell
//
// Harness drives a shell with no terminal, for ordinary tests: it types, presses keys, clicks
// and drags, runs what the shell returns, waits until the shell is idle, and gives the frame as
// plain text (Frame) or with its escapes (Styled), the clipboard writes (Copied), and the
// question being asked (Asking). Its clock moves only when told to, so a frame is the same on
// every run. Frame (the function) is one still frame of the home page at a size, for golden
// tests and previews.
package shell
