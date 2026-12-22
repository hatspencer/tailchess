package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/kit/tool"
	"tailchess/internal/match"
)

var t0 = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// game is a room in which dan (white, the host) and eva have made the moves.
func game(t *testing.T, id string, at time.Time, moves ...string) *match.Room {
	t.Helper()
	r, err := match.NewRoom(match.Config{ID: id, Site: "box", TC: match.Resolve("rapid", "10+5"), HostColor: "white", Created: at})
	must(t, err)
	for _, name := range []string{"dan", "eva"} {
		_, _, err := r.Join(at, match.JoinRequest{Name: name, Role: match.RolePlayer})
		must(t, err)
	}
	for i, m := range moves {
		do(t, r, at, i%2, match.Move(m))
	}
	return r
}

// do runs a command of the player with that colour.
func do(t *testing.T, r *match.Room, at time.Time, color int, cmd match.Command) {
	t.Helper()
	must(t, r.Do(at, r.Snapshot(at).Seats[color].ID, cmd))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func ids(t *testing.T, s *Store) string {
	t.Helper()
	list, err := s.List()
	must(t, err)
	var out []string
	for _, e := range list {
		out = append(out, e.ID)
	}
	return strings.Join(out, " ")
}

func TestDir(t *testing.T) {
	t.Setenv("HOME", "/h")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv(tool.Env("DATA_DIR"), "")
	if got, want := Dir(), filepath.Join("/h/.local/share", tool.Name(), "games"); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	t.Setenv("XDG_DATA_HOME", "/x")
	if got, want := Dir(), filepath.Join("/x", tool.Name(), "games"); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	t.Setenv(tool.Env("DATA_DIR"), "/d")
	if got := Default().dir; got != "/d/games" {
		t.Errorf("got %s", got)
	}
}

func TestNewID(t *testing.T) {
	a, b := NewID(t0), NewID(t0.Add(time.Second))
	if !match.ValidID(a) || len(a) != 11 || a >= b || a == NewID(t0) {
		t.Errorf("%s, %s", a, b)
	}
}

func TestSaveLoadList(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "games")
	s := Open(dir)
	if got := ids(t, s); got != "" {
		t.Errorf("an empty store lists %s", got)
	}
	open := game(t, "aaa1", t0, "e4", "e5", "Nf3")
	must(t, s.Save(open.State(t0)))
	mate := game(t, "bbb1", t0.Add(time.Hour), "f3", "e5", "g4", "Qh4")
	must(t, s.Save(mate.State(t0)))

	got, err := s.Load("aaa1")
	must(t, err)
	if want := open.State(t0); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	list, err := s.List()
	must(t, err)
	want := []Entry{
		{ID: "bbb1", White: "dan", Black: "eva", Host: "dan", Opponent: "eva", Mode: "rapid 10+5", Ply: 4, Result: "0-1", Reason: "checkmate", Finished: true, Updated: t0.Add(time.Hour)},
		{ID: "aaa1", White: "dan", Black: "eva", Host: "dan", Opponent: "eva", Mode: "rapid 10+5", Ply: 3, Turn: "black", Result: "*", Updated: t0},
	}
	if !reflect.DeepEqual(list, want) {
		t.Errorf("got %+v\nwant %+v", list, want)
	}
	for name, mode := range map[string]os.FileMode{"": 0o700, "aaa1.json": 0o600, "bbb1-1.pgn": 0o600} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%q: %v %v", name, info, err)
		}
	}
	must(t, s.Delete("bbb1"))
	if _, err := s.Load("bbb1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if err := s.Delete("bbb1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("left: %v", left)
	}
}

// The list says that the side to move is in check, and never that a finished game goes on.
func TestListSaysCheckAndTheEnd(t *testing.T) {
	loyd := strings.Fields("e3 a5 Qh5 Ra6 Qxa5 h5 h4 Rah6 Qxc7 f6 Qxd7+ Kf7 Qxb7 Qd3 Qxb8 Qh7 Qxc8 Kg6 Qe6")
	for _, c := range []struct {
		moves                []string
		turn, result, reason string
		check                bool
	}{
		{moves: []string{"e4", "e5"}, turn: "white", result: "*"},
		{moves: []string{"e4", "f5", "Qh5+"}, turn: "black", result: "*", check: true},
		{moves: []string{"e4", "e5", "d4", "Bb4+"}, turn: "white", result: "*", check: true},
		{moves: []string{"f3", "e5", "g4", "Qh4#"}, result: "0-1", reason: "checkmate"},
		{moves: []string{"e4", "f6", "d4", "g5", "Qh5#"}, result: "1-0", reason: "checkmate"},
		{moves: loyd, result: "1/2-1/2", reason: "stalemate"},
	} {
		s := Open(t.TempDir())
		must(t, s.Save(game(t, "eee1", t0, c.moves...).State(t0)))
		list, err := s.List()
		must(t, err)
		e := list[0]
		if e.Turn != c.turn || e.InCheck != c.check || e.Result != c.result || e.Reason != c.reason || e.Finished != (c.reason != "") {
			t.Errorf("%v: %+v", c.moves, e)
		}
	}
}

func TestPGN(t *testing.T) {
	s := Open(t.TempDir())
	r := game(t, "ccc1", t0, "e4", "e5")
	must(t, s.Save(r.State(t0)))
	check := func(id string, plies int, want map[string]string) {
		t.Helper()
		text, err := s.PGN(id)
		must(t, err)
		g, tags, err := chess.ParsePGN(text)
		must(t, err)
		if g.Ply() != plies {
			t.Errorf("%s: %d plies", id, g.Ply())
		}
		for name, value := range want {
			if got := tags.Get(name); got != value {
				t.Errorf("%s: %s is %q, want %q", id, name, got, value)
			}
		}
	}
	check("ccc1", 2, map[string]string{"Result": "*", "White": "dan", "Black": "eva", "Event": "tailchess", "Site": "box",
		"Date": t0.Local().Format("2006.01.02"), "Round": "1", "TimeControl": "600+5", "Termination": "unterminated"})
	do(t, r, t0, 0, match.Do(match.OpResign))
	must(t, s.Save(r.State(t0)))
	first := map[string]string{"Result": "0-1", "White": "dan", "Round": "1", "Termination": "normal", "Reason": "resignation"}
	check("ccc1", 2, first)
	check("ccc1-1", 2, first)
}

func TestRematchKeepsBothGames(t *testing.T) {
	s := Open(t.TempDir())
	r := game(t, "ddd1", t0, "e4", "e5")
	do(t, r, t0, 0, match.Do(match.OpResign))
	must(t, s.Save(r.State(t0)))
	if got := ids(t, s); got != "ddd1" {
		t.Errorf("a finished game is listed as %s", got)
	}
	do(t, r, t0, 0, match.Do(match.OpOfferRematch))
	do(t, r, t0, 1, match.Do(match.OpAcceptRematch))
	later := time.Now().Add(time.Hour) // the archive goes by the time of its file
	do(t, r, t0, 0, match.Say("again"))
	state := r.State(t0)
	state.Updated = later
	must(t, s.Save(state))
	list, err := s.List()
	must(t, err)
	if len(list) != 2 || list[0].ID != "ddd1" || list[1].ID != "ddd1-1" {
		t.Fatalf("%+v", list)
	}
	if e := list[1]; !e.Archived || !e.Finished || e.Result != "0-1" || e.White != "dan" || e.Ply != 2 || e.Mode != "rapid 10+5" || e.Reason != "resignation" {
		t.Errorf("%+v", e)
	}
	if _, err := s.Load("ddd1-1"); !errors.Is(err, ErrArchived) {
		t.Errorf("got %v", err)
	}
	if st, err := s.Load("ddd1-2"); err != nil || st.GameNo != 2 {
		t.Errorf("got %v", err)
	}
	if id, err := s.Resolve("dd"); err != nil || id != "ddd1" {
		t.Errorf("got %s, %v", id, err)
	}
	must(t, s.Delete("ddd1"))
	if got := ids(t, s); got != "ddd1-1" {
		t.Errorf("left: %s", got)
	}
	must(t, s.Delete("ddd1-1"))
	if got := ids(t, s); got != "" {
		t.Errorf("left: %s", got)
	}
}

func TestResolve(t *testing.T) {
	s := Open(t.TempDir())
	for _, id := range []string{"abc1", "abd1", "abd12"} {
		must(t, s.Save(game(t, id, t0).State(t0)))
	}
	for prefix, want := range map[string]string{"abc": "abc1", "abd1": "abd1", "abd12": "abd12"} {
		if got, err := s.Resolve(prefix); err != nil || got != want {
			t.Errorf("%s: %s, %v", prefix, got, err)
		}
	}
	for prefix, want := range map[string]error{"ab": ErrAmbiguous, "abd": ErrAmbiguous, "x": ErrNotFound, "": ErrBadID, "../": ErrBadID, "A": ErrBadID} {
		if _, err := s.Resolve(prefix); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", prefix, err, want)
		}
	}
}

func TestTraversal(t *testing.T) {
	dir := t.TempDir()
	s := Open(filepath.Join(dir, "games"))
	r := game(t, "eee1", t0)
	must(t, s.Save(r.State(t0)))
	outside := filepath.Join(dir, "x.json")
	must(t, os.WriteFile(outside, []byte("{}"), 0o600))
	for _, id := range []string{"../x", "..", "", ".", "/etc/passwd", "a/b", `a\b`, "a\x00", "eee1.json", "EEE1", "eee1-", "eee1-0", "eee1-01", "eee1-x", "eee1-1-1", "-1", strings.Repeat("a", 33)} {
		if _, err := s.Load(id); !errors.Is(err, ErrBadID) {
			t.Errorf("Load(%q): %v", id, err)
		}
		if _, err := s.PGN(id); !errors.Is(err, ErrBadID) {
			t.Errorf("PGN(%q): %v", id, err)
		}
		if err := s.Delete(id); !errors.Is(err, ErrBadID) {
			t.Errorf("Delete(%q): %v", id, err)
		}
		state := r.State(t0)
		state.ID = id
		if err := s.Save(state); !errors.Is(err, ErrBadID) {
			t.Errorf("Save(%q): %v", id, err)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error(err)
	}
}

func TestDamagedFiles(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	must(t, s.Save(game(t, "good1", t0, "e4").State(t0)))
	whole, err := os.ReadFile(filepath.Join(dir, "good1.json"))
	must(t, err)
	for name, content := range map[string]string{
		"bad1.json":   "",
		"bad2.json":   string(whole[:len(whole)/2]),
		"bad3.json":   string(whole), // the name of another game
		"bad4-1.pgn":  "[White \"x",
		"notes.txt":   "x",
		"no good.pgn": "x",
	} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	must(t, os.Mkdir(filepath.Join(dir, "bad5.json"), 0o700))
	list, err := s.List()
	must(t, err)
	bad := 0
	for _, e := range list {
		if e.Err != nil {
			bad++
		} else if e.ID != "good1" {
			t.Errorf("%+v", e)
		}
	}
	if bad != 5 || len(list) != 6 {
		t.Errorf("%d of %d are damaged", bad, len(list))
	}
	if _, err := s.Load("bad2"); err == nil {
		t.Error("a damaged file was loaded")
	}
	must(t, s.Delete("bad2"))
	must(t, s.Delete("bad4-1"))
}

func TestPrune(t *testing.T) {
	s := Open(t.TempDir())
	for i, id := range []string{"f1", "f2", "f3"} {
		r := game(t, id, t0.Add(time.Duration(i)*time.Hour), "e4")
		do(t, r, t0.Add(time.Duration(i)*time.Hour), 0, match.Do(match.OpResign))
		must(t, s.Save(r.State(t0)))
	}
	must(t, s.Save(game(t, "open", t0.Add(-time.Hour), "e4").State(t0.Add(-time.Hour))))
	if n, err := s.Prune(1); err != nil || n != 2 {
		t.Errorf("%d, %v", n, err)
	}
	if got := ids(t, s); got != "f3 open" {
		t.Errorf("left: %s", got)
	}
}
