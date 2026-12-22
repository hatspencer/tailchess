package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/ui"
)

// ErrNoChoices is returned by Choose for an empty list: there is nothing to ask.
var ErrNoChoices = errors.New("nothing to choose from")

// Choose asks for one of items and returns its index. def is the row the cursor starts on
// (and the line-mode default); out of range means the first.
//
// On a terminal it is a list: ↑/↓ or k/j move, Home/End and PgUp/PgDn jump, 1-9 pick a row
// directly, Enter chooses, Esc, q or Ctrl-C cancel. In line mode the list is printed numbered
// and the answer is a number, an item, or the start of exactly one item.
func (s Session) Choose(title string, items []string, def int) (int, error) {
	if len(items) == 0 {
		return -1, ErrNoChoices
	}
	if def < 0 || def >= len(items) {
		def = 0
	}
	if !s.TTY {
		return s.chooseLines(title, items, def)
	}
	final, err := s.Run(NewChooser(title, items, def))
	if err != nil {
		return -1, err
	}
	c := final.(Chooser)
	if c.Cancelled {
		return -1, prompt.ErrInterrupted
	}
	return c.Cursor, nil
}

// Choose is Default().Choose.
func Choose(title string, items []string, def int) (int, error) {
	return Default().Choose(title, items, def)
}

func (s Session) chooseLines(title string, items []string, def int) (int, error) {
	out := s.out()
	digits := len(strconv.Itoa(len(items)))
	_, _ = fmt.Fprintf(out, "  %s\n", ui.StyleBold.Render(title))
	for i, it := range items {
		_, _ = fmt.Fprintf(out, "    %s  %s\n", ui.StyleAccent.Render(fmt.Sprintf("%*d", digits, i+1)), it)
	}
	answer, err := s.lines().Ask(fmt.Sprintf("Choice 1-%d", len(items)), strconv.Itoa(def+1))
	if err != nil {
		return -1, err
	}
	if i, ok := matchChoice(items, answer); ok {
		return i, nil
	}
	return -1, fmt.Errorf("%q is not one of the %d choices", answer, len(items))
}

// matchChoice resolves a typed answer: a number, an exact item (any case), or a prefix that
// matches exactly one item. An ambiguous prefix is no answer, never the first match: guessing
// is how a script ends up acting on the wrong thing.
func matchChoice(items []string, answer string) (int, bool) {
	a := strings.ToLower(strings.TrimSpace(answer))
	if a == "" {
		return -1, false
	}
	if n, err := strconv.Atoi(a); err == nil {
		return n - 1, n >= 1 && n <= len(items)
	}
	found := -1
	for i, it := range items {
		l := strings.ToLower(it)
		if l == a {
			return i, true
		}
		if strings.HasPrefix(l, a) {
			if found >= 0 {
				return -1, false
			}
			found = i
		}
	}
	return found, found >= 0
}

// Chooser is the Bubble Tea model behind Choose, exported so a caller can embed it in a
// larger screen and a test can drive it with key messages.
type Chooser struct {
	Title string
	Items []string
	// Cursor is the highlighted row; once Done it is the answer.
	Cursor int
	// Done is set when Enter chose a row, Cancelled when the user backed out.
	Done, Cancelled bool

	top, width, height int
}

// NewChooser returns a Chooser with the cursor on def.
func NewChooser(title string, items []string, def int) Chooser {
	if def < 0 || def >= len(items) {
		def = 0
	}
	c := Chooser{Title: title, Items: items, Cursor: def}
	c.scroll()
	return c
}

// Init implements tea.Model.
func (c Chooser) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (c Chooser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		c.width, c.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		last := len(c.Items) - 1
		switch key := msg.String(); key {
		case "up", "k", "ctrl+p":
			c.Cursor = max(c.Cursor-1, 0)
		case "down", "j", "ctrl+n", "tab":
			c.Cursor = min(c.Cursor+1, last)
		case "home", "g":
			c.Cursor = 0
		case "end", "G":
			c.Cursor = last
		case "pgup":
			c.Cursor = max(c.Cursor-c.rows(), 0)
		case "pgdown":
			c.Cursor = min(c.Cursor+c.rows(), last)
		case "enter", "space":
			c.Done = true
			return c, tea.Quit
		case "esc", "q", "ctrl+c":
			c.Cancelled = true
			return c, tea.Quit
		default:
			if n, err := strconv.Atoi(key); err == nil && n >= 1 && n <= len(c.Items) && n <= 9 {
				c.Cursor, c.Done = n-1, true
				return c, tea.Quit
			}
		}
	}
	c.scroll()
	return c, nil
}

// scroll keeps the cursor inside the visible window, moving the window as little as possible.
func (c *Chooser) scroll() {
	rows := c.rows()
	if c.Cursor < c.top {
		c.top = c.Cursor
	}
	if c.Cursor >= c.top+rows {
		c.top = c.Cursor - rows + 1
	}
	c.top = max(min(c.top, len(c.Items)-rows), 0)
}

// rows is how many items fit: the window less the title and the hint, at least three, and
// never more than ten, so a long list scrolls instead of pushing its own title off screen.
func (c Chooser) rows() int {
	r := 10
	if c.height > 0 {
		r = min(r, c.height-3)
	}
	return max(r, 3)
}

// View implements tea.Model.
func (c Chooser) View() tea.View {
	if c.Done || c.Cancelled {
		return tea.NewView(c.summary() + "\n")
	}
	rows := c.rows()
	top := c.top
	width := c.width
	if width <= 0 {
		width = 80
	}
	var b strings.Builder
	b.WriteString(ui.StyleBold.Render(c.Title) + "\n")
	for i := top; i < len(c.Items) && i < top+rows; i++ {
		// Clipped one column short of the width: a row that wraps throws an inline
		// renderer's line count off and the next frame draws over the wrong lines.
		item := ansi.Truncate(c.Items[i], max(width-5, 1), "…")
		if i == c.Cursor {
			b.WriteString(ui.StyleAccent.Render("› ") + ui.StyleSelected.Render(" "+item+" ") + "\n")
			continue
		}
		b.WriteString("   " + item + "\n")
	}
	hint := "↑/↓ move · enter choose · esc cancel"
	if len(c.Items) > rows {
		hint = fmt.Sprintf("%d/%d · %s", c.Cursor+1, len(c.Items), hint)
	}
	b.WriteString(ui.StyleDim.Render(ansi.Truncate(hint, max(width-1, 1), "…")) + "\n")
	return tea.NewView(b.String())
}

func (c Chooser) summary() string {
	if c.Cancelled {
		return ui.StyleBold.Render(c.Title) + "  " + ui.StyleDim.Render("cancelled")
	}
	return ui.StyleBold.Render(c.Title) + "  " + ui.StyleAccent.Render(c.Items[c.Cursor])
}
