// Package netplay carries a match.Host over TCP: the server that a host runs, the client that
// gives a remote game as a match.Conn, and the search for games on the tailnet.
//
// The wire format is one JSON object on each line. The client starts with a hello that has the
// protocol version and either a join or an info request. The server answers with its own
// version and a refusal, the description of the game, or the word that the client is in. After
// a join, the server sends the updates of the game, and the client sends commands that have a
// number, which the server answers by that number. Both sides send a ping while the line is
// idle, so a silent line is a dead one.
package netplay

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"tailchess/internal/match"
	"tailchess/internal/plain"
)

// Proto is the version of the wire format. The two sides must have the same one. The fields
// "tailchess" and "err" of the first line of each side keep their meaning in every version, so
// that two versions can tell each other apart.
const Proto = 1

const (
	maxToClient = 256 << 10 // the longest line to a client, with its newline
	maxToServer = 8 << 10
	maxToken    = 256
)

// The refusals of the connection itself. They cross the wire and compare like those of match.
var (
	ErrVersion      = &match.Error{Code: "version", Msg: "the host and this tailchess have different versions"}
	ErrNotTailchess = &match.Error{Code: "not_tailchess", Msg: "what answers there is not a tailchess game"}
	ErrBusy         = &match.Error{Code: "busy", Msg: "the host has too many connections, try again in a moment"}
	ErrIdentity     = &match.Error{Code: "identity", Msg: "the host could not find out who you are on the tailnet"}
	ErrBadMessage   = &match.Error{Code: "bad_message", Msg: "the other side sent something that is not a message of the game"}
	ErrTooLong      = &match.Error{Code: "too_long", Msg: "the message is too long"}
	// ErrOffline is a command while the client has no connection. The client is reconnecting.
	ErrOffline = &match.Error{Code: "offline", Msg: "no connection to the host at the moment"}
	// ErrNoAnswer is a command without an answer in time. The host can still have run it.
	ErrNoAnswer = &match.Error{Code: "no_answer", Msg: "the host does not answer"}
	// ErrLost ends a connection that could not be made again.
	ErrLost = &match.Error{Code: "connection_lost", Msg: "the connection to the host is lost"}
)

// timing is how long things take. Tests shorten it.
type timing struct {
	ping      time.Duration // between two pings
	silence   time.Duration // after this without a line, the other side is dead
	write     time.Duration // for one line to leave
	hello     time.Duration // for a client to say what it wants, and for whois
	stop      time.Duration // for the last words when the server stops
	answer    time.Duration // for a command to be answered
	backoff   time.Duration // before the first new try, doubled up to backoffTo
	backoffTo time.Duration
	giveUp    time.Duration // of trying to reconnect
	stable    time.Duration // a connection that lived this long starts the count again
}

var defaultTiming = timing{
	ping: 5 * time.Second, silence: 15 * time.Second, write: 10 * time.Second, hello: 5 * time.Second,
	stop: time.Second, answer: 10 * time.Second,
	backoff: 250 * time.Millisecond, backoffTo: 5 * time.Second, giveUp: 60 * time.Second, stable: 10 * time.Second,
}

// hello is the first line of a client.
type hello struct {
	Proto int       `json:"tailchess"`
	Info  bool      `json:"info,omitempty"`
	Join  *joinLine `json:"join,omitempty"`
}

// joinLine is a match.JoinRequest without the login, which only the server can know.
type joinLine struct {
	Name  string     `json:"name"`
	Role  match.Role `json:"role"`
	Token string     `json:"token,omitempty"`
	// Game is the ID from the answer to an earlier join. It keeps a client that reconnects out
	// of another game that the same machine hosts by now.
	Game string `json:"game,omitempty"`
}

// answer is the first line of the server: a refusal, an Info, or neither after a join.
type answer struct {
	Proto int          `json:"tailchess"`
	Err   *match.Error `json:"err,omitempty"`
	Info  *match.Info  `json:"info,omitempty"`
	Game  string       `json:"game,omitempty"`
}

// toServer is every later line of a client: a command or a ping.
type toServer struct {
	ID   uint64          `json:"id,omitempty"`
	Cmd  json.RawMessage `json:"cmd,omitempty"`
	Ping bool            `json:"ping,omitempty"`
}

// toClient is every later line of the server: a match.Update, the answer to command Re, or a
// ping. Err without Re is the end of the connection.
type toClient struct {
	Snap  *match.Snapshot      `json:"snap,omitempty"`
	Lobby *match.LobbySnapshot `json:"lobby,omitempty"`
	You   *match.You           `json:"you,omitempty"`
	Info  string               `json:"info,omitempty"`
	Err   *match.Error         `json:"err,omitempty"`
	Re    uint64               `json:"re,omitempty"`
	Ping  bool                 `json:"ping,omitempty"`
}

// wire is a connection that carries lines. One goroutine reads; any number write.
type wire struct {
	net.Conn
	in     *bufio.Reader
	maxOut int
	mu     sync.Mutex // of a write
}

func newWire(c net.Conn, maxIn, maxOut int) *wire {
	return &wire{Conn: c, in: bufio.NewReaderSize(c, maxIn), maxOut: maxOut}
}

// next is the next line, valid until the call after it. The caller sets the deadline.
func (w *wire) next() ([]byte, error) {
	b, err := w.in.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return nil, ErrTooLong
	}
	return b, err
}

// send writes v as one line. After an error the connection is of no use: part of the line can
// be gone.
func (w *wire) send(v any, d time.Duration) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) >= w.maxOut {
		return ErrTooLong
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.SetWriteDeadline(time.Now().Add(d)); err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// bucket is a rate limit: burst at once, and rate a second in the long run.
type bucket struct {
	rate, burst float64
	left        float64
	at          time.Time
}

func newBucket(rate, burst float64, now time.Time) *bucket {
	return &bucket{rate: rate, burst: burst, left: burst, at: now}
}

func (b *bucket) refill(now time.Time) {
	b.left = min(b.burst, b.left+max(now.Sub(b.at), 0).Seconds()*b.rate)
	b.at = now
}

// allow takes one if there is one.
func (b *bucket) allow(now time.Time) bool {
	b.refill(now)
	if b.left < 1 {
		return false
	}
	b.left--
	return true
}

// take takes one in any case, and says how long to wait for it.
func (b *bucket) take(now time.Time) time.Duration {
	b.refill(now)
	b.left--
	return time.Duration(max(-b.left, 0) / b.rate * float64(time.Second))
}

// remoteIP is the address of the other side without its port. It is zero when there is none.
func remoteIP(addr string) netip.Addr {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap().WithZone("")
}

// cleanErr is an error of the other side, safe to show.
func cleanErr(e *match.Error) *match.Error {
	c := &match.Error{Code: plain.Chat(e.Code), Msg: plain.Chat(e.Msg)}
	if c.Msg == "" {
		c.Msg = fmt.Sprintf("the host refused (%s)", c.Code)
	}
	return c
}

func cleanName(s *string) {
	if *s != "" {
		*s = plain.Name(*s)
	}
}

func cleanInfo(i *match.Info) {
	for _, s := range []*string{&i.ID, &i.Format, &i.Mode, &i.Time, (*string)(&i.Phase)} {
		*s = plain.Chat(*s)
	}
	for _, s := range []*string{&i.Host, &i.White, &i.Black} {
		cleanName(s)
	}
	for _, n := range []*int{&i.Players, &i.Round, &i.Rounds, &i.Ply, &i.Spectators, &i.BotLevel} {
		*n = max(*n, 0)
	}
}

func cleanYou(y *match.You) {
	cleanName(&y.Name)
	for _, s := range []*string{(*string)(&y.Role), &y.Color, &y.Room} {
		*s = plain.Chat(*s)
	}
	if len(y.Token) > maxToken {
		y.Token = ""
	}
}
