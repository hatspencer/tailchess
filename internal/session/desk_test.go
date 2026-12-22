package session

import (
	"bytes"
	"context"
	"io"
	"net"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/shell"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/tui"
	"tailchess/internal/match"
	"tailchess/internal/tui/menu"
)

// step waits for a state of the desk, and then presses keys or calls do.
type step struct {
	what string
	when func(*desk) bool
	keys string // names, with a space between them
	do   func()
}

// actor plays a script on the desk, on the update loop of the real program.
type actor struct {
	*desk
	steps []step
}

type lookMsg struct{}

func look() tea.Cmd {
	return tea.Tick(5*time.Millisecond, func(time.Time) tea.Msg { return lookMsg{} })
}

func (a *actor) Init() tea.Cmd { return tea.Batch(a.desk.Init(), look()) }

func (a *actor) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(lookMsg); !ok {
		_, cmd := a.desk.Update(msg)
		return a, cmd
	}
	if len(a.steps) == 0 || !a.steps[0].when(a.desk) {
		return a, look()
	}
	s := a.steps[0]
	a.steps = a.steps[1:]
	if s.do != nil {
		s.do()
	}
	var cmds []tea.Cmd
	for _, k := range strings.Fields(s.keys) {
		cmds = append(cmds, func() tea.Msg { return shell.KeyPress(k) })
	}
	return a, tea.Sequence(append(cmds, look())...)
}

// play runs the launcher with a script. It gives the exit code, the desk, what the terminal
// got, and the number of programs.
func play(t *testing.T, ctx context.Context, c *config.Config, steps ...step) (code int, d *desk, screen string, programs int) {
	t.Helper()
	old := RunProgram
	defer func() { RunProgram = old }()
	var a *actor
	var out bytes.Buffer
	RunProgram = func(ctx context.Context, m tea.Model) error {
		programs++
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		a = &actor{desk: m.(*desk), steps: steps}
		in, w := io.Pipe()
		defer func() { _ = w.Close() }()
		_, err := tui.Session{In: in, Out: &out, TTY: true, Ctx: ctx, Width: 100, Height: 30}.Run(a)
		return err
	}
	actx := testContext("", io.Discard)
	actx.Ctx, actx.Cfg = ctx, c
	code = Launch(actx)
	if len(a.steps) > 0 {
		t.Fatalf("exit %d, and this did not come: %s\n%s", code, a.steps[0].what, picture(a.desk))
	}
	return code, a.desk, out.String(), programs
}

func picture(d *desk) string { return ansi.Strip(d.View().Content) }

func inMenu(text string) func(*desk) bool {
	return func(d *desk) bool {
		return d.game == nil && d.opening == nil && strings.Contains(strings.Join(strings.Fields(picture(d)), " "), text)
	}
}

func inGame(plies int) func(*desk) bool {
	return func(d *desk) bool {
		if d.game == nil || d.closing {
			return false
		}
		s := d.game.Outcome().Snap
		return s != nil && len(s.Moves) == plies
	}
}

func launcherConfig() *config.Config {
	return cfg("color", "white", "bot_level", "1", "splash", "off", "animations", "off", "fps", "15")
}

// toSolo goes from the menu to a game against the computer.
var toSolo = []step{
	{what: "the menu", when: inMenu("Host a game"), keys: "down down enter"},
	{what: "the computer screen", when: inMenu("level 1"), keys: "enter"},
}

func TestAGameOpensInsideTheLauncher(t *testing.T) {
	setup(t)
	code, d, screen, programs := play(t, context.Background(), launcherConfig(), slices.Concat(toSolo, []step{
		{what: "the game", when: inGame(0), keys: "e 2 e 4 enter"},
		{what: "the answer", when: inGame(2), keys: "q y"},
		{what: "the launcher with the notice and the saved game", when: inMenu("you left the game against"), keys: ""},
		{what: "the saved game in the menu", when: inMenu("Continue a game"), keys: "q"},
	})...)
	if code != app.ExitOK || programs != 1 {
		t.Errorf("exit %d after %d programs", code, programs)
	}
	if in, out := strings.Count(screen, "\x1b[?1049h"), strings.Count(screen, "\x1b[?1049l"); in != 1 || out != 1 {
		t.Errorf("the terminal entered the alternate screen %d times and left it %d times", in, out)
	}
	if d.table != nil {
		t.Error("the launcher kept the table of the game")
	}
}

func TestInterruptInAGameEndsTheTool(t *testing.T) {
	setup(t)
	code, d, _, _ := play(t, context.Background(), launcherConfig(), slices.Concat(toSolo, []step{
		{what: "the game", when: inGame(0), keys: "e 2 e 4 enter"},
		{what: "the answer", when: inGame(2), keys: "ctrl+c ctrl+c"},
	})...)
	if code != app.ExitInterrupted {
		t.Errorf("ctrl+c gives exit %d", code)
	}
	if d.table == nil || d.table.ResumeHint() == "" {
		t.Error("the game was not saved")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	code, d, _, _ = play(t, ctx, launcherConfig(), step{what: "the menu", when: inMenu("Host a game"), keys: "down down down enter"},
		step{what: "the computer screen", when: inMenu("level 1"), keys: "enter"},
		step{what: "the second game", when: inGame(0), do: cancel})
	if code != app.ExitInterrupted {
		t.Errorf("a done context gives exit %d", code)
	}
	if err := d.table.Conn.Do(match.Do(match.OpResign)); err == nil {
		t.Error("the connection of the game is still open")
	}
}

func TestAnErrorOfTheHostIsANotice(t *testing.T) {
	setup(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	t.Setenv(tool.Env("LISTEN"), l.Addr().String())
	code, _, _, programs := play(t, context.Background(), launcherConfig(),
		step{what: "the menu", when: inMenu("Host a game"), keys: "enter"},
		step{what: "the host screen", when: inMenu("Start hosting"), keys: "enter"},
		step{what: "the error", when: inMenu("is already in use"), keys: "q"})
	if code != app.ExitOK || programs != 1 {
		t.Errorf("exit %d after %d programs", code, programs)
	}
}

// A host that never answers: the launcher says that it waits, and esc and ctrl+c end the wait.
func TestTheUserCanStopTheWait(t *testing.T) {
	setup(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	addr := l.Addr().String()
	typed := "a " + strings.Join(strings.Split(addr, ""), " ") + " enter"
	for key, want := range map[string]int{"esc": app.ExitOK, "ctrl+c": app.ExitInterrupted} {
		steps := []step{
			{what: "the menu", when: inMenu("Host a game"), keys: "down enter"},
			{what: "the join screen", when: inMenu("address"), keys: typed},
			{what: "the wait", when: func(d *desk) bool {
				return d.opening != nil && strings.Contains(picture(d), "joining "+addr+" · esc cancels")
			}, keys: "x " + key}, // x does nothing here
		}
		if key == "esc" {
			steps = append(steps, step{what: "the menu again", when: inMenu("Host a game"), keys: "q"})
		}
		if code, _, _, _ := play(t, context.Background(), launcherConfig(), steps...); code != want {
			t.Errorf("%s gives exit %d, want %d", key, code, want)
		}
	}
}

func TestALateMessageOfAClosedGameIsDropped(t *testing.T) {
	setup(t)
	ctx := testContext("", io.Discard)
	d := newDesk(&launch{ctx: ctx, cfg: launcherConfig(), sess: &menu.Session{}})
	defer d.close()
	solo := func() {
		t.Helper()
		d.do(menu.Action{Kind: menu.Solo})
		table, err := Solo(context.Background(), d.l.cfg, "")
		if err != nil {
			t.Fatal(err)
		}
		d.opening.put(table)
		d.Update(openedMsg{from: d.opening})
		if d.game == nil {
			t.Fatal("the game did not open")
		}
	}
	solo()
	old := d.child
	late := func() {
		t.Helper()
		child, front := d.child, d.front()
		for _, msg := range []tea.Msg{tea.QuitMsg{}, shell.KeyPress("ctrl+c"), shell.KeyPress("enter")} {
			before := picture(d)
			if _, cmd := d.Update(childMsg{old, msg}); cmd != nil || d.child != child || d.front() != front || picture(d) != before {
				t.Errorf("the late message %T was not dropped", msg)
			}
		}
	}

	_, end := d.Update(childMsg{old, tea.QuitMsg{}})
	late() // while the game closes
	d.Update(end())
	if d.game != nil || d.closing {
		t.Fatal("the launcher did not come back")
	}
	late()
	solo()
	late()

	// A game that opens after the user stopped the wait closes at once.
	stopped := &opening{cancel: func() {}}
	stopped.drop()
	table, err := Solo(context.Background(), d.l.cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	stopped.put(table)
	front := d.front()
	if d.Update(openedMsg{from: stopped}); d.front() != front {
		t.Error("a game opened that nobody waits for")
	}
	if err := table.Conn.Do(match.Do(match.OpResign)); err == nil {
		t.Error("the game that nobody waits for is still open")
	}
}

func TestGuardAddressesTheMessagesOfAChild(t *testing.T) {
	type own int
	one := func(n own) tea.Cmd { return func() tea.Msg { return n } }
	var flat func(tea.Msg) []tea.Msg
	flat = func(msg tea.Msg) (out []tea.Msg) {
		if v := reflect.ValueOf(msg); v.IsValid() && v.Type().ConvertibleTo(cmdList) {
			for _, c := range v.Convert(cmdList).Interface().([]tea.Cmd) {
				out = append(out, flat(c())...)
			}
			return out
		}
		return []tea.Msg{msg}
	}
	got := flat(guard(3, tea.Batch(one(1), tea.Sequence(one(2), tea.Batch(one(3), tea.Quit), tea.Raw("x")), tea.Suspend))())
	want := []tea.Msg{childMsg{3, own(1)}, childMsg{3, own(2)}, childMsg{3, own(3)}, childMsg{3, tea.QuitMsg{}}, tea.RawMsg{Msg: "x"}, tea.SuspendMsg{}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
	if guard(3, nil) != nil {
		t.Error("no command became a command")
	}
}

// An update needs the plain terminal: the program closes for it, and a new one follows.
func TestAnUpdateClosesTheProgram(t *testing.T) {
	setup(t)
	oldProgram, oldUpdate, oldExec := RunProgram, runUpdate, execBinary
	defer func() { RunProgram, runUpdate, execBinary = oldProgram, oldUpdate, oldExec }()
	updates := 0
	runUpdate = func(*app.Context) int { updates++; return app.ExitFailure }
	execBinary = func(string, []string, []string) error { t.Error("the tool restarted without a new build"); return nil }
	acts := []menu.Action{{Kind: menu.Update, Cfg: cfg("bot_level", "2")}, {Kind: menu.Quit}}
	var pictures []string
	RunProgram = func(_ context.Context, m tea.Model) error {
		d := m.(*desk)
		pictures = append(pictures, picture(d))
		if d.do(acts[0]) == nil {
			t.Error("the program does not close")
		}
		acts = acts[1:]
		return nil
	}
	if code := Launch(testContext("\n", io.Discard)); code != app.ExitOK || updates != 1 {
		t.Errorf("exit %d after %d updates", code, updates)
	}
	if len(pictures) != 2 || !strings.Contains(pictures[1], "the update failed") {
		t.Errorf("the launcher after the update:\n%s", strings.Join(pictures, "\n"))
	}
}
