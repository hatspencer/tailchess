package session

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/match"
	"tailchess/internal/netplay"
	"tailchess/internal/store"
	"tailchess/internal/tailnet"
	"tailchess/internal/tourney"
)

// HostOptions are what a host runs. The mode, the colour, the port and the format come from
// Cfg.
type HostOptions struct {
	Cfg *config.Config
	// Bot puts the computer in the other seat of a single game.
	Bot bool
	// Resume continues a saved game or tournament: its ID, or the start of it.
	Resume string
	// Headless gives no seat to this process: all the players come over the network.
	Headless bool
	// Log gets one line for each event of the network. It can be nil.
	Log func(line string)
}

// tuneDirector lets a test shorten the breaks of a tournament.
var tuneDirector = func(*tourney.Options) {}

// Host opens a game or a tournament and listens for the others. The host's own player joins in
// this process before anybody else can.
func Host(ctx context.Context, o HostOptions) (*Table, error) {
	addrs, notes, self, err := tailnet.ListenAddrs(ctx, o.Cfg.Port())
	if err != nil {
		return nil, err
	}
	t := &Table{Notes: notes, saves: &saver{store: store.Default(), on: o.Cfg.Autosave() || o.Resume != ""}}
	seat, err := t.open(o, self)
	if err != nil {
		return nil, err
	}
	if !o.Headless {
		if t.Conn, err = t.host.Attach(seat); err != nil {
			_ = t.host.Close()
			return nil, err
		}
	}
	lns, err := netplay.Listen(addrs)
	if err != nil {
		_ = t.Close()
		if errors.Is(err, syscall.EADDRINUSE) {
			return nil, app.Errorf(app.CodeFailed, app.ExitFailure, "port %d is already in use", o.Cfg.Port()).
				WithHint("%[1]s ls shows a game that runs here; %[1]s host --port N uses another port", app.Identity.Name)
		}
		return nil, err
	}
	for _, l := range lns {
		t.Addrs = append(t.Addrs, l.Addr().String())
	}
	t.Join, t.Title = joinCommand(self, t.Addrs)

	serving, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := netplay.Serve(serving, lns, t.host, netplay.ServeOptions{Log: o.Log}); err != nil && o.Log != nil {
			o.Log("the server stopped: " + err.Error())
		}
	}()
	t.stop = func() {
		cancel()
		<-done
	}
	return t, nil
}

// open makes the host of the table, new or from the store, and says who sits down at it.
func (t *Table) open(o HostOptions, self tailnet.Self) (match.JoinRequest, error) {
	seat := match.JoinRequest{Name: playerName(o.Cfg, self), Role: match.RolePlayer, Login: self.Login}
	if o.Resume != "" {
		return seat, t.resume(o.Resume, &seat)
	}
	now := time.Now()
	t.ID = store.NewID(now)
	tc := match.Resolve(o.Cfg.Mode(), o.Cfg.Time())
	if f := o.Cfg.Format(); f != match.FormatSingle {
		opt := t.directorOptions()
		opt.ID, opt.Site, opt.HostName, opt.TC = t.ID, self.ShortHost(), seat.Name, tc
		opt.Format, opt.Rounds = tourney.Format(f), o.Cfg.Rounds()
		opt.Bots, opt.BotLevel = o.Cfg.Bots(), o.Cfg.BotLevel() // the director cuts the bots to the format
		d, err := tourney.NewDirector(opt)
		if err != nil {
			return seat, err
		}
		t.host = d
		return seat, nil
	}
	rc := match.Config{ID: t.ID, Site: self.ShortHost(), TC: tc, HostColor: o.Cfg.Color(), Created: now}
	if o.Bot {
		rc.Bot = &match.BotSeat{Level: o.Cfg.BotLevel()}
	}
	room, err := match.NewRoom(rc)
	if err != nil {
		return seat, err
	}
	t.host = match.NewHub(room, t.hubOptions())
	return seat, nil
}

func (t *Table) hubOptions() match.HubOptions {
	return match.HubOptions{Bot: think, BotDelay: botDelay, OnChange: t.saves.game}
}

func (t *Table) directorOptions() tourney.Options {
	s := t.saves
	opt := tourney.Options{Bot: think, BotDelay: botDelay,
		OnChange: func(state tourney.DirectorState) {
			if s.on && state.Begun() {
				phase, _, _, _ := state.Progress()
				s.note(phase != match.LobbyOver, s.store.SaveTournament(state))
			}
		},
		OnGame: func(state match.State) {
			if s.on && state.Begun() {
				if err := s.store.Save(state); err != nil {
					s.note(false, err)
				}
			}
		}}
	tuneDirector(&opt)
	return opt
}

// resume puts the saved game with this ID on the table, and gives seat the token of its place.
func (t *Table) resume(id string, seat *match.JoinRequest) error {
	saved, err := Find(t.saves.store, id)
	if err != nil {
		return err
	}
	t.ID = saved.ID
	if saved.Tournament {
		state, err := t.saves.store.LoadTournament(saved.ID)
		if err != nil {
			return err
		}
		if phase, _, _, _ := state.Progress(); phase == match.LobbyOver {
			return finished(saved.ID)
		}
		d, err := tourney.RestoreDirector(state, t.directorOptions())
		if err != nil {
			return err
		}
		t.host, seat.Token = d, d.HostToken()
		return nil
	}
	state, err := t.saves.store.Load(saved.ID)
	if errors.Is(err, store.ErrArchived) || err == nil && state.Over() {
		return finished(saved.ID)
	}
	if err != nil {
		return err
	}
	room, err := match.Restore(state)
	if err != nil {
		return err
	}
	t.host, seat.Token = match.NewHub(room, t.hubOptions()), seatOf(state, seat.Name)
	return nil
}

func finished(id string) error {
	return app.Errorf(app.CodeFailed, app.ExitFailure, "%s is finished, there is nothing to continue", id).
		WithHint("its moves: %s games export %s", app.Identity.Name, id)
}

// seatOf is the token of the seat that name had. The host's seat is the answer for a name that
// neither player had, because the user can have changed the name since.
func seatOf(s match.State, name string) string {
	for _, seat := range s.Seats {
		if seat.Bot == 0 && seat.Token != "" && (seat.Name == name || seat.Asked == name) {
			return seat.Token
		}
	}
	return s.HostToken()
}

// joinCommand is what a friend types to join, and where the game is for the title.
func joinCommand(self tailnet.Self, addrs []string) (join, title string) {
	best, port := "", ""
	for _, a := range addrs {
		host, p, err := net.SplitHostPort(a)
		if err != nil {
			continue
		}
		if ip := net.ParseIP(host); best == "" || ip != nil && !ip.IsLoopback() {
			best, port = host, p
		}
	}
	title = "hosted here"
	switch {
	case os.Getenv(tailnet.EnvListen()) != "":
		// The user chose the addresses, so the name on the tailnet can be another machine's.
	case self.Up():
		best, title = self.ShortHost(), "hosted on "+self.ShortHost()
	default:
		best, title = "localhost", "this machine only"
	}
	target := best
	if port != strconv.Itoa(tailnet.DefaultPort) {
		target = net.JoinHostPort(best, port)
	}
	return app.Identity.Name + " join " + target, title
}

// Saved is what Find found.
type Saved struct {
	ID         string
	Tournament bool
}

// Find completes the start of the ID of a saved game or tournament.
func Find(s *store.Store, prefix string) (Saved, error) {
	var found []Saved
	list, err := s.ListTournaments()
	if err != nil {
		return Saved{}, err
	}
	for _, t := range list {
		if t.ID == prefix {
			return Saved{t.ID, true}, nil
		}
		if prefix != "" && strings.HasPrefix(t.ID, prefix) {
			found = append(found, Saved{t.ID, true})
		}
	}
	id, err := s.Resolve(prefix)
	switch {
	case err == nil && id == prefix:
		return Saved{ID: id}, nil
	case err == nil:
		// The games of a tournament are named after it: the tournament is meant.
		if len(found) != 1 || !strings.HasPrefix(id, found[0].ID) {
			found = append(found, Saved{ID: id})
		}
	case errors.Is(err, store.ErrAmbiguous) && len(found) == 1 && onlyGamesOf(s, prefix, found[0].ID):
	case !errors.Is(err, store.ErrNotFound) || len(found) == 0:
		return Saved{}, savedError(err)
	}
	if len(found) > 1 {
		return Saved{}, savedError(store.ErrAmbiguous)
	}
	return found[0], nil
}

// onlyGamesOf says whether each game that prefix matches belongs to the tournament.
func onlyGamesOf(s *store.Store, prefix, tournament string) bool {
	list, err := s.List()
	for _, e := range list {
		if strings.HasPrefix(e.ID, prefix) && !strings.HasPrefix(e.ID, tournament) {
			return false
		}
	}
	return err == nil
}

func savedError(err error) error {
	return app.Errorf(app.CodeNotFound, app.ExitFailure, "%v", err).WithHint("the saved games: %s games", app.Identity.Name)
}
