package tourney

import (
	"fmt"
	"slices"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/match"
)

// table is one game that is running, or that has just ended and is still on the screen.
type table struct {
	id           string // of the room
	round, board int
	seats        [2]*member // by chess.Color
	hub          *match.Hub
	startAt      time.Time // set in a restored game that waits for its players
	over         bool      // the result is reported
	closeAt      time.Time
}

func (t *table) has(m *member) bool { return t.seats[0] == m || t.seats[1] == m }

// roomID is the ID of the game of a pairing.
func (d *Director) roomID(p Pairing) string { return roomID(d.id, p.Round, p.Board) }

func roomID(id string, round, board int) string { return fmt.Sprintf("%sr%02db%02d", id, round, board) }

// gameOf is the unfinished game of a player, or nil.
func (d *Director) gameOf(m *member) *table {
	for _, t := range d.tables {
		if !t.over && t.has(m) {
			return t
		}
	}
	return nil
}

func (d *Director) tick() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.settle(d.opt.Now())
}

// settle follows every change, with the lock held: it does what is due, tells everyone in the
// lobby, and sets the timer for what comes next.
func (d *Director) settle(now time.Time) {
	if d.closed {
		return
	}
	for d.step(now) {
		d.changed()
	}
	if d.seq != d.sent {
		d.sent = d.seq
		d.updated = now.Round(0).UTC()
		snap := d.lobby(now)
		for _, m := range d.members {
			if m.conn != nil && m.table == nil {
				role := match.RoleSpectator
				if m.player {
					role = match.RolePlayer
				}
				m.conn.send(match.Update{Lobby: snap, You: match.You{ID: m.id, Name: m.name, Role: role, Token: m.token,
					InLobby: true, IsHost: m == d.host}})
			}
		}
		d.save()
	}
	var next time.Time
	due := func(t time.Time) {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	if d.phase == match.LobbyBreak {
		due(d.nextAt)
	}
	for _, t := range d.tables {
		due(t.startAt)
		due(t.closeAt)
	}
	if next.IsZero() {
		d.timer.Stop()
	} else {
		d.timer.Reset(max(next.Sub(now), time.Millisecond))
	}
}

func (d *Director) save() {
	if d.saves() {
		d.unsaved = true
		d.saveReady.Signal()
	}
}

// step does one thing that is due, and reports whether there was one.
func (d *Director) step(now time.Time) bool {
	for _, t := range d.tables {
		switch {
		case !t.startAt.IsZero() && (d.present(t) || !now.Before(t.startAt)):
			d.startTable(t)
			return true
		case t.over && (!now.Before(t.closeAt) || !d.watched(t)):
			d.closeTable(t)
			return true
		}
	}
	switch d.phase {
	case match.LobbyRound:
		for _, p := range d.tour.Pairings(d.tour.Round()) {
			// The players of a replay look at the drawn game first.
			if open(p) && d.tables[d.roomID(p)] == nil && (p.TieOf == 0 || d.tables[roomID(d.id, p.Round, p.TieOf)] == nil) {
				d.openTable(now, p, nil, time.Time{})
				return true
			}
		}
		if !d.tour.RoundDone() {
			return false
		}
		if d.tour.Over() {
			d.end(now)
		} else {
			d.phase, d.nextAt = match.LobbyBreak, now.Add(d.opt.Break)
		}
		return true
	case match.LobbyBreak:
		if now.Before(d.nextAt) && !d.allReady() {
			return false
		}
		d.nextRound(now)
		return true
	}
	return false
}

// present says whether every human of a game is connected.
func (d *Director) present(t *table) bool {
	return !slices.ContainsFunc(t.seats[:], func(m *member) bool { return m.bot == 0 && m.conn == nil })
}

func (d *Director) watched(t *table) bool {
	return slices.ContainsFunc(d.members, func(m *member) bool { return m.table == t })
}

// allReady says whether the break can end: everyone who still plays, and is here, is ready.
func (d *Director) allReady() bool {
	n := 0
	for _, s := range d.tour.Standings() {
		m := d.entrant(s.PlayerID)
		if s.Withdrawn || s.Eliminated || m.conn == nil {
			continue
		}
		if !m.ready {
			return false
		}
		n++
	}
	return n > 0
}

// begin is the host's start: of the tournament, or of restored games that wait for a player.
func (d *Director) begin(now time.Time) error {
	if d.phase == match.LobbyOver {
		return ErrTournamentOver
	}
	if d.phase != match.LobbyGathering {
		waiting := false
		for _, t := range d.tables {
			if !t.startAt.IsZero() {
				d.startTable(t)
				waiting = true
			}
		}
		if !waiting {
			return ErrAlreadyStarted
		}
		d.changed()
		return nil
	}
	// Who left before the start does not play. With their token they come back to watch.
	here := func(m *member) bool { return m.bot > 0 || m.conn != nil }
	var players []Player
	for _, m := range d.field() {
		if here(m) {
			players = append(players, Player{ID: m.pid(), Name: m.name, Bot: m.bot > 0, BotLevel: m.bot})
		}
	}
	if lo, _ := Limits(d.cfg.Format); len(players) < lo {
		return &match.Error{Code: ErrTooFewPlayers.Code, Msg: fmt.Sprintf("the tournament needs %d players, and %d are here", lo, len(players))}
	}
	tour, err := New(d.cfg, players)
	if err != nil {
		return err
	}
	for _, m := range d.members {
		if !here(m) {
			m.player, m.reserved = false, false
		}
	}
	d.tour = tour
	d.system(now, "the tournament starts")
	d.nextRound(now)
	return nil
}

// nextRound pairs the next round. A round of byes alone is over at once. Step opens the games.
func (d *Director) nextRound(now time.Time) {
	for {
		if _, err := d.tour.NextRound(); err != nil { // too few are left
			d.end(now)
			return
		}
		if !d.tour.RoundDone() || d.tour.Over() {
			break
		}
	}
	for _, m := range d.members {
		m.ready = false
	}
	d.phase, d.nextAt = match.LobbyRound, time.Time{}
	d.system(now, fmt.Sprintf("round %d of %d starts", d.tour.Round(), d.tour.Rounds()))
}

func (d *Director) end(now time.Time) {
	d.phase, d.nextAt = match.LobbyOver, time.Time{}
	for _, m := range d.members {
		m.ready = false
	}
	if id, ok := d.tour.Winner(); ok {
		d.system(now, d.entrant(id).name+" wins the tournament")
	}
}

// openTable makes the game of a pairing, from its saved state if there is one, and takes its
// players there. With a time to wait until, it stands still until both are here.
func (d *Director) openTable(now time.Time, p Pairing, saved *match.State, wait time.Time) {
	t := &table{id: d.roomID(p), round: p.Round, board: p.Board, seats: [2]*member{d.entrant(p.White), d.entrant(p.Black)}, startAt: wait}
	var room *match.Room
	var err error
	if saved != nil {
		room, err = match.Restore(*saved)
	} else {
		cfg := match.Config{ID: t.id, Site: d.site, TC: d.tc, HostColor: "white", Created: now, Tournament: true, Seats: &[2]match.SeatSpec{}}
		if p.Replay > 0 {
			cfg.TC = match.Resolve(match.ModeBlitz, "3+2")
		}
		for c, m := range t.seats {
			cfg.Seats[c] = match.SeatSpec{Name: m.name, Login: m.login, Token: m.token}
			if m.bot > 0 {
				cfg.Seats[c].Bot = &match.BotSeat{Level: m.bot}
			}
		}
		room, err = match.NewRoom(cfg)
	}
	if err != nil {
		// NewDirector and Check have tried everything that a room can refuse.
		panic("tourney: " + err.Error())
	}
	t.hub = match.NewHub(room, match.HubOptions{Now: d.opt.Now, Bot: d.opt.Bot, BotDelay: d.opt.BotDelay,
		OnChange: func(s match.State) { d.hubChanged(t, s) }})
	d.tables[t.id] = t
	d.plies[t.id] = 0
	if saved != nil {
		d.plies[t.id] = len(saved.Moves)
	}
	for _, m := range t.seats {
		m.ready = false
		if m.conn != nil {
			_ = d.enter(m, t) // a seat is never refused
		}
	}
	if wait.IsZero() {
		d.startTable(t)
	}
}

// startTable starts the clock, whoever is away.
func (d *Director) startTable(t *table) {
	t.startAt = time.Time{}
	_ = t.hub.Start() // both seats are taken and the hub is open
}

// closeTable sends everyone in a finished game back to the lobby.
func (d *Director) closeTable(t *table) {
	for _, m := range d.members {
		if m.table == t {
			m.table, m.inner = nil, nil
		}
		delete(m.watched, t.id)
	}
	delete(d.tables, t.id)
	d.wg.Go(func() { _ = t.hub.Close() }) // it waits for hubChanged, which wants our lock
}

// hubChanged hears of every change of a game, from a goroutine of its hub.
func (d *Director) hubChanged(t *table, s match.State) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.tables[t.id] != t || t.over {
		return
	}
	now := d.opt.Now()
	if d.plies[t.id] != len(s.Moves) {
		d.plies[t.id] = len(s.Moves)
		d.changed()
	}
	if s.Over() {
		d.finish(now, t, s)
	}
	d.save()
	d.settle(now)
}

// finish reports the result of a game, once.
func (d *Director) finish(now time.Time, t *table, s match.State) {
	if t.over {
		return
	}
	t.over, t.startAt, t.closeAt = true, time.Time{}, now.Add(d.opt.ResultTime)
	d.plies[t.id] = len(s.Moves)
	_ = d.tour.Report(t.round, t.board, s.Result) // a table is an open pairing until here
	if d.opt.OnGame != nil {
		d.ended = append(d.ended, s)
	}
	d.system(now, fmt.Sprintf("board %d: %s – %s %s (%s)", t.board, s.Seats[chess.White].Name, s.Seats[chess.Black].Name, s.Result, s.Reason))
}

// withdraw takes a member out of the field. Before the start they only become a spectator.
func (d *Director) withdraw(now time.Time, m *member) error {
	switch {
	case !m.player:
		return match.ErrNotPlayer
	case d.phase == match.LobbyOver:
		return ErrTournamentOver
	case d.tour == nil:
		m.player, m.ready = false, false
		d.system(now, m.name+" does not play")
		return nil
	case d.tour.out(m.pid()):
		return match.ErrNotPlayer
	}
	if t := d.gameOf(m); t != nil {
		d.resign(t, m)
		if s := t.hub.State(); s.Over() {
			d.finish(now, t, s)
		}
	}
	d.tour.Withdraw(m.pid())
	m.ready = false
	d.system(now, m.name+" withdraws")
	return nil
}

// resign gives up m's game in its room, so that the opponent sees it. The game can have ended
// by itself a moment ago: then that result stands.
func (d *Director) resign(t *table, m *member) {
	d.startTable(t)
	c := m.inner
	if m.table != t {
		var err error
		if c, err = t.hub.Attach(match.JoinRequest{Name: m.name, Role: match.RolePlayer, Token: m.token}); err != nil {
			return
		}
		defer func() { _ = c.Close() }()
	}
	_ = c.Do(match.Do(match.OpResign))
}

// enter moves a member to a game: into their seat if they have one there, else to watch.
func (d *Director) enter(m *member, t *table) error {
	req := match.JoinRequest{Name: m.name, Login: m.login, Role: match.RoleSpectator, Token: m.watched[t.id]}
	seated := t.has(m)
	if seated {
		req.Role, req.Token = match.RolePlayer, m.token
	}
	inner, err := t.hub.Attach(req)
	if err != nil {
		return err
	}
	d.leave(m)
	m.table, m.inner = t, inner
	// The hub has already sent the first update of the connection.
	u := <-inner.Updates()
	if !seated {
		if m.watched == nil {
			m.watched = map[string]string{}
		}
		m.watched[t.id] = u.You.Token
	}
	// The round can be new since the last lobby that this member got. The screen of the game
	// shows the round, so the first update of the game carries the lobby.
	u.Lobby = d.lobby(d.opt.Now())
	d.forward(m, u)
	d.wg.Go(func() {
		for u := range inner.Updates() {
			d.mu.Lock()
			if m.inner == inner && u.Err == nil {
				d.forward(m, u)
			}
			d.mu.Unlock()
		}
	})
	return nil
}

// forward passes an update of a game on. The token is that of the tournament: the one of the
// room means nothing outside.
func (d *Director) forward(m *member, u match.Update) {
	u.You.Token, u.You.IsHost, u.You.InLobby = m.token, m == d.host, false
	m.conn.send(u)
}

// leave takes a member out of the game on their screen.
func (d *Director) leave(m *member) {
	if inner := m.inner; inner != nil {
		m.table, m.inner = nil, nil
		_ = inner.Close()
	}
}
