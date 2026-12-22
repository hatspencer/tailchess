package menu

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/config"
	"tailchess/internal/doctor"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/shell"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/tui"
	"tailchess/internal/kit/ui"
	"tailchess/internal/splash"
	"tailchess/internal/tailnet"
)

// isolate keeps a test away from the real home and settings, and gives its config file.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USER", "tester")
	t.Setenv(tool.Env("CONFIG_DIR"), dir)
	t.Setenv(tool.Env("CONFIG_FILE"), "")
	for _, k := range config.Keys {
		t.Setenv(k.Env(), "")
	}
	return filepath.Join(dir, "config")
}

// rig is a launcher driven by hand: its commands run at once, except the timers.
type rig struct {
	t       *testing.T
	m       *Model
	quit    bool
	copied  []string
	opened  []string
	deleted []string
	scans   int
}

func newRig(t *testing.T, o Options) *rig {
	t.Helper()
	isolate(t)
	r := &rig{t: t}
	keepStatus, keepClip, keepOpen := tailnetStatus, clipboardTool, openURL
	t.Cleanup(func() { tailnetStatus, clipboardTool, openURL = keepStatus, keepClip, keepOpen })
	tailnetStatus = func(context.Context) (tailnet.Self, []tailnet.Peer, error) { return demoSession().self, nil, nil }
	clipboardTool = func(s string) { r.copied = append(r.copied, s) }
	openURL = func(s string) error { r.opened = append(r.opened, s); return nil }

	if o.Session == nil {
		o.Session = demoSession()
	}
	if o.Saved == nil {
		o.Saved = func() ([]Saved, error) {
			var left []Saved
			for _, g := range demoSession().saved {
				if !slices.Contains(r.deleted, g.ID) {
					left = append(left, g)
				}
			}
			return left, nil
		}
	}
	if o.DeleteSaved == nil {
		o.DeleteSaved = func(id string) error { r.deleted = append(r.deleted, id); return nil }
	}
	if o.Scan == nil {
		o.Scan = func(context.Context, int) ([]Game, error) { r.scans++; return demoGames(), nil }
	}
	if o.Doctor == nil {
		o.Doctor = func(context.Context, *config.Config) doctor.Report { return doctor.Report{} }
	}
	if o.Changelog == nil {
		o.Changelog = func(context.Context) (Changelog, error) { return Changelog{}, errors.New("no network here") }
	}
	r.m = New(o)
	r.run(r.m.Init())
	r.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	return r
}

func (r *rig) run(cmd tea.Cmd) {
	r.t.Helper()
	if cmd == nil {
		return
	}
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	select {
	case msg := <-got:
		switch msg := msg.(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				r.run(c)
			}
		case tea.QuitMsg:
			r.quit = true
		default:
			r.send(msg)
		}
	case <-time.After(60 * time.Millisecond): // a timer
	}
}

func (r *rig) send(msg tea.Msg) {
	r.t.Helper()
	_, cmd := r.m.Update(msg)
	r.run(cmd)
}

func (r *rig) keys(names ...string) *rig {
	r.t.Helper()
	for _, n := range names {
		r.send(shell.KeyPress(n))
	}
	return r
}

func (r *rig) typed(s string) *rig {
	r.t.Helper()
	for _, c := range s {
		r.send(tea.KeyPressMsg{Code: c, Text: string(c)})
	}
	return r
}

// choose picks a menu item and enters it.
func (r *rig) choose(it item) *rig {
	r.t.Helper()
	r.m.picked = it
	return r.keys("enter")
}

// row picks the setting key on the open screen.
func (r *rig) row(key string) *rig {
	r.t.Helper()
	for range r.m.count() {
		if s, ok := r.m.pickedSetting(); ok && s.key == key {
			return r
		}
		r.keys("down")
	}
	r.t.Fatalf("no row %q", key)
	return r
}

func (r *rig) shows(want ...string) {
	r.t.Helper()
	f := ansi.Strip(r.m.Frame())
	for _, w := range want {
		if !strings.Contains(f, w) {
			r.t.Errorf("the frame has no %q:\n%s", w, f)
		}
	}
}

func (r *rig) hides(not ...string) {
	r.t.Helper()
	f := ansi.Strip(r.m.Frame())
	for _, w := range not {
		if strings.Contains(f, w) {
			r.t.Errorf("the frame has %q:\n%s", w, f)
		}
	}
}

// left checks that the launcher closed with this action.
func (r *rig) left(want Action) {
	r.t.Helper()
	got := r.m.Action()
	if got.Cfg == nil {
		r.t.Error("the action has no config")
	}
	got.Cfg = nil
	if !r.quit || got != want {
		r.t.Errorf("quit %v with %+v, want %+v", r.quit, got, want)
	}
}

func fileHas(t *testing.T, r *rig, want ...string) {
	t.Helper()
	b, _ := os.ReadFile(r.m.cfg.FilePath())
	for _, w := range want {
		if !strings.Contains(strings.ReplaceAll(string(b), " ", ""), w) {
			t.Errorf("the config file has no %q:\n%s", w, b)
		}
	}
}

func checkSize(t *testing.T, name, f string, w, h int) {
	t.Helper()
	lines := strings.Split(f, "\n")
	if len(lines) != h {
		t.Errorf("%s at %dx%d: %d rows", name, w, h, len(lines))
	}
	for i, l := range lines {
		if n := ansi.StringWidth(l); n != w {
			t.Errorf("%s at %dx%d: row %d is %d cells: %q", name, w, h, i, n, ansi.Strip(l))
		}
	}
}

func TestFramesFitEachSize(t *testing.T) {
	isolate(t)
	sweep := func(t *testing.T) {
		for _, format := range []string{"single", "swiss"} {
			t.Setenv(tool.Env("FORMAT"), format)
			for _, v := range Views {
				for _, w := range []int{1, 12, 39, 40, 41, 57, 80, 100, 121, 200} {
					for _, h := range []int{1, 2, 9, 10, 11, 15, 16, 18, 24, 30, 61} {
						checkSize(t, v, Frame(Options{}, w, h, v), w, h)
					}
				}
			}
		}
	}
	t.Run("plain", sweep)
	t.Run("colour", func(t *testing.T) { colour(t); sweep(t) })
	if f := Frame(Options{}, 39, 10, "menu"); !strings.Contains(f, "terminal too small") {
		t.Errorf("no notice on a small terminal:\n%s", f)
	}
}

func TestStatesFitEachSize(t *testing.T) {
	long := strings.Repeat("a long word ", 30)
	states := map[string]func(*rig){
		"notice": func(r *rig) { r.m.say(true, "%s", long) },
		"ended":  func(r *rig) { r.m.o.Notice, r.m.o.NoticeBad = long, true },
		"address": func(r *rig) {
			r.choose(itemJoin).keys("a").typed(long)
		},
		"scan error":   func(r *rig) { r.choose(itemJoin); r.m.scanErr = long },
		"delete":       func(r *rig) { r.choose(itemGames).keys("x") },
		"are you sure": func(r *rig) { r.choose(itemUninstall).keys("down", "down", "enter") },
		"no changelog": func(r *rig) { r.m.sess.log = nil; r.choose(itemChangelog) },
		"help":         func(r *rig) { r.keys("?") },
		"name":         func(r *rig) { r.choose(itemSettings).keys("enter").typed("Zoë 日本語") },
	}
	for name, set := range states {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, Options{})
			set(r)
			for _, w := range []int{40, 63, 80, 130} {
				for _, h := range []int{10, 13, 16, 24, 40} {
					r.m.w, r.m.h = w, h
					checkSize(t, name, r.m.Frame(), w, h)
					checkSize(t, name, r.m.View().Content, w, h)
				}
			}
		})
	}
}

func TestPlainFramesHaveNoEscapes(t *testing.T) {
	isolate(t)
	for _, v := range Views {
		if f := Frame(Options{}, 100, 30, v); strings.Contains(f, "\x1b") {
			t.Errorf("%s has escapes with colour off", v)
		}
	}
	colour(t)
	for _, v := range Views {
		if f := Frame(Options{}, 100, 30, v); !strings.Contains(f, "\x1b[") {
			t.Errorf("%s has no colour", v)
		}
	}
}

func TestMenuFrame(t *testing.T) {
	isolate(t)
	var got []string
	for _, l := range strings.Split(Frame(Options{}, 100, 30, "menu"), "\n") {
		got = append(got, strings.TrimRight(l, " "))
	}
	want := `  tailchess abc1234 · 2026-12-20  up to date
  ● box  100.64.0.7 · tail1234.ts.net

  ▶ Host a game
      rapid 10+5; friends join with tchess join box
    Join a game
    Continue a game (3)
    Play the computer
    Settings
    Keys
    Saved games
    Changelog
    Doctor
    Help & links
    Uninstall
    Quit





  ↑↓ move · enter choose · ? help · q quit`
	if s := strings.Join(got[8:], "\n"); s != want {
		t.Errorf("the menu is:\n%s", s)
	}
}

func TestMenuItems(t *testing.T) {
	for _, c := range []struct {
		it   item
		keys []string
		want Action
	}{
		{itemHost, []string{"enter"}, Action{Kind: Host}},
		{itemSolo, []string{"enter"}, Action{Kind: Solo}},
		{itemJoin, []string{"enter"}, Action{Kind: Join, Addr: "100.64.0.9:6464"}},
		{itemContinue, []string{"enter"}, Action{Kind: Resume, SavedID: "a"}},
		{itemContinue, []string{"down", "enter"}, Action{Kind: Resume, SavedID: "t"}},
		{itemGames, []string{"enter"}, Action{Kind: Review, SavedID: "c"}},
		{itemQuit, nil, Action{Kind: Quit}},
	} {
		r := newRig(t, Options{})
		r.choose(c.it)
		if c.keys != nil && r.quit {
			t.Fatalf("item %d closed the launcher at once", c.it)
		}
		r.keys(c.keys...)
		r.left(c.want)
	}
}

func TestMenuMoves(t *testing.T) {
	r := newRig(t, Options{})
	if r.keys("up"); r.m.picked != itemQuit {
		t.Errorf("up from the first item gives %d", r.m.picked)
	}
	r.keys("down", "j")
	if r.m.picked != itemJoin {
		t.Errorf("two down give %d", r.m.picked)
	}
	for _, it := range []item{itemSettings, itemKeys, itemChangelog, itemDoctor, itemLinks} {
		r.choose(it)
		if r.m.screen == screenMenu {
			t.Errorf("item %d opens no screen", it)
		}
		r.keys("esc")
		if r.m.screen != screenMenu || r.m.picked != it || r.quit {
			t.Errorf("esc from item %d is not back on it", it)
		}
	}
	r.keys("q")
	r.left(Action{Kind: Quit})
}

func TestMenuItemsThatComeAndGo(t *testing.T) {
	r := newRig(t, Options{Session: &Session{}, Saved: func() ([]Saved, error) { return nil, nil }})
	r.hides("Continue a game", "Update tailchess", "Uninstall", "Restart")
	r.choose(itemGames)
	r.shows("no finished games yet")

	s := demoSession()
	s.update.status.State = selfcheck.Behind
	r = newRig(t, Options{Session: s})
	r.shows("a newer one is out", "Update tailchess")
	r.keys("u")
	r.left(Action{Kind: Update})

	s = demoSession()
	s.update.after = "def5678"
	r = newRig(t, Options{Session: s})
	r.hides("Update tailchess")
	r.choose(itemRestart)
	r.left(Action{Kind: Restart})
}

// The choice stays on its item when a slow answer adds one above it.
func TestMenuChoiceStaysOnItsItem(t *testing.T) {
	s := demoSession()
	s.saved = nil
	r := newRig(t, Options{Session: s, Saved: func() ([]Saved, error) { return nil, nil }})
	r.keys("down", "down", "down")
	was := r.m.picked
	s.with(func() { s.saved = demoSession().saved })
	r.send(savedMsg{})
	r.shows("Continue a game")
	if r.m.items()[r.m.position()] != was {
		t.Error("the choice moved to another item")
	}
}

func TestHostSettings(t *testing.T) {
	r := newRig(t, Options{})
	r.choose(itemHost)
	r.shows("Start hosting", "rapid 10+5, you play a random colour, against a friend", "tchess join box")
	r.row("mode").keys("left") // rapid → blitz
	fileHas(t, r, "mode=blitz")
	r.row("time").keys("right")
	fileHas(t, r, "time=3+0")
	r.keys("enter", "ctrl+u").typed("7+3").keys("enter")
	fileHas(t, r, "mode=custom", "time=7+3")
	r.row("color").keys("right")
	r.hides("level")
	r.row(keyOpponent).keys("space")
	r.row("bot_level").keys("right")
	fileHas(t, r, "bot_level=4")
	r.row("port").keys("enter", "ctrl+u").typed("99999").keys("enter")
	if r.m.editing == "" {
		t.Error("a wrong port closed the field")
	}
	r.keys("ctrl+u").typed("7000").keys("enter")
	fileHas(t, r, "port=7000")
	r.shows("tchess join box:7000", "friends watch with")
	r.keys("y")
	if !slices.Contains(r.copied, "tchess join box:7000") {
		t.Errorf("copied %q", r.copied)
	}
	r.keys("home", "enter")
	r.left(Action{Kind: Host, Bot: true})
	if c := r.m.Action().Cfg; c.Port() != 7000 || c.BotLevel() != 4 || c.Mode() != "custom" {
		t.Error("the action's config misses the changes")
	}
}

func TestHostTournament(t *testing.T) {
	r := newRig(t, Options{})
	r.m.sess.bot = true
	r.choose(itemHost).row("mode").keys("right", "right") // rapid → classical → untimed
	fileHas(t, r, "mode=untimed")
	r.hides("10+5")
	r.row("format").keys("right")
	fileHas(t, r, "format=roundrobin")
	r.shows("round robin", "Start the tournament lobby", "players join with", "computers", "level", "a tournament needs a clock")
	r.hides("your colour", "opponent", "rounds ")
	r.row("mode")
	for range 6 {
		r.keys("right")
		r.hides("◂ untimed ▸")
	}
	r.row("format").keys("left", "left") // round the end to swiss
	fileHas(t, r, "format=swiss")
	r.row("rounds")
	r.shows("auto")
	r.keys("right", "right")
	fileHas(t, r, "rounds=2")
	r.shows("2 of 15")
	r.row("bots").keys("enter", "ctrl+u").typed("5").keys("enter")
	fileHas(t, r, "bots=5")
	r.keys("home")
	r.shows("swiss, ", "you start it when the players are in")
	r.keys("enter")
	r.left(Action{Kind: Host}) // no single opponent, whatever the session says
	if c := r.m.Action().Cfg; c.Format() != "swiss" || c.Rounds() != 2 || c.Bots() != 5 {
		t.Error("the action's config misses the tournament")
	}
}

func TestSoloSettings(t *testing.T) {
	r := newRig(t, Options{})
	r.choose(itemSolo).row("bot_level").keys("enter", "ctrl+u").typed("8").keys("enter", "right")
	fileHas(t, r, "bot_level=8")
	r.row("mode").keys("right", "right")
	r.hides("    time ")
	r.keys("home")
	r.shows("level 8, untimed")
}

func TestSettings(t *testing.T) {
	keep := ui.ActiveTheme().Name
	t.Cleanup(func() { _ = ui.SetTheme(keep) })
	r := newRig(t, Options{})
	r.choose(itemSettings).shows("Ada", "from this machine")
	r.keys("enter").typed(" Lovelace q").keys("enter")
	fileHas(t, r, "name=")
	r.shows("Lovelace q")
	r.row("sound").keys("space")
	fileHas(t, r, "sound=off")
	r.row("theme").keys("right")
	if ui.ActiveTheme().Name == keep {
		t.Error("the theme did not change at once")
	}
	r.row("board_theme").keys("right")
	fileHas(t, r, "board_theme=")
	r.row("port").keys("enter").typed("1").keys("esc")
	if r.m.editing != "" || r.m.screen != screenSettings || r.m.cfg.Port() != tailnet.DefaultPort {
		t.Error("esc did not only close the field")
	}
}

func TestSettingOverriddenByTheEnvironment(t *testing.T) {
	r := newRig(t, Options{})
	t.Setenv(tool.Env("SOUND"), "off")
	r.m.reload()
	r.choose(itemSettings).row("sound").keys("space")
	fileHas(t, r, "sound=on")
	r.shows(tool.Env("SOUND")+" overrides", "for this run")
}

func TestFlagsSurviveAChange(t *testing.T) {
	isolate(t)
	r := newRig(t, Options{Cfg: config.Load("", map[string]string{"port": "7123"})})
	r.choose(itemSettings).row("sound").keys("space")
	if r.m.cfg.Port() != 7123 {
		t.Errorf("the port of the flag is now %d", r.m.cfg.Port())
	}
}

func TestJoin(t *testing.T) {
	r := newRig(t, Options{})
	r.choose(itemJoin)
	r.shows("4 games found", "Grace waits for an opponent", "Linus vs Margaret", "round robin · round 2/4 · 5 players", "runs another version")
	r.keys("s")
	r.left(Action{Kind: Join, Addr: "100.64.0.9:6464", Spectate: true})

	r = newRig(t, Options{})
	r.choose(itemJoin).keys("down", "enter") // both seats taken
	r.left(Action{Kind: Join, Addr: "100.64.0.12:6464", Spectate: true})

	r = newRig(t, Options{})
	r.choose(itemJoin).keys("down", "down", "enter") // a tournament gives a player the seat back
	r.left(Action{Kind: Join, Addr: "100.64.0.15:6464"})

	r = newRig(t, Options{})
	r.choose(itemJoin).keys("down", "down", "down", "enter")
	if r.quit {
		t.Error("joined a game of another version")
	}
	r.shows("old-desktop: runs another version; update both")
	scans := r.scans
	r.keys("r")
	if r.scans != scans+1 {
		t.Error("r does not look again")
	}
	if g, _ := r.m.pickedGame(); g.Host != "old-desktop" {
		t.Error("the choice moved with the new answer")
	}
	r.send(rescanMsg{r.m.scanGen})
	if r.scans != scans+2 {
		t.Error("the timer does not look again")
	}
	r.keys("esc")
	r.send(rescanMsg{r.m.scanGen})
	if r.scans != scans+2 {
		t.Error("it still looks after the screen closed")
	}
}

func TestTournamentGathersPlayers(t *testing.T) {
	r := newRig(t, Options{Scan: func(context.Context, int) ([]Game, error) {
		return []Game{{Host: "club", Addr: "club", Format: "knockout", Players: 3, SeatFree: true}}, nil
	}})
	r.choose(itemJoin)
	r.shows("knockout · gathering players (3)", "play")
}

func TestJoinTypedAddress(t *testing.T) {
	for in, want := range map[string]string{
		"attic":                 "attic",
		"attic:7000":            "attic:7000",
		"tchess join box:7000 ": "box:7000",
	} {
		r := newRig(t, Options{})
		r.choose(itemJoin).keys("a").typed(in).keys("enter")
		r.left(Action{Kind: Join, Addr: want})

		r = newRig(t, Options{})
		r.choose(itemJoin).keys("a")
		r.send(tea.PasteMsg{Content: in + "\n"})
		r.keys("enter")
		r.left(Action{Kind: Join, Addr: want})
	}
	r := newRig(t, Options{})
	r.choose(itemJoin).keys("a").typed("not an address").keys("enter")
	if r.quit {
		t.Error("left with a wrong address")
	}
	if r.m.View().Cursor == nil {
		t.Error("the open field shows no cursor")
	}
	r.shows("is not an address")
	r.keys("esc", "esc", "q")
	r.left(Action{Kind: Quit})
}

// Names come from other machines. They must not reach the terminal as control characters.
func TestHostileNames(t *testing.T) {
	bad := "\x1b[2Jevil\r\n\x07\u202e"
	r := newRig(t, Options{
		Scan: func(context.Context, int) ([]Game, error) {
			return []Game{{Host: bad, Addr: "a", White: bad, Mode: bad, Status: bad, Path: bad}, {Host: bad, Addr: "b", Err: bad}, {Host: "c", Format: bad}}, nil
		},
		Saved: func() ([]Saved, error) {
			return []Saved{{ID: "x", White: bad, Black: bad, Mode: bad, Turn: bad}, {ID: "y", White: bad, Result: bad, Finished: true}, {ID: "z", Format: bad}}, nil
		},
		Notice: bad,
	})
	check := func(where string) {
		t.Helper()
		f := r.m.Frame()
		checkSize(t, where, f, 100, 30)
		if strings.ContainsAny(f, "\x1b\r\x07\u202e") {
			t.Errorf("%s shows control characters: %q", where, f)
		}
	}
	check("menu")
	for _, it := range []item{itemJoin, itemContinue, itemGames} {
		r.choose(it)
		check("a list")
		r.keys("x")
		check("a question")
		r.keys("n", "esc")
	}
}

func TestScanFails(t *testing.T) {
	r := newRig(t, Options{Scan: func(context.Context, int) ([]Game, error) { return nil, errors.New("tailscale is stopped") }})
	r.choose(itemJoin)
	r.shows("could not look: tailscale is stopped", "type an address")
}

func TestSavedGames(t *testing.T) {
	r := newRig(t, Options{})
	r.choose(itemContinue)
	r.shows("Ada vs Grace", "white to move", "3 h ago", "swiss tournament, round 2 of 4, 6 players")
	r.hides("Linus")
	r.keys("x")
	r.shows("Delete Ada vs Grace?")
	r.keys("enter")
	if len(r.deleted) > 0 {
		t.Fatal("enter deleted a game")
	}
	r.keys("x", "y")
	if !slices.Equal(r.deleted, []string{"a"}) {
		t.Fatalf("deleted %q", r.deleted)
	}
	r.hides("Ada vs Grace")
	r.keys("esc").choose(itemGames)
	r.shows("3 games", "1/2-1/2", "2026-12-19")
	r.hides("swiss")
	r.keys("end", "x", "y")
	if at := r.m.cur[screenGames]; at != 1 {
		t.Errorf("the choice is on row %d of 2", at)
	}

	r = newRig(t, Options{DeleteSaved: func(string) error { return errors.New("read-only disk") }})
	r.choose(itemContinue).keys("x", "y")
	r.shows("not deleted: read-only disk", "Ada vs Grace")
}

func TestHighlightsOfASavedGame(t *testing.T) {
	r := newRig(t, Options{})
	r.choose(itemContinue)
	r.shows("h highlights")
	r.keys("h")
	r.left(Action{Kind: Highlights, SavedID: "a"})

	r = newRig(t, Options{Saved: func() ([]Saved, error) {
		return []Saved{{ID: "b", White: "Ada", Black: "Grace"}}, nil
	}})
	r.choose(itemContinue).keys("h")
	r.shows("this game has no moves yet")

	r = newRig(t, Options{})
	r.choose(itemContinue)
	for i, g := range r.m.savedFor(screenContinue) {
		if tournament(g.Format) {
			r.m.cur[screenContinue] = i
		}
	}
	r.keys("h")
	r.shows("a tournament has no highlights")
	if r.quit {
		t.Error("the launcher closed")
	}
}

func TestSplash(t *testing.T) {
	r := newRig(t, Options{})
	r.m.splash, r.m.started, r.m.now = true, time.Now(), time.Now()
	r.m.w, r.m.h = 100, 30
	r.keys("q")
	if r.m.splash || r.quit {
		t.Error("a key must skip the splash and do nothing else")
	}
	r.m.splash = true
	r.m.Update(tickMsg{r.m.tickGen, r.m.started.Add(splash.Duration)})
	if r.m.splash {
		t.Error("the splash does not end")
	}
	// Tests have no terminal, so nothing moves: no splash, and no tick.
	m := New(Options{Session: demoSession()})
	if m.splash || m.ensureTick() != nil {
		t.Error("something moves without a terminal")
	}
}

func TestUninstall(t *testing.T) {
	r := newRig(t, Options{})
	r.choose(itemUninstall).keys("enter")
	r.shows("nothing uninstalled")
	r.choose(itemUninstall).keys("down", "enter")
	r.shows("Are you sure?", "No, keep tailchess")
	r.keys("enter") // no is picked first
	if r.quit || r.m.screen != screenMenu {
		t.Error("the first answer is not no")
	}
	r.choose(itemUninstall).keys("down", "enter", "down", "enter")
	r.left(Action{Kind: Uninstall})

	r = newRig(t, Options{})
	r.choose(itemUninstall).keys("down", "down", "enter", "y")
	r.left(Action{Kind: Uninstall, Purge: true})
}

func TestTextScreens(t *testing.T) {
	r := newRig(t, Options{})
	r.m.h = 20
	r.choose(itemKeys)
	r.shows("move the cursor", "in a tournament")
	r.keys("end")
	r.shows("leave the tournament")
	r.keys("up", "?")
	r.shows("Keys of the launcher")
	r.keys("x", "esc")

	r.choose(itemChangelog)
	r.shows("this one", "3 commits behind")
	r.keys("r")
	r.shows("could not read it: no network here")
	r.keys("esc").choose(itemLinks).keys("down", "enter")
	if !slices.Equal(r.opened, []string{sourceURL + "/issues"}) {
		t.Errorf("opened %q", r.opened)
	}
}

func TestMouse(t *testing.T) {
	r := newRig(t, Options{})
	r.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if r.m.picked != itemJoin {
		t.Error("the wheel does not move the choice")
	}
	click := func(text string) {
		t.Helper()
		for y, l := range strings.Split(r.m.Frame(), "\n") {
			if strings.Contains(l, text) {
				r.send(tea.MouseClickMsg{Button: tea.MouseLeft, X: 6, Y: y})
				return
			}
		}
		t.Fatalf("no row %q", text)
	}
	click("Host a game")
	click("your colour")
	if r.m.cfg.Color() != "random" {
		t.Error("the first click on a setting changed it")
	}
	click("your colour")
	if r.m.cfg.Color() == "random" {
		t.Error("the second click on a setting did not change it")
	}
	click("Start hosting")
	r.left(Action{Kind: Host})
}

func TestParseChangelog(t *testing.T) {
	c := parseChangelog("main", "abc1234\x1f2026-12-02\x1fOne\nbad line\nabc1235\x1f2026-12-01\x1fTwo \x1b[2J\n", "abc1235")
	if len(c.Commits) != 2 || c.Local != 1 || strings.Contains(c.Commits[1].Subject, "\x1b") {
		t.Errorf("read %+v", c)
	}
}

func TestInput(t *testing.T) {
	in := newInput("héllo", 7)
	for _, k := range []string{"left", "backspace", "X", "home", "delete", "end", "a", "b", "c"} {
		in.key(shell.KeyPress(k))
	}
	if in.value() != "élXoabc" {
		t.Errorf("the field has %q", in.value())
	}
}

// The real program, with keys on its input.
func TestRunProgram(t *testing.T) {
	r := newRig(t, Options{})
	in, w := io.Pipe()
	go func() {
		for range 3 {
			time.Sleep(100 * time.Millisecond)
			_, _ = io.WriteString(w, "\r")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o := r.m.o
	o.NoSplash = true
	m := New(o)
	_, err := tui.Session{In: in, Out: io.Discard, TTY: true, Ctx: ctx, Width: 100, Height: 30}.Run(m)
	if a := m.Action(); err != nil || a.Kind != Host || a.Cfg == nil {
		t.Errorf("the program gives %+v, %v", a, err)
	}
}
