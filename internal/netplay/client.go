package netplay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"tailchess/internal/match"
	"tailchess/internal/plain"
	"tailchess/internal/tailnet"
)

// The words of Update.Info when the connection goes and comes back.
const (
	InfoLost = "connection lost, trying again"
	InfoBack = "back online"
)

// DialOptions change how a client connects. The zero value is right for a game.
type DialOptions struct {
	// Timeout is for one try to connect and join; 10 seconds by default.
	Timeout time.Duration

	timing timing
}

// Address is addr with a port: a name or an IP address without one gets tailnet.DefaultPort.
func Address(addr string) string {
	addr = strings.TrimSpace(addr)
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = strings.Trim(addr, "[]"), ""
	}
	if port == "" {
		port = strconv.Itoa(tailnet.DefaultPort)
	}
	return net.JoinHostPort(host, port)
}

// Dial joins the game at addr. The error of a host that refuses is a *match.Error. ctx is for
// the call alone: Close ends the connection.
//
// The connection comes back by itself after it drops, with the token from the join. Update.Info
// says so, on an update that repeats the last state. In the meantime Do gives ErrOffline.
//
// Do waits for the answer of the host, one round trip or more: do not call it from a loop that
// draws.
func Dial(ctx context.Context, addr string, req match.JoinRequest, opts DialOptions) (match.Conn, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Second
	}
	if opts.timing == (timing{}) {
		opts.timing = defaultTiming
	}
	c := &client{addr: Address(addr), timeout: opts.Timeout, t: opts.timing,
		join:    joinLine{Name: req.Name, Role: req.Role, Token: req.Token},
		updates: make(chan match.Update, 1), done: make(chan struct{}), waiting: map[uint64]chan error{}}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	w, err := c.connect(ctx)
	if err != nil {
		c.cancel()
		return nil, err
	}
	c.attach(w)
	go c.run(w)
	return c, nil
}

// client is a match.Conn over the network.
type client struct {
	addr    string
	timeout time.Duration
	t       timing
	ctx     context.Context // until Close
	cancel  context.CancelFunc
	done    chan struct{} // closed when run is over

	// Of run alone, and of Dial before it.
	join    joinLine
	last    match.Update
	updates chan match.Update // holds one: the newest

	mu      sync.Mutex
	w       *wire // nil while there is no connection
	ended   bool
	id      uint64
	waiting map[uint64]chan error // commands without an answer yet
}

// connect opens a connection and joins.
func (c *client) connect(ctx context.Context) (*wire, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	w, a, _, err := open(ctx, c.addr, hello{Proto: Proto, Join: &c.join})
	if err != nil {
		return nil, err
	}
	c.join.Game = a.Game
	return w, nil
}

// open dials, says hello and reads the answer, all until ctx is done. ping is the time from the
// hello to the answer.
func open(ctx context.Context, addr string, h hello) (w *wire, a answer, ping time.Duration, err error) {
	nc, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, a, 0, unreachable(ctx, addr, err)
	}
	stop := context.AfterFunc(ctx, func() { _ = nc.Close() })
	defer func() {
		if !stop() && err == nil {
			err = unreachable(ctx, addr, ctx.Err())
		}
		if err != nil {
			_ = nc.Close()
			w = nil
		}
	}()
	w = newWire(nc, maxToClient, maxToServer)
	start := time.Now()
	sent := w.send(h, defaultTiming.write)
	if errors.Is(sent, ErrTooLong) {
		return w, a, 0, sent
	}
	// A host with no room answers without reading, so the answer counts even when send failed.
	line, err := w.next()
	ping = time.Since(start)
	switch {
	case errors.Is(err, ErrTooLong):
		return w, a, ping, ErrNotTailchess
	case err != nil:
		return w, a, ping, unreachable(ctx, addr, err)
	}
	// As in the server, the version first.
	var v struct {
		Proto int `json:"tailchess"`
	}
	if json.Unmarshal(line, &v) != nil || v.Proto <= 0 {
		return w, a, ping, ErrNotTailchess
	}
	if v.Proto != Proto {
		msg := "the host runs an older tailchess: it has to be updated there"
		if v.Proto > Proto {
			msg = "the host runs a newer tailchess: update this one"
		}
		return w, a, ping, &match.Error{Code: ErrVersion.Code, Msg: msg}
	}
	if json.Unmarshal(line, &a) != nil {
		return w, a, ping, ErrNotTailchess
	}
	if a.Err != nil {
		return w, a, ping, cleanErr(a.Err)
	}
	return w, a, ping, nil
}

// netError is a failure of the network in words, with its cause for errors.Is.
type netError struct {
	msg   string
	cause error
}

func (e *netError) Error() string { return e.msg }
func (e *netError) Unwrap() error { return e.cause }

func unreachable(ctx context.Context, addr string, err error) error {
	addr = plain.Line(addr)
	var dns *net.DNSError
	var timeout net.Error
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return ctx.Err()
	case errors.As(err, &dns) && dns.IsNotFound:
		return &netError{"no machine is called " + plain.Line(dns.Name), err}
	case errors.Is(err, syscall.ECONNREFUSED):
		return &netError{"no game is hosted at " + addr, err}
	case ctx.Err() != nil, errors.As(err, &timeout) && timeout.Timeout():
		return &netError{addr + " does not answer", err}
	case errors.Is(err, io.EOF), errors.Is(err, syscall.ECONNRESET):
		return &netError{addr + " closed the connection", err}
	}
	return &netError{"cannot reach " + addr + ": " + plain.Line(err.Error()), err}
}

func (c *client) attach(w *wire) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w = w
}

// detach ends the connection for Do: every command that waits fails.
func (c *client) detach(ended bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.w != nil {
		_ = c.w.Close()
		c.w = nil
	}
	c.ended = ended
	for id, ch := range c.waiting {
		delete(c.waiting, id)
		ch <- c.offline()
	}
}

// offline is why a command cannot be sent. The caller holds the lock.
func (c *client) offline() error {
	if c.ended {
		return match.ErrClosed
	}
	return ErrOffline
}

// run keeps the client connected until Close, a refusal of the host, or too long without one.
func (c *client) run(w *wire) {
	defer close(c.done)
	defer c.cancel()
	var down time.Time
	var delay time.Duration
	for {
		start := time.Now()
		err := c.listen(w)
		if c.ctx.Err() != nil {
			c.end(match.ErrClosed)
			return
		}
		if final(err) {
			c.end(err)
			return
		}
		c.detach(false)
		// A host that takes the connection and drops it at once is not back: go on counting.
		if down.IsZero() || time.Since(start) >= c.t.stable {
			down, delay = time.Now(), c.t.backoff
		}
		c.say(InfoLost)
		if w, err = c.reconnect(down, &delay); err != nil {
			c.end(err)
			return
		}
		c.attach(w)
		c.say(InfoBack)
	}
}

// final says whether err is an answer that another try does not change.
func final(err error) bool {
	var e *match.Error
	return errors.As(err, &e) && !errors.Is(e, ErrBusy) && !errors.Is(e, ErrIdentity)
}

func (c *client) reconnect(down time.Time, delay *time.Duration) (*wire, error) {
	for {
		// Not all clients of a host that restarts come back in the same instant.
		wait := time.NewTimer(*delay + rand.N(*delay/4+1))
		select {
		case <-c.ctx.Done():
			wait.Stop()
			return nil, match.ErrClosed
		case <-wait.C:
		}
		*delay = min(*delay*2, c.t.backoffTo)
		left := c.t.giveUp - time.Since(down)
		if left <= 0 {
			return nil, ErrLost
		}
		ctx, cancel := context.WithTimeout(c.ctx, left)
		w, err := c.connect(ctx)
		cancel()
		switch {
		case err == nil:
			return w, nil
		case c.ctx.Err() != nil:
			return nil, match.ErrClosed
		case final(err):
			return nil, err
		}
	}
}

// listen reads one connection until it ends. A *match.Error is the last word of the host.
func (c *client) listen(w *wire) error {
	// Close can have come before attach, and then nobody else closes w.
	defer context.AfterFunc(c.ctx, func() { _ = w.Close() })()
	stop := make(chan struct{})
	var pinging sync.WaitGroup
	pinging.Go(func() {
		tick := time.NewTicker(c.t.ping)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				if w.send(toServer{Ping: true}, c.t.write) != nil {
					_ = w.Close()
					return
				}
			}
		}
	})
	defer pinging.Wait()
	defer w.Close()
	defer close(stop)
	for {
		_ = w.SetReadDeadline(time.Now().Add(c.t.silence))
		line, err := w.next()
		if err != nil {
			return err
		}
		var m toClient
		if json.Unmarshal(line, &m) != nil {
			return ErrBadMessage
		}
		if m.Err != nil {
			m.Err = cleanErr(m.Err)
		}
		switch {
		case m.Ping:
			continue
		case m.Re != 0:
			c.answered(m.Re, m.Err)
			continue
		}
		if m.You != nil {
			cleanYou(m.You)
			if m.You.Token != "" {
				c.join.Token = m.You.Token
			}
			now := time.Now()
			if m.Snap != nil {
				m.Snap.Sanitize()
				m.Snap.Rebase(now)
			}
			if m.Lobby != nil {
				m.Lobby.Sanitize()
				m.Lobby.Rebase(now)
			}
			c.last = match.Update{Snap: m.Snap, Lobby: m.Lobby, You: *m.You}
		}
		if m.Err != nil {
			return m.Err
		}
		c.say(plain.Chat(m.Info))
	}
}

func (c *client) answered(id uint64, e *match.Error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch := c.waiting[id]; ch != nil {
		delete(c.waiting, id)
		if e != nil {
			ch <- e
		} else {
			ch <- nil // not e: a nil *match.Error is not a nil error
		}
	}
}

// say publishes the last state with a word on the connection.
func (c *client) say(info string) {
	u := c.last
	u.Info = info
	c.publish(u)
}

func (c *client) publish(u match.Update) {
	select {
	case old := <-c.updates:
		// The state is replaced by a newer one, but the word was not read yet.
		if u.Info == "" {
			u.Info = old.Info
		}
	default:
	}
	c.updates <- u
}

func (c *client) end(err error) {
	c.detach(true)
	u := c.last
	u.Err = err
	c.publish(u)
	close(c.updates)
}

func (c *client) Updates() <-chan match.Update { return c.updates }

func (c *client) Do(cmd match.Command) error {
	if cmd.Op == match.OpChat || cmd.Op == match.OpLobbyChat {
		cmd.Text = plain.Chat(cmd.Text) // the room cuts it too, but a long paste would not get there
	}
	b, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	if len(b) > maxToServer-64 { // the rest is for the envelope
		return ErrTooLong
	}
	c.mu.Lock()
	w := c.w
	if w == nil || c.ctx.Err() != nil {
		defer c.mu.Unlock()
		if c.ctx.Err() != nil {
			return match.ErrClosed
		}
		return c.offline()
	}
	c.id++
	id, ch := c.id, make(chan error, 1)
	c.waiting[id] = ch
	c.mu.Unlock()

	if w.send(toServer{ID: id, Cmd: b}, c.t.write) != nil {
		_ = w.Close() // run notices, and answers this command
	}
	late := time.NewTimer(c.t.answer)
	defer late.Stop()
	select {
	case err := <-ch:
		return err
	case <-late.C:
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.waiting, id)
		return ErrNoAnswer
	}
}

func (c *client) Close() error {
	c.cancel()
	<-c.done
	return nil
}
