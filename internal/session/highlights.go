package session

import (
	"context"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/highlights"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/store"
	"tailchess/internal/tui/showreel"
)

// FindHighlights is a seam for tests: the search for the best moves.
var FindHighlights = highlights.Find

// SavedGame reads a saved game, finished or not. It writes nothing. The ID can be the start of
// one, and the result has the whole one.
func SavedGame(prefix string) (id string, snap *match.Snapshot, err error) {
	s := store.Default()
	saved, err := Find(s, prefix)
	if err != nil {
		return "", nil, err
	}
	if saved.Tournament {
		return "", nil, app.Errorf(app.CodeUsage, app.ExitUsage, "%s is a tournament, and only a game has highlights", saved.ID).
			WithHint("the games of the tournament are in the list too: %s games", app.Identity.Name)
	}
	state, err := snapshot(s, saved.ID)
	if err != nil {
		return "", nil, err
	}
	return saved.ID, &state, nil
}

// Highlights are the best moves of a game in the order of the game, at most top of them. The
// search takes up to two seconds. A game without moves has none.
func Highlights(ctx context.Context, snap *match.Snapshot, top int) ([]highlights.Moment, error) {
	found, err := FindHighlights(ctx, match.State{StartFEN: snap.StartFEN, Moves: snap.Moves}, highlights.Options{Top: top})
	return highlights.InGameOrder(found), err
}

// ReelOptions is what the settings say about a reel.
func ReelOptions(ctx context.Context, cfg *config.Config) showreel.Options {
	return showreel.Options{Ctx: ctx, Cfg: cfg, FPS: cfg.FPS(), Animations: ui.SurfaceMotion() && cfg.Bool(app.AnimationSetting)}
}

// LoadMoments finds the best moves of a game for a reel.
func LoadMoments(snap *match.Snapshot, top int) func(context.Context) (*match.Snapshot, []highlights.Moment, error) {
	return func(ctx context.Context) (*match.Snapshot, []highlights.Moment, error) {
		moments, err := Highlights(ctx, snap, top)
		return snap, moments, err
	}
}

// savedReel is the reel of a saved game for the launcher. The screen reads the game itself.
func savedReel(ctx context.Context, cfg *config.Config, id string) showreel.Options {
	o := ReelOptions(ctx, cfg)
	o.Hints = true
	o.Load = func(ctx context.Context) (*match.Snapshot, []highlights.Moment, error) {
		_, snap, err := SavedGame(id)
		if err != nil {
			return nil, nil, err
		}
		return LoadMoments(snap, highlights.DefaultTop)(ctx)
	}
	return o
}
