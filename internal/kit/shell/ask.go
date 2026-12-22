package shell

import (
	tea "charm.land/bubbletea/v2"

	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/ui"
)

// Questions on the prompt line.
//
// A command running in the shell asks through IO.Ask, and the question takes the prompt line:
// the transcript stays in view above it, so the user answers while looking at what the command
// printed. The line being typed is put aside and comes back after the answer. Once answered, the
// question and the answer are written into the transcript the way a terminal prompt would leave
// them, so what was agreed to is still on screen afterwards; a secret is recorded as dots, never
// as itself, and no answer is ever put in the history.
//
// ctrl+c or esc refuses to answer (prompt.ErrInterrupted), ctrl+d on an empty answer ends input
// (prompt.ErrAborted): the same errors prompt.Reader returns, so prompt.Cancelled works on both.

// Asker is how a command asks its user something. *prompt.Reader implements it for a command
// run from the command line; the shell implements it on its prompt line for a command run in
// the shell. A command written against Asker asks the same questions in both.
type Asker interface {
	// Ask asks for a value; an empty answer is def.
	Ask(question, def string) (string, error)
	// AskSecret asks without echo; an empty answer keeps def, which is never shown.
	AskSecret(question, def string) (string, error)
	// YesNo asks a yes/no question; an empty answer is def, anything unrecognised is no.
	YesNo(question string, def bool) (bool, error)
	// Gate asks for word to be typed exactly, for something that cannot be undone.
	Gate(question, word string) (bool, error)
}

var _ Asker = (*prompt.Reader)(nil)
var _ Asker = (*asker)(nil)

type askKind int

const (
	askText askKind = iota
	askSecret
	askYesNo
	askGate
)

// ask is one question waiting on the prompt line.
type ask struct {
	kind     askKind
	question string
	// def is the default text answer, yes the default yes/no answer, word the gate's word.
	def  string
	yes  bool
	word string
	// answer delivers the reply to whoever asked; it is called exactly once.
	answer func(text string, err error)
	// then is the shell's own follow-up, for a question the shell asked itself.
	then func(text string, err error) tea.Cmd
	// tab is where the question and its answer are recorded.
	tab *tab
}

// hint is what follows the question: the default or the word to type.
func (q *ask) hint() string {
	switch q.kind {
	case askYesNo:
		if q.yes {
			return "[Y/n]"
		}
		return "[y/N]"
	case askGate:
		return "(type " + q.word + ")"
	case askSecret:
		if q.def != "" {
			return "[••••••(kept)]"
		}
		return "(hidden)"
	}
	if q.def != "" {
		return "[" + q.def + "]"
	}
	return ""
}

// asking is the question on the prompt line, or nil.
func (m *model) asking() *ask {
	if len(m.asks) == 0 {
		return nil
	}
	return m.asks[0]
}

// enqueue puts a question in line. The first takes the prompt line at once, and brings the tab
// that asked it to the front: a question from a tab nobody is looking at is one nobody answers.
func (m *model) enqueue(q *ask) {
	if len(m.asks) == 0 {
		m.stash = m.ed.Text()
		m.ed.Set("")
		m.menu = menu{}
		m.search = nil
	}
	m.asks = append(m.asks, q)
	if q.tab != nil {
		m.selectTab(m.indexOfTab(q.tab))
	}
}

// resolve answers the question on the prompt line.
func (m *model) resolve(text string, err error) tea.Cmd {
	q := m.asking()
	if q == nil {
		return nil
	}
	m.asks = m.asks[1:]
	if q.tab != nil {
		shown := text
		switch {
		case err != nil:
			shown = ui.StyleDim.Render("(cancelled)")
		case q.kind == askSecret && text != "":
			shown = "••••••"
		case q.kind == askSecret && q.def != "":
			shown = ui.StyleDim.Render("(kept)")
		case q.kind == askYesNo:
			if yesNo(text, q.yes) {
				shown = "yes"
			} else {
				shown = "no"
			}
		case text == "" && q.def != "":
			shown = q.def
		}
		q.tab.add(ui.StyleInfo.Render("? ") + q.question + " " + ui.StyleBold.Render(shown))
	}
	if len(m.asks) == 0 {
		m.ed.Set(m.stash)
		m.stash = ""
	} else {
		m.ed.Set("")
		if t := m.asks[0].tab; t != nil {
			m.selectTab(m.indexOfTab(t))
		}
	}
	if q.answer != nil {
		q.answer(text, err)
	}
	if q.then != nil {
		return q.then(text, err)
	}
	return nil
}

// dropAsks refuses every question a tab's job left behind when it ended.
func (m *model) dropAsks(t *tab) {
	for i := 0; i < len(m.asks); {
		if m.asks[i].tab == t {
			if i == 0 {
				m.resolve("", prompt.ErrInterrupted)
				continue
			}
			q := m.asks[i]
			m.asks = append(m.asks[:i], m.asks[i+1:]...)
			if q.answer != nil {
				q.answer("", prompt.ErrInterrupted)
			}
			continue
		}
		i++
	}
}

// askKey handles a key while a question is on the prompt line.
func (m *model) askKey(s string) tea.Cmd {
	switch s {
	case "enter":
		return m.resolve(m.ed.Text(), nil)
	case "ctrl+c", "esc":
		return m.resolve("", prompt.ErrInterrupted)
	case "ctrl+d":
		if m.ed.Text() == "" {
			return m.resolve("", prompt.ErrAborted)
		}
		m.ed.Key("delete")
	case "pgup", "pgdown", "shift+up", "shift+down":
		m.scrollKey(s)
	default:
		m.ed.Key(s)
	}
	return nil
}
