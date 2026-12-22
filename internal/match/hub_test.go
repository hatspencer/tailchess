package match

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"tailchess/internal/chess"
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

func newHub(t *testing.T, cfg Config, opt HubOptions) *Hub {
	t.Helper()
	cfg.ID, cfg.HostColor, cfg.Created = "hub", "white", t0
	r, err := NewRoom(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if opt.BotDelay == nil {
		opt.BotDelay = func(int) time.Duration { return 0 }
	}
	h := NewHub(r, opt)
	t.Cleanup(func() { _ = h.Close() })
	return h
}

func attach(t *testing.T, h *Hub, req JoinRequest) Conn {
	t.Helper()
	c, err := h.Attach(req)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// until reads updates up to the first that is good.
func until(t *testing.T, c Conn, good func(Update) bool) Update {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case u, ok := <-c.Updates():
			if !ok {
				t.Fatal("the updates ended")
			}
			if good(u) {
				return u
			}
		case <-timeout:
			t.Fatal("no such update came")
		}
	}
}

func ply(n int) func(Update) bool {
	return func(u Update) bool { return u.Snap != nil && len(u.Snap.Moves) == n }
}

func failed(u Update) bool { return u.Err != nil }

func TestHubLatestWins(t *testing.T) {
	h := newHub(t, Config{}, HubOptions{})
	dan := attach(t, h, JoinRequest{Name: "dan", Role: RolePlayer})
	eva := attach(t, h, JoinRequest{Name: "eva", Role: RolePlayer})
	for i, m := range []string{"e4", "e5", "Nf3", "Nc6"} {
		must(t, []Conn{dan, eva}[i%2].Do(Move(m)))
	}
	u := <-dan.Updates()
	if len(u.Snap.Moves) != 4 || u.You.Color != "white" || u.You.Token == "" {
		t.Errorf("not the newest: %+v", u)
	}
	if err := dan.Do(Move("Ke5")); !errors.Is(err, ErrIllegalMove) {
		t.Errorf("got %v", err)
	}
	select {
	case u := <-dan.Updates():
		t.Errorf("a refusal sent an update: %+v", u)
	default:
	}

	// Another connection with the token takes over, and closing the old one changes nothing.
	dan2 := attach(t, h, JoinRequest{Name: "dan", Role: RolePlayer, Token: u.You.Token})
	if last := until(t, dan, failed); !errors.Is(last.Err, ErrReplaced) || last.Snap == nil {
		t.Errorf("%+v", last)
	}
	if _, open := <-dan.Updates(); open {
		t.Error("the channel is still open")
	}
	_ = dan.Close()
	if err := dan.Do(Do(OpResign)); !errors.Is(err, ErrClosed) {
		t.Errorf("got %v", err)
	}
	if s := h.Snapshot(); !s.Seats[0].Connected {
		t.Error("the seat was marked away")
	}
	_ = dan2.Close()
	if s := h.Snapshot(); s.Seats[0].Connected {
		t.Error("the seat was not marked away")
	}
	_ = h.Close()
	if u := until(t, eva, failed); !errors.Is(u.Err, ErrRoomClosed) {
		t.Errorf("got %v", u.Err)
	}
	if _, err := h.Attach(JoinRequest{Name: "x"}); !errors.Is(err, ErrRoomClosed) {
		t.Errorf("got %v", err)
	}
}

func TestHubFlagFalls(t *testing.T) {
	over := make(chan chess.Reason, 5)
	h := newHub(t, Config{
		TC:         TimeControl{Mode: ModeCustom, Initial: 50 * time.Millisecond},
		Tournament: true, Seats: &[2]SeatSpec{{Name: "dan"}, {Name: "eva"}},
	}, HubOptions{OnOver: func(_ chess.Result, r chess.Reason) { over <- r }})
	must(t, h.Start())
	if r := <-over; r != chess.Timeout {
		t.Errorf("ended by %s", r)
	}
	if s := h.State(); s.Result != chess.BlackWins {
		t.Errorf("%s", s.Result)
	}
	_ = h.Close()
	if len(over) != 0 {
		t.Error("the end was reported twice")
	}
}

func TestHubBot(t *testing.T) {
	clock := &fakeClock{now: t0}
	started, cancelled := make(chan struct{}), make(chan struct{})
	var once sync.Once
	bot := func(ctx context.Context, g *chess.Game, level int) (chess.Move, error) {
		if level != 4 {
			t.Errorf("level %d", level)
		}
		first := false
		once.Do(func() { first = true })
		if first {
			close(started)
			<-ctx.Done()
			close(cancelled)
			return chess.Move{}, ctx.Err()
		}
		return g.Position().ParseSAN("e5")
	}
	h := newHub(t, Config{Bot: &BotSeat{Level: 4}}, HubOptions{Now: clock.Now, Bot: bot})
	dan := attach(t, h, JoinRequest{Name: "dan", Role: RolePlayer})
	must(t, dan.Do(Move("a4")))
	<-started
	must(t, dan.Do(Say("hm"))) // does not disturb the bot
	select {
	case <-cancelled:
		t.Error("a chat line cancelled the bot")
	default:
	}
	must(t, dan.Do(Do(OpRequestTakeback)))
	<-cancelled
	must(t, dan.Do(Move("e4")))
	if u := until(t, dan, ply(2)); u.Snap.SANs[1] != "e5" {
		t.Errorf("%v", u.Snap.SANs)
	}
	// "e5" is no legal reply now: the game goes on with some move.
	must(t, dan.Do(Move("d4")))
	until(t, dan, ply(4))
}

func TestHubBotAnswersInTime(t *testing.T) {
	// A bot that thinks for as long as it may, with a delay longer than its clock.
	bot := func(ctx context.Context, g *chess.Game, _ int) (chess.Move, error) {
		<-ctx.Done()
		return g.Position().LegalMoves()[0], nil
	}
	h := newHub(t, Config{Bot: &BotSeat{Level: 1}, TC: TimeControl{Mode: ModeCustom, Initial: 2 * time.Second}},
		HubOptions{Bot: bot, BotDelay: func(int) time.Duration { return time.Hour }})
	dan := attach(t, h, JoinRequest{Name: "dan", Role: RolePlayer})
	must(t, dan.Do(Move("e4")))
	until(t, dan, ply(2))
}

func TestHubSaves(t *testing.T) {
	clock := &fakeClock{now: t0}
	gate := make(chan struct{})
	var saved []State // written by one goroutine, and read after Close
	overs := 0
	h := newHub(t, Config{TC: fast}, HubOptions{Now: clock.Now, OnOver: func(chess.Result, chess.Reason) { overs++ },
		OnChange: func(s State) {
			<-gate
			saved = append(saved, s)
		}})
	dan := attach(t, h, JoinRequest{Name: "dan", Role: RolePlayer})
	eva := attach(t, h, JoinRequest{Name: "eva", Role: RolePlayer})
	must(t, dan.Do(Move("e4")))
	must(t, dan.Do(Do(OpResign)))
	must(t, dan.Do(Do(OpOfferRematch)))
	must(t, eva.Do(Do(OpAcceptRematch)))
	must(t, eva.Do(Move("d4")))
	clock.add(7 * time.Second)
	close(gate)
	_ = h.Close()
	_ = h.Close()
	end := false
	for _, s := range saved {
		end = end || s.GameNo == 1 && s.Result == chess.BlackWins
	}
	last := saved[len(saved)-1]
	if !end || overs != 1 || last.GameNo != 2 || len(last.Moves) != 1 || last.Remaining != [2]int64{62000, 53000} {
		t.Errorf("end of game 1 saved: %v (%d), last: %+v", end, overs, last)
	}
	if len(saved) > 4 {
		t.Errorf("%d saves were not coalesced", len(saved))
	}
}
