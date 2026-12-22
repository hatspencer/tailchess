package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/chess"
	"tailchess/internal/config"
	"tailchess/internal/engine"
	"tailchess/internal/match"
	"tailchess/internal/plain"
	"tailchess/internal/store"
	"tailchess/internal/tourney"
)

// Solo opens a game against the computer in this process. Nothing listens. resume continues a
// saved one: its ID or the start of it, or "" for a new game.
func Solo(ctx context.Context, cfg *config.Config, resume string) (*Table, error) {
	self := localSelf(ctx, cfg)
	t := &Table{saves: &saver{store: store.Default(), on: cfg.Autosave() || resume != ""}}
	single := cfg
	if cfg.Format() != match.FormatSingle {
		single = With(cfg, map[string]string{"format": match.FormatSingle})
	}
	seat, err := t.open(HostOptions{Cfg: single, Bot: true, Resume: resume}, self)
	if err != nil {
		return nil, err
	}
	info := t.host.Info()
	if !info.VsBot {
		_ = t.host.Close()
		return nil, app.Errorf(app.CodeFailed, app.ExitFailure, "%s is not a game against the computer", t.ID).
			WithHint("host it: %s host --resume %s", app.Identity.Name, t.ID)
	}
	t.Title = "computer, level " + engine.LevelName(info.BotLevel)
	if t.Conn, err = t.host.Attach(seat); err != nil {
		_ = t.host.Close()
		return nil, err
	}
	return t, nil
}

// Review opens a finished game or tournament to look at. It changes nothing.
func Review(id string) (*Table, error) {
	s := store.Default()
	saved, err := Find(s, id)
	if err != nil {
		return nil, err
	}
	t := &Table{ID: saved.ID, Title: "saved game " + saved.ID, review: true}
	if saved.Tournament {
		state, err := s.LoadTournament(saved.ID)
		if err != nil {
			return nil, err
		}
		if phase, _, _, _ := state.Progress(); phase != match.LobbyOver {
			return nil, app.Errorf(app.CodeFailed, app.ExitFailure, "the tournament %s is not over", saved.ID).
				WithHint("to continue it: %s host --resume %s", app.Identity.Name, saved.ID)
		}
		d, err := tourney.RestoreDirector(state, tourney.Options{})
		if err != nil {
			return nil, err
		}
		t.host, t.Title = d, "saved tournament "+saved.ID
		t.Conn, err = d.Attach(match.JoinRequest{Name: state.Host, Role: match.RolePlayer, Token: d.HostToken()})
		if err != nil {
			_ = d.Close()
			return nil, err
		}
		return t, nil
	}
	snap, err := snapshot(s, saved.ID)
	if err != nil {
		return nil, err
	}
	t.Conn = newStill(snap)
	return t, nil
}

// snapshot is a saved game as the screen takes it, also when only its PGN is left.
func snapshot(s *store.Store, id string) (match.Snapshot, error) {
	state, err := s.Load(id)
	if err == nil {
		room, err := match.Restore(state)
		if err != nil {
			return match.Snapshot{}, err
		}
		return room.Snapshot(state.Updated), nil
	}
	if !errors.Is(err, store.ErrArchived) {
		return match.Snapshot{}, err
	}
	text, err := s.PGN(id)
	if err != nil {
		return match.Snapshot{}, err
	}
	g, tags, err := chess.ParsePGN(text)
	if err != nil {
		return match.Snapshot{}, err
	}
	room, _, _ := strings.Cut(id, "-")
	// The archive has no clocks, so the game shows without them.
	snap := match.Snapshot{ID: room, GameNo: 1, Phase: match.PhaseOver, TC: match.TimeControl{Mode: match.ModeUntimed},
		Host: chess.White.String(), StartFEN: g.PositionAt(0).FEN(), FEN: g.Position().FEN(), Turn: g.Position().Turn.String(),
		SANs: g.SANs(), ServerTime: time.Now()}
	for _, m := range g.Moves() {
		snap.Moves = append(snap.Moves, m.UCI())
	}
	snap.Result, _ = chess.ParseResult(tags.Get("Result"))
	reason := plain.Line(tags.Get("Reason"))
	_ = snap.Reason.UnmarshalText([]byte(reason)) // an unknown one stays empty
	for c, tag := range []string{"White", "Black"} {
		snap.Seats[c] = match.Seat{Name: plain.Name(tags.Get(tag))}
	}
	if day, err := time.ParseInLocation("2006.01.02", tags.Get("Date"), time.Local); err == nil {
		snap.StartedAt = day
	}
	names := [2]string{snap.Seats[chess.White].Name, snap.Seats[chess.Black].Name}
	snap.Outcome = match.OutcomeText(snap.Result, snap.Reason, g.Position().Turn, names)
	if snap.Outcome == "" && snap.Result != chess.InProgress { // the file does not say how it ended
		snap.Outcome = "a draw"
		if w, ok := snap.Result.Winner(); ok {
			snap.Outcome = names[w] + " won"
		}
		if reason != "" {
			snap.Outcome += " by " + reason
		}
	}
	return snap, nil
}

// still is a connection to a game in which nothing happens any more.
type still struct {
	ch   chan match.Update
	once sync.Once
}

func newStill(s match.Snapshot) *still {
	c := &still{ch: make(chan match.Update, 1)}
	c.ch <- match.Update{Snap: &s, You: match.You{Name: "you", Role: match.RoleSpectator, Room: s.ID}}
	return c
}

func (c *still) Updates() <-chan match.Update { return c.ch }

func (c *still) Do(match.Command) error { return match.ErrGameOver }

func (c *still) Close() error {
	c.once.Do(func() { close(c.ch) })
	return nil
}
