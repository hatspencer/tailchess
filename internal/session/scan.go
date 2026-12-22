package session

import (
	"context"
	"strings"

	"tailchess/internal/match"
	"tailchess/internal/netplay"
	"tailchess/internal/store"
	"tailchess/internal/tui/menu"
)

// Scan looks for games on the tailnet, for the launcher.
func Scan(ctx context.Context, port int) ([]menu.Game, error) {
	found, err := netplay.Scan(ctx, port)
	games := make([]menu.Game, len(found))
	for i, f := range found {
		games[i] = menuGame(f)
	}
	return games, err
}

func menuGame(f netplay.Found) menu.Game {
	i := f.Info
	host := f.Host
	if host == "" && f.Self {
		host = "this machine"
	}
	return menu.Game{Host: host, Addr: f.Addr, Port: f.Port, White: i.White, Black: i.Black,
		Mode: ModeText(i), Status: string(i.Phase), Ply: i.Ply, Spectators: i.Spectators, Ping: f.Ping, Path: f.Path,
		SeatFree: i.SeatFree, Err: f.Err, Format: i.Format, Players: i.Players, Round: i.Round, Rounds: i.Rounds}
}

// ModeText is the mode and the time of a game: "rapid 10+5".
func ModeText(i match.Info) string { return strings.TrimSpace(i.Mode + " " + i.Time) }

// SavedGames lists the saved games and tournaments, for the launcher. A damaged file is not in
// the list: `tchess games` shows it and says why.
func SavedGames() ([]menu.Saved, error) {
	s := store.Default()
	games, err := s.List()
	if err != nil {
		return nil, err
	}
	tournaments, err := s.ListTournaments()
	var out []menu.Saved
	for _, e := range games {
		if e.Err != nil {
			continue
		}
		out = append(out, menu.Saved{ID: e.ID, White: e.White, Black: e.Black, Mode: e.Mode, Result: e.Result, Turn: e.Turn,
			Ply: e.Ply, Updated: e.Updated, Finished: e.Finished, VsBot: e.VsBot})
	}
	for _, t := range tournaments {
		if t.Err != nil {
			continue
		}
		result := ""
		if t.Winner != "" {
			result = t.Winner + " won"
		}
		out = append(out, menu.Saved{ID: t.ID, Mode: t.Mode, Result: result, Updated: t.Updated, Finished: t.Finished,
			Format: t.Format, Round: t.Round, Rounds: t.Rounds, Players: t.Players})
	}
	return out, err
}

// Delete removes one saved game or tournament. The finished games of a tournament stay.
func Delete(id string) error {
	s := store.Default()
	saved, err := Find(s, id)
	if err != nil {
		return err
	}
	if saved.Tournament {
		return s.DeleteTournament(saved.ID)
	}
	return s.Delete(saved.ID)
}
