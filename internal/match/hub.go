package match

import (
	"context"
	"sync"
	"time"

	"tailchess/internal/chess"
)

// BotFunc finds the computer's move in g, which is a copy of its own. The context ends when the
// move is no longer wanted, and in a timed game also when the move has to be there: then the
// best move so far is the answer.
type BotFunc func(ctx context.Context, g *chess.Game, level int) (chess.Move, error)

// HubOptions are the outside world of a Hub. Every field can be left out.
type HubOptions struct {
	Now func() time.Time // time.Now by default
	// Bot plays the computer's seat. Without it, or when it fails, the first legal move is
	// played, so that a game never hangs.
	Bot BotFunc
	// OnChange gets the state after every change, for the autosave. Calls come one at a time
	// from one goroutine. When it is slow, states between are dropped, but never the last one
	// and never the end of a game. It must not call Close.
	OnChange func(State)
	// OnOver gets the end of each game once, from the same goroutine and after OnChange had
	// that state. An aborted game ends with chess.InProgress and chess.Abandoned. It must not
	// call Close either: do that from another goroutine.
	OnOver func(chess.Result, chess.Reason)
	// BotDelay is the least time before a reply of the computer; 600 ms by default.
	BotDelay func(level int) time.Duration
}

// Update is one message to a connection. Snap and Lobby are shared: do not change them.
type Update struct {
	Snap *Snapshot // nil while you are in the lobby of a tournament
	// Lobby is the tournament around the game, nil in a single game.
	Lobby *LobbySnapshot
	You   You
	Err   error  // set on the last update before the channel closes, and only there
	Info  string // a word on the connection itself; a Hub leaves it empty, a network client can use it
}

// Conn is one participant's end of a room, in this process or over the network.
type Conn interface {
	// Updates gives the newest state of the room: a slow reader misses the ones between. The
	// last update has Err, and then the channel closes.
	Updates() <-chan Update
	// Do runs a command. A refusal of the room is an *Error.
	Do(Command) error
	// Close leaves. A player's seat stays theirs.
	Close() error
}

// Hub runs a Room for many goroutines: it watches the clock, moves for the computer and tells
// every connection what changed.
type Hub struct {
	opt HubOptions

	mu     sync.Mutex
	room   *Room
	conns  map[ParticipantID]*hubConn
	sent   uint64 // the room's Seq at the last fan-out
	timer  *time.Timer
	closed bool

	botGen    uint64 // the room's turnGen that the bot thinks about
	botCancel context.CancelFunc
	bots      sync.WaitGroup

	saves     []State
	overNo    int // the last game whose end is known
	saveReady *sync.Cond
	saverDone chan struct{}
}

// NewHub takes over room: nothing else may use it from now on.
func NewHub(room *Room, opt HubOptions) *Hub {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.BotDelay == nil {
		opt.BotDelay = func(int) time.Duration { return 600 * time.Millisecond }
	}
	h := &Hub{opt: opt, room: room, conns: map[ParticipantID]*hubConn{}, sent: room.seq, saverDone: make(chan struct{})}
	h.saveReady = sync.NewCond(&h.mu)
	h.timer = time.AfterFunc(time.Hour, h.tick)
	if room.phase == PhaseOver {
		h.overNo = room.gameNo
	}
	if !h.reports() {
		close(h.saverDone)
	} else {
		go h.saver()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.settle()
	return h
}

// reports says whether someone listens for states.
func (h *Hub) reports() bool { return h.opt.OnChange != nil || h.opt.OnOver != nil }

// Start is Room.Start: it starts a tournament game, or any game whose player stays away.
func (h *Hub) Start() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return ErrRoomClosed
	}
	err := h.room.Start(h.opt.Now())
	h.settle()
	return err
}

// State is the room as it has to be saved now.
func (h *Hub) State() State {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.room.State(h.opt.Now())
	h.settle()
	return s
}

// Attach joins the room. A participant who joins again by token takes over from the old
// connection, which ends with ErrReplaced.
func (h *Hub) Attach(req JoinRequest) (Conn, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrRoomClosed
	}
	id, _, err := h.room.Join(h.opt.Now(), req)
	if err != nil {
		h.settle()
		return nil, err
	}
	if old := h.conns[id]; old != nil {
		old.end(ErrReplaced)
	}
	c := &hubConn{hub: h, id: id, ch: make(chan Update, 1)}
	h.conns[id] = c
	h.settle()
	return c, nil
}

// Info describes the room without joining it.
func (h *Hub) Info() Info {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.room.Info()
}

// Snapshot is the room as it is now.
func (h *Hub) Snapshot() Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.room.Snapshot(h.opt.Now())
	h.settle()
	return s
}

// Close ends every connection with ErrRoomClosed. It returns when OnChange has had the final
// state, with the clocks as they are now. The error is always nil.
func (h *Hub) Close() error {
	h.mu.Lock()
	if !h.closed {
		h.settle()
		if h.reports() {
			h.queueSave(h.room.State(h.opt.Now()))
		}
		h.closed = true
		h.timer.Stop()
		h.stopBot()
		for _, c := range h.conns {
			c.end(ErrRoomClosed)
		}
		h.saveReady.Broadcast()
	}
	h.mu.Unlock()
	h.bots.Wait()
	<-h.saverDone
	return nil
}

func (h *Hub) tick() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.room.Tick(h.opt.Now())
		h.settle()
	}
}

// settle follows a call into the room, with the lock held: it tells everyone if something
// changed, and sets the timer and the bot for what comes next.
func (h *Hub) settle() {
	if h.closed {
		return
	}
	now := h.opt.Now()
	h.room.Tick(now)
	if h.room.seq != h.sent {
		h.sent = h.room.seq
		snap := h.room.Snapshot(now)
		for id, c := range h.conns {
			you, _ := h.room.You(id)
			c.send(Update{Snap: &snap, You: you})
		}
		if h.reports() {
			h.queueSave(h.room.State(now))
		}
	}
	if at, ok := h.room.NextDeadline(now); ok {
		h.timer.Reset(max(at.Sub(now), time.Millisecond))
	} else {
		h.timer.Stop()
	}
	h.runBot(now)
}

func (h *Hub) stopBot() {
	if h.botCancel != nil {
		h.botCancel()
		h.botCancel = nil
	}
}

func (h *Hub) runBot(now time.Time) {
	if h.botGen == h.room.turnGen {
		return
	}
	h.botGen = h.room.turnGen
	h.stopBot()
	id, level, ok := h.room.botToMove()
	if !ok {
		return
	}
	// The computer spends its clock like a careful player, and never waits itself into a loss.
	ctx, cancel := context.WithCancel(context.Background())
	think, delay := ctx, h.opt.BotDelay(level)
	stopThinking := context.CancelFunc(func() {})
	if h.room.clockRunning() {
		left := h.room.clock(now)[h.room.turn()]
		budget := min(left/20+h.room.tc.Increment/2, left/2)
		think, stopThinking = context.WithTimeout(ctx, budget)
		delay = min(delay, budget)
	}
	h.botCancel = cancel
	g, gen, start := h.room.game.Clone(), h.botGen, time.Now()
	h.bots.Add(1)
	go func() {
		defer h.bots.Done()
		defer cancel()
		defer stopThinking()
		var m chess.Move
		legal := false
		if h.opt.Bot != nil {
			if found, err := h.opt.Bot(think, g.Clone(), level); err == nil {
				m, legal = found, g.Position().IsLegal(found)
			}
		}
		if !legal {
			m = g.Position().LegalMoves()[0]
		}
		wait := time.NewTimer(delay - time.Since(start))
		defer wait.Stop()
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.closed || ctx.Err() != nil || h.room.turnGen != gen {
			return
		}
		_ = h.room.Do(h.opt.Now(), id, Move(m.UCI()))
		h.settle()
	}()
}

func (h *Hub) queueSave(s State) {
	if n := len(h.saves); n > 0 && h.saves[n-1].GameNo == s.GameNo {
		h.saves[n-1] = s
	} else {
		h.saves = append(h.saves, s)
	}
	h.saveReady.Signal()
}

func (h *Hub) saver() {
	defer close(h.saverDone)
	h.mu.Lock()
	defer h.mu.Unlock()
	for {
		for len(h.saves) == 0 {
			if h.closed {
				return
			}
			h.saveReady.Wait()
		}
		s := h.saves[0]
		h.saves = h.saves[1:]
		ended := s.Over() && s.GameNo != h.overNo
		if ended {
			h.overNo = s.GameNo
		}
		h.mu.Unlock()
		if h.opt.OnChange != nil {
			h.opt.OnChange(s)
		}
		if ended && h.opt.OnOver != nil {
			h.opt.OnOver(s.Result, s.Reason)
		}
		h.mu.Lock()
	}
}

// hubConn is a connection within the process. The hub's lock guards it, and only its holder
// sends.
type hubConn struct {
	hub  *Hub
	id   ParticipantID
	ch   chan Update // holds one: the newest
	last Update
	done bool
}

func (c *hubConn) send(u Update) {
	select {
	case <-c.ch:
	default:
	}
	c.last = u
	c.ch <- u
}

// end closes the channel after a last update. That one repeats the newest snapshot, because it
// can replace an update that was not read yet.
func (c *hubConn) end(err error) {
	if c.done {
		return
	}
	c.done = true
	c.last.Err = err
	c.send(c.last)
	close(c.ch)
	delete(c.hub.conns, c.id)
}

func (c *hubConn) Updates() <-chan Update { return c.ch }

func (c *hubConn) Do(cmd Command) error {
	h := c.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	if c.done {
		return ErrClosed
	}
	err := h.room.Do(h.opt.Now(), c.id, cmd)
	h.settle()
	return err
}

func (c *hubConn) Close() error {
	h := c.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	if !c.done {
		c.end(ErrClosed)
		h.room.Disconnect(h.opt.Now(), c.id)
		h.settle()
	}
	return nil
}
