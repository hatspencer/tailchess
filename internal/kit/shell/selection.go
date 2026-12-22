package shell

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

// Selecting text with the mouse.
//
// Mouse reporting is on for the wheel, and the price of that is the terminal's own selection:
// once a program asks for mouse events, dragging over it selects nothing. Copying an identifier
// out of the transcript is half the point of having one, so the shell gives selection back
// itself: press, drag, let go, and the text is on the clipboard. Double-click takes a word,
// triple-click a line. The selection stays painted until the next key or click, so what was
// copied is visible. alt+m (or `mouse off`) turns reporting off altogether and hands the
// terminal's native selection back; most terminals also give it with shift held while dragging.
//
// It works on the transcript rows, cell by cell as the terminal draws them: a wide rune is two
// cells and is taken whole or not at all, styling is stripped from what is copied and kept
// around what is painted. A selection that runs to the right edge of a row takes the rest of
// that transcript line too, so a line cut at the edge of the pane is copied whole.

// selection is a run of cells in screen coordinates, from the anchor to the other end.
type selection struct {
	// active is true from press to release, shown after a release that selected something.
	active, shown  bool
	ax, ay, cx, cy int
}

// span is the selection in reading order: start inclusive, end exclusive in cells.
func (s selection) span() (sy, sx, ey, ex int) {
	sy, sx, ey, ex = s.ay, s.ax, s.cy, s.cx
	if s.cy < s.ay || (s.cy == s.ay && s.cx < s.ax) {
		sy, sx, ey, ex = s.cy, s.cx, s.ay, s.ax
	}
	return sy, sx, ey, ex + 1
}

// clicks counts presses on one cell in quick succession: one, a double, a triple.
type clicks struct {
	at    time.Time
	x, y  int
	count int
}

// clickGap is how close together presses count as one double or triple click.
const clickGap = 400 * time.Millisecond

// wheelLines is how far one notch of the wheel scrolls.
const wheelLines = 3

// paneRow is one row of the pane as last drawn: where it is, what it shows, and the whole
// transcript line behind it when there is one.
type paneRow struct {
	y    int
	text string
	src  string
}

// layout is where the last frame put things, for the mouse to find them again.
type layout struct {
	rows []paneRow
	// x0 is the first cell of the pane's text, w its width.
	x0, w int
}

func (l layout) row(y int) (paneRow, bool) {
	for _, r := range l.rows {
		if r.y == y {
			return r, true
		}
	}
	return paneRow{}, false
}

// mouseMsg handles the mouse: the wheel scrolls, the left button selects.
func (m *model) mouseMsg(msg tea.MouseMsg) tea.Cmd {
	ms := msg.Mouse()
	switch msg.(type) {
	case tea.MouseWheelMsg:
		m.clearSelection()
		switch ms.Button {
		case tea.MouseWheelUp:
			m.scrollBy(wheelLines)
		case tea.MouseWheelDown:
			m.scrollBy(-wheelLines)
		}
		return nil
	case tea.MouseClickMsg:
		m.clearSelection()
		if ms.Button != tea.MouseLeft {
			return nil
		}
		now := m.now()
		if m.clicks.count > 0 && now.Sub(m.clicks.at) < clickGap && m.clicks.x == ms.X && m.clicks.y == ms.Y {
			m.clicks.count++
		} else {
			m.clicks.count = 1
		}
		m.clicks.at, m.clicks.x, m.clicks.y = now, ms.X, ms.Y
		switch m.clicks.count {
		case 2:
			return m.selectWord(ms.X, ms.Y)
		case 3:
			return m.selectLine(ms.Y)
		}
		if _, ok := m.layout.row(ms.Y); ok {
			m.sel = selection{active: true, ax: ms.X, ay: ms.Y, cx: ms.X, cy: ms.Y}
		}
		return nil
	case tea.MouseMotionMsg:
		if m.sel.active {
			m.sel.cx, m.sel.cy = m.clampToPane(ms.X, ms.Y)
		}
		return nil
	case tea.MouseReleaseMsg:
		if !m.sel.active {
			return nil
		}
		m.sel.cx, m.sel.cy = m.clampToPane(ms.X, ms.Y)
		m.sel.active = false
		if m.sel.ax == m.sel.cx && m.sel.ay == m.sel.cy {
			// A click selects nothing; a single character copied by accident would replace
			// what was on the clipboard.
			m.sel = selection{}
			return nil
		}
		return m.copySelection()
	}
	return nil
}

// clampToPane keeps a drag that leaves the pane on its first or last row.
func (m *model) clampToPane(x, y int) (int, int) {
	if len(m.layout.rows) == 0 {
		return x, y
	}
	top, bottom := m.layout.rows[0].y, m.layout.rows[len(m.layout.rows)-1].y
	switch {
	case y < top:
		return m.layout.x0, top
	case y > bottom:
		return m.layout.x0 + m.layout.w, bottom
	}
	return x, y
}

// selectWord selects the run of non-blank cells under x on row y.
func (m *model) selectWord(x, y int) tea.Cmd {
	r, ok := m.layout.row(y)
	if !ok {
		return nil
	}
	cells := cellsOf(r.text)
	i := x - m.layout.x0
	if i < 0 || i >= len(cells) || cells[i].blank() {
		return nil
	}
	a, b := i, i
	for a > 0 && !cells[a-1].blank() {
		a--
	}
	for b+1 < len(cells) && !cells[b+1].blank() {
		b++
	}
	m.sel = selection{ax: m.layout.x0 + a, ay: y, cx: m.layout.x0 + b, cy: y}
	return m.copySelection()
}

// selectLine selects the whole transcript line on row y.
func (m *model) selectLine(y int) tea.Cmd {
	if _, ok := m.layout.row(y); !ok {
		return nil
	}
	m.sel = selection{ax: m.layout.x0, ay: y, cx: m.layout.x0 + m.layout.w, cy: y}
	return m.copySelection()
}

func (m *model) copySelection() tea.Cmd {
	text := m.selectedText()
	if text == "" {
		m.sel = selection{}
		return nil
	}
	m.sel.shown = true
	m.say(describeCopy(text), ui.StylePass)
	return m.copy(text)
}

// clearSelection drops the painted selection.
func (m *model) clearSelection() { m.sel = selection{} }

// selectedText is the text under the selection, one line per row.
func (m *model) selectedText() string {
	if m.sel == (selection{}) {
		return ""
	}
	sy, sx, ey, ex := m.sel.span()
	var out []string
	for _, r := range m.layout.rows {
		if r.y < sy || r.y > ey {
			continue
		}
		from, to := 0, m.layout.w
		if r.y == sy {
			from = sx - m.layout.x0
		}
		if r.y == ey {
			to = ex - m.layout.x0
		}
		src := r.text
		if to >= m.layout.w && r.src != "" {
			// To the right edge: the rest of the line, past what the pane could show.
			src, to = r.src, 1<<30
		}
		out = append(out, strings.TrimRight(cutCells(src, from, to), " "))
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

func describeCopy(text string) string {
	n := len([]rune(text))
	what := fmt.Sprintf("%d characters", n)
	if lines := strings.Count(text, "\n") + 1; lines > 1 {
		what = fmt.Sprintf("%d lines", lines)
	}
	return "✔ copied " + what + "  ·  alt+m hands selection back to the terminal"
}

// paintSelection draws the selection over the rows of the frame it covers, in reverse video
// written as a raw escape: a style renders nothing with colour off, and a selection that
// cannot be seen without colour does not exist for anyone who turned colour off. The reset in
// front of it matters too: the row may have left dim open, and reverse video on top of dim is a
// different colour.
func (m *model) paintSelection(y int, row string) string {
	if !m.sel.active && !m.sel.shown {
		return row
	}
	sy, sx, ey, ex := m.sel.span()
	if y < sy || y > ey {
		return row
	}
	from, to := m.layout.x0, m.layout.x0+m.layout.w
	if y == sy {
		from = max(sx, from)
	}
	if y == ey {
		to = min(ex, to)
	}
	cells := cellsOf(row)
	from, to = snap(cells, from, to)
	if from >= to {
		return row
	}
	return ansi.Cut(row, 0, from) + "\x1b[0m\x1b[7m" + ansi.Strip(ansi.Cut(row, from, to)) + "\x1b[0m" + ansi.TruncateLeft(row, to, "")
}

// gcell is one terminal cell of a row: the grapheme that starts in it, or none for the right
// half of a wide one.
type gcell struct {
	g    string
	cont bool
}

// blank is a cell between words: the right half of a wide rune belongs to its word.
func (c gcell) blank() bool { return !c.cont && strings.TrimSpace(c.g) == "" }

func (c gcell) text() string {
	if c.cont {
		return ""
	}
	return c.g
}

// cellsOf is a row's cells, escapes stripped, one per column.
func cellsOf(s string) []gcell {
	s = ansi.Strip(s)
	var out []gcell
	for len(s) > 0 {
		g, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if g == "" {
			break
		}
		s = s[len(g):]
		if w <= 0 {
			// A zero-width cluster joins the cell before it.
			if n := len(out); n > 0 && !out[n-1].cont {
				out[n-1].g += g
			}
			continue
		}
		out = append(out, gcell{g: g})
		for i := 1; i < w; i++ {
			out = append(out, gcell{g: g, cont: true})
		}
	}
	return out
}

// snap widens from..to so neither end splits a wide rune.
func snap(cells []gcell, from, to int) (int, int) {
	from, to = max(0, from), min(len(cells), to)
	for from > 0 && from < len(cells) && cells[from].cont {
		from--
	}
	for to < len(cells) && to > 0 && cells[to].cont {
		to++
	}
	return from, to
}

// cutCells is the plain text of cells from..to of s.
func cutCells(s string, from, to int) string {
	cells := cellsOf(s)
	from, to = snap(cells, from, to)
	var b strings.Builder
	for i := from; i < to; i++ {
		b.WriteString(cells[i].text())
	}
	return b.String()
}

// copyToClipboard puts text on the clipboard two ways at once. OSC 52 asks the terminal, the
// only way that works over SSH and inside tmux, and goes through Bubble Tea's renderer
// (tea.SetClipboard) so the sequence cannot land in the middle of a frame. A clipboard tool on
// the machine is asked as well (ui.RunClipboardTool, the same path and SSH rule as a copy made
// outside the shell), because a terminal that ignores OSC 52 ignores it silently, and "copied"
// followed by an empty paste is the worst outcome.
func copyToClipboard(text string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		ui.RunClipboardTool(text)
		return nil
	})
}
