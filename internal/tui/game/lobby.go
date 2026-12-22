package game

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
	"tailchess/internal/kit/fx"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
)

// The smallest terminal that the lobby draws on.
const (
	lobbyMinW, lobbyMinH = 38, 10
	// lobbyWide is the width from which the pairings are beside the standings.
	lobbyWide = 92
)

// tourney says that the game or the lobby on the screen belongs to a tournament.
func (m *Model) tourney() bool {
	return m.lobby != nil || m.snap != nil && m.snap.Tournament
}

// me is the user's row of the standings, nil for a spectator.
func (m *Model) me() *match.LobbyPlayer {
	if m.lobby == nil {
		return nil
	}
	for i := range m.lobby.Players {
		if p := &m.lobby.Players[i]; p.Name == m.you.Name && !p.Bot {
			return p
		}
	}
	return nil
}

func (m *Model) lobbyNews(l *match.LobbySnapshot) {
	old := m.lobby
	m.lobby = l
	if old != nil && old.Phase != match.LobbyOver && l.Phase == match.LobbyOver && l.Winner != "" {
		m.wonAt = m.elapsed()
	}
	if old == nil || old.Round != l.Round {
		m.round = 0
	}
	m.keepWatch()
}

// shownRound is the number of the round whose pairings show, 0 before the first.
func (m *Model) shownRound() int {
	n := len(m.lobby.Pairings)
	if m.round > 0 {
		return min(m.round, n)
	}
	if r := m.lobby.Round; r > 0 {
		return min(r, n)
	}
	return n
}

func (m *Model) pairings() []match.LobbyPairing {
	if r := m.shownRound(); r > 0 {
		return m.lobby.Pairings[r-1]
	}
	return nil
}

// watchable are the rooms of the running games of the round.
func (m *Model) watchable() []string {
	var out []string
	for _, p := range m.pairings() {
		if p.Live && p.Room != "" {
			out = append(out, p.Room)
		}
	}
	return out
}

// keepWatch moves the choice to a running game when the one it was on is over.
func (m *Model) keepWatch() {
	if rooms := m.watchable(); !slices.Contains(rooms, m.watch) {
		m.watch = ""
		if len(rooms) > 0 {
			m.watch = rooms[0]
		}
	}
}

func (m *Model) lobbyKey(name string) tea.Cmd {
	l := m.lobby
	switch name {
	case "s":
		switch {
		case !m.you.IsHost:
			m.say(true, "only "+l.Host+", the host, starts the tournament")
		case l.Phase != match.LobbyGathering:
			m.say(true, "the tournament has started already")
		default:
			return m.do(match.Do(match.OpLobbyStart))
		}
	case "r":
		p := m.me()
		switch {
		case p == nil:
			m.say(true, "you watch this tournament")
		case l.Phase == match.LobbyOver:
			m.say(true, "the tournament is over")
		default:
			return m.do(match.LobbyReady(!p.Ready))
		}
	case "up", "k", "down", "j":
		rooms := m.watchable()
		if len(rooms) == 0 {
			return nil
		}
		d := 1
		if name == "up" || name == "k" {
			d = len(rooms) - 1
		}
		m.watch = rooms[(max(slices.Index(rooms, m.watch), 0)+d)%len(rooms)]
	case "enter", "space":
		if m.watch == "" {
			m.say(true, "no game is running in this round")
			return nil
		}
		return m.do(match.LobbyWatch(m.watch))
	case "[", "left", "h":
		m.showRound(-1)
	case "]", "right", "l":
		m.showRound(1)
	case "y":
		if m.o.Join != "" && l.Phase == match.LobbyGathering {
			m.say(false, "copied: "+m.o.Join)
			return copyText(m.o.Join)
		}
	}
	return nil
}

func (m *Model) showRound(d int) {
	if n := len(m.lobby.Pairings); n > 0 {
		m.round = min(max(m.shownRound()+d, 1), n)
		m.keepWatch()
	}
}

// lobbyClick watches the game under the mouse.
func (m *Model) lobbyClick(x, y int) tea.Cmd {
	if m.w < lobbyMinW || m.h < lobbyMinH {
		return nil
	}
	_, hits := m.lobbyRows(m.w, m.h)
	for _, h := range hits {
		if h.has(x, y) {
			m.watch = h.room
			return m.do(match.LobbyWatch(h.room))
		}
	}
	return nil
}

// hit is a game that a click watches.
type hit struct {
	rect
	room string
}

// lobbyRows is the lobby in h rows, and where its running games are.
func (m *Model) lobbyRows(w, h int) (rows []string, hits []hit) {
	l := m.lobby
	mar := margin(w)
	inner := w - 2*len(mar)
	rows = make([]string, h)
	put := func(y int, s string) { rows[y] = mar + s }

	name := l.Name
	if name == "" {
		name = formatName(l.Format) + " tournament"
	}
	put(0, spread(ui.StyleBrand.Render(app.DisplayName)+ui.StyleDim.Render("  "+name), ui.StyleDim.Render(m.o.Title), inner))
	y := 1
	if h >= 20 {
		y++
	}
	if l.Phase == match.LobbyOver && l.Winner != "" && h >= 18 {
		for _, r := range m.party(inner) {
			put(y, r)
			y++
		}
	} else {
		put(y, cut(m.phaseLine(), inner))
		y++
	}
	if h >= 18 {
		y++
	}
	room := h - 2 - y
	if h >= 20 {
		room--
	}

	chat := func(y, n int) {
		if n < 2 {
			return
		}
		put(y, rule("lobby chat", inner))
		for i, line := range chatLines(l.Chat, inner, n-1) {
			put(y+1+i, line)
		}
	}
	if w >= lobbyWide {
		const gap = 4
		left := (inner - gap) * 11 / 20
		right := inner - gap - left
		// The chat gets what the tables leave, and at least a third.
		n := min(max(len(l.Players)+2, len(m.pairings())+1), room-max(room/3, 4))
		a := m.standings(left, n)
		b, rooms := m.pairingLines(right, n)
		for i := range n {
			s, t := "", ""
			if i < len(a) {
				s = a[i]
			}
			if i < len(b) {
				t = b[i]
				if rooms[i] != "" {
					hits = append(hits, hit{rect{len(mar) + left + gap, y + i, right, 1}, rooms[i]})
				}
			}
			put(y+i, fit(s, left)+strings.Repeat(" ", gap)+t)
		}
		chat(y+n+1, room-n-1)
	} else {
		gap := 0
		if room >= 12 {
			gap = 1
		}
		p := len(m.pairings()) + 1
		if len(m.pairings()) == 0 {
			p = 2
		}
		p = min(p, max(room/2-gap, 3))
		s := min(len(l.Players)+2, room-p-gap)
		if left := room - p - s - 2*gap; left < 3 && room >= 16 {
			s = max(s-(3-left), 5)
		}
		for i, line := range m.standings(inner, s) {
			put(y+i, line)
		}
		y += s + gap
		b, rooms := m.pairingLines(inner, p)
		for i, line := range b {
			put(y+i, line)
			if rooms[i] != "" {
				hits = append(hits, hit{rect{0, y + i, w, 1}, rooms[i]})
			}
		}
		chat(y+p+gap, room-p-s-2*gap)
	}

	status := ""
	switch text, ok := m.urgent(); {
	case ok:
		status = text
	case m.ended != nil:
		status = ui.StyleDim.Render(errText(m.ended))
	default:
		status = m.lobbyState()
	}
	put(h-2, cut(status, inner))
	put(h-1, ui.StyleDim.Render(hintLine(m.lobbyHints(), inner)))
	return rows, hits
}

func formatName(f string) string {
	switch f {
	case match.FormatRoundRobin:
		return "round robin"
	case match.FormatKnockout, match.FormatSwiss:
		return f
	}
	return "chess"
}

func (m *Model) phaseLine() string {
	l := m.lobby
	rest := ui.StyleDim.Render(fmt.Sprintf(" · %s · %s · %d players", formatName(l.Format), l.TC, len(l.Players)))
	round := fmt.Sprintf("round %d of %d", l.Round, max(l.Rounds, l.Round))
	switch l.Phase {
	case match.LobbyGathering:
		return ui.StyleYellow.Render("players come in") + rest
	case match.LobbyRound:
		return ui.StyleBold.Render(round) + rest
	case match.LobbyBreak:
		return ui.StyleBold.Render(round+" is over") + rest
	}
	if l.Winner != "" {
		return ui.StylePass.Render(l.Winner+" wins the tournament") + rest
	}
	return ui.StyleBold.Render("the tournament is over") + rest
}

// lobbyState is what the tournament waits for.
func (m *Model) lobbyState() string {
	l := m.lobby
	switch l.Phase {
	case match.LobbyGathering:
		if m.you.IsHost {
			text := ui.StyleBold.Render("s starts the tournament")
			if m.o.Join != "" {
				text += ui.StyleDim.Render(" · players type  ") + ui.StyleCyan.Render(m.o.Join) + ui.StyleDim.Render("  y copies it")
			}
			return text
		}
		return "waiting for " + l.Host + " to start"
	case match.LobbyRound:
		if n := len(m.watchable()); n > 0 && m.shownRound() == l.Round {
			return plural(n, "game") + " running" + ui.StyleDim.Render(" · enter watches the marked one")
		}
		return ui.StyleDim.Render("the round is under way")
	case match.LobbyBreak:
		text := "the next round starts soon"
		if left := l.NextRoundAt.Sub(m.now); !l.NextRoundAt.IsZero() {
			// Rounded up, so that it ends at one and not at zero.
			text = "next round in " + ui.StyleBold.Render(clockWhole(left+time.Second-1))
		}
		ready, all := 0, 0
		for _, p := range l.Players {
			if p.Bot || p.Withdrawn || p.Eliminated || !p.Connected {
				continue
			}
			all++
			if p.Ready {
				ready++
			}
		}
		text += ui.StyleDim.Render(fmt.Sprintf(" · %d of %d ready", ready, all))
		if p := m.me(); p != nil && !p.Ready && !p.Withdrawn && !p.Eliminated {
			text += ui.StyleAccent.Render(" · r when you are")
		}
		return text
	}
	return ui.StyleDim.Render("the tournament is over · q leaves")
}

func clockWhole(d time.Duration) string {
	s := int(max(d, 0) / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (m *Model) lobbyHints() []string {
	switch {
	case m.dialog != noDialog:
		return []string{"esc back"}
	case m.chatting:
		return []string{"enter send", "esc back to the lobby"}
	case m.ended != nil:
		return []string{"[ ] rounds", "? keys", "q leave"}
	}
	var keys []string
	if m.lobby.Phase == match.LobbyGathering && m.you.IsHost {
		keys = append(keys, "s start")
	}
	if len(m.watchable()) > 0 {
		keys = append(keys, "↑↓ enter watch")
	}
	if m.lobby.Phase == match.LobbyBreak && m.me() != nil {
		keys = append(keys, "r ready")
	}
	keys = append(keys, "tab chat")
	if len(m.lobby.Pairings) > 1 {
		keys = append(keys, "[ ] rounds")
	}
	return append(keys, "? keys", "q leave")
}

// standings is the table of the players in at most n rows, with the user's own row in it.
func (m *Model) standings(w, n int) []string {
	l := m.lobby
	if n < 1 {
		return nil
	}
	started := l.Round > 0
	out := []string{rule("standings", w)}
	if !started {
		out[0] = rule("players", w)
	}
	// The columns at the right go before the names get narrow.
	const nameMin = 18
	score, tie, wdl := started, started && w >= nameMin+6+7+7+12, started && w >= nameMin+6+7+12
	right := func(pts, tb, res string) string {
		s := ""
		if score {
			s += fmt.Sprintf("%7s", pts)
		}
		if tie {
			s += fmt.Sprintf("%7s", tb)
		}
		if wdl {
			s += fmt.Sprintf("%12s", res)
		}
		return s
	}
	if n > 3 {
		head := right("points", "tie", "w  d  l")
		out = append(out, ui.StyleDim.Render(fit("  #  name", max(w-ansi.StringWidth(head), 0))+head))
	}
	room := n - len(out)
	own := slices.IndexFunc(l.Players, func(p match.LobbyPlayer) bool { return !p.Bot && p.Name == m.you.Name })
	first := 0
	if len(l.Players) > room {
		first = min(max(own-room/2, 0), len(l.Players)-room)
	}
	for i := first; i < len(l.Players) && i < first+room; i++ {
		p := l.Players[i]
		mark := ui.StyleGreen.Render("● ")
		if !p.Connected && !p.Bot {
			mark = ui.StyleYellow.Render("○ ")
		}
		name := p.Name
		switch {
		case i == own:
			name = ui.StyleBold.Render(name) + ui.StyleAccent.Render(" ◂")
		case p.Withdrawn || p.Eliminated:
			name = ui.StyleDim.Render(name)
		}
		note := ""
		switch {
		case p.Withdrawn:
			note = ui.StyleDim.Render(" withdrawn")
		case p.Eliminated:
			note = ui.StyleDim.Render(" out")
		case p.Bot:
			note = ui.StyleDim.Render(fmt.Sprintf(" level %d", p.BotLevel))
		case !p.Connected:
			note = ui.StyleYellow.Render(" away")
		case p.Ready:
			note = ui.StyleGreen.Render(" ready")
		}
		tail := right(match.Points(p.Score2), fmt.Sprintf("%.4g", p.Tiebreak), fmt.Sprintf("%d  %d  %d", p.Wins, p.Draws, p.Losses))
		rank := "  "
		if started {
			rank = fmt.Sprintf("%2d", p.Rank)
		}
		width := w - ansi.StringWidth(tail)
		label := cut(name, max(width-6-ansi.StringWidth(note), 4)) + note
		out = append(out, fit(ui.StyleDim.Render(rank+" ")+" "+mark+label, width)+tail)
	}
	return out
}

// pairingLines is the round that shows in at most n rows, and the room that each row watches.
func (m *Model) pairingLines(w, n int) (out, rooms []string) {
	if n < 1 {
		return nil, nil
	}
	list, r := m.pairings(), m.shownRound()
	add := func(line, room string) { out, rooms = append(out, line), append(rooms, room) }
	title := "games"
	if r > 0 {
		title = fmt.Sprintf("round %d", r)
		if r != m.lobby.Round {
			title += fmt.Sprintf(" of %d", max(m.lobby.Rounds, m.lobby.Round))
		}
	}
	add(rule(title, w), "")
	if len(list) == 0 {
		if n > 1 {
			add(ui.StyleDim.Render("the pairings come with the start"), "")
		}
		return out, rooms
	}
	room := n - 1
	at := max(slices.IndexFunc(list, func(p match.LobbyPairing) bool { return p.Room != "" && p.Room == m.watch }), 0)
	first := min(max(at-room/2, 0), max(len(list)-room, 0))
	state := 10
	if w < 44 {
		state = 5
	}
	side := (w - 2 - 3 - 5 - 1 - state) / 2
	for _, p := range list[first:min(first+room, len(list))] {
		mark, watch := "  ", ""
		if p.Live && p.Room != "" {
			watch = p.Room
			if p.Room == m.watch {
				mark = ui.StyleAccent.Render("▶ ")
			}
		}
		white, black, mid, end := p.White, p.Black, " vs  ", ""
		bold := ui.StyleBold.Render
		switch p.Result {
		case "1-0":
			white, mid = bold(white), " 1–0 "
		case "0-1":
			black, mid = bold(black), " 0–1 "
		case "1/2-1/2":
			mid = " ½–½ "
		case match.ResultBye:
			black, mid = ui.StyleDim.Render("has a bye"), "     "
		}
		if p.Live {
			end = ui.StyleGreen.Render("● " + fmt.Sprint(p.Ply/2+1))
			if state >= 10 {
				end = ui.StyleGreen.Render(fmt.Sprintf("● move %d", p.Ply/2+1))
			}
		}
		add(mark+ui.StyleDim.Render(fmt.Sprintf("%-3d", p.Board))+fit(white, side)+mid+fit(black, side)+" "+end, watch)
	}
	return out, rooms
}

// party is the end of a tournament: the winner, with confetti above and below.
func (m *Model) party(w int) []string {
	text := "♛  " + m.lobby.Winner + " wins the tournament  ♛"
	if m.lobby.Winner == m.you.Name {
		text = "♛  you win the tournament  ♛"
	}
	paper := []lipgloss.Style{ui.StyleAccent, ui.StyleGreen, ui.StyleYellow, ui.StyleCyan, ui.StyleRed}
	step := uint64(0)
	if d := m.elapsed() - m.wonAt; m.o.Animations && d >= 0 && d < partyTime {
		step = uint64(d/partyStep) + 1
	}
	confetti := func(seed uint64) string {
		var b strings.Builder
		for x := range uint64(w) {
			// Each piece turns at a pace of its own.
			turn := (step + x%3) / 3
			if fx.HashFrac(seed+x, turn) > 0.16 {
				b.WriteByte(' ')
				continue
			}
			i := int(fx.HashFrac(x, seed+turn) * 20)
			b.WriteString(paper[i%5].Render([]string{"·", "•", "*", "+"}[i/5]))
		}
		return b.String()
	}
	left := max((w-ansi.StringWidth(text))/2, 0)
	return []string{confetti(11), fit(strings.Repeat(" ", left)+ui.StylePass.Render(text), w), confetti(1700)}
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
