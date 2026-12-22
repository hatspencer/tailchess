package session

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"tailchess/internal/app"
	"tailchess/internal/highlights"
	"tailchess/internal/match"
	"tailchess/internal/store"
)

// saveOpera saves a finished game of 33 plies.
func saveOpera(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile("../../cmd/highlights/testdata/0opera1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Dir()+"/0opera1.json", b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func search(t *testing.T, find func(context.Context, match.State, highlights.Options) ([]highlights.Moment, error)) {
	t.Helper()
	old := FindHighlights
	t.Cleanup(func() { FindHighlights = old })
	FindHighlights = find
}

func inReel(text string) func(*desk) bool {
	return func(d *desk) bool { return d.reel != nil && strings.Contains(picture(d), text) }
}

// openReel goes to the list of saved games and opens the reel of the first one.
func openReel() []step {
	return []step{
		{what: "the menu", when: inMenu("Saved games"), keys: "down down down down down enter"},
		{what: "the list", when: inMenu("h highlights"), keys: "h"},
	}
}

func TestAReelOpensInsideTheLauncher(t *testing.T) {
	setup(t)
	saveOpera(t)
	search(t, func(_ context.Context, s match.State, o highlights.Options) ([]highlights.Moment, error) {
		return []highlights.Moment{{Ply: 32, Lead: 1, SAN: "Rd8#", Number: "17.", Note: "Checkmate"}}, nil
	})
	code, d, screen, programs := play(t, context.Background(), launcherConfig(), append(openReel(),
		step{what: "the reel", when: inReel("The best move"), keys: "right"},
		step{what: "the moment", when: inReel("17. Rd8#"), keys: "esc"},
		step{what: "the launcher", when: inMenu("Host a game"), keys: "q"})...)
	if code != app.ExitOK || programs != 1 || d.reel != nil {
		t.Errorf("exit %d after %d programs, reel %v", code, programs, d.reel != nil)
	}
	if in := strings.Count(screen, "\x1b[?1049h"); in != 1 {
		t.Errorf("the terminal entered the alternate screen %d times", in)
	}

	code, _, _, _ = play(t, context.Background(), launcherConfig(), append(openReel(),
		step{what: "the reel", when: inReel("The best move"), keys: "ctrl+c"})...)
	if code != app.ExitInterrupted {
		t.Errorf("ctrl+c gives exit %d", code)
	}
}

func TestAnErrorOfAReelIsANotice(t *testing.T) {
	setup(t)
	saveOpera(t)
	search(t, func(context.Context, match.State, highlights.Options) ([]highlights.Moment, error) {
		return nil, errors.New("the search broke")
	})
	code, _, _, _ := play(t, context.Background(), launcherConfig(), append(openReel(),
		step{what: "the notice", when: inMenu("the search broke"), keys: "q"})...)
	if code != app.ExitOK {
		t.Errorf("exit %d", code)
	}
}

// A game of which only the PGN is left has a reel too, with its players and its day.
func TestSavedGameFromTheArchive(t *testing.T) {
	setup(t)
	saveOpera(t)
	s := store.Default()
	state, err := s.Load("0opera1")
	if err != nil {
		t.Fatal(err)
	}
	pgn, err := store.PGN(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Dir()+"/0opera1-1.pgn", []byte(pgn), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.Dir() + "/0opera1.json"); err != nil {
		t.Fatal(err)
	}
	id, snap, err := SavedGame("0op")
	if err != nil {
		t.Fatal(err)
	}
	if id != "0opera1-1" || len(snap.Moves) != 33 || snap.Seats[0].Name != "Ada" || snap.StartedAt.Format("2006-01-02") != "2026-12-20" {
		t.Errorf("%s with %d moves, white %q, day %v", id, len(snap.Moves), snap.Seats[0].Name, snap.StartedAt)
	}
}
