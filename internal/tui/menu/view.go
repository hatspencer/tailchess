package menu

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
	"tailchess/internal/doctor"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/ui"
	"tailchess/internal/plain"
	"tailchess/internal/splash"
)

const (
	gutter = "  "
	// labelWidth is the column of the setting names.
	labelWidth = 13
	// The smallest terminal that the launcher draws on.
	minWidth, minHeight = 40, 10
)

func tooSmall(w, h int) bool { return w < minWidth || h < minHeight }

// View implements tea.Model.
func (m *Model) View() tea.View {
	content, cursor := m.render(true)
	v := tea.NewView(content)
	v.AltScreen = true
	v.Cursor = cursor
	v.MouseMode = tea.MouseModeCellMotion
	// The mark stands still while the user is in another window.
	v.ReportFocus = true
	return v
}

// Frame is the launcher as text: exactly h rows of exactly w cells.
func (m *Model) Frame() string {
	s, _ := m.render(false)
	return s
}

// render draws the launcher. With live, an open field leaves its cursor to the terminal, and
// render says where it goes.
func (m *Model) render(live bool) (string, *tea.Cursor) {
	w, h := max(m.w, 1), max(m.h, 1)
	if tooSmall(w, h) {
		lines := make([]string, h)
		lines[h/2] = ui.StyleYellow.Render("terminal too small") + ui.StyleDim.Render(fmt.Sprintf("  need %d×%d", minWidth, minHeight))
		if w < 30 {
			lines[h/2] = ui.StyleYellow.Render(fmt.Sprintf("need %d×%d", minWidth, minHeight))
		}
		for i := range lines {
			lines[i] = fit(lines[i], w)
		}
		return strings.Join(lines, "\n"), nil
	}
	if m.splash && splash.Fits(w, h) {
		return splash.View(w, h, m.now.Sub(m.started)), nil
	}

	m.live = live
	rows, _ := m.layout()
	m.live = false
	var cursor *tea.Cursor
	lines := make([]string, h)
	for i := range lines {
		l := ""
		if i < len(rows) {
			l = rows[i].text
		}
		if before, after, ok := strings.Cut(l, cursorMark); ok {
			l = before + after
			if x := ansi.StringWidth(before); x < w {
				cursor = tea.NewCursor(x, i)
				cursor.Shape = tea.CursorBar
			}
		}
		lines[i] = fit(l, w)
	}
	return strings.Join(lines, "\n"), cursor
}

// row is one line, and the choice that a click on it picks, -1 for none.
type row struct {
	text string
	hit  int
}

func still(lines ...string) []row {
	out := make([]row, len(lines))
	for i, l := range lines {
		out[i] = row{l, -1}
	}
	return out
}

// page is a screen before it knows how much room it has.
type page struct {
	title []row
	list  []row // what gives way: it scrolls when the window is short
	at    int   // the row of the list to keep in view
	// text says that the list scrolls by itself (m.scroll) and has nothing picked.
	text bool
	tail []row
}

func (p page) size() int { return len(p.title) + len(p.list) + len(p.tail) }

// fit is the page in at most room rows. off is where a page of text is scrolled to. It stops at
// the end of the text here, and a negative one opens the text with p.at in view.
func (p page) fit(room int, off *int) []row {
	for room-len(p.title)-len(p.tail) < 3 && len(p.tail) > 0 {
		p.tail = p.tail[:len(p.tail)-1]
	}
	n, total := room-len(p.title)-len(p.tail), len(p.list)
	list := p.list
	switch {
	case total <= n:
		*off = 0
	case n < 1:
		list = nil
	case p.text:
		shown := max(n-1, 1)
		if *off < 0 {
			*off = 0
			if p.at >= shown {
				*off = p.at - shown/2
			}
		}
		*off = min(*off, total-shown)
		list = append(list[*off:*off+shown:*off+shown],
			row{gutter + ui.StyleDim.Render(fmt.Sprintf("  %d–%d of %d", *off+1, *off+shown, total)), -1})
	default:
		start := min(max(p.at-(n-2)/2, 0), total-n)
		list = append([]row{}, list[start:start+n]...)
		// The first and the last row say that there is more, but not over the choice and the
		// hint under it.
		if start > 0 && p.at > start {
			list[0] = row{gutter + ui.StyleDim.Render("  ↑ more"), -1}
		}
		if start+n < total && p.at+1 < start+n-1 {
			list[n-1] = row{gutter + ui.StyleDim.Render("  ↓ more"), -1}
		}
	}
	out := append(append(append([]row{}, p.title...), list...), p.tail...)
	return out[:min(len(out), max(room, 0))]
}

// layout is the frame as rows, and whether the big mark is in it. The header is the largest one
// that leaves the page whole, or the smallest one.
func (m *Model) layout() (rows []row, big bool) {
	p := m.page()
	foot := still(gutter + ui.StyleDim.Render(m.footer()))
	if m.h >= 16 {
		foot = append(still(""), foot...)
	}
	var head []row
	for level := headBig; level <= headTiny; level++ {
		h, ok := m.header(level)
		if !ok {
			continue
		}
		head, big = still(h...), level == headBig
		if len(head)+p.size()+len(foot) <= m.h {
			break
		}
	}
	room := m.h - len(head) - len(foot)
	rows = append(head, p.fit(room, &m.scroll[m.screen])...)
	for len(rows) < m.h-len(foot) {
		rows = append(rows, row{"", -1})
	}
	return append(rows, foot...), big
}

// The headers, from the largest to the smallest.
const (
	headBig = iota
	headSmall
	headLine
	headTiny
)

func (m *Model) header(level int) (out []string, ok bool) {
	switch level {
	case headBig:
		if !splash.MarkFits(m.w, m.h) {
			return nil, false
		}
		at := time.Duration(0)
		if ui.SurfaceMotion() || m.o.At > 0 {
			at = m.now.Sub(m.markFrom)
		}
		out = append(out, "")
		for _, r := range splash.MarkRowsAt(m.w, m.h, at) {
			out = append(out, gutter+r)
		}
		out = append(out, "")
	case headSmall:
		mark := splash.SmallMark()
		if m.h < 18 || m.w < ansi.StringWidth(mark[0])+2*len(gutter) {
			return nil, false
		}
		out = append(out, "")
		for _, r := range mark {
			out = append(out, gutter+r)
		}
		out = append(out, "")
	default:
		out = append(out, gutter+ui.StyleBrand.Render(app.DisplayName)+ui.StyleDim.Render("  "+app.Tagline))
	}
	if level != headTiny {
		out = append(out, gutter+m.versionLine(), gutter+m.tailnetLine())
	}
	if m.o.Notice != "" && m.screen == screenMenu && !m.help {
		out = append(out, m.endedLines()...)
	}
	return append(out, ""), true
}

// endedLines is the notice about the game that ended: wrapped, because an error must be read
// whole.
func (m *Model) endedLines() []string {
	mark, text := ui.StyleAccent.Render("▸ "), plain.Line(m.o.Notice)
	if m.o.NoticeBad {
		mark = ui.StyleRed.Render("✘ ")
	}
	lines := ui.WrapWords(text, max(m.w-2*len(gutter)-2, 20))
	var out []string
	for i, l := range lines[:min(len(lines), 3)] {
		if m.o.NoticeBad {
			l = ui.StyleRed.Render(l)
		}
		out = append(out, gutter+mark+l)
		if i == 0 {
			mark = "  "
		}
	}
	return out
}

func (m *Model) versionLine() string {
	line := app.DisplayName + " " + m.o.Version
	if m.o.Date != "" {
		line += " · " + m.o.Date
	}
	line = ui.StyleDim.Render(line) + "  "
	u := m.sess.updates()
	switch {
	case u.after != "":
		return line + ui.StyleGreen.Render("✔ updated to "+selfcheck.Short(u.after)) + ui.StyleDim.Render(" · starts with the next run")
	case u.running:
		return line + ui.StyleCyan.Render("updating to "+selfcheck.Short(u.status.Remote)+" in the background")
	case u.failed != "":
		return line + ui.StyleYellow.Render("the update failed") + ui.StyleDim.Render(" · u shows why")
	}
	switch u.status.State {
	case selfcheck.Behind:
		return line + ui.StyleYellow.Render("a newer one is out") + ui.StyleDim.Render(" · press u")
	case selfcheck.Current:
		return line + ui.StyleDim.Render("up to date")
	case selfcheck.Pinned:
		return line + ui.StyleDim.Render("pinned to "+selfcheck.Short(u.status.Pin))
	case selfcheck.BranchGone:
		return line + ui.StyleYellow.Render("its branch is gone") + ui.StyleDim.Render(" · "+app.Identity.Name+" update -f")
	}
	return strings.TrimRight(line, " ")
}

func (m *Model) tailnetLine() string {
	self, loaded, err := m.sess.tailnet()
	switch {
	case !loaded:
		return ui.StyleDim.Render("○ asking tailscale…")
	case err != nil:
		return ui.StyleYellow.Render("○ tailscale does not answer") + ui.StyleDim.Render(" · games stay on this machine")
	case !self.Up():
		return ui.StyleYellow.Render("○ tailscale is "+self.StateText()) + ui.StyleDim.Render(" · tailscale up lets friends join")
	}
	line := ui.StyleGreen.Render("● ") + ui.StyleBold.Render(self.ShortHost()) + ui.StyleDim.Render("  "+self.IPv4())
	// The tailnet of one person is named by the person's address, which is no business of a
	// screenshot. The MagicDNS suffix names it as well.
	name := self.Tailnet
	if name == "" || strings.Contains(name, "@") {
		_, name, _ = strings.Cut(self.DNSName, ".")
	}
	if name != "" {
		line += ui.StyleDim.Render(" · " + name)
	}
	return line
}

func (m *Model) page() page {
	var p page
	switch {
	case m.help:
		p = page{title: title("Keys of the launcher", "any key closes"), list: keyRows(menuKeys), text: true}
	case m.screen == screenHost || m.screen == screenSolo || m.screen == screenSettings:
		p = m.settingsPage()
	case m.screen == screenJoin:
		p = m.joinPage()
	case m.screen == screenContinue || m.screen == screenGames:
		p = m.savedPage()
	case m.screen == screenKeys:
		p = page{title: title("Keys", "in a game, and in a tournament"), list: keyRows(slices.Concat(GameKeys, LobbyKeys)), text: true}
	case m.screen == screenChangelog:
		p = m.changelogPage()
	case m.screen == screenDoctor:
		p = m.doctorPage()
	case m.screen == screenLinks:
		p = m.linksPage()
	case m.screen == screenUninstall:
		p = m.uninstallPage()
	default:
		p = m.menuPage()
	}
	if m.notice != "" && !m.help {
		style := ui.StyleGreen
		if m.bad {
			style = ui.StyleRed
		}
		p.tail = append(p.tail, row{"", -1})
		for _, l := range ui.WrapWords(m.notice, max(m.w-2*len(gutter), 20)) {
			p.tail = append(p.tail, row{gutter + style.Render(l), -1})
		}
	}
	return p
}

func title(name, note string) []row {
	return still(gutter+ui.StyleBold.Render(name)+ui.StyleDim.Render("  "+note), "")
}

// choice is one row to pick, with its hint on a line of its own while it is picked: a narrow
// window then keeps the end of the label and of the hint.
func (p *page) choice(i int, picked bool, label, hint string) {
	if !picked {
		p.list = append(p.list, row{gutter + "  " + label, i})
		return
	}
	p.at = len(p.list)
	p.list = append(p.list, row{gutter + ui.StyleAccent.Render("▶ ") + ui.StyleBold.Render(label), i})
	if hint != "" {
		p.list = append(p.list, row{gutter + "    " + ui.StyleDim.Render(hint), i})
	}
}

func (m *Model) menuPage() page {
	var p page
	at := m.position()
	for i, it := range m.items() {
		label, hint := m.itemText(it)
		p.choice(i, i == at, label, hint)
	}
	return p
}

func (m *Model) itemText(it item) (label, hint string) {
	switch it {
	case itemHost:
		what := m.hostControl().String()
		if m.tournament() {
			what = formatName(m.cfg.Format()) + " tournament, " + what
		}
		hint = what + "; this machine only for now"
		if cmd, ok := m.joinCommand(); ok {
			hint = what + "; friends join with " + cmd
		}
		return "Host a game", hint
	case itemJoin:
		return "Join a game", "find games on your tailnet, or type an address"
	case itemContinue:
		list := m.savedFor(screenContinue)
		return "Continue a game " + ui.StyleDim.Render(fmt.Sprintf("(%d)", len(list))),
			"the last one: " + players(list[0]) + ", " + ago(m.now.Sub(list[0].Updated))
	case itemSolo:
		return "Play the computer", fmt.Sprintf("level %d, %s", m.cfg.BotLevel(), m.timeControl())
	case itemSettings:
		name, _ := m.playerName()
		return "Settings", "name " + name + " · board " + m.cfg.BoardTheme() + " · port " + fmt.Sprint(m.cfg.Port())
	case itemKeys:
		return "Keys", "the keys in a game, and what each does"
	case itemGames:
		return "Saved games", "look through a finished game, move by move"
	case itemChangelog:
		return "Changelog", "the latest changes, and which of them you have"
	case itemDoctor:
		return "Doctor", "check tailscale, the game port and this machine"
	case itemLinks:
		return "Help & links", "the source, the manual, and where to report a problem"
	case itemUpdate:
		u := m.sess.updates().status
		return "Update " + app.DisplayName, selfcheck.Short(u.Version) + " → " + selfcheck.Short(u.Remote) + ", then back here"
	case itemRestart:
		return "Restart into the new " + app.DisplayName, "the update is installed; this is still the old one"
	case itemUninstall:
		return "Uninstall", "remove " + app.DisplayName + " from this machine; asks first"
	}
	return "Quit", ""
}

func (m *Model) settingsPage() page {
	saves := "changes save as you make them"
	var p page
	first := 0
	switch m.screen {
	case screenHost:
		p.title = title("Host a game", saves)
		against := "against a friend"
		if m.sess.bot {
			against = fmt.Sprintf("against the computer, level %d", m.cfg.BotLevel())
		}
		if m.tournament() {
			p.choice(0, m.cur[m.screen] == 0, "Start the tournament lobby",
				formatName(m.cfg.Format())+", "+m.hostControl().String()+"; you start it when the players are in")
			break
		}
		p.choice(0, m.cur[m.screen] == 0, "Start hosting", m.timeControl().String()+", you play "+side(m.cfg.Color())+", "+against)
	case screenSolo:
		p.title = title("Play the computer", saves)
		p.choice(0, m.cur[m.screen] == 0, "Start", fmt.Sprintf("level %d, %s, you play %s", m.cfg.BotLevel(), m.timeControl(), side(m.cfg.Color())))
	default:
		// The title says it, because there is no step to save. It names the file where it fits.
		if long := saves + ", to " + m.cfg.FilePath(); ansi.StringWidth(long)+len("Settings")+3*len(gutter) <= m.w {
			saves = long
		}
		p.title = title("Settings", saves)
	}
	if len(p.list) > 0 {
		p.list = append(p.list, row{"", -1})
		first = 1
	}
	for i, s := range m.settings() {
		picked := i+first == m.cur[m.screen]
		mark, label := "  ", fit(s.label, labelWidth)
		if picked {
			mark, label = ui.StyleAccent.Render("▶ "), ui.StyleBold.Render(label)
			p.at = len(p.list)
		}
		line := gutter + mark + label + " " + m.controlView(s, picked)
		if m.editing != s.key || !picked {
			if by := m.override(s); by != "" {
				line += ui.StyleYellow.Render("  " + by + " overrides")
			}
		}
		p.list = append(p.list, row{line, i + first})
		if picked {
			p.list = append(p.list, row{gutter + "    " + ui.StyleDim.Render(s.help), i + first})
		}
	}
	if m.screen == screenHost {
		cmd, ok := m.joinCommand()
		line := ui.StyleYellow.Render("only this machine can join until tailscale is up")
		if ok {
			line = ui.StyleDim.Render("friends join with  ") + ui.StyleCyan.Render(cmd) + ui.StyleDim.Render("  y copies it")
			if m.tournament() {
				line = ui.StyleDim.Render("players join with  ") + ui.StyleCyan.Render(cmd) + ui.StyleDim.Render("  y copies it")
			} else if m.sess.bot {
				line = ui.StyleDim.Render("friends watch with  ") + ui.StyleCyan.Render(cmd) + ui.StyleDim.Render("  y copies it")
			}
		}
		p.tail = still("", gutter+line)
	}
	return p
}

func side(color string) string {
	if color == "random" {
		return "a random colour"
	}
	return color
}

func (m *Model) joinPage() page {
	note := ui.StyleDim.Render("starting to look…")
	switch {
	case m.o.Scan == nil:
		note = ui.StyleDim.Render("type the address of a game")
	case m.scanning:
		note = ui.StyleCyan.Render(m.spinner() + " looking on port " + fmt.Sprint(m.cfg.Port()))
	case m.scanned:
		note = ui.StyleDim.Render(plural(len(m.games), "game") + " found · looks again by itself")
	}
	p := page{title: still(gutter+ui.StyleBold.Render("Join a game")+"  "+note, "")}

	at := m.cur[screenJoin]
	cells := make([][]string, len(m.games))
	for i, g := range m.games {
		cells[i] = gameCells(g)
	}
	if len(cells) > 0 {
		head, lines := table(m.w-len(gutter)-2-1, []column{
			{"host", 18, 0}, {"players", 40, 0}, {"mode", 16, 3}, {"move", 8, 4}, {"watching", 8, 6}, {"ping", 8, 2}, {"path", 12, 5}, {"you", 5, 1},
		}, 1, cells)
		p.title = append(p.title, row{gutter + "  " + ui.StyleDim.Render(head), -1})
		for i, l := range lines {
			mark := "  "
			if i == at && m.editing == "" {
				mark = ui.StyleAccent.Render("▶ ")
				p.at = i
			}
			p.list = append(p.list, row{gutter + mark + l, i})
		}
	} else if m.scanned && m.scanErr == "" {
		p.list = still(gutter + "  " + ui.StyleDim.Render("no games on the tailnet yet; host one, or ask a friend to"))
	}
	label := gutter + "  type an address…"
	if at >= len(m.games) {
		p.at = len(p.list)
		label = gutter + ui.StyleAccent.Render("▶ ") + ui.StyleBold.Render("type an address…")
	}
	if m.editing == addrField {
		label = gutter + ui.StyleAccent.Render("▶ ") + "address  " + m.input.view(m.live, min(m.w-2*len(gutter)-11, 60))
	}
	p.list = append(p.list, row{label, len(m.games)})
	if m.editing == addrField {
		p.list = append(p.list, row{gutter + "    " + ui.StyleDim.Render("a machine on your tailnet, host:port, or an IP address"), -1})
	}
	if m.scanErr != "" {
		p.tail = still("", gutter+ui.StyleYellow.Render("could not look: "+m.scanErr))
	}
	return p
}

// gameCells is the row of one found game.
func gameCells(g Game) []string {
	who := g.White + " vs " + g.Black
	switch {
	case tournament(g.Format):
		who = formatName(g.Format) + " · "
		if g.Round > 0 {
			who += fmt.Sprintf("round %d/%d · %s", g.Round, max(g.Rounds, g.Round), plural(g.Players, "player"))
		} else {
			who += ui.StyleGreen.Render(fmt.Sprintf("gathering players (%d)", g.Players))
		}
	case g.White == "" && g.Black == "":
		who = ui.StyleGreen.Render("waiting for an opponent")
	case g.White == "" || g.Black == "":
		who = g.White + g.Black + ui.StyleGreen.Render(" waits for an opponent")
	}
	ping := "—"
	if g.Ping > 0 {
		ping = fmt.Sprintf("%d ms", max(g.Ping.Milliseconds(), 1))
	}
	path := g.Path
	if l := strings.ToLower(path); strings.Contains(l, "derp") || strings.Contains(l, "relay") {
		path = ui.StyleYellow.Render(path) // the usual reason of a slow game
	}
	if g.Err != "" {
		return []string{g.Host, ui.StyleYellow.Render("✗ " + g.Err), "", "", "", ping, path, ""}
	}
	watching := ""
	if g.Spectators > 0 {
		watching = fmt.Sprint(g.Spectators)
	}
	you := ui.StyleDim.Render("watch")
	if g.SeatFree {
		you = ui.StyleGreen.Render("play")
	}
	move := g.Status
	if tournament(g.Format) {
		move = ""
	} else if g.Ply > 0 {
		move = fmt.Sprint(g.Ply/2 + 1)
	}
	return []string{ui.StyleBold.Render(g.Host), who, g.Mode, move, watching, ping, path, you}
}

func (m *Model) savedPage() page {
	finished := m.screen == screenGames
	list := m.savedFor(m.screen)
	name, none := "Continue a game", "no unfinished games; a hosted game is saved after every move"
	note := "hosts it again, clocks and all"
	if finished {
		name, none, note = "Saved games", "no finished games yet", plural(len(list), "game")+", the latest first"
	}
	p := page{title: title(name, note)}
	if m.savedErr != "" {
		p.tail = still("", gutter+ui.StyleRed.Render("could not read the saved games: "+m.savedErr))
	}
	if len(list) == 0 {
		p.list = still(gutter + "  " + ui.StyleDim.Render(none))
		return p
	}
	cells := make([][]string, len(list))
	for i, g := range list {
		move, state, when := fmt.Sprint(g.Ply/2+1), plain.Line(g.Turn)+" to move", ago(m.now.Sub(g.Updated))
		if g.Turn == "" {
			state = ""
		}
		if finished {
			move, state, when = fmt.Sprint((g.Ply+1)/2), plain.Line(g.Result), g.Updated.Format("2006-01-02")
		}
		if tournament(g.Format) {
			move = ""
			if !finished {
				state = ""
			}
		}
		cells[i] = []string{ui.StyleBold.Render(players(g)), plain.Line(g.Mode), move, state, ui.StyleDim.Render(when)}
	}
	columns := []column{{"players", 50, 0}, {"mode", 16, 2}, {"move", 5, 1}, {"turn", 14, 4}, {"last played", 14, 0}}
	if finished {
		columns[2].name, columns[3], columns[4].name = "moves", column{"result", 20, 0}, "played"
	}
	head, lines := table(m.w-len(gutter)-2-1, columns, 0, cells)
	p.title = append(p.title, row{gutter + "  " + ui.StyleDim.Render(head), -1})
	for i, l := range lines {
		mark := "  "
		if i == m.cur[m.screen] {
			mark = ui.StyleAccent.Render("▶ ")
			p.at = i
		}
		p.list = append(p.list, row{gutter + mark + l, i})
	}
	if m.deleting != nil {
		p.tail = append(p.tail, still("", gutter+ui.StyleYellow.Render("Delete "+players(*m.deleting)+"?")+"  y deletes it for good, any other key keeps it")...)
	}
	return p
}

// players names a saved game: who plays, or which tournament it is.
func players(g Saved) string {
	if tournament(g.Format) {
		s := formatName(plain.Line(g.Format)) + " tournament"
		switch {
		case g.Finished:
		case g.Round > 0:
			s += fmt.Sprintf(", round %d of %d", g.Round, max(g.Rounds, g.Round))
		default:
			s += ", not started"
		}
		return s + ", " + plural(g.Players, "player")
	}
	name := func(s string) string {
		if s = plain.Line(s); s == "" {
			return "nobody"
		}
		return s
	}
	return name(g.White) + " vs " + name(g.Black)
}

func keyRows(keys []KeyRow) []row {
	var cells [][]string
	last := ""
	for _, k := range keys {
		g := ""
		if k.Group != last {
			g, last = k.Group, k.Group
		}
		cells = append(cells, []string{ui.StyleDim.Render(g), ui.StyleCyan.Render(k.Keys), k.Does})
	}
	return still(strings.Split(strings.TrimRight(ui.Table(cells, gutter+"  "), "\n"), "\n")...)
}

func (m *Model) changelogPage() page {
	c, reading, err := m.sess.changelog()
	note := ""
	switch {
	case reading:
		note = ui.StyleCyan.Render(m.spinner() + " reading the latest changes")
	case c != nil:
		note = ui.StyleDim.Render(fmt.Sprintf("the latest %s on %s", plural(len(c.Commits), "commit"), plain.Line(c.Source)))
	}
	p := page{title: still(gutter+ui.StyleBold.Render("Changelog")+"  "+note, ""), text: true}
	if err != nil && !reading {
		p.tail = still(gutter+ui.StyleRed.Render("✘ could not read it: "+plain.Line(err.Error())), gutter+ui.StyleDim.Render("  r tries again"))
	}
	if c == nil {
		return p
	}
	switch {
	case c.Local == 0:
		p.title = append(p.title, still(gutter+ui.StyleGreen.Render("✔ you have the latest"), "")...)
	case c.Local > 0:
		p.title = append(p.title, still(gutter+ui.StyleYellow.Render("you are "+plural(c.Local, "commit")+" behind"), "")...)
	default:
		p.title = append(p.title, still(gutter+ui.StyleDim.Render("your build is not among these: older, or built elsewhere"), "")...)
	}
	p.at = max(c.Local, 0)
	for i, e := range c.Commits {
		line := gutter + "  " + ui.StyleCyan.Render(e.Hash) + "  " + ui.StyleDim.Render(e.Date) + "  " + e.Subject
		switch {
		case i == c.Local:
			line = gutter + ui.StyleGreen.Render("▶ "+e.Hash) + "  " + ui.StyleDim.Render(e.Date) + "  " +
				ui.StyleBold.Render(e.Subject) + ui.StyleGreen.Render("  ◀ this one")
		case c.Local >= 0 && i > c.Local:
			line = gutter + "  " + ui.StyleDim.Render(e.Hash+"  "+e.Date+"  "+e.Subject)
		}
		p.list = append(p.list, row{line, -1})
	}
	return p
}

func (m *Model) doctorPage() page {
	lines, ok, running := m.sess.doctor()
	note := ""
	switch {
	case running:
		note = ui.StyleCyan.Render(m.spinner() + " checking this machine")
	case lines != nil && ok:
		note = ui.StyleGreen.Render("✔ ready to play")
	case lines != nil:
		note = ui.StyleYellow.Render("something needs a fix")
	}
	return page{title: still(gutter+ui.StyleBold.Render("Doctor")+"  "+note, ""), list: still(lines...), text: true}
}

// doctorLines is a report as the doctor command prints it, less the blank lines at its ends.
func doctorLines(r doctor.Report) []string {
	var b bytes.Buffer
	doctor.Render(ui.New(&b), r, false)
	return strings.Split(strings.Trim(b.String(), "\n"), "\n")
}

type link struct{ label, hint, url string }

const sourceURL = "https://github.com/hatspencer/tailchess"

// links are the rows of Help & links.
var links = []link{
	{"Manual", "how to host, join and play", sourceURL + "#readme"},
	{"Report a problem", "or ask for something, in the issues on GitHub", sourceURL + "/issues"},
	{"Source", "the code and its history on GitHub", sourceURL},
}

func (m *Model) linksPage() page {
	p := page{title: title("Help & links", "each opens in your browser")}
	for i, l := range links {
		p.choice(i, i == m.cur[screenLinks], l.label, l.hint)
	}
	return p
}

// The ways out of the uninstall screen, in the sequence of its rows.
const (
	uninstallCancel = iota
	uninstallKeep
	uninstallPurge
)

var uninstallChoices = [][2]string{
	uninstallCancel: {"Cancel", "keep " + app.DisplayName + " as it is"},
	uninstallKeep:   {"Uninstall, keep my settings and saved games", "the program goes, and what it put on your PATH and in your shell"},
	uninstallPurge:  {"Uninstall and remove everything", "the settings and every saved game go too"},
}

func (m *Model) uninstallPage() page {
	if !m.sure {
		p := page{title: title("Uninstall", "the launcher closes after, and says what went")}
		for i, c := range uninstallChoices {
			p.choice(i, i == m.cur[screenUninstall], c[0], c[1])
		}
		return p
	}
	c := uninstallChoices[m.cur[screenUninstall]]
	p := page{title: still(gutter+ui.StyleBold.Render("Are you sure?")+"  "+c[0], gutter+ui.StyleDim.Render(c[1]), "")}
	yes := "Yes, uninstall"
	if m.cur[screenUninstall] == uninstallPurge {
		yes = "Yes, remove everything"
	}
	p.choice(0, !m.yes, "No, keep "+app.DisplayName, "")
	p.choice(1, m.yes, ui.StyleRed.Render(yes), "")
	return p
}

// footer is the keys of the screen, as many as fit. The last one, the way back, always stays.
func (m *Model) footer() string {
	keys := []string{"↑↓ move", "enter choose", "? help", "q quit"}
	switch {
	case m.editing == addrField:
		keys = []string{"enter join", "ctrl+u clear", "esc cancel"}
	case m.editing != "":
		keys = []string{"enter save", "ctrl+u clear", "esc cancel"}
	case m.help:
		keys = []string{"any key closes"}
	case m.deleting != nil:
		keys = []string{"y delete", "esc keep"}
	case m.screen == screenHost || m.screen == screenSolo || m.screen == screenSettings:
		keys = m.settingHint()
	case m.screen == screenJoin:
		keys = []string{"↑↓ move", "enter join", "s watch", "a address", "r look again", "? help", "esc back"}
	case m.screen == screenContinue:
		keys = []string{"↑↓ move", "enter continue", "h highlights", "x delete", "? help", "esc back"}
	case m.screen == screenGames:
		keys = []string{"↑↓ move", "enter review", "h highlights", "x delete", "? help", "esc back"}
	case m.screen == screenKeys:
		keys = []string{"↑↓ scroll", "? launcher keys", "esc back"}
	case m.screen == screenChangelog:
		keys = []string{"↑↓ scroll", "r read again", "? help", "esc back"}
	case m.screen == screenDoctor:
		keys = []string{"↑↓ scroll", "r check again", "? help", "esc back"}
	case m.screen == screenLinks:
		keys = []string{"↑↓ move", "enter open", "? help", "esc back"}
	case m.screen == screenUninstall && m.sure:
		keys = []string{"↑↓ move", "enter choose", "y yes", "esc no"}
	case m.screen == screenUninstall:
		keys = []string{"↑↓ move", "enter choose", "esc cancel"}
	}
	for len(keys) > 1 && ansi.StringWidth(strings.Join(keys, " · ")) > m.w-2*len(gutter) {
		keys = append(keys[:len(keys)-2:len(keys)-2], keys[len(keys)-1])
	}
	return strings.Join(keys, " · ")
}

func (m *Model) spinner() string {
	if !ui.AnimEnabled() {
		return "…"
	}
	return ui.Spinner(max(m.now.Sub(m.started), 0))
}

// column is one column of a table: its heading, its widest width, and when it goes on a narrow
// window: the highest drop first, 0 never. From dropEarly on, it goes before the text of the
// flex column is cut.
type column struct {
	name      string
	max, drop int
}

const dropEarly = 4

// table lays rows out in width cells. Columns go until the rest fits, and then the flex column
// gets narrower.
func table(width int, cols []column, flex int, rows [][]string) (head string, lines []string) {
	widths := make([]int, len(cols))
	for i, c := range cols {
		used := false
		for _, r := range rows {
			n := ansi.StringWidth(r[i])
			used = used || n > 0
			widths[i] = max(widths[i], min(n, c.max))
		}
		if used {
			widths[i] = max(widths[i], len(c.name))
		}
	}
	const gap = 2
	total := func() int {
		n := -gap
		for _, w := range widths {
			if w > 0 {
				n += w + gap
			}
		}
		return n
	}
	for total() > width {
		worst := -1 // the column to go next
		for i, c := range cols {
			if widths[i] > 0 && c.drop > 0 && (worst < 0 || c.drop > cols[worst].drop) {
				worst = i
			}
		}
		// What is only nice to know goes first. Then the flex column gives what it has over a
		// readable width, and the other columns go last.
		if worst >= 0 && cols[worst].drop >= dropEarly {
			widths[worst] = 0
			continue
		}
		if spare := widths[flex] - 24; spare > 0 {
			widths[flex] -= min(spare, total()-width)
			continue
		}
		if worst < 0 {
			widths[flex] = max(widths[flex]-(total()-width), 4)
			break
		}
		widths[worst] = 0
	}
	line := func(cells []string) string {
		var out []string
		for i, w := range widths {
			if w > 0 {
				out = append(out, fit(cells[i], w))
			}
		}
		return strings.TrimRight(strings.Join(out, strings.Repeat(" ", gap)), " ")
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.name
	}
	for _, r := range rows {
		lines = append(lines, line(r))
	}
	return line(names), lines
}

// fit is s in exactly w cells.
func fit(s string, w int) string {
	n := ansi.StringWidth(s)
	if n > w {
		s = ansi.Truncate(s, w, "…")
		n = ansi.StringWidth(s)
	}
	return s + strings.Repeat(" ", max(w-n, 0))
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// ago is an age in words.
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return plural(int(d.Hours()/24), "day") + " ago"
}
