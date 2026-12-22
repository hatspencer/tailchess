package tui

import (
	tea "charm.land/bubbletea/v2"

	"tailchess/internal/kit/install"
	"tailchess/internal/kit/selfcheck"
)

// SelfCheckedMsg is the answer to CheckCmd: what to show, and whether the update was started.
type SelfCheckedMsg struct {
	Snapshot selfcheck.Snapshot
	Notices  []install.Notice
	// Start is a command that runs the update and answers SelfUpdatedMsg, nil when there is
	// nothing to run. Return it from Update.
	Start tea.Cmd
}

// SelfUpdatedMsg is the end of a background update, and the notice to show for it.
type SelfUpdatedMsg struct {
	Before, After string
	Err           error
	Notice        install.Notice
}

// CheckCmd asks whether the install is behind, off the UI goroutine, and decides what to say.
// A nil updater, a demo, a frame or a test model, gives a nil command, so it never reaches the
// network. Start it from Init:
//
//	func (m model) Init() tea.Cmd { return tui.CheckCmd(m.updates) }
//
// and handle the two messages:
//
//	case tui.SelfCheckedMsg:
//		m.show(msg.Notices)
//		return m, msg.Start
//	case tui.SelfUpdatedMsg:
//		m.show([]install.Notice{msg.Notice})
func CheckCmd(u *install.AutoUpdater) tea.Cmd {
	if u == nil {
		return nil
	}
	return func() tea.Msg {
		snap := u.Snapshot()
		notices, start := u.Decide(snap)
		msg := SelfCheckedMsg{Snapshot: snap, Notices: notices}
		if start {
			msg.Start = StartCmd(u)
		}
		return msg
	}
}

// StartCmd runs the background update and answers SelfUpdatedMsg.
func StartCmd(u *install.AutoUpdater) tea.Cmd {
	if u == nil {
		return nil
	}
	return func() tea.Msg {
		before, after, err := u.Run()
		return SelfUpdatedMsg{Before: before, After: after, Err: err, Notice: u.Report(before, after, err)}
	}
}
