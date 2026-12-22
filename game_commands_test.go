// The commands of the game, through the dispatcher: what each one does without a terminal, and
// a game between `host` and `join` with the screens replaced by a player that types moves.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/kit/tool"
	"tailchess/internal/match"
	"tailchess/internal/session"
	"tailchess/internal/store"
	"tailchess/internal/tui/game"
	"tailchess/internal/tui/menu"
)

// screens replaces the two full screens, and says that there is a terminal for them.
func screens(t *testing.T, play func(game.Options) (game.Outcome, error)) {
	t.Helper()
	oldGame, oldProgram, oldFull := session.RunGame, session.RunProgram, session.FullScreen
	t.Cleanup(func() { session.RunGame, session.RunProgram, session.FullScreen = oldGame, oldProgram, oldFull })
	session.RunGame, session.FullScreen = play, func() bool { return true }
	session.RunProgram = func(context.Context, tea.Model) error { return nil }
}

// scratchGames gives a test a data directory of its own and a free port.
func scratchGames(t *testing.T) {
	t.Helper()
	t.Setenv(tool.Env("DATA_DIR"), t.TempDir())
	t.Setenv(tool.Env("LISTEN"), "127.0.0.1:0")
}

func atTerminal(args ...string) runResult {
	var out, errb bytes.Buffer
	code := cli.Run(args, app.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Terminal: true})
	return runResult{code, out.String(), errb.String()}
}

// next is the first update that ok accepts, or false when none came.
func next(c match.Conn, ok func(match.Snapshot) bool) bool {
	timeout := time.After(20 * time.Second)
	for {
		select {
		case u, open := <-c.Updates():
			if !open {
				return false
			}
			if u.Snap != nil && ok(*u.Snap) {
				return true
			}
		case <-timeout:
			return false
		}
	}
}

func TestFullScreenCommandsNeedATerminal(t *testing.T) {
	for _, args := range [][]string{{"play"}, {"host"}, {"join", "box"}, {"solo"}} {
		r := runTool(t, args...)
		if r.code != app.ExitUsage || !strings.Contains(r.stderr, "needs a terminal") || r.stdout != "" {
			t.Errorf("%v: exit %d\n%s%s", args, r.code, r.stdout, r.stderr)
		}
	}
	for _, args := range [][]string{{"host", "--time", "soon"}, {"join"}, {"join", "a b"}, {"solo", "--level", "9"}, {"play", "x"},
		{"serve", "--mode", "x"}, {"ls", "--port", "x"}, {"keys", "x"}, {"games", "x"}, {"games", "export"}, {"frame", "nosuch"},
		{"frame", "game", "--width", "0"}} {
		if r := atTerminal(args...); r.code != app.ExitUsage {
			t.Errorf("%v: exit %d, want %d\n%s", args, r.code, app.ExitUsage, r.stderr)
		}
	}
}

func TestABareRunOpensTheLauncher(t *testing.T) {
	screens(t, nil)
	opened := false
	session.RunProgram = func(context.Context, tea.Model) error { opened = true; return nil }
	if r := atTerminal(); r.code != 0 || !opened {
		t.Errorf("exit %d, launcher opened: %v\n%s", r.code, opened, r.stderr)
	}
}

func TestHostAndJoinPlayAGame(t *testing.T) {
	scratchGames(t)
	addr := make(chan string, 1)
	seen := make(chan bool, 2)
	screens(t, func(o game.Options) (game.Outcome, error) {
		defer func() { _ = o.Conn.Close() }()
		if o.Join != "" { // the host has the command that a friend types
			addr <- strings.TrimPrefix(o.Join, "tchess join ")
			next(o.Conn, func(s match.Snapshot) bool { return s.Phase == match.PhasePlaying })
			_ = o.Conn.Do(match.Move("e2e4"))
			seen <- next(o.Conn, func(s match.Snapshot) bool { return len(s.Moves) == 2 && s.Moves[1] == "c7c5" })
			return game.Outcome{Notice: "host left"}, nil
		}
		seen <- next(o.Conn, func(s match.Snapshot) bool { return len(s.Moves) == 1 && s.Moves[0] == "e2e4" })
		_ = o.Conn.Do(match.Move("c7c5"))
		next(o.Conn, func(s match.Snapshot) bool { return len(s.Moves) == 2 })
		return game.Outcome{Notice: "guest left"}, nil
	})
	// A run of the dispatcher owns the ui modes of the process, so the guest does not use it.
	var host runResult
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		host = atTerminal("host", "--color", "white", "--name", "Ada")
	}()
	guestCtx := app.New(nil, app.IO{Stdin: strings.NewReader(""), Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Terminal: true}, app.Flags{}, nil) //nolint:staticcheck // New takes nil for the background
	guestCtx.Command = "join"
	select {
	case a := <-addr:
		if code := cli.Table.Lookup("join").Run(guestCtx, []string{a, "--name", "Bob"}); code != 0 {
			t.Errorf("join: exit %d", code)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the host did not open a game")
	}
	wg.Wait()
	if !<-seen || !<-seen {
		t.Error("a move did not reach the other side")
	}
	if host.code != 0 || !strings.Contains(host.stdout, "host left") || !strings.Contains(host.stdout, "tchess host --resume ") {
		t.Fatalf("host: exit %d\n%s%s", host.code, host.stdout, host.stderr)
	}

	// The game that the host left is in the list, prints as PGN, and goes only with --yes.
	var doc struct {
		Games []struct{ ID, White, Black string }
	}
	if err := json.Unmarshal([]byte(runTool(t, "games", "--json").stdout), &doc); err != nil || len(doc.Games) != 1 ||
		doc.Games[0].White != "Ada" || doc.Games[0].Black != "Bob" {
		t.Fatalf("games: %+v, %v", doc, err)
	}
	id := doc.Games[0].ID
	if r := runTool(t, "games"); !strings.Contains(r.stdout, "Ada vs Bob") {
		t.Errorf("games:\n%s", r.stdout)
	}
	if r := runTool(t, "games", "export", id[:8]); r.code != 0 || !strings.Contains(r.stdout, "1. e4 c5") {
		t.Errorf("export: exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if r := runTool(t, "games", "delete", id); r.code != app.ExitUsage {
		t.Errorf("delete without --yes: exit %d", r.code)
	}
	if r := runTool(t, "games", "delete", id, "--yes"); r.code != 0 {
		t.Errorf("delete: exit %d\n%s", r.code, r.stderr)
	}
	if r := runTool(t, "games", "export", id); r.code != app.ExitFailure {
		t.Errorf("export of a deleted game: exit %d", r.code)
	}
}

// The list of the saved games says check, checkmate and stalemate, in prose and in JSON.
func TestGamesSaysCheckAndTheEnd(t *testing.T) {
	for _, c := range []struct {
		moves, prose string
		check        bool
	}{
		{"e4 e5", "move 2, white to move", false},
		{"e4 f5 Qh5", "move 2, black to move, black is in check", true},
		{"e4 e5 d4 Bb4", "move 3, white to move, white is in check", true},
		{"f3 e5 g4 Qh4", "0-1 checkmate", false},
		{"e4 f6 d4 g5 Qh5", "1-0 checkmate", false},
		{"e3 a5 Qh5 Ra6 Qxa5 h5 h4 Rah6 Qxc7 f6 Qxd7+ Kf7 Qxb7 Qd3 Qxb8 Qh7 Qxc8 Kg6 Qe6", "1/2-1/2 stalemate", false},
	} {
		scratchGames(t)
		now := time.Now()
		r, err := match.NewRoom(match.Config{ID: "game1", HostColor: "white", Created: now})
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"Ada", "Bob"} {
			if _, _, err := r.Join(now, match.JoinRequest{Name: name, Role: match.RolePlayer}); err != nil {
				t.Fatal(err)
			}
		}
		for i, m := range strings.Fields(c.moves) {
			if err := r.Do(now, r.Snapshot(now).Seats[i%2].ID, match.Move(m)); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.Default().Save(r.State(now)); err != nil {
			t.Fatal(err)
		}
		out := runTool(t, "games").stdout
		if !strings.Contains(out, c.prose) || !c.check && strings.Contains(out, "in check") {
			t.Errorf("%s: want %q in\n%s", c.moves, c.prose, out)
		}
		var doc struct {
			Games []struct{ InCheck *bool }
		}
		if err := json.Unmarshal([]byte(runTool(t, "games", "--json").stdout), &doc); err != nil || len(doc.Games) != 1 ||
			doc.Games[0].InCheck == nil || *doc.Games[0].InCheck != c.check {
			t.Errorf("%s: %+v, %v", c.moves, doc, err)
		}
	}
}

func TestSoloPlaysTheComputer(t *testing.T) {
	scratchGames(t)
	screens(t, func(o game.Options) (game.Outcome, error) {
		defer func() { _ = o.Conn.Close() }()
		_ = o.Conn.Do(match.Move("d2d4"))
		if !next(o.Conn, func(s match.Snapshot) bool { return len(s.Moves) == 2 }) {
			return game.Outcome{Bad: true, Notice: "no answer"}, nil
		}
		return game.Outcome{Quit: true}, nil
	})
	r := atTerminal("solo", "--level", "1", "--color", "white")
	if r.code != app.ExitInterrupted || !strings.Contains(r.stdout, "tchess solo --resume ") {
		t.Errorf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
}

// lines is a writer that a test reads while the command runs.
type lines struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func TestServeRunsUntilASignal(t *testing.T) {
	scratchGames(t)
	var out lines
	done := make(chan int, 1)
	go func() {
		done <- cli.Run([]string{"serve", "--time", "3+2"}, app.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &lines{}})
	}()
	for end := time.Now().Add(20 * time.Second); !strings.Contains(out.String(), "to join: tchess join "); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("serve did not start:\n%s", out.String())
		}
	}
	// The dispatcher has its handler installed before the command runs, so this ends only serve.
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if s := out.String(); code != 0 || !strings.Contains(s, "blitz 3+2") || !strings.Contains(s, "stopped") {
			t.Errorf("exit %d\n%s", code, s)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not stop")
	}
}

func TestLsSaysWhyTheListIsShort(t *testing.T) {
	r := runTool(t, "ls", "--port", "1024")
	if r.code != 0 || !strings.Contains(r.stdout, "no game on port 1024") || !strings.Contains(r.stdout, "tailscale") {
		t.Errorf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
}

func TestKeysAreThoseOfTheLauncher(t *testing.T) {
	r := runTool(t, "keys")
	for _, k := range append(append([]menu.KeyRow{}, menu.GameKeys...), menu.LobbyKeys...) {
		if !strings.Contains(r.stdout, k.Does) {
			t.Errorf("keys does not say %q", k.Does)
		}
	}
}

func TestFrameIsExactlyTheSize(t *testing.T) {
	views := strings.Fields(runTool(t, "frame").stdout)
	if want := len(game.Views) + len(menu.Views); len(views) != want {
		t.Fatalf("%d views, want %d", len(views), want)
	}
	for _, v := range views {
		r := runTool(t, "frame", v, "--width", "90", "--height", "28")
		rows := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
		if r.code != 0 || len(rows) != 28 {
			t.Errorf("%s: exit %d, %d rows\n%s", v, r.code, len(rows), r.stderr)
			continue
		}
		for i, row := range rows {
			if w := ansi.StringWidth(row); w > 90 {
				t.Errorf("%s: row %d is %d wide", v, i, w)
			}
		}
	}
}

func TestNoAnimIsTheSettingForOneRun(t *testing.T) {
	r := runTool(t, "config", "get", "animations", "--no-anim")
	if r.code != 0 || !strings.Contains(r.stdout, "off") {
		t.Errorf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if r := runTool(t, "config", "show", "--no-anim", "--json"); !strings.Contains(r.stdout, `"--no-anim"`) {
		t.Errorf("config show does not name the flag:\n%s", r.stdout)
	}
}

func TestPurgeAllRemovesTheGames(t *testing.T) {
	scratchGames(t)
	dir := filepath.Join(os.Getenv(tool.Env("DATA_DIR")), "games")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if r := runTool(t, "purge", "--yes"); r.code != 0 {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("purge without --all removed the games: %v", err)
	}
	if r := runTool(t, "purge", "--all", "--yes"); r.code != 0 {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("purge --all kept the games: %v", err)
	}
}
