package session

import (
	"context"
	"reflect"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/tui/game"
	"tailchess/internal/tui/menu"
	"tailchess/internal/tui/showreel"
)

// slowOpen is how long a game may take to open before the launcher says that it waits.
const slowOpen = 150 * time.Millisecond

// desk is the one program of the launcher. It owns the launcher and, while a game or a reel is
// open, the screen of that. The terminal thus stays in the alternate screen between the two.
//
// The screen in front is the child. The desk wraps each command of a child with the generation
// of that child (guard), and drops the messages of an older one. A tea.Quit of a child ends the
// child and not the program.
type desk struct {
	l *launch

	menu  *menu.Model
	game  *game.Model // nil while the launcher or a reel is in front
	reel  *showreel.Model
	child int // the generation of the child in front
	size  tea.WindowSizeMsg
	blur  bool

	opening *opening // the game that is on its way to the screen
	table   *Table   // the game on the screen
	closing bool     // table is on its way out: its last picture stays until it is saved

	// act is what the launcher asked for that needs the plain terminal, or Quit.
	act         menu.Action
	interrupted bool
}

type (
	// childMsg is a message for the child of one generation.
	childMsg struct {
		child int
		msg   tea.Msg
	}
	openedMsg struct {
		from *opening
		err  error
	}
	slowMsg   struct{ from *opening }
	closedMsg struct{ out game.Outcome }
)

func newDesk(l *launch) *desk {
	d := &desk{l: l}
	d.newMenu()
	return d
}

func (d *desk) newMenu() {
	d.child++
	d.game, d.reel, d.table, d.closing = nil, nil, nil, false
	d.menu = menu.New(menu.Options{Cfg: d.l.cfg, Session: d.l.sess, Scan: Scan, Saved: SavedGames,
		DeleteSaved: Delete, Notice: d.l.notice, NoticeBad: d.l.bad})
	d.l.notice, d.l.bad = "", false
}

// front is the child that has the screen.
func (d *desk) front() tea.Model {
	switch {
	case d.game != nil:
		return d.game
	case d.reel != nil:
		return d.reel
	}
	return d.menu
}

// Init implements tea.Model.
func (d *desk) Init() tea.Cmd { return guard(d.child, d.menu.Init()) }

// View implements tea.Model.
func (d *desk) View() tea.View { return d.front().View() }

// start gives a new child the size and the focus of the terminal, which reports only changes.
func (d *desk) start() tea.Cmd {
	var cmds []tea.Cmd
	if d.size.Width > 0 {
		cmds = append(cmds, d.pass(d.size))
	}
	if d.blur {
		cmds = append(cmds, d.pass(tea.BlurMsg{}))
	}
	return tea.Batch(append(cmds, guard(d.child, d.front().Init()))...)
}

// pass gives a message to the child in front. Both children change in place.
func (d *desk) pass(msg tea.Msg) tea.Cmd {
	_, cmd := d.front().Update(msg)
	return guard(d.child, cmd)
}

// Update implements tea.Model.
func (d *desk) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case childMsg:
		if msg.child != d.child {
			return d, nil
		}
		if _, quit := msg.msg.(tea.QuitMsg); quit {
			if d.opening != nil {
				return d, nil // two fast presses of enter quit the launcher two times
			}
			return d, d.childQuit()
		}
		return d, d.pass(msg.msg)
	case openedMsg:
		return d, d.opened(msg)
	case slowMsg:
		if msg.from == d.opening {
			d.menu.Status(msg.from.text + " · esc cancels")
		}
		return d, nil
	case closedMsg:
		d.l.notice, d.l.bad = msg.out.Notice, msg.out.Bad
		return d, d.showMenu()
	case tea.WindowSizeMsg:
		d.size = msg
	case tea.FocusMsg:
		d.blur = false
	case tea.BlurMsg:
		d.blur = true
	case tea.KeyPressMsg:
		if d.opening != nil || d.closing {
			return d, d.waitKey(msg)
		}
	case tea.PasteMsg, tea.MouseMsg:
		if d.opening != nil || d.closing {
			return d, nil
		}
	}
	return d, d.pass(msg)
}

// waitKey is a key while a game opens or closes. The user can only stop the wait.
func (d *desk) waitKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.Keystroke() {
	case "ctrl+c":
		d.interrupted = true
		return tea.Quit
	case "esc":
		if d.opening != nil {
			// The drop can wait for a server to stop.
			o := d.opening
			d.opening = nil
			return tea.Batch(func() tea.Msg { o.drop(); return nil }, d.showMenu())
		}
	}
	return nil
}

func (d *desk) showMenu() tea.Cmd {
	d.newMenu()
	return d.start()
}

// childQuit is the end of the child in front.
func (d *desk) childQuit() tea.Cmd {
	if d.reel != nil {
		out := d.reel.Outcome()
		if out.Quit {
			d.interrupted = true
			return tea.Quit
		}
		if out.Err != nil {
			d.l.say(out.Err)
		}
		return d.showMenu()
	}
	if d.game == nil {
		return d.do(d.menu.Action())
	}
	out, t := d.game.Outcome(), d.table
	if out.Quit {
		d.interrupted = true
		return tea.Quit // Launch closes the table
	}
	// From here on, the messages of the game have an old generation. The close also ends the
	// command that waits for the next update of the game.
	d.child++
	d.closing = true
	return func() tea.Msg { return closedMsg{t.finish(out)} }
}

// do is what the user picked in the launcher.
func (d *desk) do(act menu.Action) tea.Cmd {
	if act.Cfg != nil {
		d.l.cfg = act.Cfg
	}
	cfg := d.l.cfg
	switch act.Kind {
	case menu.Host:
		return d.open("opening the game", func(ctx context.Context) (*Table, error) {
			return Host(ctx, HostOptions{Cfg: cfg, Bot: act.Bot})
		})
	case menu.Solo:
		return d.open("opening the game", func(ctx context.Context) (*Table, error) { return Solo(ctx, cfg, "") })
	case menu.Join:
		return d.open("joining "+act.Addr, func(ctx context.Context) (*Table, error) {
			return Join(ctx, cfg, act.Addr, act.Spectate)
		})
	case menu.Resume:
		return d.open("opening "+act.SavedID, func(ctx context.Context) (*Table, error) { return Resume(ctx, cfg, act.SavedID) })
	case menu.Review:
		return d.open("opening "+act.SavedID, func(context.Context) (*Table, error) { return Review(act.SavedID) })
	case menu.Highlights:
		// The reel reads the game and looks for the moves itself, off the update loop.
		d.reel = showreel.New(savedReel(d.l.ctx.Ctx, cfg, act.SavedID))
		d.child++
		return d.start()
	}
	d.act = act
	return tea.Quit
}

// open opens a game off the update loop. The launcher stays on the screen until it is there.
func (d *desk) open(text string, how func(context.Context) (*Table, error)) tea.Cmd {
	ctx, cancel := context.WithCancel(d.l.ctx.Ctx)
	o := &opening{text: text, cancel: cancel}
	d.opening = o
	return tea.Batch(
		func() tea.Msg {
			t, err := how(ctx)
			if err == nil {
				o.put(t)
			}
			return openedMsg{o, err}
		},
		tea.Tick(slowOpen, func(time.Time) tea.Msg { return slowMsg{o} }))
}

func (d *desk) opened(msg openedMsg) tea.Cmd {
	if msg.from != d.opening {
		return nil // the user did not wait for it, and drop closes it
	}
	d.opening = nil
	defer msg.from.cancel()
	if msg.err != nil {
		d.l.say(msg.err)
		return d.showMenu()
	}
	d.table = msg.from.take()
	d.game = game.New(screenOptions(d.l.ctx, d.l.cfg, d.table))
	d.child++
	return d.start()
}

// close ends what is still open after the program. It waits until the game is saved.
func (d *desk) close() {
	d.menu.Close()
	if d.opening != nil {
		d.opening.drop()
	}
	if d.table != nil {
		_ = d.table.Close()
	}
}

// opening is a game on its way to the screen. It has the table until somebody takes it, because
// the user can leave before the table is there.
type opening struct {
	text   string
	cancel context.CancelFunc

	mu      sync.Mutex
	table   *Table
	dropped bool
}

func (o *opening) put(t *Table) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.dropped {
		_ = t.Close()
		return
	}
	o.table = t
}

func (o *opening) take() *Table {
	o.mu.Lock()
	defer o.mu.Unlock()
	t := o.table
	o.table = nil
	return t
}

func (o *opening) drop() {
	o.cancel()
	o.mu.Lock()
	o.dropped = true
	o.mu.Unlock()
	if t := o.take(); t != nil {
		_ = t.Close()
	}
}

var (
	teaPackage = reflect.TypeFor[tea.QuitMsg]().PkgPath()
	cmdList    = reflect.TypeFor[[]tea.Cmd]()
)

// guard is cmd with its message addressed to one child. The messages of Bubble Tea itself go to
// the program as they are: the clipboard, the bell, a suspend. A quit is the exception, because
// it is the child that quits.
func guard(child int, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		msg := cmd()
		switch m := msg.(type) {
		case nil:
			return nil
		case tea.QuitMsg:
			return childMsg{child, m}
		case tea.BatchMsg:
			return tea.BatchMsg(guardAll(child, m))
		}
		t := reflect.TypeOf(msg)
		if t.PkgPath() != teaPackage {
			return childMsg{child, msg}
		}
		// The list of tea.Sequence has a type without a name outside its package.
		if t.Kind() == reflect.Slice && t.ConvertibleTo(cmdList) {
			list := reflect.ValueOf(msg).Convert(cmdList).Interface().([]tea.Cmd)
			return tea.Sequence(guardAll(child, list)...)()
		}
		return msg
	}
}

func guardAll(child int, cmds []tea.Cmd) []tea.Cmd {
	out := make([]tea.Cmd, len(cmds))
	for i, c := range cmds {
		out[i] = guard(child, c)
	}
	return out
}
