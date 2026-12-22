package game

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/config"
	"tailchess/internal/kit/shell"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/tui"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/tui/menu"
)

// isolate keeps a test away from the real home and settings.
func isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv(tool.Env("CONFIG_DIR"), dir)
	t.Setenv(tool.Env("CONFIG_FILE"), "")
	for _, k := range config.Keys {
		t.Setenv(k.Env(), "")
	}
}

// rig is a screen driven by hand, on a clock of its own. Its commands run at once, except the
// ticks, which a test sends, and the wait for the next update, which pull takes in.
type rig struct {
	t      *testing.T
	m      *Model
	conn   match.Conn
	now    *time.Time
	quit   bool
	copied []string
	raw    []any
}

// deaf is a connection whose updates only pull reads. A wait for one that the rig gave up on
// would take it away.
type deaf struct{ match.Conn }

func (deaf) Updates() <-chan match.Update { return nil }

func newRig(t *testing.T, conn match.Conn, now *time.Time, o Options) *rig {
	t.Helper()
	r := &rig{t: t, conn: conn, now: now}
	keep := clipboardTool
	t.Cleanup(func() { clipboardTool = keep })
	clipboardTool = func(s string) { r.copied = append(r.copied, s) }
	o.Conn = deaf{conn}
	r.m = newModel(o, func() time.Time { return *now })
	r.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	return r.pull()
}

// pull takes in what waits on the connection.
func (r *rig) pull() *rig {
	r.t.Helper()
	for {
		select {
		case u, ok := <-r.conn.Updates():
			r.send(updateMsg{u, ok})
			if !ok {
				return r
			}
		default:
			return r
		}
	}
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
		case tea.RawMsg:
			r.raw = append(r.raw, msg.Msg)
		case doneMsg:
			r.send(msg)
		}
	case <-time.After(40 * time.Millisecond): // a timer, or the wait for an update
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

func (r *rig) shows(want ...string) *rig {
	r.t.Helper()
	f := r.m.Frame()
	for _, s := range want {
		if !strings.Contains(ansi.Strip(f), s) {
			r.t.Fatalf("the frame does not show %q:\n%s", s, f)
		}
	}
	return r
}

func (r *rig) moves(want ...string) {
	r.t.Helper()
	if got := r.m.snap.Moves; !slices.Equal(got, want) {
		r.t.Fatalf("moves = %v, want %v", got, want)
	}
}

// cell is the middle of a square on the screen.
func (r *rig) cell(name string) (x, y int) {
	r.t.Helper()
	sq, err := chess.ParseSquare(name)
	if err != nil {
		r.t.Fatal(err)
	}
	b := planFor(r.m.w, r.m.h, r.m.style()).board
	c := r.m.scene().Layout(b.W, b.H).Rect(sq)
	return b.X + c.X + c.W/2, b.Y + c.Y + c.H/2
}

func (r *rig) click(name string) *rig {
	r.t.Helper()
	x, y := r.cell(name)
	r.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	return r
}

func (r *rig) dragTo(from, to string) *rig {
	r.t.Helper()
	x, y := r.cell(from)
	r.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	x, y = r.cell(to)
	r.send(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
	r.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	return r
}

// table is a hub with ada on White and eva on Black, both on a screen.
type table struct {
	hub      *match.Hub
	now      *time.Time
	ada, eva *rig
}

func newTable(t *testing.T, fen string, o Options) *table {
	t.Helper()
	isolate(t)
	now := demoNow
	room, err := match.NewRoom(match.Config{ID: "r1", TC: match.Resolve("rapid", "10+5"), HostColor: "white", Created: now, StartFEN: fen})
	if err != nil {
		t.Fatal(err)
	}
	h := match.NewHub(room, match.HubOptions{Now: func() time.Time { return now }})
	t.Cleanup(func() { h.Close() })
	join := func(name string, role match.Role) match.Conn {
		c, err := h.Attach(match.JoinRequest{Name: name, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, e := join("ada", match.RolePlayer), join("eva", match.RolePlayer)
	return &table{h, &now, newRig(t, a, &now, o), newRig(t, e, &now, o)}
}

func (tb *table) sync() {
	tb.ada.t.Helper()
	tb.ada.pull()
	tb.eva.pull()
}

func TestMoveByKeysTextAndMouse(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.shows("your move", "ada", "eva", "10:00")
	tb.eva.shows("ada is to move")

	// The cursor starts on e2.
	tb.ada.keys("enter").shows("esc put back")
	if n := len(tb.ada.m.targets()); n != 2 {
		t.Fatalf("e2 has %d targets", n)
	}
	tb.ada.keys("up", "k", "enter")
	tb.sync()
	tb.ada.moves("e2e4")
	tb.ada.shows("eva is to move")

	tb.eva.typed("e5").shows("move  e5").keys("enter")
	tb.sync()
	tb.eva.moves("e2e4", "e7e5")

	tb.ada.click("g1").click("f3")
	tb.sync()
	tb.ada.moves("e2e4", "e7e5", "g1f3")

	tb.eva.dragTo("b8", "c6")
	tb.sync()
	tb.eva.moves("e2e4", "e7e5", "g1f3", "b8c6")
	tb.eva.shows("Nf3", "Nc6")
}

func TestClickAgainPutsBack(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.click("e2")
	if tb.ada.m.selected == chess.NoSquare {
		t.Fatal("a click did not pick the pawn up")
	}
	tb.ada.click("e2")
	if tb.ada.m.selected != chess.NoSquare {
		t.Fatal("a second click did not put it back")
	}
	tb.ada.click("e2").keys("esc")
	if tb.ada.m.selected != chess.NoSquare {
		t.Fatal("esc did not put it back")
	}
	tb.ada.click("e2").click("e5").shows("cannot go to e5")
	tb.ada.keys("esc").click("a1").shows("no legal move")
	tb.eva.click("e7").shows("not your turn")
}

// The first letter of a typed move can be a key of its own.
func TestLettersThatAreKeysToo(t *testing.T) {
	for _, mv := range []string{"d4", "c4", "f4", "h4", "Rg1", "Nf3", "e2e4", "nf3", "a3", "b4"} {
		tb := newTable(t, "", Options{})
		if mv == "Rg1" {
			tb = newTable(t, "4k3/8/8/8/8/8/8/4K2R w - - 0 1", Options{})
		}
		tb.ada.typed(mv).keys("enter")
		tb.sync()
		if s := tb.ada.m.snap; len(s.Moves) != 1 || s.Offers.Draw != "" || tb.ada.m.turned || len(tb.eva.copied) > 0 {
			t.Errorf("%s: moves %v, offers %+v", mv, s.Moves, s.Offers)
		}
	}
	tb := newTable(t, "", Options{})
	tb.ada.keys("f")
	if tb.ada.m.turned {
		t.Fatal("f did not wait")
	}
	*tb.now = tb.now.Add(typeWait)
	tb.ada.send(tickMsg{tb.ada.m.tickGen})
	if !tb.ada.m.turned {
		t.Fatal("f did not turn the board")
	}
	// A d waits for enter, however long.
	tb.ada.keys("d")
	*tb.now = tb.now.Add(time.Minute)
	tb.ada.send(tickMsg{tb.ada.m.tickGen})
	tb.sync()
	if tb.ada.m.snap.Offers.Draw != "" {
		t.Fatal("a slow d offered a draw")
	}
}

func TestTypedErrors(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.typed("e5").keys("enter").shows("e5 is not a legal move here").keys("esc")
	tb.ada.typed("Nxx").keys("enter").shows("is not a move").keys("backspace", "backspace", "backspace")
	if tb.ada.m.typed != "" {
		t.Fatalf("typed = %q", tb.ada.m.typed)
	}
	tb.eva.typed("e5").keys("enter").shows("not your turn")
	*tb.now = tb.now.Add(toastTime)
	tb.eva.keys("esc").shows("ada is to move")
}

func TestPromotion(t *testing.T) {
	const fen = "7k/P7/8/8/8/8/8/K7 w - - 0 1"
	tb := newTable(t, fen, Options{})
	tb.ada.click("a7").click("a8").shows("Promote to").keys("n")
	tb.sync()
	tb.ada.moves("a7a8n")

	tb = newTable(t, fen, Options{})
	tb.ada.typed("a8").keys("enter").shows("Promote to").keys("right", "enter")
	tb.sync()
	tb.ada.moves("a7a8r")

	tb = newTable(t, fen, Options{})
	tb.ada.typed("a8").keys("enter", "esc")
	tb.ada.click("a7").click("a8")
	box, x, y := tb.ada.m.promotionBox(100, 30)
	_, cw, _ := tb.ada.m.promotionArea(100, 30)
	tb.ada.send(tea.MouseClickMsg{X: x + 2 + 2*(cw+2) + 1, Y: y + len(box)/2, Button: tea.MouseLeft})
	tb.sync()
	tb.ada.moves("a7a8b")
}

func TestDraw(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.keys("d", "enter")
	tb.sync()
	tb.ada.shows("you offer a draw")
	tb.eva.shows("ada offers a draw", "y accept").keys("x")
	tb.sync()
	if tb.ada.m.snap.Offers.Draw != "" {
		t.Fatal("x did not decline")
	}
	tb.eva.keys("d", "d")
	tb.sync()
	tb.ada.shows("eva offers a draw").keys("d", "enter")
	tb.sync()
	tb.ada.shows("draw by agreement")
	tb.eva.shows("draw by agreement", "n rematch")
	if o := tb.ada.m.Outcome(); o.End != Finished || o.Notice != "you drew with eva by agreement" {
		t.Fatalf("outcome = %+v", o)
	}
}

func TestResignAndRematch(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.keys("R").shows("Resign?", "eva wins", "a abort").keys("esc")
	tb.ada.typed("e4").keys("enter")
	tb.sync()
	tb.eva.keys("R", "y")
	tb.sync()
	tb.eva.shows("eva resigned, ada wins")
	if n := tb.eva.m.Outcome().Notice; n != "you lost to ada by resignation" {
		t.Fatalf("notice = %q", n)
	}
	tb.ada.keys("n")
	tb.sync()
	tb.eva.shows("ada wants a rematch").keys("y")
	tb.sync()
	tb.eva.shows("your move", "ada 1 – 0 eva")
	if tb.eva.m.flipped() || !tb.ada.m.flipped() {
		t.Fatal("the boards did not turn with the colours")
	}
}

func TestAbort(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.keys("R", "a")
	tb.sync()
	tb.eva.shows("the game was aborted")
}

func TestTakeback(t *testing.T) {
	tb := newTable(t, "", Options{Animations: true})
	tb.ada.typed("e4").keys("enter")
	tb.sync()
	tb.ada.keys("u")
	tb.sync()
	tb.eva.shows("ada asks to take a move back").keys("y")
	*tb.now = tb.now.Add(time.Second)
	tb.ada.m.anims, tb.ada.m.now = nil, *tb.now
	tb.sync()
	tb.ada.moves()
	if !tb.ada.m.scene().Moving() {
		t.Fatal("the pawn does not glide home")
	}
	tb.ada.shows("your move")
}

func TestHistory(t *testing.T) {
	tb := newTable(t, "", Options{})
	for i, mv := range []string{"e4", "e5", "Nf3"} {
		r := tb.ada
		if i%2 == 1 {
			r = tb.eva
		}
		r.typed(mv).keys("enter")
		tb.sync()
	}
	e := tb.eva.keys("[", "[")
	e.shows("after 1. e4", "1 of 3")
	if e.m.position().Board[chess.Sq(4, 4)] != chess.NoPiece {
		t.Fatal("the board still shows e5")
	}
	// No moves while the board is old, and a new move does not pull it back.
	e.click("e7").typed("d5").keys("enter")
	if e.m.ply != live {
		t.Fatal("enter did not go back to the game")
	}
	e.keys("[").typed("]").keys("[")
	e.m.stepTo(1)
	e.keys("\\").shows("your move")
	if tb.eva.m.snap.Moves[2] != "g1f3" || len(tb.eva.m.snap.Moves) != 3 {
		t.Fatal("a move was played on an old board")
	}
	tb.ada.keys("[", "[", "[", "[").shows("at the start")
	e.typed("d6").keys("enter")
	tb.sync()
	tb.ada.shows("at the start", "of 4")
}

func TestChat(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.keys("tab").typed("q d4 good luck").shows("say  q d4").keys("enter")
	tb.sync()
	tb.eva.shows("ada: q d4 good luck")
	if !tb.ada.m.chatting {
		t.Fatal("enter closed the chat")
	}
	tb.ada.keys("esc")
	if tb.ada.m.chatting || tb.ada.quit {
		t.Fatal("esc did not close the chat")
	}
	// Without room for the chat, a line shows in the status line.
	tb.eva.send(tea.WindowSizeMsg{Width: 40, Height: 12})
	tb.ada.keys("tab").typed("psst").keys("enter")
	tb.sync()
	tb.eva.shows("ada: psst")
}

func TestCopyPGN(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.typed("e4").keys("enter")
	tb.sync()
	// The rig made last has the clipboard.
	tb.eva.keys("c", "c")
	if c := tb.eva.copied; len(c) != 1 || !strings.Contains(c[0], "[White \"ada\"]") || !strings.Contains(c[0], "1. e4 *") {
		t.Fatalf("copied %q", c)
	}
}

func TestLeave(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.ada.keys("q").shows("Leave the game?").keys("esc")
	if tb.ada.quit {
		t.Fatal("q left at once")
	}
	tb.ada.keys("q", "y")
	if o := tb.ada.m.Outcome(); !tb.ada.quit || o.End != Left || o.Quit || !strings.Contains(o.Notice, "eva") {
		t.Fatalf("quit %v, outcome %+v", tb.ada.quit, o)
	}
	tb.eva.keys("ctrl+c").shows("Leave the game?").keys("ctrl+c")
	if !tb.eva.quit || !tb.eva.m.Outcome().Quit {
		t.Fatal("ctrl+c twice did not quit")
	}
}

func TestSpectator(t *testing.T) {
	tb := newTable(t, "", Options{})
	c, err := tb.hub.Attach(match.JoinRequest{Name: "kim", Role: match.RoleSpectator})
	if err != nil {
		t.Fatal(err)
	}
	k := newRig(t, c, tb.now, Options{})
	k.shows("ada is to move").click("e2").typed("e4").keys("enter", "d")
	k.shows("you watch this game")
	if len(k.m.snap.Moves) > 0 || k.m.selected != chess.NoSquare {
		t.Fatal("a spectator moved")
	}
	k.keys("f")
	if !k.m.flipped() {
		t.Fatal("f does not turn the board at once")
	}
	k.keys("q")
	if !k.quit {
		t.Fatal("q asked a spectator")
	}
}

func TestLostConnection(t *testing.T) {
	tb := newTable(t, "", Options{})
	tb.hub.Close()
	tb.sync()
	tb.ada.shows("the host closed the game")
	*tb.now = tb.now.Add(time.Minute)
	tb.ada.keys("f").shows("10:00").typed("e4")
	tb.ada.keys("esc", "q")
	o := tb.ada.m.Outcome()
	if !tb.ada.quit || o.End != Lost || !o.Bad || !errors.Is(o.Err, match.ErrRoomClosed) {
		t.Fatalf("outcome %+v", o)
	}
}

func TestBell(t *testing.T) {
	isolate(t)
	t.Setenv(tool.Env("SOUND"), "true")
	cfg := config.Load("", nil)
	if !cfg.Sound() {
		t.Fatal("sound is off")
	}
	tb := newTable(t, "", Options{Cfg: cfg})
	tb.ada.typed("e4").keys("enter")
	tb.sync()
	if len(tb.ada.raw) != 0 || !slices.Equal(tb.eva.raw, []any{"\a"}) {
		t.Fatalf("bells: ada %v, eva %v", tb.ada.raw, tb.eva.raw)
	}
}

func TestClockRunsBetweenUpdates(t *testing.T) {
	tb := newTable(t, "", Options{})
	*tb.now = tb.now.Add(65 * time.Second)
	tb.ada.keys("left").shows("8:55")
	if d := tb.ada.m.interval(); d != time.Second {
		t.Fatalf("the next tick is in %v", d)
	}
	*tb.now = tb.now.Add(8*time.Minute + 50*time.Second)
	tb.ada.keys("left").shows("0:05.0")
	if d := tb.ada.m.interval(); d != breathTick {
		t.Fatalf("the next tick is in %v", d)
	}
}

// fakeConn is a connection that says what a test tells it.
type fakeConn struct {
	ch     chan match.Update
	did    []match.Command
	err    error
	closed bool
}

func (c *fakeConn) Updates() <-chan match.Update { return c.ch }
func (c *fakeConn) Do(cmd match.Command) error   { c.did = append(c.did, cmd); return c.err }
func (c *fakeConn) Close() error                 { c.closed = true; return nil }

func (c *fakeConn) ops() (out []match.Op) {
	for _, d := range c.did {
		out = append(out, d.Op)
	}
	return out
}

func TestRefusedMoveGoesBack(t *testing.T) {
	isolate(t)
	c := &fakeConn{ch: make(chan match.Update, 1), err: match.ErrNotYourTurn}
	c.ch <- match.Update{Snap: demoSnapshot(nil), You: match.You{Name: "Ada", Role: match.RolePlayer, Color: "white"}}
	now := demoNow
	r := newRig(t, c, &now, Options{})
	r.typed("e4").keys("enter").shows("it is not your turn")
	if r.m.pending != nil || r.m.position().Board[chess.Sq(4, 1)] == chess.NoPiece {
		t.Fatal("the pawn did not go back")
	}
	// A word on the connection alone keeps the game.
	c.ch <- match.Update{Info: "connection lost, trying again"}
	*r.now = r.now.Add(toastTime)
	r.pull().shows("connection lost, trying again", "Ada")
	if r.m.you.Color != "white" {
		t.Fatal("the update took the seat away")
	}
}

func TestLobby(t *testing.T) {
	isolate(t)
	c := &fakeConn{ch: make(chan match.Update, 1)}
	now := demoNow
	you := match.You{ID: 1, Name: "Ada", Role: match.RolePlayer, InLobby: true, IsHost: true}
	c.ch <- match.Update{Lobby: demoLobby(match.LobbyGathering), You: you}
	r := newRig(t, c, &now, Options{Join: "tchess join box"})
	r.shows("Friday night", "s starts the tournament", "tchess join box", "Margaret").keys("s", "r")

	l := demoLobby(match.LobbyRound)
	l.Pairings[1][1].Live, l.Pairings[1][1].Room, l.Pairings[1][1].Result = true, "r2b2", "*"
	c.ch <- match.Update{Lobby: l, You: you}
	r.pull().shows("round 2 of 5", "2 games running", "has a bye", "1½").keys("down", "enter")
	want := []match.Op{match.OpLobbyStart, match.OpLobbyReady, match.OpLobbyWatch}
	if !slices.Equal(c.ops(), want) || c.did[2].Room != "r2b2" || !c.did[1].Ready {
		t.Fatalf("did %+v", c.did)
	}
	r.keys("[").shows("round 1 of 5", "½–½").keys("]")

	// A click watches too.
	_, hits := r.m.lobbyRows(100, 30)
	r.send(tea.MouseClickMsg{X: hits[0].X + 2, Y: hits[0].Y, Button: tea.MouseLeft})
	if d := c.did[len(c.did)-1]; d.Op != match.OpLobbyWatch || d.Room != "r2b1" {
		t.Fatalf("a click did %+v", d)
	}

	r.keys("tab").typed("hi").keys("enter", "esc")
	if d := c.did[len(c.did)-1]; d != match.LobbySay("hi") {
		t.Fatalf("chat did %+v", d)
	}

	// Into a game to watch, and back. The director sends the game without the lobby.
	s := demoSnapshot(demoGame)
	s.Tournament = true
	c.ch <- match.Update{Snap: s, You: match.You{ID: 7, Name: "Ada", Role: match.RoleSpectator, Room: s.ID, IsHost: true}}
	r.pull().shows("Grace is to move", "esc goes to the lobby").keys("esc")
	if d := c.did[len(c.did)-1]; d.Op != match.OpLobbyBack {
		t.Fatalf("esc did %+v", d)
	}

	c.ch <- match.Update{Lobby: demoLobby(match.LobbyBreak), You: you}
	r.pull().shows("next round in 0:14", "1 of 3 ready")
	*r.now = r.now.Add(10 * time.Second)
	r.send(tickMsg{r.m.tickGen})
	r.shows("next round in 0:04")

	r.keys("q").shows("Leave the tournament?", "w withdraw").keys("w")
	if d := c.did[len(c.did)-1]; d.Op != match.OpLobbyWithdraw || !r.quit || r.m.Outcome().End != LeftTournament {
		t.Fatalf("w did %+v, quit %v", d, r.quit)
	}

	r.keys("esc")
	c.ch <- match.Update{Lobby: demoLobby(match.LobbyOver), You: you}
	r.pull().shows("Grace wins the tournament")
	if n := r.m.Outcome().Notice; n != "Grace won the tournament" {
		t.Fatalf("notice %q", n)
	}
	r.quit = false
	if r.keys("q"); !r.quit {
		t.Fatal("q asks after the end")
	}
}

// A player in a running game is not thrown out of it by an esc too many.
func TestEscStaysInOwnGame(t *testing.T) {
	isolate(t)
	c := &fakeConn{ch: make(chan match.Update, 1)}
	s := demoSnapshot(nil)
	s.Tournament = true
	c.ch <- match.Update{Snap: s, You: match.You{Name: "Ada", Role: match.RolePlayer, Color: "white", Room: s.ID}}
	now := demoNow
	r := newRig(t, c, &now, Options{})
	r.keys("esc", "esc")
	if len(c.did) > 0 {
		t.Fatalf("did %+v", c.did)
	}
	r.keys("q").shows("Leave the tournament?")
}

func TestHelpHasTheContract(t *testing.T) {
	isolate(t)
	game, lobby := Frame(Options{}, 100, 40, "keys"), Frame(Options{}, 100, 40, "lobby-keys")
	for _, k := range menu.GameKeys {
		if !strings.Contains(game, k.Keys) || !strings.Contains(game, k.Does) {
			t.Errorf("the help of the game lacks %q", k.Keys)
		}
	}
	for _, k := range menu.LobbyKeys {
		if !strings.Contains(lobby, k.Keys) || !strings.Contains(lobby, k.Does) {
			t.Errorf("the help of the lobby lacks %q", k.Keys)
		}
	}
}

// A narrow help drops the groups, then wraps. It cuts no text, and it says when it scrolls.
func TestNarrowHelpIsWhole(t *testing.T) {
	isolate(t)
	for _, w := range []int{60, 40} {
		m := demo(Options{}, w, 60, "keys")
		text := strings.Join(strings.Fields(m.Frame()), " ")
		for _, k := range m.helpKeys() {
			if !strings.Contains(text, k.Does) {
				t.Errorf("at %d columns the help cuts %q", w, k.Does)
			}
		}
		if s := Frame(Options{}, w, 12, "keys"); !strings.Contains(s, "↑↓ scroll · lines 1–10 of ") {
			t.Errorf("at %d columns nothing says that the help scrolls:\n%s", w, s)
		}
	}
}

func TestChatNoticeHasOneBullet(t *testing.T) {
	isolate(t)
	got := chatLines([]match.ChatLine{{Text: "the game starts: Ada plays white", System: true}}, 20, 2)
	if want := []string{"· the game starts:  ", "  Ada plays white   "}; !slices.Equal(got, want) {
		t.Errorf("the notice is %q, want %q", got, want)
	}
}

// The box and the key line say the same, and the box lies on the squares.
func TestQuestionLiesOnTheBoard(t *testing.T) {
	isolate(t)
	colour(t)
	for _, size := range [][2]int{{160, 70}, {120, 40}, {100, 30}, {60, 40}, {60, 20}} {
		for _, view := range []string{"leave", "resign", "promotion"} {
			w, h := size[0], size[1]
			m := demo(Options{}, w, h, view)
			box, x, y := m.dialogBox(w, h)
			bw := ansi.StringWidth(box[0])
			if a := m.dialogArea(w, h); view != "promotion" || w > 60 {
				if a.W == w || x <= a.X || x+bw >= a.X+a.W || y < a.Y || y+len(box) > a.Y+a.H {
					t.Errorf("%s at %v: a box of %d by %d at %d, %d is not on the board %+v", view, size, bw, len(box), x, y, a)
				}
			}
			if view == "leave" {
				rows := strings.Split(ansi.Strip(m.Frame()), "\n")
				if n := strings.Count(strings.Join(rows, "\n"), "y leave · esc stay"); n != 2 {
					t.Errorf("%v: the keys show %d times, want 2", size, n)
				}
			}
		}
	}
}

// The board alone has the names and the clocks in one row, and at last the clocks alone.
func TestClocksInOneRow(t *testing.T) {
	isolate(t)
	for w, want := range map[int]string{
		34: "▸ Ada  6:42            Grace  6:11 ",
		15: "▸ 6:42   6:11 ",
	} {
		m := demo(Options{}, 36, 9, "start")
		want = strings.Join(strings.Fields(want), " ")
		if got := m.clocks(w); strings.Join(strings.Fields(got), " ") != want || ansi.StringWidth(got) != w {
			t.Errorf("%d cells: %q, want %q", w, got, want)
		}
	}
}

func frameSizes() [][2]int {
	out := [][2]int{{130, 65}, {100, 30}, {80, 24}, {60, 20}, {60, 40}, {40, 12}, {20, 9}, {10, 4}, {1, 1}, {300, 90}, {16, 8}, {17, 8}, {18, 9}}
	for w := 5; w < 150; w += 13 {
		for h := 3; h < 60; h += 5 {
			out = append(out, [2]int{w, h})
		}
	}
	return out
}

func checkFrames(t *testing.T, o Options) {
	t.Helper()
	for _, v := range Views {
		for _, s := range frameSizes() {
			rows := strings.Split(Frame(o, s[0], s[1], v), "\n")
			if len(rows) != s[1] {
				t.Fatalf("%s at %v has %d rows", v, s, len(rows))
			}
			for y, r := range rows {
				if n := ansi.StringWidth(r); n != s[0] {
					t.Fatalf("%s at %v: row %d has %d cells: %q", v, s, y, n, r)
				}
			}
		}
	}
}

func TestFramesAreExact(t *testing.T) {
	isolate(t)
	t.Run("plain", func(t *testing.T) { checkFrames(t, Options{}) })
	t.Run("colour", func(t *testing.T) {
		colour(t)
		checkFrames(t, Options{Animations: true, At: 120 * time.Millisecond})
	})
}

func TestWideNamesAreExact(t *testing.T) {
	isolate(t)
	wide := strings.Repeat("漢", 24)
	s := demoSnapshot(demoGame)
	s.Seats[0].Name, s.Seats[1].Name = wide, strings.Repeat("👩\u200d🚀", 8)
	s.Chat = append(s.Chat, match.ChatLine{From: wide, Text: strings.Repeat("漢", 200)})
	l := demoLobby(match.LobbyRound)
	for i := range l.Players {
		l.Players[i].Name = wide
	}
	l.Pairings[1][0].White, l.Pairings[1][0].Black = wide, wide
	for _, size := range frameSizes() {
		for _, u := range []match.Update{{Snap: s, You: match.You{Name: wide, Color: "white", Role: match.RolePlayer}},
			{Lobby: l, You: match.You{Name: wide, InLobby: true}}} {
			for _, d := range []dialog{noDialog, askLeave} {
				m := newModel(Options{Title: wide}, func() time.Time { return demoNow })
				m.w, m.h = size[0], size[1]
				m.apply(u)
				m.dialog = d
				rows := strings.Split(m.Frame(), "\n")
				for y, r := range rows {
					if n := ansi.StringWidth(r); n != size[0] || len(rows) != size[1] {
						t.Fatalf("%v: row %d of %d has %d cells: %q", size, y, len(rows), n, r)
					}
				}
			}
		}
	}
}

// With the animations off a frame says what the moving one says at its end.
func TestStillFrameIsTheLastOne(t *testing.T) {
	isolate(t)
	for _, v := range []string{"game", "check", "over", "history", "winner"} {
		still := Frame(Options{At: 10 * time.Second}, 100, 30, v)
		moved := Frame(Options{At: 10 * time.Second, Animations: true}, 100, 30, v)
		if still != moved {
			t.Errorf("%s differs:\n%s\n%s", v, still, moved)
		}
	}
}

func TestTicksOnlyWhileSomethingMoves(t *testing.T) {
	isolate(t)
	s := demoSnapshot(demoGame)
	s.TC, s.ClockRunning = match.Resolve("untimed", ""), false
	you := match.You{Name: "Kim", Role: match.RoleSpectator}
	now := demoNow
	m := newModel(Options{Animations: true}, func() time.Time { return now })
	m.apply(match.Update{Snap: s, You: you})
	if d := m.interval(); d != 0 {
		t.Fatalf("a still untimed game ticks every %v", d)
	}
	more := *s
	more.Moves = append(slices.Clone(s.Moves), "c5f2")
	m.apply(match.Update{Snap: &more, You: you})
	if d := m.interval(); d != 33*time.Millisecond {
		t.Fatalf("a move ticks every %v", d)
	}
	now = now.Add(5 * time.Second)
	m.now = now
	m.anims = board.Prune(m.anims, m.elapsed())
	if d := m.interval(); d != breathTick { // Bxf2 gives check
		t.Fatalf("a check ticks every %v", d)
	}
	m.blurred = true
	if d := m.interval(); d != 0 {
		t.Fatalf("a window in the background ticks every %v", d)
	}
}

// The largest board goes with a panel, and a small terminal keeps the board.
func TestPlan(t *testing.T) {
	isolate(t)
	colour(t)
	for _, c := range []struct{ w, h, rows int }{{130, 65, 6}, {100, 30, 3}, {80, 24, 2}, {60, 20, 2}, {60, 40, 3}, {40, 12, 1}, {20, 9, 1}} {
		p := planFor(c.w, c.h, board.Auto)
		if got := board.Fit(p.board.W, p.board.H, board.Auto, true).SqH; got != c.rows {
			t.Errorf("%dx%d has squares of %d rows, want %d", c.w, c.h, got, c.rows)
		}
	}
	if !planFor(10, 4, board.Auto).small {
		t.Error("10x4 is not too small")
	}
}

// The real program: it draws, takes a key and gives the terminal back.
func TestRun(t *testing.T) {
	isolate(t)
	ui.InitColorNoQuery(true)
	c := &fakeConn{ch: make(chan match.Update, 1)}
	c.ch <- match.Update{Snap: demoSnapshot(demoGame), You: match.You{Name: "Kim", Role: match.RoleSpectator}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	in, press := io.Pipe()
	var out strings.Builder
	go func() {
		time.Sleep(500 * time.Millisecond)
		press.Write([]byte("q"))
	}()
	o, err := run(Options{Conn: c}, tui.Session{In: in, Out: &out, Ctx: ctx, TTY: true, Width: 100, Height: 30})
	if err != nil || !c.closed || o.Snap == nil {
		t.Fatalf("err %v, closed %v, outcome %+v", err, c.closed, o)
	}
	if !strings.Contains(out.String(), "Grace") {
		t.Fatal("nothing was drawn")
	}
}
