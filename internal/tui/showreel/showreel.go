// Package showreel is the full screen that plays the best moves of a saved game on the board,
// one after the other. It ends by itself, so a tape can record it.
//
// The timeline (timeline.go) and the pictures (view.go) are functions of the elapsed time. Only
// the Model in this file has a clock.
package showreel

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/board"
	"tailchess/internal/config"
	"tailchess/internal/highlights"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
)

// Options are one run of the reel.
type Options struct {
	// Ctx ends the search of Load. Nil means context.Background().
	Ctx context.Context
	// Cfg gives board_theme and pieces. Nil loads it.
	Cfg *config.Config
	// Snap is the game, and Moments are its best moves in any sequence. Without Moments, the
	// reel calls Load for both, off the update loop.
	Snap    *match.Snapshot
	Moments []highlights.Moment
	Load    func(context.Context) (*match.Snapshot, []highlights.Moment, error)

	Speed Speed
	// Loop plays the reel again until a key ends it.
	Loop bool
	// Hints shows the keys in the last row. A recording leaves it empty.
	Hints bool
	// Animations lets the pieces move. Without it, each position is one still picture.
	Animations bool
	// FPS is how many frames a second the pieces move with. With 0, the size of the screen
	// decides.
	FPS int
}

// Outcome is why the reel closed.
type Outcome struct {
	// Err is what Load gave, or why the game cannot be shown.
	Err error
	// Quit says that the user pressed ctrl+c: the tool should end, not go back to a menu.
	Quit bool
}

// Model is the screen. A test can drive Update with messages and read Frame, with no program
// and no terminal.
type Model struct {
	o      Options
	ctx    context.Context
	cancel context.CancelFunc
	w, h   int

	clock  func() time.Time
	now    time.Time
	opened time.Time
	gen    int // the tick that counts: an older one is dropped

	pic    *picture      // nil while Load runs
	pos    time.Duration // where the reel was at since
	since  time.Time
	paused bool
	done   bool
	out    Outcome
}

type (
	tickMsg   struct{ gen int }
	loadedMsg struct {
		snap    *match.Snapshot
		moments []highlights.Moment
		err     error
	}
)

// New is the screen, before its program runs.
func New(o Options) *Model { return newModel(o, time.Now) }

func newModel(o Options, clock func() time.Time) *Model {
	if o.Cfg == nil {
		o.Cfg = config.Load("", nil)
	}
	if o.Ctx == nil {
		o.Ctx = context.Background()
	}
	m := &Model{o: o, w: 80, h: 24, clock: clock, now: clock()}
	m.ctx, m.cancel = context.WithCancel(o.Ctx)
	m.opened = m.now
	if len(o.Moments) > 0 || o.Load == nil {
		m.show(o.Snap, o.Moments)
	}
	return m
}

// show starts the reel of a game.
func (m *Model) show(snap *match.Snapshot, moments []highlights.Moment) {
	g, moments, err := check(snap, moments)
	if err != nil {
		m.out.Err = err
		return
	}
	m.pic = &picture{timeline: plan(g, moments, m.o.Speed), game: g, sans: g.SANs(), moments: moments, snap: snap,
		theme: board.Theme(m.o.Cfg.BoardTheme()), style: board.Style(m.o.Cfg.Pieces()),
		blocks: board.Blocks(m.o.Cfg.Blocks()), still: !m.o.Animations}
	m.pos, m.since = 0, m.now
}

// Outcome is why the reel closed, as it is now.
func (m *Model) Outcome() Outcome { return m.out }

// Init implements tea.Model. The reel starts here.
func (m *Model) Init() tea.Cmd {
	m.now = m.clock()
	m.since, m.opened = m.now, m.now
	if m.out.Err != nil {
		return m.leave()
	}
	if m.pic != nil {
		return m.tick()
	}
	load, ctx := m.o.Load, m.ctx
	return tea.Batch(m.tick(), func() tea.Msg {
		snap, moments, err := load(ctx)
		return loadedMsg{snap, moments, err}
	})
}

// at is where the reel is.
func (m *Model) at() time.Duration {
	if m.paused {
		return m.pos
	}
	return m.pos + m.now.Sub(m.since)
}

// seek goes to a place of the reel.
func (m *Model) seek(at time.Duration) { m.pos, m.since = at, m.now }

func (m *Model) leave() tea.Cmd {
	m.done = true
	m.cancel()
	return tea.Quit
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.now = m.clock()
	if m.done {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		if msg.gen != m.gen {
			return m, nil
		}
	case loadedMsg:
		if m.out.Err = msg.err; msg.err == nil {
			m.show(msg.snap, msg.moments)
		}
		if m.out.Err != nil {
			return m, m.leave()
		}
		// The opening card was on the screen during the search, so it does not start again.
		m.seek(min(m.now.Sub(m.opened), m.pic.shots[0].dur/2))
	case tea.KeyPressMsg:
		if leave := m.key(msg.Keystroke()); leave {
			return m, m.leave()
		}
	default:
		return m, nil
	}
	if m.pic != nil && !m.paused && m.at() >= m.pic.total+Linger {
		if !m.o.Loop {
			return m, m.leave()
		}
		m.seek(0)
	}
	return m, m.tick()
}

func (m *Model) key(name string) (leave bool) {
	switch name {
	case "ctrl+c":
		m.out.Quit = true
		return true
	case "q", "esc":
		return true
	}
	if m.pic == nil {
		return false
	}
	switch name {
	case "space":
		m.seek(min(m.at(), m.pic.total-1))
		m.paused = !m.paused
	case "left", "h":
		m.jump(-1)
	case "right", "l":
		m.jump(1)
	}
	return false
}

// jump goes to another part of the reel, after its wipe. The parts are the cards and the
// moments.
func (m *Model) jump(by int) {
	n := min(max(m.pic.chapter(m.at())+by, 0), len(m.pic.chapters)-1)
	m.seek(max(m.pic.chapters[n], m.pic.wiped(m.pic.chapters[n])))
}

// searchTick is one step of the dots during the search.
const searchTick = 250 * time.Millisecond

// frame is the time from one frame to the next while pieces move. A large screen gets fewer
// frames, because the terminal needs longer for each.
func (m *Model) frame() time.Duration {
	fps := m.o.FPS
	if fps <= 0 {
		if fps = 30; m.w*m.h > 60_000 {
			fps = 15
		}
	}
	return time.Second / time.Duration(min(fps, 60))
}

// tick asks for the next change of the picture, and for nothing while the picture stays.
func (m *Model) tick() tea.Cmd {
	m.gen++
	var every time.Duration
	switch {
	case m.paused:
		return nil
	case m.pic != nil:
		every = m.pic.changes(m.at(), m.frame())
	case m.o.Animations:
		every = searchTick
	default:
		return nil
	}
	gen := m.gen
	return tea.Tick(max(every, time.Millisecond), func(time.Time) tea.Msg { return tickMsg{gen} })
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(m.Frame())
	v.AltScreen = true
	return v
}

// Frame is the screen as text: exactly h rows of exactly w cells.
func (m *Model) Frame() string {
	w, h := max(m.w, 1), max(m.h, 1)
	if w < MinWidth || h < MinHeight {
		return strings.Join(tooSmall(w, h), "\n")
	}
	var rows []string
	if m.pic == nil {
		dots := "…"
		if m.o.Animations {
			n := int(m.now.Sub(m.opened)/searchTick) % 4
			dots = strings.Repeat(".", n) + strings.Repeat(" ", 3-n)
		}
		rows = card(tight(append(mark(w, h), "", ui.StyleBadge.Render(" HIGHLIGHTS "), "", ui.StyleDim.Render("finding the best moves"+dots)), h), w, h)
	} else {
		rows = m.pic.rows(m.at(), w, h)
	}
	switch {
	case m.paused:
		rows[h-1] = fit("  "+ui.StyleYellow.Render("paused")+ui.StyleDim.Render(" · "+hints("space goes on", w-11)), w)
	case m.o.Hints:
		rows[h-1] = fit("  "+ui.StyleDim.Render(hints("space pause", w-2)), w)
	}
	return strings.Join(rows, "\n")
}

// hints are the keys, as many as fit. The last one always stays.
func hints(first string, w int) string {
	keys := []string{first, "← → other move", "q leave"}
	for len(keys) > 1 && len([]rune(strings.Join(keys, " · "))) > w {
		keys = slices.Delete(keys, len(keys)-2, len(keys)-1)
	}
	return strings.Join(keys, " · ")
}
