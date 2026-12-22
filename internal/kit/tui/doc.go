// Package tui is the small Bubble Tea (v2) layer the kit shares: one-off interactive screens
// (Choose, Confirm, or any model through Session.Run) and the background self-update as
// commands and messages (CheckCmd, StartCmd). A screen that is the whole point of a command
// stays in that command; this package only holds what every such screen would otherwise
// re-implement.
//
// # Rules
//
//   - A Bubble Tea program only runs on a terminal this process owns: stdin and stdout both a
//     TTY (platform.CanHostFullscreen). Anywhere else (a pipe, CI, a script feeding answers)
//     the same question is asked in line mode through the prompt package, so a scripted run
//     answers it with one line of stdin and a transcript shows the question and the answer.
//   - The screens are inline, not the alternate screen: they draw under the output above them
//     and, when they finish, leave one summary line ("Pick a widget  beta") in the scrollback,
//     so the record of what was chosen survives the program.
//   - Esc, q and Ctrl-C cancel. Cancelling returns prompt.ErrInterrupted, in either mode, so a
//     caller checks prompt.Cancelled(err) once and writes nothing.
//   - No colour of its own: the views use the ui styles, which are already empty with colour
//     off, and the selected row is reverse video, which survives the loss of colour.
//   - Blocking work never runs in Update: it goes in a tea.Cmd that returns a message, and the
//     next command travels inside that message (see CheckCmd). A nil updater gives a nil
//     command, so demos and tests never reach the network.
//
// # Headless tests
//
// The models are exported, so a test can drive Update with tea.KeyPressMsg values and read the
// result without a program at all. To exercise the real program, give a Session a fixed input
// and an output buffer and set TTY: the program runs against them, never touching the
// terminal:
//
//	var out bytes.Buffer
//	s := tui.Session{In: strings.NewReader("j\r"), Out: &out, TTY: true}
//	i, err := s.Choose("Pick a widget", []string{"alpha", "beta"}, 0) // 1, nil
//
// Leave TTY false and the same Session exercises the line-mode fallback instead.
//
// # Usage
//
//	s := tui.Default() // stdin/stdout; TTY decided from the terminal
//	i, err := s.Choose("Pick a widget", widgets, 0)
//	if prompt.Cancelled(err) {
//		return 130
//	}
//	ok, err := s.Confirm("Delete "+widgets[i]+"?", false)
//
// Any other model runs the same way, with the same input, output and context:
//
//	final, err := s.Run(myModel{})
package tui
