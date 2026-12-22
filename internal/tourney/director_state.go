package tourney

import (
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"tailchess/internal/match"
	"tailchess/internal/plain"
)

// DirectorStateVersion is the format of DirectorState that this program writes and reads.
const DirectorStateVersion = 1

// DirectorState is all of a tournament that outlives the process, for a JSON file. It holds
// the players' tokens: keep the file private. Spectators are not in it.
type DirectorState struct {
	Version    int               `json:"version"`
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Site       string            `json:"site,omitempty"`
	Host       string            `json:"host"` // the host's name
	HostToken  string            `json:"host_token"`
	Config     Config            `json:"config"`
	TC         match.TimeControl `json:"time_control"`
	Players    []PlayerState     `json:"players"`              // in the order of their seeds
	Tournament *State            `json:"tournament,omitempty"` // nil while the players gather
	Games      []match.State     `json:"games,omitempty"`      // the unfinished ones
	Plies      map[string]int    `json:"plies,omitempty"`      // the length of each game, by room
	Chat       []match.ChatLine  `json:"chat,omitempty"`
	Created    time.Time         `json:"created"`
	Updated    time.Time         `json:"updated"`
}

// PlayerState is a saved entrant.
type PlayerState struct {
	ID    match.ParticipantID `json:"id"`
	Name  string              `json:"name"`
	Asked string              `json:"asked,omitempty"` // the name before it was made unique, when that differs
	Login string              `json:"login,omitempty"`
	Token string              `json:"token,omitempty"`
	Bot   int                 `json:"bot,omitempty"` // the level of the computer, 0 for a human
}

// Begun says whether the tournament has started: before that there is little to come back to.
func (s DirectorState) Begun() bool { return s.Tournament != nil }

// Progress is where the tournament is, how far, and the name of who won it. A state that Check
// refuses has no phase.
func (s DirectorState) Progress() (phase match.LobbyPhase, round, rounds int, winner string) {
	if s.Tournament == nil {
		return match.LobbyGathering, 0, RoundsFor(s.Config, len(s.Players)), ""
	}
	t, err := Restore(*s.Tournament)
	if err != nil {
		return "", 0, 0, ""
	}
	phase = match.LobbyRound
	if id, over := t.Winner(); over {
		p, _ := t.Player(id)
		phase, winner = match.LobbyOver, p.Name
	} else if t.RoundDone() {
		phase = match.LobbyBreak
	}
	return phase, t.Round(), t.Rounds(), winner
}

// State is the tournament as it has to be saved now.
func (d *Director) State() DirectorState {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.final != nil {
		return *d.final
	}
	return d.state()
}

func (d *Director) state() DirectorState {
	s := DirectorState{Version: DirectorStateVersion, ID: d.id, Name: d.name, Site: d.site, Host: d.hostName, HostToken: d.hostToken,
		Config: d.cfg, TC: d.tc, Plies: maps.Clone(d.plies), Chat: slices.Clone(d.chat), Created: d.created, Updated: d.updated}
	for _, m := range d.field() {
		p := PlayerState{ID: m.id, Name: m.name, Login: m.login, Token: m.token, Bot: m.bot}
		if m.asked != m.name {
			p.Asked = m.asked
		}
		s.Players = append(s.Players, p)
	}
	if d.tour != nil {
		t := d.tour.State()
		s.Tournament = &t
	}
	for _, id := range slices.Sorted(maps.Keys(d.tables)) {
		if t := d.tables[id]; !t.over {
			s.Games = append(s.Games, t.hub.State())
		}
	}
	return s
}

// Check refuses a state that did not come from a Director, as far as RestoreDirector depends
// on it: the file can be damaged or edited.
func (s DirectorState) Check() error {
	if err := s.check(); err != nil {
		return fmt.Errorf("saved tournament: %w", err)
	}
	return nil
}

func (s DirectorState) check() error {
	if s.Version != DirectorStateVersion {
		return fmt.Errorf("version %d is not supported (this program reads %d)", s.Version, DirectorStateVersion)
	}
	if err := checkSetup(s.ID, s.TC); err != nil {
		return err
	}
	_, hi := Limits(s.Config.Format)
	if hi == 0 || s.Config.Rounds < 0 {
		return errors.New("the format is not valid")
	}
	if len(s.Players) > hi {
		return errors.New("too many players")
	}
	if !validToken(s.HostToken) {
		return errors.New("the host has no valid token")
	}
	for _, at := range []time.Time{s.Created, s.Updated} {
		if y := at.UTC().Year(); y < 0 || y > 9999 { // JSON has no form for these
			return errors.New("a date is out of range")
		}
	}
	for _, l := range s.Chat {
		if y := l.At.UTC().Year(); y < 0 || y > 9999 {
			return errors.New("a date is out of range")
		}
	}
	byID, seen := map[string]PlayerState{}, map[string]bool{}
	for _, p := range s.Players {
		switch {
		case p.ID < 1 || p.ID > 1<<30:
			return errors.New("a player has no valid id")
		case p.Name != plain.Name(p.Name):
			return errors.New("a player has no valid name")
		case p.Bot < 0 || p.Bot > maxBotLevel, p.Bot > 0 && p.Token != "":
			return fmt.Errorf("the computer %q is not valid", p.Name)
		case p.Bot == 0 && !validToken(p.Token):
			return fmt.Errorf("player %q has no valid token", p.Name)
		case seen[pid(p.ID)], seen["name "+p.Name], p.Bot == 0 && seen["token "+p.Token]:
			return fmt.Errorf("player %q is there twice", p.Name)
		}
		seen[pid(p.ID)], seen["name "+p.Name], seen["token "+p.Token] = true, true, true
		byID[pid(p.ID)] = p
	}
	if s.Tournament == nil {
		if len(s.Games) > 0 {
			return errors.New("there are games before the start")
		}
		return nil
	}
	t, err := Restore(*s.Tournament)
	if err != nil {
		return err
	}
	if t.cfg.Format != s.Config.Format || len(t.players) != len(s.Players) {
		return errors.New("the tables do not fit the players")
	}
	for _, p := range t.players {
		if q, ok := byID[p.ID]; !ok || q.Name != p.Name || q.Bot != p.BotLevel || p.Bot != (q.Bot > 0) {
			return errors.New("the tables do not fit the players")
		}
	}
	open := map[string]Pairing{}
	for _, p := range t.openPairings() {
		open[roomID(s.ID, p.Round, p.Board)] = p
	}
	for _, g := range s.Games {
		p, ok := open[g.ID]
		if !ok || !g.Tournament || !g.TC.Timed() || g.GameNo != 1 {
			return errors.New("a game does not belong to the round")
		}
		delete(open, g.ID) // so that it cannot come twice
		for c, id := range []string{p.White, p.Black} {
			seat, q := g.Seats[c], byID[id]
			if seat.Name != q.Name || seat.Bot != q.Bot || seat.Token != q.Token {
				return errors.New("a game does not have the players of its pairing")
			}
		}
		if _, err := match.Restore(g); err != nil {
			return err
		}
	}
	return nil
}

func validToken(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 16
}

// openPairings is the unfinished games of the current round.
func (t *Tournament) openPairings() []Pairing {
	return slices.DeleteFunc(t.Pairings(t.Round()), func(p Pairing) bool { return !open(p) })
}

// RestoreDirector continues a saved tournament. The host comes back with HostToken, a player
// with their token or name. An unfinished game waits until both players are here, or for
// ResumeWait, and a break starts anew.
func RestoreDirector(s DirectorState, opt Options) (*Director, error) {
	if err := s.Check(); err != nil {
		return nil, err
	}
	opt.defaults()
	d := newDirector(opt)
	d.id, d.name, d.site, d.cfg, d.tc = s.ID, plain.Chat(s.Name), plain.Chat(s.Site), s.Config, s.TC
	d.hostName, d.hostToken, d.claimed = plain.Name(s.Host), s.HostToken, true
	d.created, d.updated = s.Created, s.Updated
	for _, l := range s.Chat[max(len(s.Chat)-chatKept, 0):] {
		l.Text = plain.Chat(l.Text)
		if l.From != "" {
			l.From = plain.Name(l.From)
		}
		d.chat = append(d.chat, l)
	}
	for _, p := range s.Players {
		m := &member{id: p.ID, name: p.Name, asked: p.Name, login: cleanLogin(p.Login), token: p.Token, bot: p.Bot,
			player: true, reserved: p.Bot == 0}
		if p.Asked != "" {
			m.asked = plain.Name(p.Asked)
		}
		if m.bot == 0 && sameToken(m.token, d.hostToken) {
			d.host = m
		}
		d.members = append(d.members, m)
		d.nextID = max(d.nextID, p.ID+1)
	}
	if s.Tournament != nil {
		t, err := Restore(*s.Tournament)
		if err != nil {
			return nil, err
		}
		d.tour = t
		for r := 1; r <= t.Round(); r++ {
			for _, p := range t.Pairings(r) {
				if ply, ok := s.Plies[d.roomID(p)]; ok {
					d.plies[d.roomID(p)] = max(ply, 0)
				}
			}
		}
	}
	d.run(func(now time.Time) { d.resume(now, s) })
	return d, nil
}

// resume opens the games of the round again.
func (d *Director) resume(now time.Time, s DirectorState) {
	switch {
	case d.tour == nil:
		return
	case d.tour.Over():
		d.phase = match.LobbyOver
		return
	case d.tour.RoundDone():
		d.phase, d.nextAt = match.LobbyBreak, now.Add(d.opt.Break)
		return
	}
	d.phase = match.LobbyRound
	for _, p := range d.tour.openPairings() {
		var saved *match.State
		if i := slices.IndexFunc(s.Games, func(g match.State) bool { return g.ID == d.roomID(p) }); i >= 0 {
			saved = &s.Games[i]
		}
		d.openTable(now, p, saved, now.Add(d.opt.ResumeWait))
		if saved != nil && saved.Over() { // it ended just before the program did
			d.finish(now, d.tables[d.roomID(p)], *saved)
		}
	}
}
