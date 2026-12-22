package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/kit/fsx"
	"tailchess/internal/kit/tool"
	"tailchess/internal/match"
	"tailchess/internal/netplay"
)

// CheckAddr refuses text that cannot be the address of a game.
func CheckAddr(addr string) error {
	if addr == "" || strings.HasPrefix(addr, "-") || strings.ContainsAny(addr, " \t\r\n/") {
		return app.Errorf(app.CodeUsage, app.ExitUsage, "%q is not an address", addr).
			WithHint("a machine on your tailnet, with a port when it is not the usual one: %s join box", app.Identity.Name)
	}
	return nil
}

// Join joins the game at addr, only to look at it when watch is set. A player who comes back
// to the same game gets the seat back.
func Join(ctx context.Context, cfg *config.Config, addr string, watch bool) (*Table, error) {
	if err := CheckAddr(addr); err != nil {
		return nil, err
	}
	full := netplay.Address(addr)
	req := match.JoinRequest{Name: playerName(cfg, localSelf(ctx, cfg)), Role: match.RolePlayer}
	// The game says its id first: the seat belongs to the game, and one machine has more than
	// one address. Dial reports a game that does not answer.
	id := ""
	if watch {
		req.Role = match.RoleSpectator
	} else if info, _, err := netplay.Probe(ctx, full); err == nil {
		id = info.ID
		req.Token = loadSeats()[id].Token
	}
	conn, err := netplay.Dial(ctx, full, req, netplay.DialOptions{})
	if err != nil {
		return nil, joinError(addr, err)
	}
	if id != "" {
		conn = rememberSeat(conn, id)
	}
	return &Table{Conn: conn, Title: addr}, nil
}

func joinError(addr string, err error) error {
	name := app.Identity.Name
	e := app.Errorf(app.CodeFailed, app.ExitFailure, "cannot join %s: %v", addr, err)
	var refused *match.Error
	switch {
	case errors.Is(err, netplay.ErrVersion):
		return e.WithHint("run %s update on both machines", name)
	case errors.As(err, &refused):
		return e
	}
	return e.WithHint("%[1]s ls shows the games on your tailnet; %[1]s doctor checks this machine", name)
}

// seat is the token of a seat at a host, for a player whose program ended in the middle of a
// game.
type seat struct {
	Token string    `json:"token"`
	At    time.Time `json:"at"`
}

const (
	seatLife = 14 * 24 * time.Hour
	maxSeats = 100
)

var seatsMu sync.Mutex

func seatsFile() string { return filepath.Join(tool.StateDir(), "seats.json") }

// loadSeats is the seats by the id of the game. A file that cannot be read is no seats: the player then
// joins as somebody new.
func loadSeats() map[string]seat {
	seats := map[string]seat{}
	if b, err := os.ReadFile(seatsFile()); err == nil {
		_ = json.Unmarshal(b, &seats)
	}
	for id, s := range seats {
		if time.Since(s.At) > seatLife {
			delete(seats, id)
		}
	}
	return seats
}

// keepSeat writes one seat. A failure costs only the way back into the game, so nobody hears
// of it.
func keepSeat(id, token string) {
	seatsMu.Lock()
	defer seatsMu.Unlock()
	seats := loadSeats()
	if seats[id].Token == token {
		return
	}
	seats[id] = seat{Token: token, At: time.Now()}
	for len(seats) > maxSeats {
		oldest := id
		for other, s := range seats {
			if s.At.Before(seats[oldest].At) {
				oldest = other
			}
		}
		delete(seats, oldest)
	}
	b, err := json.Marshal(seats)
	if err != nil || os.MkdirAll(filepath.Dir(seatsFile()), 0o700) != nil {
		return
	}
	_ = fsx.WriteFile(seatsFile(), b, 0o600)
}

// seatConn passes a connection on and keeps the token of its seat.
type seatConn struct {
	match.Conn
	ch   chan match.Update
	done chan struct{}
	once sync.Once
}

func rememberSeat(c match.Conn, id string) match.Conn {
	s := &seatConn{Conn: c, ch: make(chan match.Update), done: make(chan struct{})}
	go func() {
		defer close(s.ch)
		kept := ""
		for u := range c.Updates() {
			if y := u.You; y.Role == match.RolePlayer && y.Token != "" && y.Token != kept {
				kept = y.Token
				keepSeat(id, kept)
			}
			select {
			case s.ch <- u:
			case <-s.done:
				return
			}
		}
	}()
	return s
}

func (s *seatConn) Updates() <-chan match.Update { return s.ch }

func (s *seatConn) Close() error {
	s.once.Do(func() { close(s.done) })
	return s.Conn.Close()
}
