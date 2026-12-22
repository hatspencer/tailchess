// Package store keeps games on disk. A room is one JSON file, <room>.json: its newest state,
// from which it can go on. Each finished game is also a PGN file, <room>-<number>.pgn, and
// stays when a rematch in the same room replaces the state. Thus one ID, "<room>" or
// "<room>-<number>", is one game in the list.
//
// The state files hold the tokens of the players' seats, so only the user can read them.
package store

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/kit/fsx"
	"tailchess/internal/kit/tool"
	"tailchess/internal/match"
	"tailchess/internal/plain"
)

// The errors of an ID that a person typed.
var (
	ErrNotFound  = errors.New("no saved game has that id")
	ErrAmbiguous = errors.New("more than one saved game has an id that starts like that")
	ErrBadID     = errors.New("not the id of a saved game")
	ErrArchived  = errors.New("that game is finished and only its moves are kept")
)

// maxFile is far more than the longest game takes.
const maxFile = 4 << 20

// Store is a directory of saved games. The directory is made on the first Save.
type Store struct{ dir string }

// Dir is where saved games go: games under $TCHESS_DATA_DIR, else under
// $XDG_DATA_HOME/tchess, else under ~/.local/share/tchess.
func Dir() string {
	if v := os.Getenv(tool.Env("DATA_DIR")); v != "" {
		return filepath.Join(v, "games")
	}
	base := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, tool.Name(), "games")
}

// Open is the store in dir.
func Open(dir string) *Store { return &Store{dir} }

// Default is the store in Dir.
func Default() *Store { return Open(Dir()) }

// Entry is one saved game in the list.
type Entry struct {
	ID       string    `json:"id"`
	White    string    `json:"white,omitempty"`
	Black    string    `json:"black,omitempty"`
	Host     string    `json:"host,omitempty"`     // the name of the host; "" in the archive
	Opponent string    `json:"opponent,omitempty"` // the other one; "" in the archive
	Mode     string    `json:"mode,omitempty"`     // "rapid 10+5"
	Ply      int       `json:"ply"`
	Turn     string    `json:"turn,omitempty"`     // "white" or "black"; "" when finished
	InCheck  bool      `json:"in_check,omitempty"` // the side to move is in check; false when finished
	Result   string    `json:"result"`             // as in PGN, "*" for no result
	Reason   string    `json:"reason,omitempty"`
	Finished bool      `json:"finished"`
	Archived bool      `json:"archived,omitempty"` // only the PGN is left: Load refuses it
	VsBot    bool      `json:"vs_bot,omitempty"`
	BotLevel int       `json:"bot_level,omitempty"`
	Updated  time.Time `json:"updated"`
	Err      error     `json:"-"` // why the file cannot be read; then only ID and Updated are set
}

const idLetters = "0123456789abcdefghjkmnpqrstvwxyz"

// NewID is an ID for a new room: 7 characters of time, so that IDs sort by age, and 4 random.
func NewID(now time.Time) string {
	var b [11]byte
	_, _ = rand.Read(b[7:]) // it never fails
	for i := range b[7:] {
		b[7+i] = idLetters[b[7+i]&31]
	}
	n := now.Unix()
	for i := 6; i >= 0; i-- {
		b[i] = idLetters[n&31]
		n >>= 5
	}
	return string(b[:])
}

// splitID reads "<room>" or "<room>-<number>"; the number is 0 for a room.
func splitID(id string) (room string, game int, err error) {
	room, number, archived := strings.Cut(id, "-")
	if archived {
		game, err = strconv.Atoi(number)
		if err != nil || game < 1 || strconv.Itoa(game) != number {
			return "", 0, badID(id)
		}
	}
	if !match.ValidID(room) {
		return "", 0, badID(id)
	}
	return room, game, nil
}

func badID(id string) error {
	id = plain.Chat(id)
	return fmt.Errorf("%q: %w", id, ErrBadID)
}

func (s *Store) file(name string) string { return filepath.Join(s.dir, name) }

// Save writes the state of a room, and the PGN of its game when that is over. A game that was
// aborted has no PGN.
func (s *Store) Save(state match.State) error {
	if !match.ValidID(state.ID) {
		return badID(state.ID)
	}
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if state.Over() && state.Result != chess.InProgress {
		pgn, err := PGN(state)
		if err != nil {
			return err
		}
		if err := fsx.WriteFile(s.file(state.GameID()+".pgn"), []byte(pgn), 0o600); err != nil {
			return err
		}
	}
	return fsx.WriteFile(s.file(state.ID+".json"), b, 0o600)
}

// read is the content of a regular file of a sane size.
func (s *Store) read(name string) ([]byte, time.Time, error) {
	path := s.file(name)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, time.Time{}, ErrNotFound
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		return nil, info.ModTime(), errors.New("not a saved game")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, info.ModTime(), err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxFile))
	return b, info.ModTime(), err
}

func (s *Store) load(room string) (match.State, time.Time, error) {
	b, at, err := s.read(room + ".json")
	if err != nil {
		return match.State{}, at, err
	}
	var state match.State
	if err := json.Unmarshal(b, &state); err != nil {
		return match.State{}, at, fmt.Errorf("saved game: %w", err)
	}
	if state.ID != room {
		return match.State{}, at, errors.New("saved game: the file has the name of another game")
	}
	r, err := match.Restore(state)
	if err != nil {
		return match.State{}, at, err
	}
	return r.State(state.Updated), at, nil // with its texts cleaned
}

// Load is the state of a room, checked: match.Restore accepts it.
func (s *Store) Load(id string) (match.State, error) {
	room, game, err := splitID(id)
	if err != nil {
		return match.State{}, err
	}
	state, _, err := s.load(room)
	switch {
	case game == 0:
		return state, err
	case err == nil && state.GameNo == game:
		return state, nil
	}
	if _, _, err := s.read(id + ".pgn"); err != nil {
		return match.State{}, err
	}
	return match.State{}, ErrArchived
}

// List is every saved game, the newest first. A damaged file does not fail the list: its entry
// has Err.
func (s *Store) List() ([]Entry, error) {
	files, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	current := map[string]bool{} // the PGN files of games that their room's state still shows
	for _, f := range files {
		room, isState := strings.CutSuffix(f.Name(), ".json")
		if !isState || !match.ValidID(room) {
			continue
		}
		state, at, err := s.load(room)
		if errors.Is(err, ErrNotFound) { // deleted meanwhile
			continue
		}
		if err != nil {
			out = append(out, Entry{ID: room, Result: "*", Updated: at, Err: err})
			continue
		}
		current[state.GameID()] = true
		out = append(out, entryOf(state))
	}
	for _, f := range files {
		id, isPGN := strings.CutSuffix(f.Name(), ".pgn")
		if !isPGN || current[id] {
			continue
		}
		if _, game, err := splitID(id); err != nil || game == 0 {
			continue
		}
		e, err := s.archived(id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int {
		return cmp.Or(b.Updated.Compare(a.Updated), cmp.Compare(b.ID, a.ID))
	})
	return out, nil
}

func entryOf(state match.State) Entry {
	host, _ := match.ParseColor(state.Host)
	e := Entry{ID: state.ID, White: state.Seats[chess.White].Name, Black: state.Seats[chess.Black].Name,
		Host: state.Seats[host].Name, Opponent: state.Seats[host.Other()].Name, Mode: state.TC.String(),
		Ply: len(state.Moves), Result: state.Result.String(), Reason: state.Reason.String(),
		Finished: state.Over(), Updated: state.Updated}
	if g, err := state.Game(); err == nil && !e.Finished {
		p := g.Position()
		e.Turn, e.InCheck = p.Turn.String(), p.InCheck()
	}
	for _, seat := range state.Seats {
		if seat.Bot > 0 {
			e.VsBot, e.BotLevel = true, seat.Bot
		}
	}
	return e
}

// archived is the entry of a game that only its PGN remembers.
func (s *Store) archived(id string) (Entry, error) {
	b, at, err := s.read(id + ".pgn")
	e := Entry{ID: id, Result: "*", Finished: true, Archived: true, Updated: at}
	if err != nil {
		e.Err = err
		return e, err
	}
	g, tags, err := chess.ParsePGN(string(b))
	if err != nil {
		e.Err = err
		return e, err
	}
	e.White, e.Black = plain.Name(tags.Get("White")), plain.Name(tags.Get("Black"))
	e.Mode, e.Reason = plain.Chat(tags.Get("Mode")), plain.Chat(tags.Get("Reason"))
	e.Result, e.Ply = plain.Chat(tags.Get("Result")), g.Ply()
	if n, err := strconv.Atoi(tags.Get("BotLevel")); err == nil && n > 0 {
		e.VsBot, e.BotLevel = true, n
	}
	return e, nil
}

// Delete removes one game: the state of a room with the PGN of its game, or a game from the
// archive. The other games of the room stay.
func (s *Store) Delete(id string) error {
	room, game, err := splitID(id)
	if err != nil {
		return err
	}
	state, _, loadErr := s.load(room)
	isCurrent := loadErr == nil && (game == 0 || game == state.GameNo)
	var names []string
	switch {
	case isCurrent:
		names = []string{state.GameID() + ".pgn", room + ".json"}
	case game == 0: // possibly damaged
		names = []string{room + ".json"}
	default:
		names = []string{id + ".pgn"}
	}
	found := false
	for _, name := range names {
		switch err := os.Remove(s.file(name)); {
		case err == nil:
			found = true
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
	}
	if !found {
		return ErrNotFound
	}
	return nil
}

// PGN is the moves of a saved game, finished or not.
func (s *Store) PGN(id string) (string, error) {
	room, game, err := splitID(id)
	if err != nil {
		return "", err
	}
	state, _, err := s.load(room)
	if err == nil && (game == 0 || game == state.GameNo) {
		return PGN(state)
	}
	if game == 0 {
		return "", err
	}
	b, _, err := s.read(id + ".pgn")
	return string(b), err
}

// Resolve completes the start of an ID. When a room and only its own earlier games match, the
// room is meant.
func (s *Store) Resolve(prefix string) (string, error) {
	if prefix == "" || strings.Trim(prefix, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return "", badID(prefix)
	}
	list, err := s.List()
	if err != nil {
		return "", err
	}
	var found []string
	for _, e := range list {
		if e.ID == prefix {
			return e.ID, nil
		}
		if strings.HasPrefix(e.ID, prefix) {
			found = append(found, e.ID)
		}
	}
	if len(found) == 0 {
		return "", fmt.Errorf("%q: %w", prefix, ErrNotFound)
	}
	shortest := slices.MinFunc(found, func(a, b string) int { return cmp.Compare(len(a), len(b)) })
	for _, id := range found {
		if id != shortest && (strings.Contains(shortest, "-") || !strings.HasPrefix(id, shortest+"-")) {
			return "", fmt.Errorf("%q: %w", prefix, ErrAmbiguous)
		}
	}
	return shortest, nil
}

// Prune deletes the oldest finished games beyond keep. It reports how many.
func (s *Store) Prune(keep int) (int, error) {
	list, err := s.List()
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, e := range list {
		if !e.Finished {
			continue
		}
		if keep--; keep >= 0 {
			continue
		}
		if err := s.Delete(e.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return deleted, err
		}
		deleted++
	}
	return deleted, nil
}

// PGN writes the current game of a state. Mode, Reason and BotLevel are tags of our own, for
// the list.
func PGN(state match.State) (string, error) {
	g, err := state.Game()
	if err != nil {
		return "", err
	}
	at := state.Started
	if at.IsZero() {
		at = state.Created
	}
	clock := "-"
	if state.TC.Timed() {
		clock = fmt.Sprintf("%d+%d", int(state.TC.Initial/time.Second), int(state.TC.Increment/time.Second))
	}
	termination := "normal"
	switch state.Reason {
	case chess.NoReason:
		termination = "unterminated"
	case chess.Timeout:
		termination = "time forfeit"
	case chess.Abandoned:
		termination = "abandoned"
	}
	tags := chess.Tags{{Name: "Event", Value: "tailchess"}, {Name: "Site", Value: state.Site},
		{Name: "Date", Value: at.Local().Format("2006.01.02")}, {Name: "Round", Value: strconv.Itoa(state.GameNo)},
		{Name: "White", Value: state.Seats[chess.White].Name}, {Name: "Black", Value: state.Seats[chess.Black].Name},
		{Name: "Result", Value: state.Result.String()}, {Name: "TimeControl", Value: clock},
		{Name: "Termination", Value: termination}, {Name: "Mode", Value: state.TC.String()}}
	if state.Over() {
		tags.Set("Reason", state.Reason.String())
	}
	for _, seat := range state.Seats {
		if seat.Bot > 0 {
			tags.Set("BotLevel", strconv.Itoa(seat.Bot))
		}
	}
	return g.PGN(tags), nil
}
