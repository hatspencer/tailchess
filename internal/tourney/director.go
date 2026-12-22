package tourney

import (
	"cmp"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"tailchess/internal/match"
	"tailchess/internal/plain"
)

const (
	// maxID leaves room for the round and the board that follow it in the ID of a game.
	maxID       = 24
	maxBotLevel = 8

	maxSpectators = match.MaxSpectators

	// The chat of the lobby has the limits of the chat of a game.
	chatKept   = 200
	chatShown  = 50
	chatBytes  = 24 << 10
	chatBurst  = 5
	chatWindow = 10 * time.Second
)

// The refusals of a Director, next to those of package match.
var (
	ErrTooFewPlayers  = &match.Error{Code: "too_few_players", Msg: "the tournament needs more players"}
	ErrAlreadyStarted = &match.Error{Code: "already_started", Msg: "the tournament has already started"}
	ErrTournamentOver = &match.Error{Code: "tournament_over", Msg: "the tournament is over"}
	ErrNoSuchGame     = &match.Error{Code: "no_such_game", Msg: "that game is not running"}
	ErrPlaying        = &match.Error{Code: "playing", Msg: "finish your own game first"}
	ErrInLobby        = &match.Error{Code: "in_lobby", Msg: "you are in the lobby, not in a game"}
)

// Options are a new tournament and the outside world of its Director. RestoreDirector takes
// what the tournament is from the saved state, and only the outside world from here.
type Options struct {
	ID       string // match.ValidID, at most 24 characters
	Name     string // "<host>'s tournament" by default
	Site     string // the machine that hosts, for the PGN; can be empty
	HostName string // shown until the host has joined
	Format   Format
	Rounds   int // Swiss only, 0 is automatic
	Double   bool
	TC       match.TimeControl // without a clock it becomes rapid 10+5
	Bots     int               // cut to what the format allows next to one human
	BotLevel int               // 1 to 8, 3 by default

	Break      time.Duration // between two rounds; 20 s by default
	ResultTime time.Duration // how long a finished game stays on the screen; 8 s by default
	// ResumeWait is how long a restored game waits for both players before its clock runs
	// anyway; 2 minutes by default. The host can cut it short with match.OpLobbyStart.
	ResumeWait time.Duration

	Now      func() time.Time
	Bot      match.BotFunc
	BotDelay func(level int) time.Duration
	Rand     io.Reader // the source of tokens and of the coin flip; nil is crypto/rand

	// OnChange gets the state after each change, for the autosave, and OnGame each finished
	// game once, before the state without it. The calls come one at a time from one goroutine.
	// When it is slow, states between are dropped, but never the last one. Neither may call
	// Close.
	OnChange func(DirectorState)
	OnGame   func(match.State)
}

func (o *Options) defaults() {
	o.Break = cmp.Or(max(o.Break, 0), 20*time.Second)
	o.ResultTime = cmp.Or(max(o.ResultTime, 0), 8*time.Second)
	o.ResumeWait = cmp.Or(max(o.ResumeWait, 0), 2*time.Minute)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Rand == nil {
		o.Rand = rand.Reader
	}
}

// member is one participant: an entrant, the computer among them, or a spectator.
type member struct {
	id     match.ParticipantID
	name   string // unique in the tournament
	asked  string // as it was before it was made unique
	login  string
	token  string // "" for the computer
	bot    int    // the level, 0 for a human
	player bool   // in the field
	ready  bool
	// reserved is a player of a restored tournament who is not back yet: the name is enough.
	reserved bool
	said     []time.Time

	conn    *directorConn     // nil while away
	table   *table            // the game on the screen, nil in the lobby
	inner   match.Conn        // the connection to table
	watched map[string]string // the token of a spectator's place, by room
}

// pid is the ID of the member in the Tournament.
func (m *member) pid() string { return pid(m.id) }

func pid(id match.ParticipantID) string { return fmt.Sprintf("p%d", id) }

// Director runs a tournament for many goroutines. It is a match.Host: a connection shows the
// lobby, or the game that its participant plays or watches.
//
// Its lock comes before the lock of a hub: a Director calls its hubs with the lock held, and
// the hubs report back from a goroutine that holds neither.
type Director struct {
	opt  Options
	cfg  Config
	tc   match.TimeControl
	id   string
	name string
	site string

	mu        sync.Mutex
	members   []*member // in the order in which they joined
	nextID    match.ParticipantID
	host      *member
	claimed   bool // there was a host: another one needs the token
	hostToken string
	hostName  string

	tour    *Tournament // nil while the players gather
	phase   match.LobbyPhase
	nextAt  time.Time         // the end of the break
	tables  map[string]*table // by room, until everyone has left the finished game
	plies   map[string]int    // the length of each game, by room
	chat    []match.ChatLine
	created time.Time
	updated time.Time

	seq, sent uint64
	timer     *time.Timer
	closed    bool
	wg        sync.WaitGroup // the pumps, and the hubs that are closing

	unsaved   bool
	ended     []match.State
	final     *DirectorState // what Close leaves to save
	saveReady *sync.Cond
	saverDone chan struct{}
}

var _ match.Host = (*Director)(nil)

// NewDirector is a tournament that waits for its players. The first to attach is the host.
func NewDirector(opt Options) (*Director, error) {
	opt.defaults()
	_, hi := Limits(opt.Format)
	if hi == 0 {
		return nil, fmt.Errorf("unknown tournament format %q", plain.Chat(string(opt.Format)))
	}
	if !opt.TC.Timed() {
		opt.TC = match.Resolve(match.ModeRapid, "")
	}
	d := newDirector(opt)
	var err error
	if d.hostToken, err = d.newToken(); err != nil {
		return nil, err
	}
	var seed [8]byte
	if _, err := io.ReadFull(opt.Rand, seed[:]); err != nil {
		return nil, err
	}
	d.id, d.site, d.tc = opt.ID, plain.Chat(opt.Site), opt.TC
	d.cfg = Config{Format: opt.Format, Rounds: max(opt.Rounds, 0), Double: opt.Double, RandSeed: binary.LittleEndian.Uint64(seed[:])}
	d.hostName = plain.Name(opt.HostName)
	if d.name = plain.Chat(opt.Name); d.name == "" {
		d.name = d.hostName + "'s tournament"
	}
	d.created = opt.Now().Round(0).UTC()
	d.updated = d.created
	if err := checkSetup(d.id, d.tc); err != nil {
		return nil, err
	}
	level := min(max(cmp.Or(opt.BotLevel, 3), 1), maxBotLevel)
	bots := min(max(opt.Bots, 0), hi-1)
	for i := range bots {
		name := "computer"
		if bots > 1 {
			name = fmt.Sprintf("computer %d", i+1)
		}
		d.members = append(d.members, &member{id: d.newID(), name: name, asked: name, bot: level, player: true})
	}
	d.run(nil)
	return d, nil
}

func newDirector(opt Options) *Director {
	d := &Director{opt: opt, nextID: 1, phase: match.LobbyGathering, tables: map[string]*table{}, plies: map[string]int{},
		saverDone: make(chan struct{})}
	d.saveReady = sync.NewCond(&d.mu)
	return d
}

// run starts what goes on in the background, and with it the games of a restored round.
func (d *Director) run(resume func(now time.Time)) {
	d.timer = time.AfterFunc(time.Hour, d.tick)
	if d.saves() {
		go d.saver()
	} else {
		close(d.saverDone)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.opt.Now()
	if resume != nil {
		resume(now)
	}
	d.changed()
	d.settle(now)
}

// checkSetup asks a room whether it could run these games.
func checkSetup(id string, tc match.TimeControl) error {
	if !match.ValidID(id) || len(id) > maxID {
		return fmt.Errorf("tournament id %q is not 1 to %d of a-z and 0-9", plain.Chat(id), maxID)
	}
	if !tc.Timed() {
		return errors.New("a tournament needs a clock")
	}
	_, err := match.NewRoom(match.Config{ID: id, TC: tc, HostColor: "white"})
	return err
}

func (d *Director) newID() match.ParticipantID {
	d.nextID++
	return d.nextID - 1
}

func (d *Director) newToken() (string, error) {
	var b [16]byte
	_, err := io.ReadFull(d.opt.Rand, b[:])
	return hex.EncodeToString(b[:]), err
}

// HostToken makes its owner the host, before anybody has joined and also in a restored
// tournament.
func (d *Director) HostToken() string { return d.hostToken }

// Attach lets someone in. While the players gather, who asks for a place in the field gets it
// if there is one. A known token gets its place back, and in a restored tournament so does
// the name of a player who is not back yet. Everybody else watches. A second connection with
// the same token ends the first with match.ErrReplaced.
func (d *Director) Attach(req match.JoinRequest) (match.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, match.ErrRoomClosed
	}
	now := d.opt.Now()
	d.settle(now)
	m, err := d.admit(now, req)
	if err != nil {
		return nil, err
	}
	d.leave(m)
	if m.conn != nil {
		m.conn.end(match.ErrReplaced)
	}
	m.conn = &directorConn{d: d, m: m, ch: make(chan match.Update, 1)}
	c := m.conn // a slow reader keeps this one, whoever takes over
	if t := d.gameOf(m); t != nil {
		_ = d.enter(m, t) // it is running, so the seat is there; if not, the lobby shows why
	}
	d.changed()
	d.settle(now)
	return c, nil
}

// admit finds or makes the member for a request.
func (d *Director) admit(now time.Time, req match.JoinRequest) (*member, error) {
	name, login := plain.Name(req.Name), cleanLogin(req.Login)
	wantsSeat := req.Role == match.RolePlayer
	m := d.byToken(req.Token)
	if m == nil && wantsSeat {
		m = d.reservedFor(name, login)
	}
	if m != nil {
		if login != "" {
			m.login = login
		}
		if !m.player && wantsSeat && d.makeSeat() {
			m.player = true
			// The seeds follow the order in which players enter.
			d.members = append(slices.DeleteFunc(d.members, func(o *member) bool { return o == m }), m)
			d.system(now, m.name+" joined")
		} else if m.conn == nil {
			d.system(now, m.name+" is back")
		}
		m.reserved = false
		return m, nil
	}

	seat := wantsSeat && d.makeSeat()
	isHost := d.host == nil && (!d.claimed || sameToken(req.Token, d.hostToken))
	if !seat && !isHost {
		if d.count(func(o *member) bool { return !o.player && o.conn != nil }) >= maxSpectators {
			return nil, match.ErrFull
		}
		d.forgetSpectator()
	}
	m = &member{name: d.uniqueName(name), asked: name, login: login, player: seat, token: d.hostToken}
	if !isHost {
		var err error
		if m.token, err = d.newToken(); err != nil {
			return nil, err
		}
	}
	m.id = d.newID()
	if isHost {
		d.host, d.claimed, d.hostName = m, true, m.name
	}
	d.members = append(d.members, m)
	if seat {
		d.system(now, m.name+" joined")
	} else {
		d.system(now, m.name+" watches")
	}
	return m, nil
}

// makeSeat says whether the field has a place for one more. In a full field an entrant who
// went away before the start gives theirs up.
func (d *Director) makeSeat() bool {
	if d.phase != match.LobbyGathering {
		return false
	}
	if !d.full() {
		return true
	}
	for _, m := range d.members {
		if d.displaceable(m) {
			m.player, m.reserved = false, false
			return true
		}
	}
	return false
}

func (d *Director) full() bool {
	_, hi := Limits(d.cfg.Format)
	return d.count(func(m *member) bool { return m.player }) >= hi
}

func (d *Director) displaceable(m *member) bool {
	return m.player && m.bot == 0 && m.conn == nil && m != d.host
}

func (d *Director) count(is func(*member) bool) int {
	n := 0
	for _, m := range d.members {
		n += btoi(is(m))
	}
	return n
}

// forgetSpectator drops the spectator who left first when too many are remembered.
func (d *Director) forgetSpectator() {
	if d.count(func(m *member) bool { return !m.player }) < 2*maxSpectators {
		return
	}
	i := slices.IndexFunc(d.members, func(m *member) bool { return !m.player && m.conn == nil && m != d.host })
	if i >= 0 {
		d.members = slices.Delete(d.members, i, i+1)
	}
}

func sameToken(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (d *Director) byToken(token string) *member {
	for _, m := range d.members {
		if sameToken(m.token, token) {
			return m
		}
	}
	return nil
}

// reservedFor is the rule of a restored match.Room: the name in the tournament goes before the
// name as it was asked for, and two logins that are both known have to agree.
func (d *Director) reservedFor(name, login string) *member {
	for _, asked := range []bool{false, true} {
		for _, m := range d.members {
			if !m.reserved || login != "" && m.login != "" && login != m.login {
				continue
			}
			if m.name == name || asked && m.asked == name {
				return m
			}
		}
	}
	return nil
}

func (d *Director) uniqueName(name string) string {
	for n, try := 2, name; ; n++ {
		if !slices.ContainsFunc(d.members, func(m *member) bool { return m.name == try }) {
			return try
		}
		suffix := fmt.Sprintf(" (%d)", n)
		base := []rune(name)
		base = base[:min(len(base), plain.MaxName-len(suffix))]
		try = strings.TrimRight(string(base), " \u200c\u200d") + suffix
	}
}

func cleanLogin(s string) string {
	r := []rune(plain.Line(s))
	return string(r[:min(len(r), 128)])
}

// Info describes the tournament to someone who has not joined.
func (d *Director) Info() match.Info {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := match.Info{ID: d.id, Format: string(d.cfg.Format), Host: d.hostName, Mode: d.tc.Mode, Time: d.tc.Clock(),
		Players:    d.count(func(m *member) bool { return m.player }),
		Spectators: d.count(func(m *member) bool { return !m.player && m.conn != nil }),
		Phase:      match.PhasePlaying}
	i.Round, i.Rounds = d.rounds()
	switch d.phase {
	case match.LobbyGathering:
		i.Phase = match.PhaseWaiting
		i.SeatFree = !d.full() || slices.ContainsFunc(d.members, d.displaceable)
	case match.LobbyOver:
		i.Phase = match.PhaseOver
	}
	return i
}

// rounds is the current round and the number planned, before the start for the field so far.
func (d *Director) rounds() (round, rounds int) {
	if d.tour == nil {
		return 0, RoundsFor(d.cfg, d.count(func(m *member) bool { return m.player }))
	}
	return d.tour.Round(), d.tour.Rounds()
}

// Close ends every game and every connection with match.ErrRoomClosed. It returns when
// OnChange has had the final state and nothing runs any more. The error is always nil.
func (d *Director) Close() error {
	d.mu.Lock()
	var hubs []*match.Hub
	if !d.closed {
		now := d.opt.Now()
		for _, t := range d.tables {
			if s := t.hub.State(); s.Over() {
				d.finish(now, t, s) // it ended a moment ago
			}
			hubs = append(hubs, t.hub)
		}
		s := d.state()
		d.final, d.unsaved, d.closed = &s, true, true
		d.timer.Stop()
		for _, m := range d.members {
			m.table, m.inner = nil, nil
			if m.conn != nil {
				m.conn.end(match.ErrRoomClosed)
			}
		}
		d.saveReady.Broadcast()
	}
	d.mu.Unlock()
	for _, h := range hubs {
		_ = h.Close()
	}
	d.wg.Wait()
	<-d.saverDone
	return nil
}

func (d *Director) saves() bool { return d.opt.OnChange != nil || d.opt.OnGame != nil }

func (d *Director) saver() {
	defer close(d.saverDone)
	d.mu.Lock()
	defer d.mu.Unlock()
	for {
		for !d.unsaved {
			if d.closed {
				return
			}
			d.saveReady.Wait()
		}
		games := d.ended
		d.unsaved, d.ended = false, nil
		var s DirectorState
		if d.final != nil {
			s = *d.final
		} else {
			s = d.state()
		}
		d.mu.Unlock()
		if d.opt.OnGame != nil {
			for _, g := range games {
				d.opt.OnGame(g)
			}
		}
		if d.opt.OnChange != nil {
			d.opt.OnChange(s)
		}
		d.mu.Lock()
	}
}

// changed counts a change of the lobby. Settle sends it.
func (d *Director) changed() { d.seq++ }

func (d *Director) system(now time.Time, text string) {
	d.addChat(match.ChatLine{Text: text, At: now.Round(0).UTC(), System: true})
}

func (d *Director) addChat(l match.ChatLine) {
	d.chat = append(d.chat, l)
	if n := len(d.chat) - chatKept; n > 0 {
		d.chat = slices.Delete(d.chat, 0, n)
	}
	d.changed()
}

func (d *Director) say(now time.Time, m *member, text string) error {
	if text = plain.Chat(text); text == "" {
		return match.ErrChatEmpty
	}
	m.said = slices.DeleteFunc(m.said, func(t time.Time) bool { return now.Sub(t) >= chatWindow })
	if len(m.said) >= chatBurst {
		return match.ErrChatFast
	}
	m.said = append(m.said, now)
	d.addChat(match.ChatLine{From: m.name, Text: text, At: now.Round(0).UTC()})
	return nil
}

// lobby is what the lobby shows now.
func (d *Director) lobby(now time.Time) *match.LobbySnapshot {
	l := &match.LobbySnapshot{Seq: d.seq, ID: d.id, Name: d.name, Format: string(d.cfg.Format), TC: d.tc, Phase: d.phase,
		Host: d.hostName, Players: []match.LobbyPlayer{}, Pairings: [][]match.LobbyPairing{}, ServerTime: now}
	l.Round, l.Rounds = d.rounds()
	if d.phase == match.LobbyBreak {
		l.NextRoundAt = d.nextAt
	}
	first, size := len(d.chat), 0
	for first > 0 && len(d.chat)-first < chatShown {
		b, _ := json.Marshal(d.chat[first-1])
		if size += len(b) + 1; size > chatBytes {
			break
		}
		first--
	}
	l.Chat = append([]match.ChatLine{}, d.chat[first:]...)

	row := func(m *member) match.LobbyPlayer {
		return match.LobbyPlayer{Name: m.name, Login: m.login, Bot: m.bot > 0, BotLevel: m.bot,
			Connected: m.bot > 0 || m.conn != nil, Ready: m.ready}
	}
	if d.tour == nil {
		for _, m := range d.field() {
			l.Players = append(l.Players, row(m))
		}
		return l
	}
	names := map[string]string{}
	for _, s := range d.tour.Standings() {
		names[s.PlayerID] = s.Name
		p := row(d.entrant(s.PlayerID))
		p.Withdrawn, p.Eliminated, p.Score2, p.Played, p.Rank = s.Withdrawn, s.Eliminated, s.Score2, s.Played, s.Rank
		p.Wins, p.Draws, p.Losses = s.Wins, s.Draws, s.Losses
		switch d.cfg.Format {
		case RoundRobin:
			p.Tiebreak = s.SonnebornBerger
		case Swiss:
			p.Tiebreak = s.Buchholz
		case Knockout:
			p.Tiebreak = float64(s.TiesWon)
		}
		l.Players = append(l.Players, p)
	}
	for round := 1; round <= d.tour.Round(); round++ {
		boards := []match.LobbyPairing{}
		for _, p := range d.tour.Pairings(round) {
			b := match.LobbyPairing{Board: p.Board, White: names[p.White], Black: names[p.Black], Result: p.Result.String()}
			if p.Bye {
				b.Result = match.ResultBye
			} else {
				room := d.roomID(p)
				if ply, played := d.plies[room]; played {
					b.Room, b.Ply = room, ply
				}
				t := d.tables[room]
				b.Live = t != nil && !t.over
			}
			boards = append(boards, b)
		}
		l.Pairings = append(l.Pairings, boards)
	}
	if id, ok := d.tour.Winner(); ok && d.phase == match.LobbyOver {
		l.Winner = names[id]
	}
	return l
}

// field is the entrants in the order of their seeds: humans as they joined, then the computer.
func (d *Director) field() []*member {
	var humans, bots []*member
	for _, m := range d.members {
		switch {
		case !m.player:
		case m.bot > 0:
			bots = append(bots, m)
		default:
			humans = append(humans, m)
		}
	}
	return append(humans, bots...)
}

// entrant is the member behind an ID of the Tournament. The field never shrinks after the
// start, so there is one.
func (d *Director) entrant(playerID string) *member {
	return d.members[slices.IndexFunc(d.members, func(m *member) bool { return m.player && m.pid() == playerID })]
}

// directorConn is a connection within the process. The lock of the Director guards it.
type directorConn struct {
	d    *Director
	m    *member
	ch   chan match.Update // holds one: the newest
	last match.Update
	done bool
}

func (c *directorConn) send(u match.Update) {
	select {
	case <-c.ch:
	default:
	}
	c.last = u
	c.ch <- u
}

// end closes the channel after a last update, which repeats the newest state.
func (c *directorConn) end(err error) {
	c.done = true
	c.last.Err = err
	c.send(c.last)
	close(c.ch)
	c.m.conn = nil
}

func (c *directorConn) Updates() <-chan match.Update { return c.ch }

func (c *directorConn) Close() error {
	d := c.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if c.done {
		return nil
	}
	now := d.opt.Now()
	c.end(match.ErrClosed)
	d.leave(c.m)
	c.m.ready = false
	d.system(now, c.m.name+" left")
	d.settle(now)
	return nil
}

func (c *directorConn) Do(cmd match.Command) error {
	d := c.d
	d.mu.Lock()
	if c.done {
		d.mu.Unlock()
		return match.ErrClosed
	}
	if cmd.Op.Lobby() {
		defer d.mu.Unlock()
		now := d.opt.Now()
		d.settle(now)
		err := d.do(now, c.m, cmd)
		d.settle(now)
		return err
	}
	inner := c.m.inner
	d.mu.Unlock()
	if inner == nil {
		return ErrInLobby
	}
	err := inner.Do(cmd)
	if errors.Is(err, match.ErrClosed) {
		return match.ErrGameOver // the game closed meanwhile, this connection did not
	}
	return err
}

// do runs a command of the lobby.
func (d *Director) do(now time.Time, m *member, cmd match.Command) error {
	switch cmd.Op {
	case match.OpLobbyChat:
		return d.say(now, m, cmd.Text)
	case match.OpLobbyBack:
		if m.table != nil {
			d.leave(m)
			d.changed()
		}
		return nil
	case match.OpLobbyWatch:
		t := d.tables[cmd.Room]
		own := d.gameOf(m)
		switch {
		case t == nil:
			return ErrNoSuchGame
		case t == m.table:
			return nil
		case own != nil && own != t:
			return ErrPlaying
		}
		if err := d.enter(m, t); err != nil {
			return err
		}
		d.changed()
		return nil
	case match.OpLobbyStart:
		if m != d.host {
			return match.ErrNotHost
		}
		return d.begin(now)
	case match.OpLobbyReady:
		switch {
		case !m.player:
			return match.ErrNotPlayer
		case d.phase == match.LobbyOver:
			return ErrTournamentOver
		case cmd.Ready && d.gameOf(m) != nil:
			return ErrPlaying
		}
		if m.ready != cmd.Ready {
			m.ready = cmd.Ready
			d.changed()
		}
		return nil
	case match.OpLobbyWithdraw:
		return d.withdraw(now, m)
	}
	return match.ErrBadCommand
}
