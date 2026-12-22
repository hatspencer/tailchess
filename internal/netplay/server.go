package netplay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"tailchess/internal/match"
	"tailchess/internal/plain"
	"tailchess/internal/tailnet"
)

// The bounds on what clients can take. A tournament with 16 players and 16 spectators fits
// well, with room for those who only look.
const (
	maxConns      = 128
	maxConnsPerIP = 24
	// A client that reconnects or scans stays far below the rate of new connections.
	connRate, connBurst = 2, 30
	// Commands over the rate wait: the server reads no further until there is room.
	cmdRate, cmdBurst = 10, 30
	maxAddrs          = 1024 // remote addresses remembered for the rate
)

// ServeOptions are the outside world of a server. Every field can be left out.
type ServeOptions struct {
	// Whois is the tailnet login behind a remote address, "" for someone who has none. With an
	// error the client is refused. TailnetWhois by default.
	Whois func(ctx context.Context, remoteAddr string) (login string, err error)
	// Log gets one line for each event that a person who runs a server wants to know. Calls
	// can come from several goroutines at once.
	Log func(line string)

	timing timing
}

// TailnetWhois asks the local tailscale who is behind remoteAddr. Loopback has no login, and
// neither has an address outside the tailnet: a host listens there only when its owner says so.
func TailnetWhois(ctx context.Context, remoteAddr string) (string, error) {
	if !onTailnet(remoteIP(remoteAddr)) {
		return "", nil
	}
	id, err := tailnet.Whois(ctx, remoteAddr)
	return id.Login, err
}

// tailnetRanges are the addresses that Tailscale gives out.
var tailnetRanges = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48")}

func onTailnet(a netip.Addr) bool {
	for _, p := range tailnetRanges {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Listen listens on every address, or on none and gives the error. tailnet.ListenAddrs says
// which addresses a host uses.
func Listen(addrs []string) ([]net.Listener, error) {
	var lns []net.Listener
	for _, a := range addrs {
		ln, err := net.Listen("tcp", a)
		if err != nil {
			for _, l := range lns {
				_ = l.Close()
			}
			return nil, fmt.Errorf("cannot listen on %s: %w", a, err)
		}
		lns = append(lns, ln)
	}
	if len(lns) == 0 {
		return nil, errors.New("no address to listen on")
	}
	return lns, nil
}

// Serve serves host on the listeners until ctx is done, and closes them. Every client then
// hears that the game is closed, and Serve returns nil when all of them are gone, after about a
// second at the latest. It does not close host.
func Serve(ctx context.Context, lns []net.Listener, host match.Host, opts ServeOptions) error {
	if len(lns) == 0 {
		return errors.New("no address to listen on")
	}
	if opts.Whois == nil {
		opts.Whois = TailnetWhois
	}
	if opts.Log == nil {
		opts.Log = func(string) {}
	}
	if opts.timing == (timing{}) {
		opts.timing = defaultTiming
	}
	served, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &server{host: host, opt: opts, t: opts.timing, open: map[netip.Addr]int{}, rates: map[netip.Addr]*bucket{}}
	stop := context.AfterFunc(served, func() {
		for _, ln := range lns {
			_ = ln.Close()
		}
	})
	defer stop()
	var accepting sync.WaitGroup
	for _, ln := range lns {
		accepting.Go(func() { s.accept(served, ln) })
	}
	accepting.Wait()
	cancel()
	s.clients.Wait()
	if ctx.Err() == nil {
		return errors.New("the listeners were closed")
	}
	return nil
}

type server struct {
	host    match.Host
	opt     ServeOptions
	t       timing
	clients sync.WaitGroup

	mu    sync.Mutex
	total int
	open  map[netip.Addr]int
	rates map[netip.Addr]*bucket
}

func (s *server) log(format string, args ...any) { s.opt.Log(plain.Line(fmt.Sprintf(format, args...))) }

func (s *server) accept(ctx context.Context, ln net.Listener) {
	for {
		nc, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			// Out of file descriptors, for instance: that passes, and the game goes on.
			s.log("cannot accept a connection: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		ip := remoteIP(nc.RemoteAddr().String())
		if !s.enter(ip) {
			// No goroutine and no wait for someone who is over the limit. The line fits into the
			// buffer of a new connection.
			_ = newWire(nc, 16, maxToClient).send(answer{Proto: Proto, Err: ErrBusy}, 50*time.Millisecond)
			_ = nc.Close()
			continue
		}
		s.clients.Go(func() {
			defer s.leave(ip)
			s.serve(ctx, nc)
		})
	}
}

// enter counts a connection, or refuses it. Loopback is this machine's own user: only the total
// holds for it.
func (s *server) enter(ip netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.total >= maxConns {
		return false
	}
	if !ip.IsLoopback() {
		now := time.Now()
		b := s.rates[ip]
		if b == nil {
			if len(s.rates) >= maxAddrs {
				for a, old := range s.rates {
					if old.refill(now); old.left >= old.burst {
						delete(s.rates, a)
					}
				}
				if len(s.rates) >= maxAddrs {
					return false
				}
			}
			b = newBucket(connRate, connBurst, now)
			s.rates[ip] = b
		}
		if !b.allow(now) || s.open[ip] >= maxConnsPerIP {
			return false
		}
	}
	s.total++
	s.open[ip]++
	return true
}

func (s *server) leave(ip netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total--
	if s.open[ip]--; s.open[ip] <= 0 {
		delete(s.open, ip)
	}
}

// serve is the life of one connection.
func (s *server) serve(ctx context.Context, nc net.Conn) {
	defer nc.Close()
	// Whatever still waits for the network when the server stops gets s.t.stop to finish.
	gone := make(chan struct{})
	defer close(gone)
	defer context.AfterFunc(ctx, func() {
		select {
		case <-gone:
		case <-time.After(s.t.stop):
			_ = nc.Close()
		}
	})()

	w := newWire(nc, maxToServer, maxToClient)
	first, last := s.greet(ctx, w)
	if first != nil {
		s.converse(ctx, w, first)
		return
	}
	if last != nil && w.send(last, s.t.stop) == nil {
		hangUp(w, s.t.stop/2)
	}
}

// joined is a client that is in.
type joined struct {
	conn  match.Conn
	hello answer
	who   string // for the log
}

// greet reads the hello. It gives the client that joined, or the answer that ends the
// connection, or neither when the client is gone.
func (s *server) greet(ctx context.Context, w *wire) (*joined, *answer) {
	refuse := func(err error) (*joined, *answer) { return nil, &answer{Proto: Proto, Err: match.AsError(err)} }
	ctx, cancel := context.WithTimeout(ctx, s.t.hello)
	defer cancel()
	_ = w.SetReadDeadline(time.Now().Add(s.t.hello))
	line, err := w.next()
	if errors.Is(err, ErrTooLong) {
		return refuse(ErrTooLong)
	}
	if err != nil {
		return nil, nil
	}
	// The version alone first: the rest of a hello of another version can have any shape.
	var v struct {
		Proto int `json:"tailchess"`
	}
	if json.Unmarshal(line, &v) != nil || v.Proto == 0 {
		return refuse(ErrBadMessage)
	}
	if v.Proto != Proto {
		return refuse(ErrVersion)
	}
	var h hello
	if json.Unmarshal(line, &h) != nil || h.Info == (h.Join != nil) {
		return refuse(ErrBadMessage)
	}
	info := s.host.Info()
	if h.Info {
		return nil, &answer{Proto: Proto, Info: &info}
	}
	if h.Join.Game != "" && h.Join.Game != info.ID {
		return refuse(match.ErrRoomClosed)
	}
	remote := w.RemoteAddr().String()
	login, err := s.opt.Whois(ctx, remote)
	if err != nil {
		s.log("refused %s: %v", remote, err)
		return refuse(ErrIdentity)
	}
	c, err := s.host.Attach(match.JoinRequest{Name: h.Join.Name, Role: h.Join.Role, Token: h.Join.Token, Login: login})
	if err != nil {
		s.log("refused %s at %s: %v", plain.Name(h.Join.Name), remote, err)
		return refuse(err)
	}
	who := plain.Name(h.Join.Name)
	if login != "" {
		who += " (" + login + ")"
	}
	return &joined{conn: c, hello: answer{Proto: Proto, Game: info.ID}, who: who + " at " + remote}, nil
}

// converse carries a joined client: this goroutine writes, another one reads.
func (s *server) converse(ctx context.Context, w *wire, j *joined) {
	defer j.conn.Close()
	s.log("%s connected", j.who)
	if w.send(j.hello, s.t.write) != nil {
		return
	}
	talk, hangup := context.WithCancelCause(ctx)
	replies := make(chan toClient, 4)
	var reading sync.WaitGroup
	reading.Go(func() { hangup(s.read(talk, w, j.conn, replies)) })

	last, why := s.write(talk, w, j.conn.Updates(), replies)
	hangup(nil)
	// The reader looks at talk after it sets its own deadline, so one of the two stops it.
	_ = w.SetReadDeadline(time.Unix(1, 0))
	reading.Wait()
	s.log("%s left: %v", j.who, why)
	if last != nil && w.send(last, s.t.stop) == nil {
		hangUp(w, s.t.stop/2)
	}
}

// read runs the commands of a client until the connection ends, and says why it did.
func (s *server) read(ctx context.Context, w *wire, c match.Conn, replies chan<- toClient) error {
	limit := newBucket(cmdRate, cmdBurst, time.Now())
	for {
		_ = w.SetReadDeadline(time.Now().Add(s.t.silence))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line, err := w.next()
		if err != nil {
			return err
		}
		var m toServer
		if json.Unmarshal(line, &m) != nil {
			return ErrBadMessage
		}
		if wait := limit.take(time.Now()); wait > 0 {
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		}
		if m.Ping {
			continue
		}
		if m.ID == 0 {
			return ErrBadMessage
		}
		var cmd match.Command
		if json.Unmarshal(m.Cmd, &cmd) != nil {
			err = match.ErrBadCommand
		} else {
			err = c.Do(cmd)
		}
		select {
		case replies <- toClient{Re: m.ID, Err: match.AsError(err)}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// write sends the updates, the answers and the pings. It gives the last line that the client
// still has to get, nil when it is of no use, and why the connection ends.
//
// A slow client holds up only this goroutine: its match.Conn keeps nothing but the newest
// state, and a line that does not leave within s.t.write ends the connection.
func (s *server) write(ctx context.Context, w *wire, updates <-chan match.Update, replies <-chan toClient) (*toClient, error) {
	ping := time.NewTicker(s.t.ping)
	defer ping.Stop()
	for {
		var m toClient
		select {
		case <-ctx.Done():
			why := context.Cause(ctx)
			var e *match.Error
			switch {
			case errors.As(why, &e):
				return &toClient{Err: e}, why
			case errors.Is(why, context.Canceled):
				return &toClient{Err: match.ErrRoomClosed}, errors.New("the server stops")
			case errors.Is(why, io.EOF):
				why = errors.New("connection closed")
			}
			return nil, why
		case u, ok := <-updates:
			if !ok {
				return &toClient{Err: match.ErrClosed}, match.ErrClosed
			}
			m = toClient{Snap: u.Snap, Lobby: u.Lobby, You: &u.You, Info: u.Info, Err: match.AsError(u.Err)}
			if u.Err != nil {
				return &m, u.Err
			}
		case m = <-replies:
		case <-ping.C:
			m.Ping = true
		}
		if err := w.send(m, s.t.write); err != nil {
			return nil, err
		}
	}
}

// hangUp waits a moment for the other side to close first. Closing with unread input makes the
// kernel reset the connection, and the last line would be lost with it.
func hangUp(w *wire, d time.Duration) {
	if c, ok := w.Conn.(interface{ CloseWrite() error }); ok {
		_ = c.CloseWrite()
	}
	_ = w.SetReadDeadline(time.Now().Add(d))
	_, _ = io.CopyN(io.Discard, w.Conn, 1<<20)
}
