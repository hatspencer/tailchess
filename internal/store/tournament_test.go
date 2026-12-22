package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tailchess/internal/match"
	"tailchess/internal/tourney"
)

func TestTournaments(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "games"))
	if list, err := s.ListTournaments(); err != nil || list != nil {
		t.Fatalf("%v, %v", list, err)
	}
	at := t0
	d, err := tourney.NewDirector(tourney.Options{ID: "cup", HostName: "dan", Format: tourney.RoundRobin, Bots: 2,
		TC: match.Resolve("blitz", "5+3"), Now: func() time.Time { return at },
		BotDelay: func(int) time.Duration { return time.Hour },
		OnGame:   func(g match.State) { must(t, s.Save(g)) },
		OnChange: func(st tourney.DirectorState) { must(t, s.SaveTournament(st)) }})
	must(t, err)
	c, err := d.Attach(match.JoinRequest{Name: "dan", Role: match.RolePlayer})
	must(t, err)
	must(t, c.Do(match.Do(match.OpLobbyStart)))
	// The first seed has the bye of round 1, so dan watches the computers.
	must(t, c.Do(match.LobbyWatch("cupr01b01")))
	must(t, d.Close())

	list, err := s.ListTournaments()
	must(t, err)
	want := []Tournament{{ID: "cup", Name: "dan's tournament", Host: "dan", Format: "roundrobin", Mode: "blitz 5+3", Players: 3,
		Phase: match.LobbyRound, Round: 1, Rounds: 3, Updated: t0}}
	if !reflect.DeepEqual(list, want) {
		t.Errorf("got %+v", list)
	}
	state, err := s.LoadTournament("cup")
	must(t, err)
	if len(state.Games) != 1 || state.HostToken != d.HostToken() {
		t.Errorf("got %+v", state)
	}
	if info, err := os.Stat(filepath.Join(s.dir, "tournaments", "cup.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info, err)
	}
	if got := ids(t, s); got != "" {
		t.Errorf("the tournament is in the list of games: %s", got)
	}

	// A damaged file is listed with its error, and not loaded.
	must(t, os.WriteFile(filepath.Join(s.dir, "tournaments", "bad.json"), []byte(`{"id":"bad"}`), 0o600))
	list, err = s.ListTournaments()
	must(t, err)
	if len(list) != 2 || list[0].ID != "bad" || list[0].Err == nil {
		t.Errorf("got %+v", list)
	}
	if _, err := s.LoadTournament("bad"); err == nil {
		t.Error("a damaged file was loaded")
	}
	must(t, s.DeleteTournament("bad"))
	must(t, s.DeleteTournament("cup"))
	for _, err := range []error{s.DeleteTournament("cup"), second(s.LoadTournament("cup"))} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("got %v", err)
		}
	}
	for _, err := range []error{s.DeleteTournament("../x"), second(s.LoadTournament("a-1")), s.SaveTournament(tourney.DirectorState{ID: "/"})} {
		if !errors.Is(err, ErrBadID) {
			t.Errorf("got %v", err)
		}
	}
}

func second(_ tourney.DirectorState, err error) error { return err }

// A finished game of a tournament is a saved game like any other.
func TestTournamentGameInArchive(t *testing.T) {
	s := Open(t.TempDir())
	at := t0
	saved := make(chan match.State, 1)
	d, err := tourney.NewDirector(tourney.Options{ID: "cup", Format: tourney.Knockout, Bots: 2, Now: func() time.Time { return at },
		BotDelay: func(int) time.Duration { return time.Hour },
		OnGame: func(g match.State) {
			must(t, s.Save(g))
			saved <- g
		}})
	must(t, err)
	defer func() { _ = d.Close() }()
	c, err := d.Attach(match.JoinRequest{Name: "dan", Role: match.RolePlayer})
	must(t, err)
	eva, err := d.Attach(match.JoinRequest{Name: "eva", Role: match.RolePlayer})
	must(t, err)
	must(t, c.Do(match.Do(match.OpLobbyStart)))
	must(t, eva.Do(match.Do(match.OpResign)))
	g := <-saved
	if pgn, err := s.PGN(g.GameID()); err != nil || pgn == "" {
		t.Errorf("%q, %v", pgn, err)
	}
	if got := ids(t, s); got != g.ID {
		t.Errorf("got %q", got)
	}
}
