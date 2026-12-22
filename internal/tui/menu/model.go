package menu

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/tui"
	"tailchess/internal/kit/ui"
	"tailchess/internal/plain"
	"tailchess/internal/splash"
	"tailchess/internal/tailnet"
)

type screen int

const (
	screenMenu screen = iota
	screenHost
	screenJoin
	screenContinue
	screenSolo
	screenSettings
	screenKeys
	screenGames
	screenChangelog
	screenDoctor
	screenLinks
	screenUninstall
	screens
)

type item int

const (
	itemHost item = iota
	itemJoin
	itemContinue
	itemSolo
	itemSettings
	itemKeys
	itemGames
	itemChangelog
	itemDoctor
	itemLinks
	itemUpdate
	itemRestart
	itemUninstall
	itemQuit
)

const (
	// rescanEvery is the time between two scans while the join screen is open.
	rescanEvery = 5 * time.Second
	scanTimeout = 10 * time.Second
)

// addrField is the name of the address field, among the names of the settings.
const addrField = "address"

// Seams for tests: what reaches outside the process.
var (
	tailnetStatus = tailnet.Status
	clipboardTool = ui.RunClipboardTool
	openURL       = platform.OpenURL
)

// Model is the launcher. A test can drive Update with messages and read Frame, with no program
// and no terminal.
type Model struct {
	o    Options
	sess *Session
	cfg  *config.Config
	w, h int

	started  time.Time
	now      time.Time
	markFrom time.Time // when the mark above the menu began to stand
	splash   bool
	tickAt   time.Time // when the tick that is under way arrives, zero for none
	tickGen  int
	blurred  bool
	live     bool // a frame for the terminal: a field leaves its cursor to it

	screen screen
	picked item         // the menu's choice: an item, because the list of them changes
	cur    [screens]int // the row picked on each other screen
	scroll [screens]int // the first row shown on the screens that only scroll
	help   bool         // the launcher's own keys

	action Action
	notice string
	bad    bool

	// editing names what is typed in input: a setting, addrField, or "" for nothing.
	editing string
	input   lineInput

	games    []Game
	scanErr  string
	scanned  bool
	scanning bool
	scanGen  int
	cancel   context.CancelFunc

	savedErr string
	deleting *Saved // asked about, not deleted yet

	sure, yes bool // uninstall: the second question, and its answer
}

type (
	tickMsg struct {
		gen int
		at  time.Time
	}
	refreshMsg struct{} // the session has news
	updateMsg  struct{}
	scanMsg    struct {
		gen   int
		games []Game
		err   error
	}
	rescanMsg struct{ gen int }
	savedMsg  struct{ err error }
	deleteMsg struct{ err error }
)

// New is the launcher, before its program runs.
func New(o Options) *Model {
	if o.Session == nil {
		o.Session = &Session{}
	}
	if o.Cfg == nil {
		o.Cfg = config.Load("", nil)
	}
	if o.Version == "" {
		o.Version, o.Date = buildVersion(), buildDate()
	}
	if o.Doctor == nil {
		o.Doctor = runDoctor
	}
	if o.Changelog == nil {
		o.Changelog = ReadChangelog
	}
	now := time.Now()
	m := &Model{o: o, sess: o.Session, cfg: o.Cfg, w: 80, h: 24, started: now, now: now, markFrom: now}
	m.scroll[screenChangelog] = -1
	m.splash = !o.NoSplash && !m.sess.splashed && o.Notice == "" && m.cfg.Splash() && ui.SurfaceMotion()
	m.sess.splashed = true
	return m
}

// Action is what the user picked, Quit until then.
func (m *Model) Action() Action { return m.action }

// Status shows one line below the screen: what the caller does while the launcher waits.
func (m *Model) Status(text string) { m.say(false, "%s", plain.Line(text)) }

// Close ends the scan that runs. A launcher that quit by itself has no scan.
func (m *Model) Close() { m.stopScan() }

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.loadTailnet(), m.checkUpdates(), m.loadSaved(), m.ensureTick())
}

func (m *Model) loadTailnet() tea.Cmd {
	s := m.sess
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		self, _, err := tailnetStatus(ctx)
		s.with(func() { s.self, s.tailErr, s.tailLoaded = self, err, true })
		return refreshMsg{}
	}
}

// checkUpdates asks for a newer build, once in a session. The answer goes to the session and
// not to the model, so it survives a launcher that closed for a game.
func (m *Model) checkUpdates() tea.Cmd {
	s := m.sess
	first := false
	s.with(func() { first, s.checked = !s.checked, true })
	if s.Updates == nil {
		return nil
	}
	if !first {
		return m.startUpdate()
	}
	check := tui.CheckCmd(s.Updates)
	return func() tea.Msg {
		if got, ok := check().(tui.SelfCheckedMsg); ok {
			s.with(func() {
				s.update.status, s.start = got.Snapshot.Status, got.Start
				s.update.running = got.Start != nil
			})
		}
		return updateMsg{}
	}
}

// startUpdate runs a background update that was decided: at once, or in the next launcher
// when this one closed before.
func (m *Model) startUpdate() tea.Cmd {
	s := m.sess
	var start tea.Cmd
	s.with(func() { start, s.start = s.start, nil })
	if start == nil {
		return nil
	}
	return func() tea.Msg {
		if got, ok := start().(tui.SelfUpdatedMsg); ok {
			s.with(func() {
				s.update.running = false
				switch {
				case got.Err != nil:
					s.update.failed = plain.Line(got.Err.Error())
				case got.After != "" && got.After != got.Before:
					s.update.after = got.After
				}
			})
		}
		return refreshMsg{}
	}
}

func (m *Model) loadSaved() tea.Cmd {
	load, s := m.o.Saved, m.sess
	if load == nil {
		return nil
	}
	return func() tea.Msg {
		list, err := load()
		if err != nil {
			return savedMsg{err}
		}
		list = slices.Clone(list)
		slices.SortStableFunc(list, func(a, b Saved) int { return b.Updated.Compare(a.Updated) })
		s.with(func() { s.saved = list })
		return savedMsg{}
	}
}

// savedFor is the games of the Continue screen or of the Saved games screen.
func (m *Model) savedFor(s screen) []Saved {
	var out []Saved
	for _, g := range m.sess.savedGames() {
		if g.Finished == (s == screenGames) {
			out = append(out, g)
		}
	}
	return out
}

func (m *Model) scan() tea.Cmd {
	if m.o.Scan == nil {
		return nil
	}
	m.stopScan()
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	m.cancel, m.scanning = cancel, true
	gen, port, scan := m.scanGen, m.cfg.Port(), m.o.Scan
	return tea.Batch(func() tea.Msg {
		defer cancel()
		games, err := scan(ctx, port)
		return scanMsg{gen, games, err}
	}, m.ensureTick())
}

// stopScan ends the scan that runs and the wait for the next one.
func (m *Model) stopScan() {
	m.scanGen++
	m.scanning = false
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
}

func (m *Model) readChangelog() tea.Cmd {
	s, read, first := m.sess, m.o.Changelog, false
	s.with(func() { first, s.logLoading = !s.logLoading, true })
	if !first {
		return nil
	}
	return tea.Batch(func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c, err := read(ctx)
		s.with(func() {
			s.log, s.logErr, s.logLoading = &c, err, false
			if err != nil {
				s.log = nil
			}
		})
		return refreshMsg{}
	}, m.ensureTick())
}

func (m *Model) runDoctor() tea.Cmd {
	s, check, cfg, first := m.sess, m.o.Doctor, m.cfg, false
	s.with(func() { first, s.docRunning = !s.docRunning, true })
	if !first {
		return nil
	}
	return tea.Batch(func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		r := check(ctx, cfg)
		lines := doctorLines(r)
		s.with(func() { s.doc, s.docOK, s.docRunning = lines, r.Failures() == 0, false })
		return refreshMsg{}
	}, m.ensureTick())
}

// interval is how long the picture stays as it is, 0 for until something happens.
func (m *Model) interval(now time.Time) time.Duration {
	next := time.Duration(0)
	if m.splash {
		return splash.TickFor(m.w, m.h)
	}
	if m.busy() && ui.AnimEnabled() {
		next = ui.TickInterval()
	}
	if m.markMoves() {
		if d := splash.MarkNext(now.Sub(m.markFrom)); next == 0 || d < next {
			next = d
		}
	}
	return next
}

// ensureTick keeps one tick under way while something on the screen moves. A tick that is
// needed earlier than the one under way takes its place. An idle launcher whose animations are
// off gets no tick at all.
func (m *Model) ensureTick() tea.Cmd {
	now := time.Now()
	every := m.interval(now)
	if every == 0 {
		return nil
	}
	// Not before the edge that it waits for: a timer never fires early, but a picture that
	// changes in less than a millisecond is not worth a frame.
	every = max(every, time.Millisecond)
	at := now.Add(every)
	if !m.tickAt.IsZero() && !m.tickAt.After(at) {
		return nil
	}
	m.tickGen++
	m.tickAt = at
	gen := m.tickGen
	return tea.Tick(every, func(t time.Time) tea.Msg { return tickMsg{gen, t} })
}

// busy says that the screen shows a spinner.
func (m *Model) busy() bool {
	_, reading, _ := m.sess.changelog()
	_, _, checking := m.sess.doctor()
	return (m.screen == screenJoin && m.scanning) || (m.screen == screenChangelog && reading) ||
		(m.screen == screenDoctor && checking)
}

// markMoves says that the big mark is on the screen and may move.
func (m *Model) markMoves() bool {
	if m.blurred || !ui.SurfaceMotion() || !splash.MarkFits(m.w, m.h) {
		return false
	}
	_, big := m.layout()
	return big
}

func (m *Model) endSplash() {
	m.splash, m.now = false, time.Now()
	m.markFrom = m.now
}

func (m *Model) say(bad bool, format string, a ...any) {
	m.notice, m.bad = fmt.Sprintf(format, a...), bad
}

func (m *Model) leave(a Action) (tea.Model, tea.Cmd) {
	m.stopScan()
	a.Cfg = m.cfg
	m.action = a
	return m, tea.Quit
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h, m.now = msg.Width, msg.Height, time.Now()
		if m.splash && !splash.Fits(m.w, m.h) {
			m.endSplash()
		}
	case tickMsg:
		if msg.gen != m.tickGen {
			return m, nil
		}
		m.tickAt, m.now = time.Time{}, msg.at
		if m.splash && m.now.Sub(m.started) >= splash.Duration {
			m.endSplash()
		}
	case updateMsg:
		return m, m.startUpdate()
	case refreshMsg:
		m.now = time.Now()
	case savedMsg:
		m.now, m.savedErr = time.Now(), ""
		if msg.err != nil {
			m.savedErr = plain.Line(msg.err.Error())
		}
		m.clamp()
	case deleteMsg:
		if msg.err != nil {
			m.say(true, "not deleted: %s", plain.Line(msg.err.Error()))
			return m, nil
		}
		m.say(false, "deleted")
		return m, m.loadSaved()
	case scanMsg:
		return m, m.scanDone(msg)
	case rescanMsg:
		if msg.gen == m.scanGen && m.screen == screenJoin && !m.scanning {
			return m, m.scan()
		}
	case tea.FocusMsg:
		m.blurred, m.now = false, time.Now()
	case tea.BlurMsg:
		m.blurred = true
	case tea.ResumeMsg:
		m.now = time.Now()
	case tea.KeyPressMsg:
		// The key can bring the mark back, and the mark waits long for its next tick.
		m.now = time.Now()
		_, cmd := m.key(msg)
		return m, tea.Batch(cmd, m.ensureTick())
	case tea.PasteMsg:
		m.paste(msg.Content)
	case tea.MouseWheelMsg:
		if !m.splash && !m.help && m.editing == "" && m.deleting == nil {
			switch msg.Mouse().Button {
			case tea.MouseWheelUp:
				m.move(-1, false)
			case tea.MouseWheelDown:
				m.move(1, false)
			}
		}
	case tea.MouseClickMsg:
		m.now = time.Now()
		if ms := msg.Mouse(); ms.Button == tea.MouseLeft {
			_, cmd := m.click(ms.Y)
			return m, tea.Batch(cmd, m.ensureTick())
		}
	}
	return m, m.ensureTick()
}

func (m *Model) scanDone(msg scanMsg) tea.Cmd {
	if msg.gen != m.scanGen {
		return nil
	}
	m.scanning, m.scanned, m.scanErr = false, true, ""
	if msg.err != nil {
		m.scanErr = plain.Line(msg.err.Error())
	}
	// The choice stays on its game, or on the address row, when the list changes under it.
	onAddr, target := m.cur[screenJoin] >= len(m.games) && len(m.games) > 0, ""
	if g, ok := m.pickedGame(); ok {
		target = g.Target()
	}
	m.games = make([]Game, len(msg.games))
	for i, g := range msg.games {
		// The answers come from other machines.
		for _, f := range []*string{&g.Host, &g.White, &g.Black, &g.Mode, &g.Status, &g.Path, &g.Err, &g.Format} {
			*f = plain.Line(*f)
		}
		m.games[i] = g
	}
	at := slices.IndexFunc(m.games, func(g Game) bool { return target != "" && g.Target() == target })
	switch {
	case at >= 0:
		m.cur[screenJoin] = at
	case onAddr || m.editing == addrField:
		m.cur[screenJoin] = len(m.games)
	}
	m.clamp()
	gen := m.scanGen
	return tea.Tick(rescanEvery, func(time.Time) tea.Msg { return rescanMsg{gen} })
}

// paste types into the open field. Elsewhere it only closes what any key closes, so a pasted
// "q" never quits.
func (m *Model) paste(s string) {
	switch {
	case m.splash:
		m.endSplash()
	case m.editing != "":
		m.input.insert(strings.TrimSpace(s))
	case m.help:
		m.help = false
	}
}

// chordMods are the modifiers that make a key a chord and not a letter.
const chordMods = tea.ModCtrl | tea.ModAlt | tea.ModMeta | tea.ModHyper | tea.ModSuper

// keyName is the key as the screens match it. Enter is enter with any modifier, because only
// some terminals report the difference. A chord never reads as its letter.
func keyName(k tea.KeyPressMsg) string {
	if k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter {
		return "enter"
	}
	if k.Mod&chordMods != 0 {
		return k.Keystroke()
	}
	return k.String()
}

func (m *Model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	name := keyName(k)
	switch name {
	case "ctrl+c":
		return m.leave(Action{Kind: Quit})
	case "ctrl+z":
		return m, tea.Suspend
	}
	switch {
	case m.splash:
		m.endSplash() // any key skips it, and does nothing else
		return m, nil
	case m.editing != "":
		return m.typeKey(k)
	case m.help:
		m.help = false
		return m, nil
	case m.deleting != nil:
		return m, m.deleteKey(name)
	}
	switch name {
	case "?":
		m.help = true
		return m, nil
	case "u":
		if m.sess.updates().offered() {
			return m.leave(Action{Kind: Update})
		}
		return m, nil
	case "up", "k", "shift+tab":
		m.move(-1, true)
		return m, nil
	case "down", "j", "tab":
		m.move(1, true)
		return m, nil
	case "pgup":
		m.move(-10, false)
		return m, nil
	case "pgdown":
		m.move(10, false)
		return m, nil
	case "home", "g":
		m.move(-1<<20, false)
		return m, nil
	case "end", "G":
		m.move(1<<20, false)
		return m, nil
	case "enter":
		return m.activate()
	case "q", "esc":
		return m.back()
	}
	switch m.screen {
	case screenHost, screenSolo, screenSettings:
		return m.settingKey(name)
	case screenJoin:
		return m.joinKey(name)
	case screenContinue, screenGames:
		if name == "h" {
			return m.highlights()
		}
		if name == "x" || name == "delete" {
			list := m.savedFor(m.screen)
			if at := m.cur[m.screen]; at < len(list) && m.o.DeleteSaved != nil {
				m.deleting, m.notice = &list[at], ""
			}
			return m, nil
		}
	case screenChangelog:
		if name == "r" {
			m.scroll[screenChangelog] = -1
			return m, m.readChangelog()
		}
	case screenDoctor:
		if name == "r" {
			return m, m.runDoctor()
		}
	case screenUninstall:
		if m.sure {
			switch name {
			case "y":
				m.yes = true
				return m.activate()
			case "n":
				return m.back()
			case "left", "right", "h", "l":
				m.yes = !m.yes
				return m, nil
			}
		}
	}
	if name == "space" {
		return m.activate()
	}
	return m, nil
}

func (m *Model) back() (tea.Model, tea.Cmd) {
	switch m.screen {
	case screenMenu:
		return m.leave(Action{Kind: Quit})
	case screenJoin:
		m.stopScan()
	case screenUninstall:
		m.screen = screenMenu
		m.say(false, "nothing uninstalled")
		return m, nil
	}
	m.screen, m.notice = screenMenu, ""
	return m, nil
}

// scrolls says that a screen is a text to scroll, with nothing to pick.
func scrolls(s screen) bool {
	return s == screenKeys || s == screenChangelog || s == screenDoctor
}

// count is how many rows of the screen can be picked.
func (m *Model) count() int {
	switch m.screen {
	case screenMenu:
		return len(m.items())
	case screenHost, screenSolo:
		return 1 + len(m.settings())
	case screenSettings:
		return len(m.settings())
	case screenJoin:
		return len(m.games) + 1 // the address row is the last
	case screenContinue, screenGames:
		return len(m.savedFor(m.screen))
	case screenLinks:
		return len(links)
	case screenUninstall:
		if m.sure {
			return 2
		}
		return len(uninstallChoices)
	}
	return 0
}

// position is the row picked, and setPosition picks another.
func (m *Model) position() int {
	switch {
	case m.screen == screenMenu:
		return max(slices.Index(m.items(), m.picked), 0)
	case m.screen == screenUninstall && m.sure:
		if m.yes {
			return 1
		}
		return 0
	}
	return m.cur[m.screen]
}

func (m *Model) setPosition(i int) {
	switch {
	case m.screen == screenMenu:
		m.picked = m.items()[i]
	case m.screen == screenUninstall && m.sure:
		m.yes = i == 1
	default:
		m.cur[m.screen] = i
	}
}

// move moves the choice by d rows, round the ends with wrap, or scrolls a screen of text. The
// frame stops a scroll at the end of the text.
func (m *Model) move(d int, wrap bool) {
	if scrolls(m.screen) {
		m.scroll[m.screen] = max(m.scroll[m.screen]+d, 0)
		return
	}
	n := m.count()
	if n == 0 {
		return
	}
	at := m.position() + d
	if wrap {
		at = (at + n) % n
	}
	m.setPosition(min(max(at, 0), n-1))
}

func (m *Model) clamp() {
	for _, s := range []screen{screenJoin, screenContinue, screenGames} {
		n := len(m.games) + 1
		if s != screenJoin {
			n = len(m.savedFor(s))
		}
		m.cur[s] = max(min(m.cur[s], n-1), 0)
	}
}

// click picks the row under the mouse. It also chooses it, except on a setting, where the
// first click picks and the next one changes.
func (m *Model) click(y int) (tea.Model, tea.Cmd) {
	switch {
	case m.splash:
		m.endSplash()
		return m, nil
	case m.help:
		m.help = false
		return m, nil
	case m.editing != "" || m.deleting != nil || tooSmall(m.w, m.h):
		return m, nil
	}
	rows, _ := m.layout()
	if y < 0 || y >= len(rows) || rows[y].hit < 0 {
		return m, nil
	}
	was := m.position()
	m.setPosition(rows[y].hit)
	if _, setting := m.pickedSetting(); setting && was != rows[y].hit {
		return m, nil
	}
	return m.activate()
}

func (m *Model) open(s screen) {
	m.screen, m.notice = s, ""
	if s != screenSettings {
		m.cur[s] = 0
	}
	m.scroll[s] = 0
}

// activate is enter on the row picked.
func (m *Model) activate() (tea.Model, tea.Cmd) {
	switch m.screen {
	case screenMenu:
		return m.chooseItem(m.items()[m.position()])
	case screenHost, screenSolo, screenSettings:
		if s, ok := m.pickedSetting(); ok {
			return m.settingEnter(s)
		}
		if m.screen == screenSolo {
			return m.leave(Action{Kind: Solo})
		}
		return m.leave(Action{Kind: Host, Bot: m.sess.bot && !m.tournament()})
	case screenJoin:
		g, ok := m.pickedGame()
		if !ok {
			m.editing, m.input = addrField, newInput("", 255)
			m.notice = ""
			return m, nil
		}
		// A tournament seats a player who comes back, and shows the rest around.
		return m.join(g, !g.SeatFree && !tournament(g.Format))
	case screenContinue, screenGames:
		list, at := m.savedFor(m.screen), m.cur[m.screen]
		if at >= len(list) {
			return m, nil
		}
		kind := Resume
		if m.screen == screenGames {
			kind = Review
		}
		return m.leave(Action{Kind: kind, SavedID: list[at].ID})
	case screenLinks:
		// The address shows either way: xdg-open can start and still find no browser.
		l := links[m.cur[screenLinks]]
		if err := openURL(l.url); err != nil {
			m.say(true, "no browser opened: %s", l.url)
		} else {
			m.say(false, "opened %s", l.url)
		}
	case screenUninstall:
		return m.uninstallEnter()
	}
	return m, nil
}

func (m *Model) chooseItem(it item) (tea.Model, tea.Cmd) {
	switch it {
	case itemHost:
		m.open(screenHost)
	case itemJoin:
		m.open(screenJoin)
		return m, m.scan()
	case itemContinue:
		m.open(screenContinue)
	case itemSolo:
		m.open(screenSolo)
	case itemSettings:
		m.open(screenSettings)
	case itemKeys:
		m.open(screenKeys)
	case itemGames:
		m.open(screenGames)
	case itemChangelog:
		m.open(screenChangelog)
		m.scroll[screenChangelog] = -1
		if c, _, err := m.sess.changelog(); c == nil || err != nil {
			return m, m.readChangelog()
		}
	case itemDoctor:
		m.open(screenDoctor)
		return m, m.runDoctor()
	case itemLinks:
		m.open(screenLinks)
	case itemUpdate:
		return m.leave(Action{Kind: Update})
	case itemRestart:
		return m.leave(Action{Kind: Restart})
	case itemUninstall:
		m.open(screenUninstall)
		m.sure, m.yes = false, false
	case itemQuit:
		return m.leave(Action{Kind: Quit})
	}
	return m, nil
}

// uninstallEnter goes on from the way that was picked to "are you sure?", and from a yes there
// to the action. The caller removes the tool, because this process is a part of it.
func (m *Model) uninstallEnter() (tea.Model, tea.Cmd) {
	switch {
	case !m.sure && m.cur[screenUninstall] != uninstallCancel:
		m.sure, m.yes = true, false
		return m, nil
	case m.sure && m.yes:
		return m.leave(Action{Kind: Uninstall, Purge: m.cur[screenUninstall] == uninstallPurge})
	}
	return m.back()
}

func (m *Model) items() []item {
	out := []item{itemHost, itemJoin}
	if len(m.savedFor(screenContinue)) > 0 {
		out = append(out, itemContinue)
	}
	out = append(out, itemSolo, itemSettings, itemKeys, itemGames, itemChangelog, itemDoctor, itemLinks)
	switch u := m.sess.updates(); {
	case u.after != "":
		out = append(out, itemRestart)
	case u.offered():
		out = append(out, itemUpdate)
	}
	if m.sess.Installed {
		out = append(out, itemUninstall)
	}
	return append(out, itemQuit)
}

func (m *Model) pickedGame() (Game, bool) {
	if at := m.cur[screenJoin]; at < len(m.games) {
		return m.games[at], true
	}
	return Game{}, false
}

func (m *Model) join(g Game, watch bool) (tea.Model, tea.Cmd) {
	if g.Err != "" {
		m.say(true, "%s: %s", g.Host, g.Err)
		return m, nil
	}
	return m.leave(Action{Kind: Join, Addr: g.Target(), Spectate: watch})
}

func (m *Model) joinKey(name string) (tea.Model, tea.Cmd) {
	switch name {
	case "r":
		m.notice = ""
		return m, m.scan()
	case "a":
		m.cur[screenJoin] = len(m.games)
		return m.activate()
	case "s":
		if g, ok := m.pickedGame(); ok {
			return m.join(g, true)
		}
	case "space":
		return m.activate()
	}
	return m, nil
}

// highlights plays the best moves of the picked game.
func (m *Model) highlights() (tea.Model, tea.Cmd) {
	list, at := m.savedFor(m.screen), m.cur[m.screen]
	switch {
	case at >= len(list):
	case tournament(list[at].Format):
		m.say(true, "a tournament has no highlights, only a game has")
	case list[at].Ply == 0:
		m.say(true, "this game has no moves yet")
	default:
		return m.leave(Action{Kind: Highlights, SavedID: list[at].ID})
	}
	return m, nil
}

func (m *Model) deleteKey(name string) tea.Cmd {
	g, del := m.deleting, m.o.DeleteSaved
	m.deleting = nil
	if name != "y" {
		m.say(false, "kept")
		return nil
	}
	return func() tea.Msg { return deleteMsg{del(g.ID)} }
}

// typeKey is a key while a field is open. The field takes each of them: q and h are text.
func (m *Model) typeKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName(k) {
	case "esc":
		m.editing, m.notice = "", ""
		return m, nil
	case "enter":
		if m.editing != addrField {
			if m.saveTyped(m.editing, m.input.value()) {
				m.editing = ""
			}
			return m, nil
		}
		addr := m.input.value()
		// The whole command, as a friend sends it, is as good as the address.
		if _, rest, ok := strings.Cut(addr, app.Identity.Name+" join "); ok {
			addr = strings.TrimSpace(rest)
		}
		switch {
		case addr == "":
			m.editing = ""
		case strings.ContainsAny(addr, " \t/"):
			m.say(true, "%q is not an address", addr)
		default:
			return m.leave(Action{Kind: Join, Addr: addr})
		}
		return m, nil
	}
	m.input.key(k)
	return m, nil
}

// joinCommand is what a friend types to join a game on this machine, and false while only this
// machine can.
func (m *Model) joinCommand() (string, bool) {
	self, loaded, err := m.sess.tailnet()
	if !loaded || err != nil || !self.Up() {
		return "", false
	}
	cmd := app.Identity.Name + " join " + self.ShortHost()
	if p := m.cfg.Port(); p != tailnet.DefaultPort {
		cmd += fmt.Sprintf(":%d", p)
	}
	return cmd, true
}

// copyText puts text on the clipboard through the terminal and through a clipboard tool.
func copyText(s string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(s), func() tea.Msg {
		clipboardTool(s)
		return nil
	})
}
