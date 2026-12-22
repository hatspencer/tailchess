package tourney

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/match"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// foolsMate is the game that everybody plays here: Black wins.
var foolsMate = []string{"f2f3", "e7e5", "g2g4", "d8h4"}

func foolBot(_ context.Context, g *chess.Game, _ int) (chess.Move, error) {
	if g.Ply() >= len(foolsMate) {
		return chess.Move{}, errors.New("no idea")
	}
	return chess.ParseUCI(foolsMate[g.Ply()])
}

// stuckBot never moves.
func stuckBot(ctx context.Context, _ *chess.Game, _ int) (chess.Move, error) {
	<-ctx.Done()
	return chess.Move{}, ctx.Err()
}

func noDelay(int) time.Duration { return 0 }

type rig struct {
	*testing.T
	*Director
	clock *fakeClock
}

func newRig(t *testing.T, opt Options) *rig {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	opt = withClock(opt, clock)
	opt.ID, opt.HostName = "cup", "dan"
	d, err := NewDirector(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return &rig{t, d, clock}
}

func withClock(opt Options, clock *fakeClock) Options {
	opt.Now = clock.Now
	if opt.BotDelay == nil {
		opt.BotDelay = noDelay
	}
	if opt.Bot == nil {
		opt.Bot = foolBot
	}
	return opt
}

// pass lets time go by and wakes everything that has a timer.
func (r *rig) pass(d time.Duration) {
	r.Helper()
	r.reported()
	r.clock.add(d)
	r.reported()
	r.tick()
}

// reported waits until the Director knows of every game that has ended: a hub tells it from
// another goroutine than the players.
func (r *rig) reported() {
	r.Helper()
	waitFor(r.T, "the results", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, t := range r.tables {
			if !t.over && t.hub.State().Over() { // State looks at the clock
				return false
			}
		}
		return true
	})
}

func (r *rig) join(name string) match.Conn {
	r.Helper()
	return r.attach(match.JoinRequest{Name: name, Role: match.RolePlayer})
}

func (r *rig) attach(req match.JoinRequest) match.Conn {
	r.Helper()
	c, err := r.Attach(req)
	r.must(err)
	return c
}

func (r *rig) must(err error) {
	r.Helper()
	if err != nil {
		r.Fatal(err)
	}
}

func (r *rig) refuses(want *match.Error, got error) {
	r.Helper()
	if !errors.Is(got, want) {
		r.Errorf("got %v, want %v", got, want)
	}
}

// until reads updates up to the first that is good.
func (r *rig) until(c match.Conn, what string, good func(match.Update) bool) match.Update {
	r.Helper()
	timeout := time.After(20 * time.Second)
	for {
		select {
		case u, ok := <-c.Updates():
			if !ok {
				r.Fatalf("the updates ended before: %s", what)
			}
			if u.Snap == nil && u.Lobby == nil || (u.Snap == nil) != u.You.InLobby || u.You.Token == "" {
				r.Fatalf("neither the lobby nor a game, or a game in the lobby: %+v", u)
			}
			if good(u) {
				return u
			}
		case <-timeout:
			r.Fatalf("no update came: %s", what)
		}
	}
}

func (r *rig) phase(c match.Conn, p match.LobbyPhase, round int) match.Update {
	r.Helper()
	return r.until(c, fmt.Sprintf("%s %d", p, round), func(u match.Update) bool {
		return u.Lobby != nil && u.Lobby.Phase == p && u.Lobby.Round == round
	})
}

// playing waits for a running game that is not the one in the room before.
func (r *rig) playing(c match.Conn, before string) match.Update {
	r.Helper()
	return r.until(c, "a game after "+before, func(u match.Update) bool {
		return u.Snap != nil && u.Snap.Phase == match.PhasePlaying && u.You.Room != before
	})
}

func (r *rig) ended(c match.Conn) match.Update {
	r.Helper()
	return r.until(c, "the end of the game", func(u match.Update) bool { return u.Snap != nil && u.Snap.Phase == match.PhaseOver })
}

func (r *rig) do(c match.Conn, op match.Op) {
	r.Helper()
	r.must(c.Do(match.Do(op)))
}

func (r *rig) row(l *match.LobbySnapshot, name string) match.LobbyPlayer {
	r.Helper()
	for _, p := range l.Players {
		if p.Name == name {
			return p
		}
	}
	r.Fatalf("no %s in %+v", name, l.Players)
	return match.LobbyPlayer{}
}

// fool plays foolsMate through a connection until the tournament is over. It also answers the
// updates that the test has already read.
func (r *rig) fool(c match.Conn, read ...match.Update) *match.LobbySnapshot {
	r.Helper()
	answer := func(u match.Update) bool {
		switch {
		case u.Lobby != nil && u.Lobby.Phase == match.LobbyBreak && !r.row(u.Lobby, u.You.Name).Ready:
			_ = c.Do(match.LobbyReady(true)) // the next round can have started meanwhile
		case u.Snap != nil && u.Snap.Phase == match.PhaseOver:
			r.do(c, match.OpLobbyBack)
		case u.Snap != nil && u.Snap.Phase == match.PhasePlaying && u.Snap.Turn == u.You.Color:
			_ = c.Do(match.Move(foolsMate[len(u.Snap.Moves)]))
		}
		return u.Lobby != nil && u.Lobby.Phase == match.LobbyOver
	}
	for _, u := range read {
		answer(u)
	}
	return r.until(c, "the end of the tournament", answer).Lobby
}

func TestDirectorRoundRobin(t *testing.T) {
	var games []match.State // from one goroutine, read after Close
	var last DirectorState
	r := newRig(t, Options{Format: RoundRobin, Bots: 3, OnGame: func(s match.State) { games = append(games, s) },
		OnChange: func(s DirectorState) { last = s }})
	if i := r.Info(); i.Players != 3 || !i.SeatFree || i.Phase != match.PhaseWaiting || i.Host != "dan" || i.Time != "10+5" || i.Format != "roundrobin" {
		t.Errorf("%+v", i)
	}
	dan := r.join("dan")
	if u := r.phase(dan, match.LobbyGathering, 0); !u.You.IsHost || u.You.Role != match.RolePlayer || u.Lobby.Rounds != 3 || u.Lobby.Host != "dan" {
		t.Errorf("%+v", u)
	}
	r.do(dan, match.OpLobbyStart)
	if i := r.Info(); i.SeatFree || i.Phase != match.PhasePlaying || i.Round != 1 || i.Rounds != 3 {
		t.Errorf("%+v", i)
	}
	l := r.fool(dan)
	if l.Round != 3 || len(l.Pairings) != 3 || r.Info().Phase != match.PhaseOver {
		t.Fatalf("%+v", l)
	}
	score := map[string]int{}
	for _, round := range l.Pairings {
		for _, p := range round {
			if p.Result != "0-1" || p.Ply != 4 || p.Live || p.Room == "" {
				t.Errorf("%+v", p)
			}
			score[p.Black] += 2
		}
	}
	for i, p := range l.Players {
		if p.Score2 != score[p.Name] || p.Played != 3 || p.Wins*2 != p.Score2 || p.Wins+p.Losses != 3 || i > 0 && p.Score2 > l.Players[i-1].Score2 {
			t.Errorf("%+v, want %d", p, score[p.Name])
		}
	}
	if l.Winner != l.Players[0].Name || l.Players[0].Rank != 1 {
		t.Errorf("winner %q", l.Winner)
	}
	r.refuses(ErrTournamentOver, dan.Do(match.LobbyReady(true)))
	r.must(r.Close())
	if phase, _, _, winner := last.Progress(); len(games) != 6 || phase != match.LobbyOver || winner != l.Winner || len(last.Games) != 0 {
		t.Errorf("%d games, then %s %s", len(games), phase, winner)
	}
	if u := r.until(dan, "the end", func(u match.Update) bool { return u.Err != nil }); !errors.Is(u.Err, match.ErrRoomClosed) || u.Lobby == nil {
		t.Errorf("%+v", u)
	}
}

// Each game of a tournament ends on the board, for the side that the board says.
func TestDirectorBoardEndings(t *testing.T) {
	for _, c := range []struct {
		moves   string
		result  chess.Result
		reason  chess.Reason
		outcome string
	}{
		{"e4 e5 Bc4 Nc6 Qh5 Nf6 Qxf7", chess.WhiteWins, chess.Checkmate, "%s wins by checkmate"},
		{"e3 a5 Qh5 Ra6 Qxa5 h5 h4 Rah6 Qxc7 f6 Qxd7+ Kf7 Qxb7 Qd3 Qxb8 Qh7 Qxc8 Kg6 Qe6", chess.Draw, chess.Stalemate, "draw by stalemate"},
	} {
		moves := strings.Fields(c.moves)
		var games []match.State // from one goroutine, read after Close
		r := newRig(t, Options{Format: RoundRobin, Bots: 3, OnGame: func(s match.State) { games = append(games, s) },
			Bot: func(_ context.Context, g *chess.Game, _ int) (chess.Move, error) {
				return g.Position().ParseSAN(moves[g.Ply()])
			}})
		dan := r.join("dan")
		r.do(dan, match.OpLobbyStart)
		ends := 0
		r.until(dan, "the end of the tournament", func(u match.Update) bool {
			s := u.Snap
			switch {
			case u.Lobby != nil && u.Lobby.Phase == match.LobbyBreak && !r.row(u.Lobby, "dan").Ready:
				_ = dan.Do(match.LobbyReady(true)) // the next round can have started meanwhile
			case s != nil && s.Phase == match.PhaseOver:
				want := c.outcome
				if w, won := c.result.Winner(); won {
					want = fmt.Sprintf(want, s.Seats[w].Name)
				}
				if s.Result != c.result || s.Reason != c.reason || s.Outcome != want {
					t.Errorf("%s (%s), %q, want %q", s.Result, s.Reason, s.Outcome, want)
				}
				ends++
				r.do(dan, match.OpLobbyBack)
			case s != nil && len(s.Moves) == len(moves):
				t.Errorf("after the last move the game is %s", s.Phase)
			case s != nil && s.Phase == match.PhasePlaying && s.Turn == u.You.Color:
				_ = dan.Do(match.Move(moves[len(s.Moves)]))
			}
			return u.Lobby != nil && u.Lobby.Phase == match.LobbyOver
		})
		_ = r.Close()
		if ends < 3 || len(games) != 6 {
			t.Errorf("dan saw %d ends, and %d games were reported", ends, len(games))
		}
		for _, g := range games {
			if g.Result != c.result || g.Reason != c.reason {
				t.Errorf("%s: %s (%s)", g.ID, g.Result, g.Reason)
			}
		}
	}
}

func TestDirectorKnockoutReplay(t *testing.T) {
	r := newRig(t, Options{Format: Knockout})
	dan, eva, pia := r.join("dan"), r.join("eva"), r.join("pia") // dan has the bye
	r.do(dan, match.OpLobbyStart)
	if u := r.phase(dan, match.LobbyRound, 1); u.Lobby.Pairings[0][0].Result != match.ResultBye || u.Lobby.Pairings[0][0].Room != "" {
		t.Errorf("%+v", u.Lobby.Pairings)
	}
	draw := func(room string) match.Update {
		t.Helper()
		first := r.playing(eva, room)
		r.playing(pia, room)
		r.do(eva, match.OpOfferDraw)
		r.do(pia, match.OpAcceptDraw)
		if u := r.ended(eva); u.Snap.Result != chess.Draw {
			t.Errorf("%s", u.Snap.Result)
		}
		r.ended(pia)
		r.until(dan, "the draw in the lobby", func(u match.Update) bool {
			return strings.Contains(u.Lobby.Chat[len(u.Lobby.Chat)-1].Text, "agreement")
		})
		return first
	}
	first := draw("")
	r.pass(7 * time.Second) // still on the screen
	if len(r.tables) != 1 {
		t.Fatalf("%d tables", len(r.tables))
	}
	r.pass(2 * time.Second)
	replay := draw(first.You.Room)
	if replay.You.Color == first.You.Color || replay.Snap.TC.String() != "blitz 3+2" || first.Snap.TC.String() != "rapid 10+5" {
		t.Errorf("%s %s after %s", replay.You.Color, replay.Snap.TC, first.You.Color)
	}
	// Black of the replay goes on. After the result comes the break, and after it the final.
	black, white := eva, pia
	if replay.You.Color == "white" {
		black, white = pia, eva
	}
	r.pass(9 * time.Second)
	if u := r.phase(white, match.LobbyBreak, 1); !r.row(u.Lobby, u.You.Name).Eliminated || !u.Lobby.NextRoundAt.After(r.clock.Now()) {
		t.Errorf("%+v", u.Lobby)
	}
	r.pass(12 * time.Second)
	r.playing(dan, "")
	r.playing(black, replay.You.Room)
	r.do(black, match.OpResign)
	r.ended(dan)
	r.pass(9 * time.Second)
	if u := r.phase(dan, match.LobbyOver, 2); u.Lobby.Winner != "dan" || r.row(u.Lobby, "dan").Tiebreak != 2 {
		t.Errorf("%+v", u.Lobby)
	}
}

func TestDirectorReadyEndsBreak(t *testing.T) {
	r := newRig(t, Options{Format: RoundRobin})
	dan, eva, pia := r.join("dan"), r.join("eva"), r.join("pia")
	all := []match.Conn{dan, eva, pia}
	r.do(dan, match.OpLobbyStart)
	r.phase(dan, match.LobbyRound, 1) // eva and pia play
	r.playing(eva, "")
	r.refuses(ErrPlaying, eva.Do(match.LobbyReady(true)))
	r.do(eva, match.OpResign)
	r.ended(pia)
	for _, c := range all {
		r.do(c, match.OpLobbyBack)
		r.phase(c, match.LobbyBreak, 1)
	}
	for _, c := range all[:2] {
		r.must(c.Do(match.LobbyReady(true)))
	}
	r.must(eva.Do(match.LobbyReady(false)))
	r.must(pia.Do(match.LobbyReady(true)))
	if i := r.Info(); i.Round != 1 {
		t.Fatal("the round started without eva")
	}
	r.must(eva.Do(match.LobbyReady(true)))
	if i := r.Info(); i.Round != 2 {
		t.Fatal("the round did not start")
	}
	// Those who are away do not hold up the others, and their clock runs in the next round.
	r.must(pia.Close())
	r.playing(dan, "")
	r.do(dan, match.OpResign)
	r.ended(eva)
	for _, c := range all[:2] {
		r.do(c, match.OpLobbyBack)
		r.phase(c, match.LobbyBreak, 2)
		r.must(c.Do(match.LobbyReady(true)))
	}
	u := r.playing(dan, "")
	if u.You.Color == "white" {
		r.must(dan.Do(match.Move("e4")))
	}
	r.pass(11 * time.Minute)
	if u := r.ended(dan); u.Snap.Reason != chess.Timeout || u.Snap.Outcome != "pia ran out of time, dan wins" {
		t.Errorf("%s", u.Snap.Outcome)
	}
}

func TestDirectorAbsentPlayerLosesOnTime(t *testing.T) {
	r := newRig(t, Options{Format: RoundRobin, Bots: 2, Bot: stuckBot, TC: match.Resolve(match.ModeBullet, "1+0")})
	dan := r.join("dan")
	r.do(dan, match.OpLobbyStart) // dan has the bye in round 1
	r.must(dan.Close())
	waitFor(t, "the end", func() bool { r.pass(time.Minute); return r.Info().Phase == match.PhaseOver })
	back := r.join("dan") // the name does not open a place that was never saved
	if u := r.phase(back, match.LobbyOver, 3); u.You.Role != match.RoleSpectator || u.You.IsHost || r.row(u.Lobby, "dan").Losses == 0 {
		t.Errorf("%+v %+v", u.You, u.Lobby.Players)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

func TestDirectorSpectator(t *testing.T) {
	r := newRig(t, Options{Format: RoundRobin, Bots: 3, Bot: stuckBot})
	dan := r.join("dan")
	max := r.attach(match.JoinRequest{Name: "max", Role: match.RoleSpectator})
	r.refuses(match.ErrNotHost, max.Do(match.Do(match.OpLobbyStart)))
	r.refuses(match.ErrNotPlayer, max.Do(match.LobbyReady(true)))
	r.refuses(match.ErrNotPlayer, max.Do(match.Do(match.OpLobbyWithdraw)))
	r.refuses(ErrInLobby, max.Do(match.Say("hi")))
	r.do(dan, match.OpLobbyStart)
	own := r.playing(dan, "").You
	u := r.phase(max, match.LobbyRound, 1)
	var other string
	for _, p := range u.Lobby.Pairings[0] {
		if !p.Live || p.Room == "" {
			t.Errorf("%+v", p)
		}
		if p.Room != own.Room {
			other = p.Room
		}
	}
	r.refuses(ErrNoSuchGame, max.Do(match.LobbyWatch("nope")))
	r.must(max.Do(match.LobbyWatch(own.Room)))
	in := r.playing(max, "")
	if in.You.Role != match.RoleSpectator || in.You.Room != own.Room || in.You.Token != u.You.Token || in.You.Color != "" {
		t.Errorf("%+v", in.You)
	}
	r.refuses(match.ErrNotPlayer, max.Do(match.Do(match.OpResign)))
	r.must(max.Do(match.Say("good luck")))
	r.until(dan, "the chat", func(u match.Update) bool { return u.Snap.Chat[len(u.Snap.Chat)-1].From == "max" })
	// From one game to the other, to the lobby, and in again under the same name.
	r.must(max.Do(match.LobbyWatch(other)))
	r.playing(max, own.Room)
	r.do(max, match.OpLobbyBack)
	r.phase(max, match.LobbyRound, 1)
	r.must(max.Do(match.LobbyWatch(own.Room)))
	if u := r.playing(max, ""); u.You.Name != "max" || !reflect.DeepEqual(u.Snap.Spectators, []string{"max"}) {
		t.Errorf("%+v %v", u.You, u.Snap.Spectators)
	}
	// A player can look into the lobby and has to go back to their own game.
	r.do(dan, match.OpLobbyBack)
	r.phase(dan, match.LobbyRound, 1)
	r.refuses(ErrPlaying, dan.Do(match.LobbyWatch(other)))
	r.must(dan.Do(match.LobbyWatch(own.Room)))
	if u := r.playing(dan, ""); u.You.Color != own.Color || !u.You.IsHost {
		t.Errorf("%+v", u.You)
	}
	r.do(dan, match.OpResign)
	r.ended(max)
	r.pass(9 * time.Second)
	waitFor(t, "the lobby", func() bool {
		r.pass(time.Second)
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.byName("max").table == nil
	})
	r.phase(max, match.LobbyRound, 1)
}

func (d *Director) byName(name string) *member {
	for _, m := range d.members {
		if m.name == name {
			return m
		}
	}
	return nil
}

func TestDirectorWithdraw(t *testing.T) {
	r := newRig(t, Options{Format: RoundRobin})
	dan, eva, pia, kim := r.join("dan"), r.join("eva"), r.join("pia"), r.join("kim")
	r.do(kim, match.OpLobbyWithdraw) // before the start: only out of the field
	if u := r.phase(kim, match.LobbyGathering, 0); u.You.Role != match.RoleSpectator || len(u.Lobby.Players) != 3 {
		t.Errorf("%+v", u)
	}
	r.do(dan, match.OpLobbyStart)
	r.playing(eva, "")
	r.do(eva, match.OpLobbyBack) // also from the lobby
	r.do(eva, match.OpLobbyWithdraw)
	if u := r.ended(pia); u.Snap.Reason != chess.Resignation {
		t.Errorf("%s", u.Snap.Reason)
	}
	r.refuses(match.ErrNotPlayer, eva.Do(match.Do(match.OpLobbyWithdraw)))
	r.do(pia, match.OpLobbyBack)
	u := r.phase(dan, match.LobbyBreak, 1)
	if p := r.row(u.Lobby, "eva"); !p.Withdrawn || p.Losses != 1 || r.row(u.Lobby, "pia").Wins != 1 {
		t.Errorf("%+v", u.Lobby.Players)
	}
	// Eva does not have to be ready any more.
	r.must(dan.Do(match.LobbyReady(true)))
	r.must(pia.Do(match.LobbyReady(true)))
	// Round 2 would be dan against eva, and pia's bye: it is skipped.
	if i := r.Info(); i.Round != 3 {
		t.Errorf("round %d", i.Round)
	}
	// With the second withdrawal one player is left, and wins.
	r.do(dan, match.OpLobbyWithdraw)
	r.pass(time.Minute)
	if u := r.phase(kim, match.LobbyOver, r.Info().Round); u.Lobby.Winner != "pia" {
		t.Errorf("%+v", u.Lobby)
	}
}

func TestDirectorGathering(t *testing.T) {
	r := newRig(t, Options{Format: RoundRobin, Bots: 99, TC: match.Resolve(match.ModeUntimed, ""), Name: "The \x1b[31mCup"})
	dan := r.join("dan")
	u := r.phase(dan, match.LobbyGathering, 0)
	if len(u.Lobby.Players) != 10 || u.Lobby.TC.String() != "rapid 10+5" || u.Lobby.Name != "The Cup" || r.Info().SeatFree {
		t.Errorf("%+v", u.Lobby)
	}
	if u := r.phase(r.join("dan"), match.LobbyGathering, 0); u.You.Name != "dan (2)" || u.You.Role != match.RoleSpectator || u.You.IsHost {
		t.Errorf("%+v", u.You)
	}
	for i := range maxSpectators - 1 {
		r.join(fmt.Sprint("fan", i))
	}
	_, err := r.Attach(match.JoinRequest{Name: "late"})
	r.refuses(match.ErrFull, err)
	// The token takes the place over.
	again := r.attach(match.JoinRequest{Name: "x", Role: match.RolePlayer, Token: r.HostToken()})
	if last := r.until(dan, "the end", func(u match.Update) bool { return u.Err != nil }); !errors.Is(last.Err, match.ErrReplaced) {
		t.Errorf("%v", last.Err)
	}
	r.refuses(match.ErrClosed, dan.Do(match.LobbySay("hi")))
	r.must(dan.Close())
	for range chatBurst {
		r.must(again.Do(match.LobbySay("hi\x1b[2J")))
	}
	r.refuses(match.ErrChatFast, again.Do(match.LobbySay("hi")))
	r.refuses(match.ErrChatEmpty, again.Do(match.LobbySay(" ")))
	if u := r.phase(again, match.LobbyGathering, 0); !u.You.IsHost || u.You.Name != "dan" || u.Lobby.Chat[len(u.Lobby.Chat)-1].Text != "hi" {
		t.Errorf("%+v", u)
	}

	r = newRig(t, Options{Format: Knockout, Bots: 1})
	dan, eva, pia := r.join("dan"), r.join("eva"), r.join("pia")
	token := r.phase(pia, match.LobbyGathering, 0).You.Token
	r.must(eva.Close())
	r.must(pia.Close())
	r.refuses(ErrTooFewPlayers, dan.Do(match.Do(match.OpLobbyStart)))
	r.join("kim")
	r.do(dan, match.OpLobbyStart)
	r.refuses(ErrAlreadyStarted, dan.Do(match.Do(match.OpLobbyStart)))
	// Pia was not here at the start.
	if u := r.phase(r.attach(match.JoinRequest{Name: "pia", Role: match.RolePlayer, Token: token}), match.LobbyRound, 1); u.You.Role != match.RoleSpectator ||
		len(u.Lobby.Players) != 3 {
		t.Errorf("%+v", u)
	}

	for _, opt := range []Options{{ID: "x", Format: "single"}, {ID: "X", Format: Swiss}, {ID: strings.Repeat("x", 25), Format: Swiss}, {Format: Swiss}} {
		if _, err := NewDirector(opt); err == nil {
			t.Errorf("%+v was accepted", opt)
		}
	}
}

func reloaded(t *testing.T, s DirectorState) DirectorState {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var out DirectorState
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDirectorRestore(t *testing.T) {
	var last DirectorState
	r := newRig(t, Options{Format: Swiss, Rounds: 3, Bots: 2, OnChange: func(s DirectorState) { last = s }})
	dan, eva := r.join("dan"), r.join("eva")
	r.do(dan, match.OpLobbyStart)
	r.playing(eva, "")
	u := r.playing(dan, "")
	black := u.You.Color == "black"
	if !black {
		r.must(dan.Do(match.Move(foolsMate[0])))
	}
	turn := func(u match.Update) bool { return len(u.Snap.Moves) >= 1 && u.Snap.Turn == u.You.Color }
	if !turn(u) { // the computer can have moved at once
		r.until(dan, "a move", turn)
	}
	r.clock.add(30 * time.Second)
	r.must(r.Close())

	s := reloaded(t, last)
	if !s.Begun() || len(s.Games) == 0 || !reflect.DeepEqual(s, reloaded(t, r.State())) {
		t.Fatalf("%+v", s)
	}
	clock := &fakeClock{now: r.clock.Now().Add(24 * time.Hour)}
	d, err := RestoreDirector(s, withClock(Options{}, clock))
	r.must(err)
	defer func() { _ = d.Close() }()
	r = &rig{t, d, clock}
	if i := r.Info(); i.Round != 1 || i.Rounds != 3 || i.Players != 4 || i.Host != "dan" {
		t.Errorf("%+v", i)
	}
	// A stranger is not the host.
	if u := r.phase(r.join("zoe"), match.LobbyRound, 1); u.You.IsHost || u.You.Role != match.RoleSpectator {
		t.Errorf("%+v", u.You)
	}
	eva = r.join("eva")
	evas := r.until(eva, "eva's place", func(match.Update) bool { return true })
	if evas.You.Role != match.RolePlayer || evas.You.IsHost {
		t.Errorf("%+v", evas.You)
	}
	r.clock.add(time.Minute) // dan's clock stands still
	dan = r.attach(match.JoinRequest{Name: "dan", Role: match.RolePlayer, Token: r.HostToken()})
	u = r.playing(dan, "")
	c, _ := u.You.Side()
	if left := u.Snap.Remaining(c, r.clock.Now()); !u.You.IsHost || len(u.Snap.Moves) == 0 || left > 10*time.Minute-20*time.Second || left < 9*time.Minute {
		t.Errorf("%s left, %+v", left, u.You)
	}
	ends := make(chan *match.LobbySnapshot)
	go func() { ends <- r.fool(dan, u) }()
	go func() { ends <- r.fool(eva, evas) }()
	for range 2 {
		select {
		case l := <-ends:
			points := 0
			for _, p := range l.Players {
				points += p.Score2
			}
			if l.Round != 3 || points != 12 {
				t.Errorf("%+v", l)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the tournament did not end")
		}
	}

	// The break and the end are restored too.
	s = reloaded(t, r.State())
	d2, err := RestoreDirector(s, withClock(Options{}, clock))
	r.must(err)
	defer func() { _ = d2.Close() }()
	if i := d2.Info(); i.Phase != match.PhaseOver {
		t.Errorf("%+v", i)
	}
}

func TestDirectorRestoredGameWaits(t *testing.T) {
	r := newRig(t, Options{Format: RoundRobin, Bots: 1})
	dan, eva := r.join("dan"), r.join("eva")
	r.do(dan, match.OpLobbyStart)
	r.must(eva.Close())
	s := reloaded(t, r.State())
	r.must(r.Close())
	for _, how := range []string{"time", "host"} {
		d, err := RestoreDirector(s, withClock(Options{Bot: stuckBot}, r.clock))
		r.must(err)
		r := &rig{t, d, r.clock}
		dan := r.attach(match.JoinRequest{Token: r.HostToken()})
		started := func() bool {
			r.mu.Lock()
			defer r.mu.Unlock()
			for _, tb := range r.tables {
				return tb.hub.Info().Phase == match.PhasePlaying
			}
			return false
		}
		if started() {
			t.Error("the game did not wait for eva")
		}
		if how == "time" {
			r.pass(119 * time.Second)
			if started() {
				t.Error("too soon")
			}
			r.pass(time.Second)
		} else {
			r.do(dan, match.OpLobbyStart)
		}
		if !started() {
			t.Errorf("%s did not start the game", how)
		}
		r.must(r.Close())
	}
}

func TestDirectorStateCheck(t *testing.T) {
	r := newRig(t, Options{Format: RoundRobin, Bots: 2, Bot: stuckBot})
	dan := r.join("dan")
	r.join("eva")
	r.do(dan, match.OpLobbyStart)
	good := r.State()
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	for name, damage := range map[string]func(*DirectorState){
		"version":     func(s *DirectorState) { s.Version = 9 },
		"id":          func(s *DirectorState) { s.ID = "../x" },
		"format":      func(s *DirectorState) { s.Config.Format = Swiss },
		"clock":       func(s *DirectorState) { s.TC = match.TimeControl{} },
		"host token":  func(s *DirectorState) { s.HostToken = "" },
		"token":       func(s *DirectorState) { s.Players[0].Token = "x" },
		"same token":  func(s *DirectorState) { s.Players[0].Token = s.Players[1].Token },
		"same name":   func(s *DirectorState) { s.Players[0].Name = s.Players[1].Name },
		"name":        func(s *DirectorState) { s.Players[0].Name = "\x1b[2J" },
		"bot":         func(s *DirectorState) { s.Players[3].Bot = 9 },
		"player gone": func(s *DirectorState) { s.Players = s.Players[1:] },
		"tables":      func(s *DirectorState) { s.Tournament.Rounds = nil },
		"same game":   func(s *DirectorState) { s.Games[1] = s.Games[0] },
		"game":        func(s *DirectorState) { s.Games[0].Moves = []string{"e2e5"} },
		"game player": func(s *DirectorState) { s.Games[0].Seats[0].Name = "zoe" },
		"date":        func(s *DirectorState) { s.Created = time.Date(20000, 1, 1, 0, 0, 0, 0, time.UTC) },
	} {
		s := reloaded(t, good)
		damage(&s)
		if _, err := RestoreDirector(s, Options{}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// With the real clock and its timers, many connections at once, and nothing left behind.
func TestDirectorCloseLeaksNothing(t *testing.T) {
	before := runtime.NumGoroutine()
	for _, wait := range []bool{true, false} {
		d, err := NewDirector(Options{ID: "cup", Format: Swiss, Bots: 3, Bot: foolBot, BotDelay: noDelay, Break: 5 * time.Millisecond,
			ResultTime: 5 * time.Millisecond, OnChange: func(DirectorState) {}})
		if err != nil {
			t.Fatal(err)
		}
		r := &rig{T: t, Director: d}
		var conns []match.Conn
		for _, name := range []string{"dan", "eva", "pia", "kim", "max"} {
			conns = append(conns, r.join(name))
		}
		r.do(conns[0], match.OpLobbyStart)
		var players sync.WaitGroup
		for _, c := range conns {
			players.Go(func() {
				for u := range c.Updates() {
					switch {
					case u.Snap != nil && u.Snap.Phase == match.PhasePlaying && u.Snap.Turn == u.You.Color && len(u.Snap.Moves) < 4:
						_ = c.Do(match.Move(foolsMate[len(u.Snap.Moves)]))
					case u.Lobby != nil && u.Lobby.Phase == match.LobbyRound:
						for _, p := range u.Lobby.Pairings[u.Lobby.Round-1] {
							_ = c.Do(match.LobbyWatch(p.Room))
						}
					}
				}
			})
		}
		if wait {
			waitFor(t, "the end", func() bool { return d.Info().Phase == match.PhaseOver })
		}
		_ = d.Close()
		_ = d.Close()
		players.Wait()
		if _, err := d.Attach(match.JoinRequest{Name: "x"}); !errors.Is(err, match.ErrRoomClosed) {
			t.Errorf("got %v", err)
		}
	}
	waitFor(t, "the goroutines", func() bool { return runtime.NumGoroutine() <= before })
}
