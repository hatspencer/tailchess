package netplay

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tailchess/internal/match"
	"tailchess/internal/tailnet"
)

const (
	probeTime  = 5 * time.Second
	scanTime   = 2500 * time.Millisecond // a first packet through a DERP relay takes a while
	scanAtOnce = 64
)

// Probe asks what is played at addr, without joining. ping is one round trip. It takes five
// seconds at most, or until ctx is done.
func Probe(ctx context.Context, addr string) (info match.Info, ping time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, probeTime)
	defer cancel()
	w, a, ping, err := open(ctx, Address(addr), hello{Proto: Proto, Info: true})
	if err != nil {
		return match.Info{}, 0, err
	}
	_ = w.Close()
	if a.Info == nil {
		return match.Info{}, 0, ErrNotTailchess
	}
	cleanInfo(a.Info)
	return *a.Info, ping, nil
}

// Found is one game of a scan.
type Found struct {
	Host string // the short name of the machine
	Addr string // its IP address, without the port
	Port int
	Self bool       // it is this machine
	Info match.Info // zero when Err is set
	Ping time.Duration
	Path string // how packets get there, as tailnet.PathLabel says it; can be ""
	Err  string // why the game cannot be joined, such as another version; "" when it can
}

// Scanner looks for games. The zero value uses the local tailscale.
type Scanner struct {
	Status func(context.Context) (tailnet.Self, []tailnet.Peer, error) // tailnet.Status by default

	probe func(context.Context, string) (match.Info, time.Duration, error)
}

// Scan is Scanner.Scan with the local tailscale.
func Scan(ctx context.Context, port int) ([]Found, error) { return Scanner{}.Scan(ctx, port) }

// Scan asks this machine and each peer that is online for a game on port, 0 for the default
// one. This machine comes first, then the others by name. The list is good even with an error:
// that says why it can be incomplete, because tailscale is down (then only this machine was
// asked) or because ctx ended.
func (s Scanner) Scan(ctx context.Context, port int) ([]Found, error) {
	if s.Status == nil {
		s.Status = tailnet.Status
	}
	if s.probe == nil {
		s.probe = Probe
	}
	if port == 0 {
		port = tailnet.DefaultPort
	}
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("port %d is out of range: 1 to 65535", port)
	}
	self, peers, err := s.Status(ctx)
	if err == nil && !self.Running {
		err = errors.New("tailscale is " + self.StateText())
	}
	if err != nil {
		peers = nil
	}

	type target struct {
		host  string
		addrs []string // tried in turn
		self  bool
	}
	here := target{host: self.ShortHost(), addrs: []string{"127.0.0.1"}, self: true}
	if ip := self.IPv4(); ip != "" {
		here.addrs = append(here.addrs, ip) // a host can be told to listen there alone
	}
	targets := []target{here}
	for _, p := range peers {
		if p.Online && p.Addr() != "" {
			host, _, _ := strings.Cut(p.DNSName, ".")
			targets = append(targets, target{host: cmp.Or(host, p.Host), addrs: []string{p.Addr()}})
		}
	}

	var mu sync.Mutex
	var found []Found
	var asking sync.WaitGroup
	slots := make(chan struct{}, scanAtOnce)
	for _, t := range targets {
		asking.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			for _, addr := range t.addrs {
				ctx, cancel := context.WithTimeout(ctx, scanTime)
				info, ping, err := s.probe(ctx, net.JoinHostPort(addr, strconv.Itoa(port)))
				cancel()
				f := Found{Host: t.host, Addr: addr, Port: port, Self: t.self, Info: info, Ping: ping}
				if err != nil {
					// Only a tchess that refuses is worth a line. Most machines run none.
					var e *match.Error
					if !errors.As(err, &e) || errors.Is(e, ErrNotTailchess) {
						continue
					}
					f.Err = e.Msg
				}
				mu.Lock()
				found = append(found, f)
				mu.Unlock()
				return
			}
		})
	}
	asking.Wait()

	// The probes were traffic: a peer that was idle before can have a path now.
	if err == nil && slices.ContainsFunc(found, func(f Found) bool { return !f.Self }) {
		again, cancel := context.WithTimeout(ctx, scanTime)
		if s2, p2, err := s.Status(again); err == nil {
			self, peers = s2, p2
		}
		cancel()
	}
	for i := range found {
		f := &found[i]
		path, via, _ := tailnet.PeerPath(self, peers, f.Addr)
		f.Path = tailnet.PathLabel(path, via)
	}
	slices.SortFunc(found, func(a, b Found) int {
		if a.Self != b.Self {
			if a.Self {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Host, b.Host), cmp.Compare(a.Addr, b.Addr))
	})
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return found, err
}

// Describe is a game in a few words: "dan vs eva, rapid 10+5, move 12".
func Describe(i match.Info) string {
	var parts []string
	switch {
	case i.Format != "" && i.Format != match.FormatSingle:
		parts = append(parts, i.Format+" tournament", fmt.Sprintf("%d players", i.Players))
		if i.Round > 0 {
			parts = append(parts, fmt.Sprintf("round %d of %d", i.Round, i.Rounds))
		}
	case i.White != "" && i.Black != "":
		parts = append(parts, i.White+" vs "+i.Black)
	case i.Host != "":
		parts = append(parts, i.Host+" waits for a player")
	default:
		parts = append(parts, "an empty game")
	}
	if tc := strings.TrimSpace(i.Mode + " " + i.Time); tc != "" {
		parts = append(parts, tc)
	}
	switch {
	case i.Phase == match.PhaseOver:
		parts = append(parts, "over")
	case i.Ply > 0:
		parts = append(parts, fmt.Sprintf("move %d", (i.Ply+1)/2))
	}
	return strings.Join(parts, ", ")
}

// ProbeGame fits doctor.ProbeGame: whether tchess answers at addr, and what is played there.
func ProbeGame(ctx context.Context, addr string) (game string, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	info, _, err := Probe(ctx, addr)
	var e *match.Error
	switch {
	case err == nil:
		return Describe(info), true
	case errors.As(err, &e) && !errors.Is(e, ErrNotTailchess):
		return e.Msg, true
	}
	return "", false
}
