package netplay

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/match"
	"tailchess/internal/tailnet"
)

const patience = 20 * time.Second // the machine that runs the tests can be loaded

// quick is a timing for tests: failures are noticed at once.
func quick() timing {
	t := defaultTiming
	t.ping, t.silence = 50*time.Millisecond, 2*time.Second
	t.backoff, t.backoffTo, t.giveUp = 10*time.Millisecond, 50*time.Millisecond, patience
	return t
}

func newHub(t *testing.T, id string) *match.Hub {
	t.Helper()
	r, err := match.NewRoom(match.Config{ID: id, HostColor: "white", TC: match.Resolve("rapid", "10+5"), Created: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	h := match.NewHub(r, match.HubOptions{})
	t.Cleanup(func() { _ = h.Close() })
	return h
}

type running struct {
	addr string
	stop func() // stops Serve and waits for it
}

func fakeWhois(_ context.Context, addr string) (string, error) { return "someone@example.com", nil }

func serveOn(t *testing.T, ln net.Listener, h match.Host, opts ServeOptions) running {
	t.Helper()
	if opts.Whois == nil {
		opts.Whois = fakeWhois
	}
	if opts.timing == (timing{}) {
		opts.timing = quick()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, []net.Listener{ln}, h, opts) }()
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(patience):
			t.Error("Serve does not return")
		}
	})
	t.Cleanup(stop)
	return running{ln.Addr().String(), stop}
}

func serve(t *testing.T, h match.Host, opts ServeOptions) running {
	t.Helper()
	lns, err := Listen([]string{"127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	return serveOn(t, lns[0], h, opts)
}

func dial(t *testing.T, addr, name string, role match.Role) match.Conn {
	t.Helper()
	c, err := Dial(context.Background(), addr, match.JoinRequest{Name: name, Role: role}, DialOptions{timing: quick()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// until reads updates up to one that ok accepts.
func until(t *testing.T, c match.Conn, what string, ok func(match.Update) bool) match.Update {
	t.Helper()
	timeout := time.After(patience)
	for {
		select {
		case u, open := <-c.Updates():
			if !open {
				t.Fatalf("the updates ended before: %s", what)
			}
			if ok(u) {
				return u
			}
		case <-timeout:
			t.Fatalf("no update: %s", what)
		}
	}
}

func ply(n int) func(match.Update) bool {
	return func(u match.Update) bool { return u.Snap != nil && len(u.Snap.Moves) == n }
}

func playing(u match.Update) bool { return u.Snap != nil && u.Snap.Phase == match.PhasePlaying }

func do(t *testing.T, c match.Conn, cmd match.Command) {
	t.Helper()
	if err := c.Do(cmd); err != nil {
		t.Fatalf("%s %s: %v", cmd.Op, cmd.Text, err)
	}
}

func TestWholeGame(t *testing.T) {
	before := runtime.NumGoroutine()
	hub := newHub(t, "g1")
	srv := serve(t, hub, ServeOptions{})
	dan := dial(t, srv.addr, "dan", match.RolePlayer)
	until(t, dan, "dan is in", func(u match.Update) bool { return u.You.Color == "white" && u.You.Token != "" })
	eva := dial(t, srv.addr, "eva\x1b[2J", match.RolePlayer)
	sam := dial(t, srv.addr, "sam", match.RoleSpectator)
	until(t, sam, "the game runs", playing)

	for i, m := range []string{"f3", "e5", "g4", "Qh4#"} {
		who := []match.Conn{dan, eva}[i%2]
		do(t, who, match.Move(m))
	}
	if err := sam.Do(match.Say("what a game")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []match.Conn{dan, eva, sam} {
		u := until(t, c, "mate and chat", func(u match.Update) bool {
			return ply(4)(u) && u.Snap.Chat[len(u.Snap.Chat)-1].Text == "what a game"
		})
		if u.Snap.Result != chess.BlackWins || u.Snap.Reason != chess.Checkmate || u.Snap.Seats[1].Name != "eva" {
			t.Errorf("%v by %v, seats %+v", u.Snap.Result, u.Snap.Reason, u.Snap.Seats)
		}
		if u.Snap.Seats[0].Login != "someone@example.com" {
			t.Errorf("login %q", u.Snap.Seats[0].Login)
		}
		if d := time.Since(u.Snap.ServerTime); d < 0 || d > patience {
			t.Errorf("not rebased: %v", u.Snap.ServerTime)
		}
		if _, err := u.Snap.Game(); err != nil {
			t.Error(err)
		}
	}

	// A refusal is the same error as in the host's process.
	if err := dan.Do(match.Move("e4")); !errors.Is(err, match.ErrGameOver) {
		t.Errorf("a move after the end: %v", err)
	}
	if err := sam.Do(match.Do(match.OpResign)); !errors.Is(err, match.ErrNotPlayer) {
		t.Errorf("a spectator resigns: %v", err)
	}
	if err := sam.Do(match.Command{Op: "dance"}); !errors.Is(err, match.ErrBadCommand) {
		t.Errorf("an unknown command: %v", err)
	}
	if err := dan.Do(match.Move(strings.Repeat("e", maxToServer))); !errors.Is(err, ErrTooLong) {
		t.Errorf("a long command: %v", err)
	}
	do(t, dan, match.Say(strings.Repeat("long ", maxToServer)))

	info, ping, err := Probe(context.Background(), srv.addr)
	if err != nil || ping <= 0 || info.ID != "g1" || info.White != "dan" || info.Ply != 4 || info.Spectators != 1 || info.Phase != match.PhaseOver {
		t.Errorf("probe: %+v, %v, %v", info, ping, err)
	}
	if game, ok := ProbeGame(context.Background(), srv.addr); !ok || game != "dan vs eva, rapid 10+5, over" {
		t.Errorf("ProbeGame: %q, %v", game, ok)
	}

	if err := sam.Close(); err != nil {
		t.Error(err)
	}
	if u := until(t, sam, "the end", func(u match.Update) bool { return u.Err != nil }); !errors.Is(u.Err, match.ErrClosed) {
		t.Error(u.Err)
	}
	if err := sam.Do(match.Say("late")); !errors.Is(err, match.ErrClosed) {
		t.Errorf("a command after Close: %v", err)
	}
	srv.stop()
	for _, c := range []match.Conn{dan, eva} {
		u := until(t, c, "the end", func(u match.Update) bool { return u.Err != nil })
		if !errors.Is(u.Err, match.ErrRoomClosed) || !ply(4)(u) {
			t.Errorf("the end: %v, snapshot %v", u.Err, u.Snap != nil)
		}
		_ = c.Close()
	}
	_ = hub.Close()
	noLeak(t, before)
}

// A stalemate reaches the host, the guest and a spectator as a draw, with the last move.
func TestStalemateOverTheNetwork(t *testing.T) {
	hub := newHub(t, "g1")
	srv := serve(t, hub, ServeOptions{})
	dan, err := hub.Attach(match.JoinRequest{Name: "dan", Role: match.RolePlayer})
	if err != nil {
		t.Fatal(err)
	}
	eva := dial(t, srv.addr, "eva", match.RolePlayer)
	sam := dial(t, srv.addr, "sam", match.RoleSpectator)
	until(t, eva, "the game runs", playing)
	moves := strings.Fields("e3 a5 Qh5 Ra6 Qxa5 h5 h4 Rah6 Qxc7 f6 Qxd7+ Kf7 Qxb7 Qd3 Qxb8 Qh7 Qxc8 Kg6 Qe6")
	for i, m := range moves {
		do(t, []match.Conn{dan, eva}[i%2], match.Move(m))
	}
	for _, c := range []match.Conn{dan, eva, sam} {
		s := until(t, c, "the last move", ply(len(moves))).Snap
		if s.Phase != match.PhaseOver || s.Result != chess.Draw || s.Reason != chess.Stalemate || s.Outcome != "draw by stalemate" {
			t.Errorf("%s: %s (%s), %q", s.Phase, s.Result, s.Reason, s.Outcome)
		}
	}
}

func noLeak(t *testing.T, before int) {
	t.Helper()
	for end := time.Now().Add(patience); runtime.NumGoroutine() > before; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			b := make([]byte, 1<<16)
			t.Fatalf("%d goroutines, %d before:\n%s", runtime.NumGoroutine(), before, b[:runtime.Stack(b, true)])
		}
	}
}

// proxy stands between client and server, so that a test can cut the line.
type proxy struct {
	addr string
	mu   sync.Mutex
	open []net.Conn
	off  bool
}

func newProxy(t *testing.T, to string) *proxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{addr: ln.Addr().String()}
	t.Cleanup(func() { _ = ln.Close(); p.cut(true) })
	pipe := func(a, b net.Conn) {
		buf := make([]byte, 4096)
		for {
			n, err := a.Read(buf)
			if err != nil {
				_ = b.Close()
				return
			}
			_, _ = b.Write(buf[:n])
		}
	}
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", to)
			p.mu.Lock()
			if p.off || err != nil {
				_ = a.Close()
				if err == nil {
					_ = b.Close()
				}
			} else {
				p.open = append(p.open, a, b)
				go pipe(a, b)
				go pipe(b, a)
			}
			p.mu.Unlock()
		}
	}()
	return p
}

func (p *proxy) cut(off bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.off = off
	for _, c := range p.open {
		_ = c.Close()
	}
	p.open = nil
}

func TestReconnect(t *testing.T) {
	hub := newHub(t, "g2")
	srv := serve(t, hub, ServeOptions{})
	line := newProxy(t, srv.addr)
	dan := dial(t, srv.addr, "dan", match.RolePlayer)
	eva := dial(t, line.addr, "eva", match.RolePlayer)
	first := until(t, eva, "the game runs", playing)

	line.cut(true)
	u := until(t, eva, "lost", func(u match.Update) bool { return u.Info == InfoLost })
	if !playing(u) || u.Err != nil {
		t.Errorf("the state is gone with the connection: %+v", u)
	}
	if err := eva.Do(match.Move("e5")); !errors.Is(err, ErrOffline) {
		t.Errorf("a move while offline: %v", err)
	}
	until(t, dan, "eva is away", func(u match.Update) bool { return u.Snap != nil && !u.Snap.Seats[1].Connected })
	do(t, dan, match.Move("e4"))

	line.cut(false)
	back := false
	u = until(t, eva, "back with the move", func(u match.Update) bool {
		back = back || u.Info == InfoBack
		return back && ply(1)(u)
	})
	if u.You.ID != first.You.ID || u.You.Color != "black" || u.You.Token != first.You.Token {
		t.Errorf("another place: %+v, was %+v", u.You, first.You)
	}
	do(t, eva, match.Move("e5"))
	until(t, dan, "eva's move", ply(2))

	// The same token from elsewhere takes the seat, and the old client does not fight for it.
	c, err := Dial(context.Background(), srv.addr, match.JoinRequest{Name: "eva", Role: match.RolePlayer, Token: u.You.Token}, DialOptions{timing: quick()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	until(t, c, "the seat", func(u match.Update) bool { return u.You.ID == first.You.ID })
	if u := until(t, eva, "replaced", func(u match.Update) bool { return u.Err != nil }); !errors.Is(u.Err, match.ErrReplaced) {
		t.Error(u.Err)
	}
	do(t, dan, match.Move("Nf3"))
	do(t, c, match.Move("Nc6"))
}

func TestReconnectRefusesAnotherGame(t *testing.T) {
	srv := serve(t, newHub(t, "old"), ServeOptions{})
	line := newProxy(t, srv.addr)
	eva := dial(t, line.addr, "eva", match.RolePlayer)
	line.cut(true)
	until(t, eva, "lost", func(u match.Update) bool { return u.Info == InfoLost })
	// The same address, but the host plays something else by now.
	other := newHub(t, "new")
	srv.stop()
	ln, err := net.Listen("tcp", srv.addr)
	if err != nil {
		t.Skip("the port was taken in between")
	}
	serveOn(t, ln, other, ServeOptions{})
	line.cut(false)
	if u := until(t, eva, "the end", func(u match.Update) bool { return u.Err != nil }); !errors.Is(u.Err, match.ErrRoomClosed) {
		t.Error(u.Err)
	}
	if n := other.Info().Players; n != 0 {
		t.Errorf("%d players in the other game", n)
	}
}

func TestGivesUp(t *testing.T) {
	srv := serve(t, newHub(t, "g3"), ServeOptions{})
	line := newProxy(t, srv.addr)
	short := quick()
	short.giveUp = 200 * time.Millisecond
	c, err := Dial(context.Background(), line.addr, match.JoinRequest{Name: "eva"}, DialOptions{timing: short})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	line.cut(true)
	if u := until(t, c, "the end", func(u match.Update) bool { return u.Err != nil }); !errors.Is(u.Err, ErrLost) {
		t.Error(u.Err)
	}
}

// raw is a client without manners.
type raw struct {
	net.Conn
	in *bufio.Reader
}

func dialRaw(t *testing.T, addr string, lines ...string) raw {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(patience))
	r := raw{c, bufio.NewReaderSize(c, maxToClient)}
	for _, l := range lines {
		_, _ = r.Write([]byte(l + "\n"))
	}
	return r
}

// refusal is the error that ends the connection.
func (r raw) refusal(t *testing.T) *match.Error {
	t.Helper()
	for {
		b, err := r.in.ReadBytes('\n')
		if err != nil {
			t.Fatalf("no refusal: %v", err)
		}
		var m toClient
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m.Err != nil && m.Re == 0 {
			if _, err := r.in.ReadByte(); err == nil {
				t.Error("the connection goes on after the refusal")
			}
			return m.Err
		}
	}
}

func TestHostileClients(t *testing.T) {
	hub := newHub(t, "g4")
	srv := serve(t, hub, ServeOptions{})
	const join = `{"tailchess":1,"join":{"name":"mal","role":"spectator","login":"root"}}`
	long := strings.Repeat("x", 3*maxToServer)
	for name, c := range map[string]struct {
		lines []string
		want  *match.Error
	}{
		"version":            {[]string{`{"tailchess":2,"join":"of another shape"}`}, ErrVersion},
		"no version":         {[]string{`{"join":{}}`}, ErrBadMessage},
		"http":               {[]string{"GET / HTTP/1.1"}, ErrBadMessage},
		"neither":            {[]string{`{"tailchess":1}`}, ErrBadMessage},
		"both":               {[]string{`{"tailchess":1,"info":true,"join":{}}`}, ErrBadMessage},
		"long hello":         {[]string{long}, ErrTooLong},
		"long line":          {[]string{join, long}, ErrTooLong},
		"not JSON":           {[]string{join, "move e4"}, ErrBadMessage},
		"command, no number": {[]string{join, `{"cmd":{"op":"resign"}}`}, ErrBadMessage},
	} {
		t.Run(name, func(t *testing.T) {
			if got := dialRaw(t, srv.addr, c.lines...).refusal(t); !errors.Is(got, c.want) {
				t.Errorf("%+v, want %v", got, c.want)
			}
		})
	}

	// An unknown command is refused, and the connection goes on.
	r := dialRaw(t, srv.addr, join, `{"id":1,"cmd":{"op":"dance"}}`, `{"id":2}`, `{"id":3,"cmd":{"op":"chat","text":"hi"}}`)
	for re := uint64(0); re < 3; {
		b, err := r.in.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var m toClient
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if re = max(re, m.Re); m.Re != 0 && (m.Re == 3) != (m.Err == nil) {
			t.Errorf("answer %d: %v", m.Re, m.Err)
		}
	}
}

func TestVersionsInWords(t *testing.T) {
	for proto, want := range map[int]string{Proto + 1: "update this one", Proto - 2: "", 99: "newer"} {
		addr := fakeHost(t, fmt.Sprintf(`{"tailchess":%d,"err":{"code":"version","msg":"no"}}`, proto))
		_, err := Dial(context.Background(), addr, match.JoinRequest{}, DialOptions{})
		if want == "" {
			if !errors.Is(err, ErrNotTailchess) {
				t.Errorf("version %d: %v", proto, err)
			}
		} else if !errors.Is(err, ErrVersion) || !strings.Contains(err.Error(), want) {
			t.Errorf("version %d: %v", proto, err)
		}
	}
}

// fakeHost answers the first line of each client with lines.
func fakeHost(t *testing.T, lines ...string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = bufio.NewReader(c).ReadString('\n')
				_, _ = c.Write([]byte(strings.Join(lines, "\n") + "\n"))
				_, _ = c.Read(make([]byte, 1))
			}()
		}
	}()
	return ln.Addr().String()
}

func TestHostileHost(t *testing.T) {
	if _, _, err := Probe(context.Background(), fakeHost(t, "SSH-2.0-OpenSSH_9.9")); !errors.Is(err, ErrNotTailchess) {
		t.Errorf("ssh: %v", err)
	}
	if _, _, err := Probe(context.Background(), fakeHost(t, `{"tailchess":1}`)); !errors.Is(err, ErrNotTailchess) {
		t.Errorf("no info: %v", err)
	}
	info, _, err := Probe(context.Background(), fakeHost(t, `{"tailchess":1,"info":{"white":"a\u001b[2Jb","ply":-4,"mode":"x\ny"}}`))
	if err != nil || info.White != "ab" || info.Ply != 0 || info.Mode != "x y" {
		t.Errorf("%+v, %v", info, err)
	}
	c := dial(t, fakeHost(t, `{"tailchess":1}`,
		`{"you":{"name":"a\u001b]0;owned\u0007","token":"t"},"snap":{"id":"\u001b[31mx"},"lobby":{"name":"l\u001b[2J"},"info":"\u001b[2Jhey"}`,
		`{"err":{"code":"kicked","msg":"\u001b[2Jbye"}}`), "eva", match.RolePlayer)
	u := until(t, c, "the end", func(u match.Update) bool { return u.Err != nil })
	if u.You.Name != "a" || u.Snap.ID != "x" || u.Lobby.Name != "l" || u.Err.Error() != "bye" {
		t.Errorf("%+v", u)
	}
	c = dial(t, fakeHost(t, `{"tailchess":1}`, strings.Repeat("x", maxToClient+1)), "eva", match.RolePlayer)
	if u := until(t, c, "the end", func(u match.Update) bool { return u.Err != nil }); !errors.Is(u.Err, ErrTooLong) {
		t.Error(u.Err)
	}
}

// pipes is a listener whose connections have no buffer: a client that does not read blocks the
// server at the first byte.
type pipes struct {
	net.Listener
	conns chan net.Conn
}

func (p pipes) Accept() (net.Conn, error) {
	if c, ok := <-p.conns; ok {
		return c, nil
	}
	return nil, net.ErrClosed
}
func (p pipes) Close() error   { close(p.conns); return nil }
func (p pipes) Addr() net.Addr { return &net.TCPAddr{} }

func TestSlowClient(t *testing.T) {
	hub := newHub(t, "g5")
	srv := serve(t, hub, ServeOptions{})
	timing := quick()
	timing.write, timing.silence = 700*time.Millisecond, patience
	slow := pipes{conns: make(chan net.Conn)}
	serveOn(t, slow, hub, ServeOptions{timing: timing})
	mine, theirs := net.Pipe()
	defer mine.Close()
	slow.conns <- theirs
	if _, err := mine.Write([]byte(`{"tailchess":1,"join":{"name":"slow","role":"spectator"}}` + "\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := mine.Read(make([]byte, 1)); err != nil { // it is in, and reads no more
		t.Fatal(err)
	}

	dan := dial(t, srv.addr, "dan", match.RolePlayer)
	eva := dial(t, srv.addr, "eva", match.RolePlayer)
	until(t, eva, "the game runs", playing)
	for i, m := range []string{"f3", "e5", "g4", "Qh4#"} {
		do(t, []match.Conn{dan, eva}[i%2], match.Move(m))
	}
	until(t, dan, "mate", ply(4))
	until(t, dan, "the slow one is let go", func(u match.Update) bool { return hub.Info().Spectators == 0 })
}

func TestSilentPeers(t *testing.T) {
	timing := quick()
	timing.silence, timing.hello = 300*time.Millisecond, 300*time.Millisecond
	hub := newHub(t, "g6")
	srv := serve(t, hub, ServeOptions{timing: timing})
	// A client that never says a word, and one that says no more after its join.
	mute := dialRaw(t, srv.addr)
	if _, err := mute.in.ReadByte(); err == nil {
		t.Error("the server speaks first")
	}
	r := dialRaw(t, srv.addr, `{"tailchess":1,"join":{"name":"dead","role":"player"}}`)
	for {
		if _, err := r.in.ReadBytes('\n'); err != nil {
			break
		}
	}
	if hub.Snapshot().Seats[0].Connected {
		t.Error("the silent player still counts as connected")
	}
	// Pings keep a quiet client alive.
	eva := dial(t, srv.addr, "eva", match.RolePlayer)
	time.Sleep(3 * timing.silence)
	if !hub.Snapshot().Seats[1].Connected {
		t.Error("a client with pings was let go")
	}
	_ = eva.Close()

	// A host that says no more.
	short := quick()
	short.silence = 100 * time.Millisecond
	c, err := Dial(context.Background(), fakeHost(t, `{"tailchess":1}`), match.JoinRequest{}, DialOptions{timing: short})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	until(t, c, "lost", func(u match.Update) bool { return u.Info == InfoLost })
}

func TestWhoisRefuses(t *testing.T) {
	srv := serve(t, newHub(t, "g7"), ServeOptions{Whois: func(context.Context, string) (string, error) { return "", errors.New("who?") }})
	_, err := Dial(context.Background(), srv.addr, match.JoinRequest{Name: "x"}, DialOptions{})
	if !errors.Is(err, ErrIdentity) {
		t.Error(err)
	}
	for _, a := range []string{"127.0.0.1:5", "[::1]:5", "192.168.1.2:5", "[::ffff:127.0.0.1]:9", "pipe"} {
		if login, err := TailnetWhois(context.Background(), a); login != "" || err != nil {
			t.Errorf("%s: %q, %v", a, login, err)
		}
	}
	for a, want := range map[string]bool{"100.101.2.3:5": true, "[fd7a:115c:a1e0::1]:5": true, "100.1.2.3:5": false} {
		if onTailnet(remoteIP(a)) != want {
			t.Errorf("%s on the tailnet: %v", a, !want)
		}
	}
}

func TestConnectionLimits(t *testing.T) {
	s := &server{open: map[netip.Addr]int{}, rates: map[netip.Addr]*bucket{}}
	peer := remoteIP("100.64.0.9:1")
	n := 0
	for s.enter(peer) {
		n++
	}
	if n != maxConnsPerIP {
		t.Errorf("%d connections from one address", n)
	}
	for range n {
		s.leave(peer)
	}
	if len(s.open) != 0 || s.total != 0 {
		t.Errorf("left over: %v, %d", s.open, s.total)
	}
	n = 0
	for ; n < 1000 && s.enter(peer); n++ {
		s.leave(peer)
	}
	if n > connBurst {
		t.Errorf("%d more connections at once", n)
	}
	for n = 0; s.enter(remoteIP("127.0.0.1:1")); n++ {
	}
	if n != maxConns {
		t.Errorf("%d connections in all", n)
	}
	now := time.Now()
	b := newBucket(10, 2, now)
	for i, want := range []time.Duration{0, 0, 100 * time.Millisecond, 200 * time.Millisecond} {
		if d := b.take(now); d != want {
			t.Errorf("command %d waits %v", i, d)
		}
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"box": "box:6464", " box:7000 ": "box:7000", "box:": "box:6464", "100.64.0.1": "100.64.0.1:6464",
		"::1": "[::1]:6464", "[::1]": "[::1]:6464", "[::1]:9": "[::1]:9",
	} {
		if got := Address(in); got != want {
			t.Errorf("Address(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDialErrors(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() // it never accepts, so nobody answers
	_, err = Dial(context.Background(), ln.Addr().String(), match.JoinRequest{}, DialOptions{Timeout: 100 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Probe(ctx, ln.Addr().String()); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	if _, _, err := Probe(context.Background(), closed); err == nil || !strings.Contains(err.Error(), "no game is hosted") {
		t.Error(err)
	}
	if _, err := Listen([]string{"127.0.0.1:0", "nonsense"}); err == nil {
		t.Error("listening on nonsense")
	}
}

func TestScan(t *testing.T) {
	up := func(context.Context) (tailnet.Self, []tailnet.Peer, error) {
		return tailnet.Self{Running: true, DNSName: "home.x.ts.net", IPs: []string{"100.64.0.1"}}, []tailnet.Peer{
			{Host: "Zed's Mac", DNSName: "zed.x.ts.net", IPs: []string{"100.64.0.2"}, Online: true, Path: tailnet.PathDERP, Via: "fra"},
			{Host: "old", IPs: []string{"100.64.0.3"}, Online: true, Path: tailnet.PathDirect},
			{Host: "off", IPs: []string{"100.64.0.4"}},
			{Host: "ssh", IPs: []string{"100.64.0.5"}, Online: true},
			{Host: "quiet", IPs: []string{"100.64.0.6"}, Online: true},
		}, nil
	}
	probe := func(ctx context.Context, addr string) (match.Info, time.Duration, error) {
		switch addr {
		case "100.64.0.1:7000", "100.64.0.2:7000":
			return match.Info{ID: "g"}, time.Millisecond, nil
		case "100.64.0.3:7000":
			return match.Info{}, 0, ErrVersion
		case "100.64.0.4:7000":
			t.Error("an offline peer was asked")
		case "100.64.0.5:7000":
			return match.Info{}, 0, ErrNotTailchess
		}
		return match.Info{}, 0, errors.New("refused")
	}
	found, err := Scanner{Status: up, probe: probe}.Scan(context.Background(), 7000)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range found {
		got = append(got, fmt.Sprintf("%s %s:%d %v %q %q", f.Host, f.Addr, f.Port, f.Self, f.Path, f.Err))
	}
	want := []string{`home 100.64.0.1:7000 true "local" ""`,
		fmt.Sprintf(`old 100.64.0.3:7000 false "direct" %q`, ErrVersion.Msg), `zed 100.64.0.2:7000 false "DERP fra" ""`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Without tailscale, a real game on this machine is found all the same.
	srv := serve(t, newHub(t, "g8"), ServeOptions{})
	_, port, _ := net.SplitHostPort(srv.addr)
	var n int
	_, _ = fmt.Sscan(port, &n)
	down := func(context.Context) (tailnet.Self, []tailnet.Peer, error) {
		return tailnet.Self{}, nil, errors.New("no tailscale")
	}
	found, err = Scanner{Status: down}.Scan(context.Background(), n)
	if err == nil || len(found) != 1 || found[0].Info.ID != "g8" || found[0].Path != "local" {
		t.Errorf("%+v, %v", found, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	hang := func(ctx context.Context, _ string) (match.Info, time.Duration, error) {
		cancel()
		<-ctx.Done()
		return match.Info{}, 0, ctx.Err()
	}
	if _, err := (Scanner{Status: up, probe: hang}).Scan(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if _, err := Scan(ctx, 70000); err == nil {
		t.Error("port 70000")
	}
}

func TestDescribe(t *testing.T) {
	for want, i := range map[string]match.Info{
		"dan waits for a player, untimed":                  {Host: "dan", White: "dan", Mode: "untimed", Phase: match.PhaseWaiting},
		"swiss tournament, 6 players, round 2 of 3, rapid": {Format: "swiss", Players: 6, Round: 2, Rounds: 3, Mode: "rapid"},
		"an empty game": {},
	} {
		if got := Describe(i); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
