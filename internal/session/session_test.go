package session

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/registry"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/store"
	"tailchess/internal/tourney"
)

// setup gives a test a home of its own, no tailscale, and a loopback port that is free.
func setup(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": home + "/config", "XDG_DATA_HOME": home + "/data",
		"XDG_STATE_HOME": home + "/state", "XDG_CACHE_HOME": home + "/cache", "NO_COLOR": "1",
		tool.Env("DATA_DIR"): "", tool.Env("SECRETS"): "file",
		tool.Env("TAILSCALE"): filepath.Join(home, "no-tailscale"), tool.Env("LISTEN"): "127.0.0.1:0"} {
		t.Setenv(k, v)
	}
	botDelay = func(int) time.Duration { return time.Millisecond }
	t.Cleanup(func() { botDelay = nil })
}

func cfg(values ...string) *config.Config {
	m := map[string]string{"name": "Ada"}
	for i := 0; i < len(values); i += 2 {
		m[values[i]] = values[i+1]
	}
	return config.Load("", m)
}

func testContext(in string, out io.Writer) *app.Context {
	return app.New(context.Background(), app.IO{Stdin: strings.NewReader(in), Stdout: out, Stderr: out, Terminal: true}, app.Flags{}, cfg())
}

// until reads updates up to one that ok accepts.
func until(t *testing.T, c match.Conn, what string, ok func(match.Update) bool) match.Update {
	t.Helper()
	timeout := time.After(20 * time.Second)
	for {
		select {
		case u, open := <-c.Updates():
			if !open {
				t.Fatalf("the connection ended before: %s", what)
			}
			if ok(u) {
				return u
			}
		case <-timeout:
			t.Fatalf("this did not come: %s", what)
		}
	}
}

func ply(n int) func(match.Update) bool {
	return func(u match.Update) bool { return u.Snap != nil && len(u.Snap.Moves) == n }
}

func do(t *testing.T, c match.Conn, cmd match.Command) {
	t.Helper()
	if err := c.Do(cmd); err != nil {
		t.Fatalf("%+v: %v", cmd, err)
	}
}

func hosted(t *testing.T, o HostOptions) *Table {
	t.Helper()
	h, err := Host(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return h
}

func joined(t *testing.T, name string, h *Table, watch bool) *Table {
	t.Helper()
	j, err := Join(context.Background(), cfg("name", name), h.Addrs[0], watch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j
}

func TestAMoveCrossesTheNetworkAndASavedGameContinues(t *testing.T) {
	setup(t)
	h := hosted(t, HostOptions{Cfg: cfg("color", "white")})
	j := joined(t, "Bob", h, false)
	if !strings.HasPrefix(h.Join, "tchess join 127.0.0.1:") {
		t.Errorf("the join command is %q", h.Join)
	}
	until(t, j.Conn, "the start", func(u match.Update) bool { return u.Snap != nil && u.Snap.Phase == match.PhasePlaying })
	do(t, h.Conn, match.Move("e2e4"))
	until(t, j.Conn, "the move of the host", ply(1))
	do(t, j.Conn, match.Move("e7e5"))
	until(t, h.Conn, "the answer", ply(2))
	id := h.ID
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if want := "tchess host --resume " + id; h.ResumeHint() != want {
		t.Errorf("hint %q, want %q", h.ResumeHint(), want)
	}

	// The start of the id is enough, and both get their side back.
	h = hosted(t, HostOptions{Cfg: cfg(), Resume: id[:9]})
	if u := until(t, h.Conn, "the saved game", ply(2)); u.You.Color != "white" {
		t.Errorf("the host is back as %q", u.You.Color)
	}
	j = joined(t, "Bob", h, false)
	if u := until(t, j.Conn, "the saved game", ply(2)); u.You.Color != "black" {
		t.Errorf("the guest is back as %q", u.You.Color)
	}
	until(t, h.Conn, "the restart", func(u match.Update) bool { return u.Snap != nil && u.Snap.Phase == match.PhasePlaying })
	do(t, h.Conn, match.Do(match.OpResign))
	until(t, j.Conn, "the end", func(u match.Update) bool { return u.Snap != nil && u.Snap.Phase == match.PhaseOver })
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if h.ResumeHint() != "" {
		t.Errorf("a finished game has the hint %q", h.ResumeHint())
	}
	if _, err := Host(context.Background(), HostOptions{Cfg: cfg(), Resume: id}); err == nil || !strings.Contains(err.Error(), "finished") {
		t.Errorf("a finished game was continued: %v", err)
	}
	r, err := Review(id)
	if err != nil {
		t.Fatal(err)
	}
	if s := until(t, r.Conn, "the review", ply(2)).Snap; s.Outcome == "" || s.Seats[0].Name != "Ada" || s.Phase != match.PhaseOver {
		t.Errorf("the review shows %+v", s)
	}
}

// A player whose program ended gets the seat back in a game that still runs.
func TestAPlayerComesBackToTheSeat(t *testing.T) {
	setup(t)
	h := hosted(t, HostOptions{Cfg: cfg("color", "white")})
	j := joined(t, "Bob", h, false)
	until(t, j.Conn, "a seat", func(u match.Update) bool { return u.You.Color == "black" && u.You.Token != "" })
	_ = j.Close()
	until(t, h.Conn, "the guest away", func(u match.Update) bool { return u.Snap != nil && !u.Snap.Seats[1].Connected })
	// Another address of the same machine is still the same game.
	h.Addrs[0] = strings.Replace(h.Addrs[0], "127.0.0.1", "localhost", 1)
	if u := until(t, joined(t, "Eve", h, false).Conn, "the seat again", func(u match.Update) bool { return u.Snap != nil }); u.You.Color != "black" {
		t.Errorf("with the token of the seat, the role is %+v", u.You)
	}
	if st, err := os.Stat(seatsFile()); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the seats file: %v, %v", st, err)
	}
	if u := until(t, joined(t, "Bob", h, true).Conn, "a view", func(u match.Update) bool { return u.Snap != nil }); u.You.Role != match.RoleSpectator {
		t.Errorf("--watch gave the role %q", u.You.Role)
	}
}

func TestSoloPlaysSavesAndContinues(t *testing.T) {
	setup(t)
	s, err := Solo(context.Background(), cfg("color", "white", "bot_level", "1", "format", "swiss"), "")
	if err != nil {
		t.Fatal(err)
	}
	do(t, s.Conn, match.Move("e2e4"))
	until(t, s.Conn, "the answer of the computer", ply(2))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if want := "tchess solo --resume " + s.ID; s.ResumeHint() != want {
		t.Errorf("hint %q, want %q", s.ResumeHint(), want)
	}
	again, err := Resume(context.Background(), cfg(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	if len(again.Addrs) > 0 {
		t.Errorf("a game against the computer listens on %v", again.Addrs)
	}
	until(t, again.Conn, "the saved game", ply(2))
	do(t, again.Conn, match.Move("d2d4"))
	until(t, again.Conn, "the computer again", ply(4))
}

func TestAutosaveOffWritesNothing(t *testing.T) {
	setup(t)
	s, err := Solo(context.Background(), cfg("color", "white", "bot_level", "1", "autosave", "off"), "")
	if err != nil {
		t.Fatal(err)
	}
	do(t, s.Conn, match.Move("e2e4"))
	until(t, s.Conn, "the answer", ply(2))
	if err := s.Close(); err != nil || s.ResumeHint() != "" {
		t.Errorf("%v, hint %q", err, s.ResumeHint())
	}
	if list, _ := SavedGames(); len(list) > 0 {
		t.Errorf("saved: %+v", list)
	}
}

func TestATournamentOfBotsReachesAWinner(t *testing.T) {
	setup(t)
	old := tuneDirector
	tuneDirector = func(o *tourney.Options) { o.Break, o.ResultTime = time.Millisecond, time.Millisecond }
	defer func() { tuneDirector = old }()

	h := hosted(t, HostOptions{Cfg: cfg("format", "knockout", "bots", "2", "bot_level", "1", "mode", "bullet", "time", "1+0")})
	j := joined(t, "Bob", h, true)
	until(t, h.Conn, "the lobby", func(u match.Update) bool { return u.Lobby != nil && len(u.Lobby.Players) == 3 })
	do(t, h.Conn, match.Do(match.OpLobbyStart))
	resigned := map[string]bool{}
	won := until(t, h.Conn, "a winner", func(u match.Update) bool {
		// The host gives up each game, so that the computers decide it.
		if s := u.Snap; s != nil && s.Phase == match.PhasePlaying && u.You.Color != "" && !resigned[s.ID] {
			resigned[s.ID] = h.Conn.Do(match.Do(match.OpResign)) == nil
		}
		return u.Lobby != nil && u.Lobby.Phase == match.LobbyOver
	})
	if won.Lobby.Winner == "" {
		t.Errorf("no winner: %+v", won.Lobby)
	}
	until(t, j.Conn, "the winner over the network", func(u match.Update) bool { return u.Lobby != nil && u.Lobby.Winner != "" })
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	list, err := store.Default().ListTournaments()
	if err != nil || len(list) != 1 || list[0].Winner != won.Lobby.Winner || h.ResumeHint() != "" {
		t.Fatalf("saved %+v, %v, hint %q", list, err, h.ResumeHint())
	}
	if saved, err := Find(store.Default(), h.ID[:8]); err != nil || !saved.Tournament {
		t.Errorf("the start of the id finds %+v, %v", saved, err)
	}
	r, err := Review(h.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	until(t, r.Conn, "the review", func(u match.Update) bool { return u.Lobby != nil && u.Lobby.Winner != "" })
}

func TestTheFlagsOfAGame(t *testing.T) {
	setup(t)
	flags := []registry.Flag{FlagMode, FlagTime, FlagColor, FlagPort, FlagFormat, FlagRounds, FlagBots, FlagBot, FlagLevel, FlagResume}
	read := func(line string) (HostOptions, error) {
		return HostFlags(testContext("", io.Discard), strings.Fields(line), flags)
	}
	for line, want := range map[string]string{
		"": "rapid 10+5", "--time 3+2": "blitz 3+2", "--time 7+1": "custom 7+1", "--mode bullet": "bullet 1+0",
		"--mode blitz --time 5+0": "blitz 5+0", "--mode custom --time 5+0": "custom 5+0",
	} {
		o, err := read(line)
		if err != nil {
			t.Errorf("%q: %v", line, err)
			continue
		}
		if tc := match.Resolve(o.Cfg.Mode(), o.Cfg.Time()); tc.Mode+" "+tc.Clock() != want {
			t.Errorf("%q is %s %s, want %s", line, tc.Mode, tc.Clock(), want)
		}
	}
	for _, line := range []string{"--mode blitz --time 10+5", "--mode untimed --time 10+5", "--mode chess960", "--time soon", "--bots 2",
		"--bot --format swiss", "--rounds 3", "--format knockout --rounds 3", "--resume x --time 3+2", "--resume=", "--port 0x", "--level 9", "box"} {
		var e *app.Error
		if _, err := read(line); !errors.As(err, &e) || e.Exit != app.ExitUsage {
			t.Errorf("%q: %v, want a usage error", line, err)
		}
	}
}

func TestUninstallKeepsOrRemovesTheGames(t *testing.T) {
	setup(t)
	oldPurge := purge
	defer func() { purge = oldPurge }()
	purge = func(_ *ui.Printer, in io.Reader) int { return app.ExitOK }

	dir := store.Dir()
	other := filepath.Join(filepath.Dir(dir), "other")
	for _, f := range []string{filepath.Join(dir, "a.json"), other} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if code := Uninstall(testContext("", io.Discard), false); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("a plain uninstall removed the games: %v", err)
	}
	if code := Uninstall(testContext("", io.Discard), true); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the games are still there: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a file that is not a game went too: %v", err)
	}
}
