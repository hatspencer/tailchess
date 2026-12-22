package shell

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

// The frame, top to bottom: the wordmark with the facts beside it, the tab strip, a rule, the
// pane, the candidate menu when it is open, the prompt between two rules, the hints. Assembled
// as exactly the terminal's height: on the alt screen Bubble Tea's renderer drops the rows of a
// frame that is too tall, and it drops them from the bottom, so the prompt and the hints would
// be the rows to go. paneHeight is the only slack and agrees with render row for row.

const (
	minWidth  = 48
	minHeight = 12
	markGap   = 3
	factsMin  = 46
	glyph     = "❯"
)

// reverse is raw reverse video, for what must be visible with colour off: a style renders
// nothing under NO_COLOR, and reverse video is not a colour.
const reverse, resetSGR = "\x1b[7m", "\x1b[0m"

func (m *model) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}
	content, cx, cy := m.frame()
	v := tea.NewView(content)
	v.AltScreen = true
	// A full theme's background and text colour go through the renderer, which sets them,
	// restores them after an Exec or a suspend, and resets them when the shell exits.
	if bg, fg, ok := ui.ThemeColors(); ok {
		v.BackgroundColor, v.ForegroundColor = bg, fg
	}
	// Focus reports let the animation rest while the window is in the background.
	v.ReportFocus = true
	if m.mouse {
		// Cell motion reports movement only while a button is held: enough to drag a
		// selection, and no flood of events from a mouse merely passing over the window.
		v.MouseMode = tea.MouseModeCellMotion
	}
	if cy >= 0 {
		v.Cursor = tea.NewCursor(cx, cy)
	}
	return v
}

func (m *model) render() string {
	s, _, _ := m.frame()
	return s
}

// frame renders the screen and says where the cursor goes, -1 for nowhere. It also records
// where the pane's rows landed, for the mouse: the frame is the only place that knows.
func (m *model) frame() (string, int, int) {
	m.layout = layout{}
	if m.w < minWidth || m.h < minHeight {
		return m.tooSmall(), -1, -1
	}
	var rows []string
	if band := m.band(); band != nil {
		for _, row := range band {
			rows = append(rows, m.clip(row))
		}
	} else {
		rows = append(rows, m.header()...)
	}
	rows = append(rows, m.clip(m.tabStrip()), m.rule())
	rows = append(rows, m.pane(len(rows))...)
	if m.menu.open() {
		rows = append(rows, m.clip(m.menuLine()))
	}
	rows = append(rows, m.rule())
	prompt, cx := m.prompt()
	cy := len(rows)
	rows = append(rows, m.clip(" "+prompt), m.rule(), m.clip(" "+m.footer()))
	return strings.Join(rows, "\n"), min(cx+1, m.w-1), cy
}

func (m *model) tooSmall() string {
	msg := []string{ui.StyleWarn.Render("terminal too small"),
		ui.StyleDim.Render(fmt.Sprintf("need %dx%d, have %dx%d", minWidth, minHeight, m.w, m.h))}
	rows := make([]string, max(m.h, 1))
	top := (len(rows) - len(msg)) / 2
	for i, l := range msg {
		if top+i >= 0 && top+i < len(rows) {
			rows[top+i] = m.clip(lipgloss.PlaceHorizontal(max(m.w, 1), lipgloss.Center, l))
		}
	}
	return strings.Join(rows, "\n")
}

func (m *model) logo() []string {
	return pickLogo(m.spec.Logo, m.spec.ShortLogo, m.spec.Word, m.spec.Short, m.w)
}

func (m *model) chromeRows() int {
	if rows := m.bandRows(); rows > 0 {
		return rows + 6
	}
	return len(m.logo()) + 6
}

// bandRows is the height of the one-band home, 0 when the header and hero are drawn apart: on
// any tab but home, and on a terminal too small to hold the band.
func (m *model) bandRows() int {
	if m.active != 0 || !m.spec.OneBand {
		return 0
	}
	return BandRows(m.w, m.h)
}

// band is the home page's top: art, wordmark, header facts, verdict and facts in one band, or
// nil when the header is drawn instead.
func (m *model) band() []string {
	rows := m.bandRows()
	if rows == 0 {
		return nil
	}
	return m.homeHero().Rows(m.w, rows, m.clock, m.motion())
}

func (m *model) homeHero() Hero {
	meta := Meta(fmt.Sprint(len(m.commandNames())) + " commands")
	return Hero{Title: m.spec.Title, Short: m.spec.Short, Tagline: m.spec.Tagline, Verdict: m.status.Verdict,
		Facts: m.status.Facts, Meta: meta, Art: m.spec.Art,
		Word: m.spec.Word, ShortWord: m.spec.Short, Header: m.headerFacts(), Busy: m.busy(),
		Logo: m.spec.Logo, ShortLogo: m.spec.ShortLogo}
}

func (m *model) paneHeight() int {
	h := m.h - m.chromeRows()
	if m.menu.open() {
		h--
	}
	return max(h, 1)
}

func (m *model) paneWidth() int { return max(m.w-3, 20) }

func (m *model) rule() string { return ui.StyleDim.Render(strings.Repeat("─", max(m.w, 0))) }

func (m *model) clip(s string) string {
	if ansi.StringWidth(s) <= m.w {
		return s
	}
	return ansi.Truncate(s, m.w, "")
}

// fitHint is the first option that fits the row, so hints shorten rather than cut mid-word.
func (m *model) fitHint(options ...string) string {
	for _, o := range options {
		if ansi.StringWidth(o) <= m.w-2 {
			return o
		}
	}
	return options[len(options)-1]
}

// header is the wordmark in the tool's accent, swept now and then, with the facts beside it.
func (m *model) header() []string {
	return HeaderRows(m.logo(), m.w, m.headerFacts(), m.clock, m.busy(), m.motion())
}

func (m *model) headerFacts() []string {
	rows := append([]string(nil), m.status.Header...)
	if len(rows) > 3 {
		rows = rows[:3]
	}
	for len(rows) < 2 {
		rows = append(rows, "")
	}
	if len(rows) < 3 {
		rows = append(rows, m.jobRow())
	}
	return rows
}

// jobRow is the shell's own header row: what is running, and the build.
func (m *model) jobRow() string {
	dim := ui.StyleDim.Render
	var running []string
	for _, t := range m.tabs {
		if t.running() {
			running = append(running, t.name+" "+ui.Elapsed(m.now().Sub(t.started)))
		}
	}
	state := ui.StyleDim.Render("○ idle")
	if len(running) > 0 {
		state = ui.StyleWarn.Render(ui.Spinner(m.clock)) + " " + ui.StyleBold.Render(strings.Join(running, ", "))
	}
	return dim("job ") + state + dim("  ·  "+m.version)
}

func (m *model) tabStrip() string {
	parts := []string{" "}
	for i, t := range m.tabs {
		label := fmt.Sprintf("%d %s", i+1, t.name)
		if i == m.active {
			parts = append(parts, ui.PaletteStyle(ui.ColorOnAccent, ui.ColorAccent, true).Render(" "+label+" "))
			continue
		}
		name := ui.StyleInfo
		switch t.state {
		case tabRunning:
			name = ui.StyleWarn
			label = fmt.Sprintf("%d %s %s", i+1, ui.Spinner(m.clock), t.name)
		case tabOK:
			name = ui.StylePass
		case tabFailed:
			name = ui.StyleFail
		}
		if i == 0 {
			name = ui.StyleAccent
		}
		num, rest, _ := strings.Cut(label, " ")
		parts = append(parts, " "+ui.StyleDim.Render(num)+" "+name.Render(rest)+" ")
	}
	return strings.Join(parts, "")
}

// pane is the page or transcript in front, h rows starting at row top of the frame.
func (m *model) pane(top int) []string {
	h, w := m.paneHeight(), m.paneWidth()
	out := make([]string, 0, h)
	if m.active == 0 {
		m.layout = layout{x0: 0, w: m.w}
		for i, row := range m.home(m.w, h) {
			row = m.clip(row)
			m.layout.rows = append(m.layout.rows, paneRow{y: top + i, text: row})
			out = append(out, m.paintSelection(top+i, row))
		}
		return out
	}
	m.layout = layout{x0: 1, w: w}
	t := m.tabs[m.active]
	all := t.all()
	end := max(0, len(all)-t.off)
	start := max(0, end-h)
	lines := all[start:end]
	empty := len(lines) == 0
	if empty {
		lines = []string{"", ui.StyleDim.Render("nothing here yet")}
	}
	bar := scrollbar(h, start, len(all))
	for i := 0; i < h; i++ {
		text, src := "", ""
		if i < len(lines) {
			src = lines[i]
			text = ansi.Truncate(src, w, "")
		}
		if empty {
			src = ""
		}
		m.layout.rows = append(m.layout.rows, paneRow{y: top + i, text: text, src: src})
		row := " " + text
		if bar != nil {
			row = " " + pad(text, w) + " " + bar[i]
		}
		out = append(out, m.paintSelection(top+i, m.clip(row)))
	}
	return out
}

func scrollbar(h, start, total int) []string {
	if total <= h || h < 1 {
		return nil
	}
	thumb := max(1, h*h/total)
	pos := start * (h - thumb) / max(1, total-h)
	bar := make([]string, h)
	for i := range bar {
		if i >= pos && i < pos+thumb {
			bar[i] = ui.StyleInfo.Render("┃")
		} else {
			bar[i] = ui.StyleDim.Render("│")
		}
	}
	return bar
}

// menuLine is the candidate menu: the candidates in a row, the one in the line reversed, the
// row scrolled so it is in view, and how many more there are at either end.
func (m *model) menuLine() string {
	u := m.menu
	room := m.w - 14
	start := 0
	width := func(from, to int) int {
		n := 0
		for _, c := range u.cands[from:to] {
			n += ansi.StringWidth(c) + 2
		}
		return n
	}
	if u.sel >= 0 {
		for start < u.sel && width(start, u.sel+1) > room {
			start++
		}
	}
	end := start
	for end < len(u.cands) && (end == start || width(start, end+1) <= room) {
		end++
	}
	_, partial, _, _ := wordAt(m.ed.Before())
	var shown []string
	for i := start; i < end; i++ {
		c := u.cands[i]
		switch {
		case i == u.sel:
			shown = append(shown, reverse+ansi.Strip(c)+resetSGR)
		case u.sel < 0 && strings.HasPrefix(c, partial):
			shown = append(shown, ui.StyleInfo.Render(partial)+ui.StyleDim.Render(c[len(partial):]))
		default:
			shown = append(shown, ui.StyleDim.Render(c))
		}
	}
	line := " " + strings.Join(shown, "  ")
	if start > 0 {
		line = ui.StyleDim.Render(fmt.Sprintf(" ‹%d", start)) + line
	}
	if rest := len(u.cands) - end; rest > 0 {
		line += ui.StyleDim.Render(fmt.Sprintf("  +%d more", rest))
	}
	return line
}

// prompt is the prompt line and the cell the cursor goes in: a command line with the history's
// suggestion in grey after it, a question being answered, or the history search.
func (m *model) prompt() (string, int) {
	rs := []rune(m.ed.Text())
	cur := min(m.ed.Cursor(), len(rs))
	before := string(rs[:cur])
	if q := m.asking(); q != nil {
		head := ui.StyleWarn.Render("? ") + q.question + " "
		if h := q.hint(); h != "" {
			head += ui.StyleDim.Render(h) + " "
		}
		if q.kind == askSecret {
			return head, ansi.StringWidth(head)
		}
		return head + string(rs), ansi.StringWidth(head + before)
	}
	if s := m.search; s != nil {
		head := ui.StyleDim.Render("search history: ") + ui.StyleBold.Render(s.query)
		cx := ansi.StringWidth(head)
		switch {
		case s.failed:
			head += ui.StyleFail.Render("  no older match")
		case s.match != "":
			head += ui.StyleDim.Render("  →  ") + s.match
		}
		return head, cx
	}
	head := ui.StyleInfo.Render(glyph + " ")
	line := head + string(rs)
	if g := m.ghost(); g != "" && cur == len(rs) {
		line += ui.StyleDim.Render(string([]rune(g)[len(rs):]))
	}
	return line, ansi.StringWidth(head + before)
}

func (m *model) footer() string {
	dim := ui.StyleDim.Render
	if m.toast != "" {
		return m.toastTone.Render(m.toast)
	}
	if q := m.asking(); q != nil {
		more := ""
		if n := len(m.asks) - 1; n > 0 {
			more = fmt.Sprintf("  ·  %d more waiting", n)
		}
		return dim("enter answers  ·  esc or ctrl+c refuses" + more)
	}
	if m.search != nil {
		return dim("ctrl+r older  ·  enter runs  ·  → edits  ·  esc puts the line back")
	}
	if m.menu.open() {
		return dim("tab next  ·  shift+tab back  ·  any other key keeps the choice")
	}
	alt := fmt.Sprintf("alt+1..%d", min(len(m.tabs), 9))
	t := m.tabs[m.active]
	if t.off > 0 {
		return ui.StyleWarn.Render(fmt.Sprintf("↑ scrolled back %d lines", t.off)) + dim("  ·  pgdn returns")
	}
	mouse := "alt+m mouse off"
	if !m.mouse {
		mouse = "alt+m mouse on"
	}
	if t.running() {
		stop := "ctrl+c stops " + t.name
		return m.fitHint(
			dim(alt+" tabs  ·  "+stop+"  ·  pgup/pgdn scroll  ·  "+mouse+"  ·  help  ·  ctrl+d exit"),
			dim(stop+"  ·  help  ·  ctrl+d exit"), dim(stop))
	}
	accept := ""
	if m.ghost() != "" {
		accept = "→ accept  ·  "
	}
	closeHint := ""
	if m.active > 1 {
		closeHint = "alt+w close  ·  "
	}
	return m.fitHint(
		dim(alt+"  ·  "+closeHint+accept+"tab complete  ·  ↑↓ ctrl+r history  ·  drag copies  ·  "+mouse+"  ·  help  ·  ctrl+d exit"),
		dim(alt+"  ·  "+closeHint+accept+"tab complete  ·  ↑↓ history  ·  help  ·  ctrl+d exit"),
		dim(closeHint+"help  ·  ctrl+d exit"))
}

// ── Home ────────────────────────────────────────────────────────────────────

func (m *model) motion() bool { return ui.SurfaceMotion() || m.frozen }

func (m *model) home(w, h int) []string {
	cards := append(append([]Card(nil), m.status.Cards...), m.sessionCard())
	tag := ui.StyleDim.Render("the " + m.name + " tab, alt+2")
	cards = append(cards, Card{Title: "TRANSCRIPT", Tag: tag, Lines: m.tabs[1].all(), Fill: true})
	if m.bandRows() > 0 {
		// The band above already carries the hero; the page is the cards.
		return fit(Cards(cards, w, h, m.clock, m.motion()), w, h)
	}
	hero := m.homeHero()
	hero.Word = ""
	return Page(hero, cards, w, h, m.clock, m.motion())
}

func (m *model) sessionCard() Card {
	dim, info := ui.StyleDim.Render, ui.StyleInfo.Render
	var lines []string
	for _, t := range m.tabs {
		if t.running() {
			lines = append(lines, ui.StyleWarn.Render(ui.Spinner(m.clock))+" "+ui.StyleBold.Render(t.name)+dim("  "+ui.Elapsed(m.now().Sub(t.started))))
		}
	}
	if len(lines) == 0 {
		lines = append(lines, dim("no job running in this shell"))
	}
	lines = append(lines, "")
	width := len("help")
	for _, q := range m.spec.Quick {
		width = max(width, len(q))
	}
	for _, q := range m.spec.Quick {
		if c, ok := m.command(q); ok {
			lines = append(lines, info(pad(q, width))+"  "+dim(c.Summary))
		}
	}
	lines = append(lines, info(pad("help", width))+"  "+dim("every command and key"))
	return Card{Title: "SESSION", Tag: dim(fmt.Sprintf("%d tabs", len(m.tabs))), Lines: lines}
}
