package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tailchess/internal/kit/fsx"
	"tailchess/internal/match"
	"tailchess/internal/plain"
	"tailchess/internal/tourney"
)

// Tournament is one saved tournament in the list.
type Tournament struct {
	ID       string           `json:"id"`
	Name     string           `json:"name,omitempty"`
	Host     string           `json:"host,omitempty"`
	Format   string           `json:"format,omitempty"` // as in match.Formats
	Mode     string           `json:"mode,omitempty"`   // "rapid 10+5"
	Players  int              `json:"players"`          // the computer too
	Phase    match.LobbyPhase `json:"phase,omitempty"`
	Round    int              `json:"round"`
	Rounds   int              `json:"rounds"`
	Winner   string           `json:"winner,omitempty"`
	Finished bool             `json:"finished"`
	Updated  time.Time        `json:"updated"`
	Err      error            `json:"-"` // why the file cannot be read; then only ID and Updated are set
}

// tournaments is the store of the tournament files, <id>.json in a directory of their own: a
// tournament and a game can never be taken for each other.
func (s *Store) tournaments() *Store { return Open(filepath.Join(s.dir, "tournaments")) }

// SaveTournament writes the state of a tournament. Its finished games are saved with Save.
func (s *Store) SaveTournament(state tourney.DirectorState) error {
	if !match.ValidID(state.ID) {
		return badID(state.ID)
	}
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	t := s.tournaments()
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return err
	}
	return fsx.WriteFile(t.file(state.ID+".json"), b, 0o600)
}

// LoadTournament is the state of a tournament, checked: tourney.RestoreDirector accepts it.
func (s *Store) LoadTournament(id string) (tourney.DirectorState, error) {
	state, _, err := s.loadTournament(id)
	return state, err
}

func (s *Store) loadTournament(id string) (tourney.DirectorState, time.Time, error) {
	var state tourney.DirectorState
	if !match.ValidID(id) {
		return state, time.Time{}, badID(id)
	}
	b, at, err := s.tournaments().read(id + ".json")
	if err != nil {
		return state, at, err
	}
	if err := json.Unmarshal(b, &state); err != nil {
		return tourney.DirectorState{}, at, fmt.Errorf("saved tournament: %w", err)
	}
	if state.ID != id {
		return tourney.DirectorState{}, at, errors.New("saved tournament: the file has the name of another tournament")
	}
	if err := state.Check(); err != nil {
		return tourney.DirectorState{}, at, err
	}
	return state, at, nil
}

// ListTournaments is every saved tournament, the newest first. As in List, a damaged file is an
// entry with Err.
func (s *Store) ListTournaments() ([]Tournament, error) {
	files, err := os.ReadDir(s.tournaments().dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Tournament
	for _, f := range files {
		id, isState := strings.CutSuffix(f.Name(), ".json")
		if !isState || !match.ValidID(id) {
			continue
		}
		state, at, err := s.loadTournament(id)
		if errors.Is(err, ErrNotFound) { // deleted meanwhile
			continue
		}
		if err != nil {
			out = append(out, Tournament{ID: id, Updated: at, Err: err})
			continue
		}
		t := Tournament{ID: id, Name: plain.Chat(state.Name), Host: plain.Name(state.Host), Format: string(state.Config.Format),
			Mode: state.TC.String(), Players: len(state.Players), Updated: state.Updated}
		t.Phase, t.Round, t.Rounds, t.Winner = state.Progress()
		t.Finished = t.Phase == match.LobbyOver
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Tournament) int {
		return cmp.Or(b.Updated.Compare(a.Updated), cmp.Compare(b.ID, a.ID))
	})
	return out, nil
}

// DeleteTournament removes a tournament. Its finished games stay in the list of games.
func (s *Store) DeleteTournament(id string) error {
	if !match.ValidID(id) {
		return badID(id)
	}
	err := os.Remove(s.tournaments().file(id + ".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	return err
}
