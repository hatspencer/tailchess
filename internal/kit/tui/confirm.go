package tui

import (
	tea "charm.land/bubbletea/v2"

	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/ui"
)

// Confirm asks a yes/no question; def is the answer Enter gives.
//
// On a terminal: y or n answers at once, ←/→ or Tab move between the two, Enter takes the
// highlighted one, Esc, q or Ctrl-C cancel. In line mode it is prompt.YesNo, where an
// unrecognised answer is a no. For a step that cannot be undone, prefer prompt.Gate (a typed
// word) over either: a y/n is a reflex.
func (s Session) Confirm(question string, def bool) (bool, error) {
	if !s.TTY {
		return s.lines().YesNo(question, def)
	}
	final, err := s.Run(NewConfirmer(question, def))
	if err != nil {
		return false, err
	}
	c := final.(Confirmer)
	if c.Cancelled {
		return false, prompt.ErrInterrupted
	}
	return c.Yes, nil
}

// Confirm is Default().Confirm.
func Confirm(question string, def bool) (bool, error) {
	return Default().Confirm(question, def)
}

// Confirmer is the Bubble Tea model behind Confirm.
type Confirmer struct {
	Question string
	// Yes is the highlighted answer; once Done it is the answer.
	Yes             bool
	Done, Cancelled bool
}

// NewConfirmer returns a Confirmer with def highlighted.
func NewConfirmer(question string, def bool) Confirmer {
	return Confirmer{Question: question, Yes: def}
}

// Init implements tea.Model.
func (c Confirmer) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (c Confirmer) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return c, nil
	}
	switch key.String() {
	case "y", "Y":
		c.Yes, c.Done = true, true
		return c, tea.Quit
	case "n", "N":
		c.Yes, c.Done = false, true
		return c, tea.Quit
	case "left", "right", "tab", "shift+tab", "h", "l":
		c.Yes = !c.Yes
	case "enter", "space":
		c.Done = true
		return c, tea.Quit
	case "esc", "q", "ctrl+c":
		c.Cancelled = true
		return c, tea.Quit
	}
	return c, nil
}

// View implements tea.Model.
func (c Confirmer) View() tea.View {
	q := ui.StyleBold.Render(c.Question) + "  "
	switch {
	case c.Cancelled:
		return tea.NewView(q + ui.StyleDim.Render("cancelled") + "\n")
	case c.Done && c.Yes:
		return tea.NewView(q + ui.StyleAccent.Render("yes") + "\n")
	case c.Done:
		return tea.NewView(q + ui.StyleAccent.Render("no") + "\n")
	}
	yes, no := "  Yes  ", "  No  "
	// The brackets carry the highlight when colour is off and reverse video is not drawn.
	if c.Yes {
		yes = ui.StyleSelected.Render(" [Yes] ")
	} else {
		no = ui.StyleSelected.Render(" [No] ")
	}
	return tea.NewView(q + yes + " " + no + "\n" + ui.StyleDim.Render("y/n · ←/→ move · enter choose · esc cancel") + "\n")
}
