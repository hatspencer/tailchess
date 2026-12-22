package match

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/plain"
)

// The limits of a room.
const (
	MaxSpectators = 16
	chatKept      = 200
	chatBurst     = 5
	chatWindow    = 10 * time.Second
	offerPlies    = 10
	offerWait     = 30 * time.Second
	maxLogin      = 128
	maxGames      = 1_000_000
)

// Role is what a participant asks to be.
type Role string

const (
	RolePlayer    Role = "player"
	RoleSpectator Role = "spectator"
)

// Phase is where the room is. In PhaseWaiting the clocks stand still.
type Phase string

const (
	PhaseWaiting Phase = "waiting" // a player is missing: not come yet, or not back in a restored room
	PhasePlaying Phase = "playing"
	PhaseOver    Phase = "over"
)

// ParticipantID names a participant within one room. It is public: it proves nothing.
type ParticipantID int

// BotSeat seats the computer opposite the host.
type BotSeat struct{ Level int }

// Config is a new room.
type Config struct {
	ID        string // see ValidID
	Site      string // the machine that hosts, for the PGN; can be empty
	TC        TimeControl
	HostColor string   // "white", "black", or "random", which "" also means
	Bot       *BotSeat // nil: two humans
	Created   time.Time
	StartFEN  string    // "" is the usual start
	Rand      io.Reader // the source of colours and tokens; nil is crypto/rand

	// Seats fixes both seats by chess.Color before anyone joins, in place of Bot. A player gets
	// the seat by the token, or by the name while nobody has come for it.
	Seats *[2]SeatSpec
	// Tournament makes the room one game of a tournament, which needs Seats. It starts only
	// with Start, and has no rematch, takeback or abort.
	Tournament bool
}

// SeatSpec is a seat that is fixed in advance. Names have to differ.
type SeatSpec struct {
	Name  string
	Login string
	Token string   // 32 hex digits; "" makes one
	Bot   *BotSeat // the computer sits here; Name is then what it is called, "computer" by default
}

// JoinRequest is someone at the door.
type JoinRequest struct {
	Name  string `json:"name"`
	Role  Role   `json:"role"`
	Token string `json:"token,omitempty"` // from an earlier join of this room
	Login string `json:"login,omitempty"` // the tailnet login as the server knows it, never as the client says it
}

// ChatLine is one line of the chat. A System line says what happened, and has no From.
type ChatLine struct {
	From   string    `json:"from,omitempty"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	System bool      `json:"system,omitempty"`
}

// The kinds of offer, as indexes.
const (
	offerDraw = iota
	offerTakeback
	offerRematch
	offerKinds
)

type participant struct {
	id        ParticipantID
	name      string // unique in the room
	asked     string // as it was before it was made unique
	login     string
	token     string
	connected bool
	said      []time.Time // the recent chat lines, for the rate limit
}

type player struct {
	participant
	bot      int // the level, 0 for a human
	half     int // the score in half points
	reserved bool
	offered  [offerKinds]offerMark
}

type offerMark struct {
	at  time.Time
	ply int
	set bool
}

// Room is one table: two seats, spectators, and one game after the other. It is a state machine
// without goroutines or I/O, and the time comes in with each call. It is not safe for
// concurrent use: Hub is.
type Room struct {
	id, site string
	tc       TimeControl
	tourney  bool
	created  time.Time
	random   io.Reader

	seats      [2]*player // by chess.Color; nil while nobody has claimed the seat
	host       chess.Color
	spectators []*participant
	nextID     ParticipantID

	phase       Phase
	gameNo      int // from 1, each rematch adds one
	game        *chess.Game
	started     time.Time // when this game first started
	result      chess.Result
	reason      chess.Reason
	clocks      [][2]time.Duration // both sides' time before each ply and now: Ply()+1 entries
	remaining   [2]time.Duration   // at turnStarted
	turnStarted time.Time
	lastMove    time.Time
	offers      [offerKinds]*chess.Color

	chat    []ChatLine
	seq     uint64
	updated time.Time
	turnGen uint64 // changes whenever the question "what should the bot play" does
}

// ValidID says whether id can name a room: 1 to 32 characters from a-z and 0-9.
func ValidID(id string) bool {
	return id != "" && len(id) <= 32 && strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789") == ""
}

// ParseColor reads "white" or "black".
func ParseColor(s string) (chess.Color, bool) {
	switch s {
	case "white":
		return chess.White, true
	case "black":
		return chess.Black, true
	}
	return chess.White, false
}

// NewRoom is an empty room. A bot has its seat at once.
func NewRoom(cfg Config) (*Room, error) {
	if !ValidID(cfg.ID) {
		return nil, fmt.Errorf("room id %q is not 1 to 32 of a-z and 0-9", plain.Line(cfg.ID))
	}
	tc, err := checkTC(cfg.TC)
	if err != nil {
		return nil, err
	}
	r := &Room{id: cfg.ID, site: plain.Chat(cfg.Site), tc: tc, tourney: cfg.Tournament, created: stamp(cfg.Created), random: cfg.Rand,
		phase: PhaseWaiting, gameNo: 1, nextID: 1, updated: stamp(cfg.Created)}
	if r.random == nil {
		r.random = rand.Reader
	}
	r.game = chess.NewGame()
	if cfg.StartFEN != "" {
		if r.game, err = chess.NewGameFEN(cfg.StartFEN); err != nil {
			return nil, err
		}
		if res, _ := r.game.Outcome(); res != chess.InProgress {
			return nil, errors.New("the game is over in the start position")
		}
	}
	if cfg.Tournament && cfg.Seats == nil {
		return nil, errors.New("a tournament game needs its seats")
	}
	switch cfg.HostColor {
	case "", "random":
		var b [1]byte
		if _, err := io.ReadFull(r.random, b[:]); err != nil {
			return nil, err
		}
		r.host = chess.Color(b[0] & 1)
	default:
		c, ok := ParseColor(cfg.HostColor)
		if !ok {
			return nil, fmt.Errorf("colour %q is not white, black or random", plain.Line(cfg.HostColor))
		}
		r.host = c
	}
	if cfg.Seats != nil {
		if err := r.fillSeats(*cfg.Seats); err != nil {
			return nil, err
		}
	} else if cfg.Bot != nil {
		if r.seats[r.host.Other()], err = r.botPlayer(botName, cfg.Bot.Level); err != nil {
			return nil, err
		}
	}
	r.resetClocks()
	return r, nil
}

const (
	maxBotLevel = 8
	botName     = "computer"
)

func (r *Room) botPlayer(name string, level int) (*player, error) {
	if level < 1 || level > maxBotLevel {
		return nil, fmt.Errorf("computer level %d is not from 1 to %d", level, maxBotLevel)
	}
	return &player{participant: participant{id: r.newID(), name: name, asked: name, connected: true}, bot: level}, nil
}

func (r *Room) fillSeats(specs [2]SeatSpec) error {
	for c, spec := range specs {
		var err error
		if spec.Bot != nil {
			if spec.Name == "" {
				spec.Name = botName
			}
			if r.seats[c], err = r.botPlayer(plain.Name(spec.Name), spec.Bot.Level); err != nil {
				return err
			}
			continue
		}
		if spec.Token == "" {
			if spec.Token, err = r.newToken(); err != nil {
				return err
			}
		}
		if r.seats[c], err = r.reservedPlayer(spec.Name, spec.Login, spec.Token); err != nil {
			return err
		}
	}
	return r.checkSeats()
}

// reservedPlayer is a seat that waits for its player.
func (r *Room) reservedPlayer(name, login, token string) (*player, error) {
	if b, err := hex.DecodeString(token); err != nil || len(b) != 16 {
		return nil, errors.New("a seat has no valid token")
	}
	name = plain.Name(name)
	p := participant{id: r.newID(), name: name, asked: name, login: cleanLogin(login), token: token}
	return &player{participant: p, reserved: true}, nil
}

// checkSeats refuses two seats that cannot be told apart.
func (r *Room) checkSeats() error {
	a, b := r.seats[0], r.seats[1]
	if a != nil && b != nil && (a.name == b.name || a.token != "" && a.token == b.token) {
		return errors.New("both seats are the same player")
	}
	return nil
}

func (r *Room) newToken() (string, error) {
	var b [16]byte
	_, err := io.ReadFull(r.random, b[:])
	return hex.EncodeToString(b[:]), err
}

// checkTC refuses a time control that the room cannot run. It takes times shorter than the
// host screen offers, for tests.
func checkTC(tc TimeControl) (TimeControl, error) {
	if tc.Mode == "" {
		tc.Mode = ModeUntimed
		if tc.Initial != 0 {
			tc.Mode = ModeCustom
		}
	}
	switch {
	case !slices.Contains(Modes, tc.Mode):
		return tc, fmt.Errorf("unknown mode %q", plain.Line(tc.Mode))
	case tc.Mode == ModeUntimed && (tc.Initial != 0 || tc.Increment != 0):
		return tc, errors.New("an untimed game has no clock")
	case tc.Mode != ModeUntimed && (tc.Initial <= 0 || tc.Initial > MaxMinutes*time.Minute):
		return tc, errors.New("the time of the clock is out of range")
	case tc.Increment < 0 || tc.Increment > MaxIncrement*time.Second:
		return tc, errors.New("the increment is out of range")
	}
	return tc, nil
}

// stamp makes t fit to be saved: without the monotonic reading and the zone.
func stamp(t time.Time) time.Time { return t.Round(0).UTC() }

func (r *Room) newID() ParticipantID {
	r.nextID++
	return r.nextID - 1
}

func (r *Room) resetClocks() {
	r.clocks = nil
	if r.tc.Timed() {
		r.remaining = [2]time.Duration{r.tc.Initial, r.tc.Initial}
		r.clocks = [][2]time.Duration{r.remaining}
	}
}

// changed counts a change. The Hub sends a snapshot when the count moved.
func (r *Room) changed(now time.Time) {
	r.seq++
	r.updated = stamp(now)
}

// ID is the room's ID.
func (r *Room) ID() string { return r.id }

// Phase is where the room is.
func (r *Room) Phase() Phase { return r.phase }

// Seq goes up with each change of the room.
func (r *Room) Seq() uint64 { return r.seq }

// Join lets someone in. The first player is the host. A known token gets its place back, and
// in a restored room so does the name of a saved seat whose player is not back yet. A player
// for whom no seat is free becomes a spectator. The token reclaims the place later.
func (r *Room) Join(now time.Time, req JoinRequest) (ParticipantID, string, error) {
	r.Tick(now)
	name := plain.Name(req.Name)
	login := cleanLogin(req.Login)
	if p, ok := r.byToken(req.Token); ok {
		_, seated := r.colorOf(p.id)
		if seated || req.Role != RolePlayer || r.openSeat() == nil {
			r.comeBack(now, p, login)
			return p.id, p.token, nil
		}
		// A spectator who asks for the free seat gives up the old place.
		r.spectators = slices.DeleteFunc(r.spectators, func(q *participant) bool { return q == p })
	}
	if req.Role == RolePlayer {
		if p := r.reservedFor(name, login); p != nil {
			r.comeBack(now, &p.participant, login)
			return p.id, p.token, nil
		}
	}
	watching := 0
	for _, s := range r.spectators {
		if s.connected {
			watching++
		}
	}
	seat := r.openSeat()
	if req.Role != RolePlayer {
		seat = nil
	}
	if seat == nil && watching >= MaxSpectators {
		return 0, "", ErrFull
	}
	token, err := r.newToken()
	if err != nil {
		return 0, "", err
	}
	p := participant{name: r.uniqueName(name), asked: name, login: login, token: token, connected: true}
	p.id = r.newID()
	if seat != nil {
		*seat = &player{participant: p}
		r.system(now, p.name+" joined")
	} else {
		if len(r.spectators) >= 2*MaxSpectators { // forget the one who left first
			i := slices.IndexFunc(r.spectators, func(q *participant) bool { return !q.connected })
			r.spectators = slices.Delete(r.spectators, i, i+1)
		}
		r.spectators = append(r.spectators, &p)
		r.system(now, p.name+" watches")
	}
	r.changed(now)
	r.maybeStart(now)
	return p.id, p.token, nil
}

func cleanLogin(s string) string {
	if v := []rune(plain.Line(s)); len(v) > maxLogin {
		return string(v[:maxLogin])
	}
	return plain.Line(s)
}

// openSeat is the seat that a new player gets, or nil: the host's until there is a host.
func (r *Room) openSeat() **player {
	for _, c := range []chess.Color{r.host, r.host.Other()} {
		if r.seats[c] == nil {
			return &r.seats[c]
		}
	}
	return nil
}

func (r *Room) comeBack(now time.Time, p *participant, login string) {
	if login != "" {
		p.login = login
	}
	if !p.connected {
		p.connected = true
		r.system(now, p.name+" is back")
	}
	if c, ok := r.colorOf(p.id); ok {
		r.seats[c].reserved = false
	}
	r.changed(now)
	r.maybeStart(now)
}

func (r *Room) byToken(token string) (*participant, bool) {
	if token == "" {
		return nil, false
	}
	for _, p := range r.everyone() {
		if p.token != "" && subtle.ConstantTimeCompare([]byte(p.token), []byte(token)) == 1 {
			return p, true
		}
	}
	return nil, false
}

// reservedFor finds the saved seat of a name in a restored room. The name as it is in the room
// goes before the name as it was asked for: two players can both have asked to be "dan".
func (r *Room) reservedFor(name, login string) *player {
	for _, asked := range []bool{false, true} {
		for _, s := range r.seats {
			if s == nil || !s.reserved || login != "" && s.login != "" && login != s.login {
				continue
			}
			if s.name == name || asked && s.asked == name {
				return s
			}
		}
	}
	return nil
}

func (r *Room) everyone() []*participant {
	var all []*participant
	for _, s := range r.seats {
		if s != nil {
			all = append(all, &s.participant)
		}
	}
	return append(all, r.spectators...)
}

func (r *Room) uniqueName(name string) string {
	taken := func(s string) bool {
		return slices.ContainsFunc(r.everyone(), func(p *participant) bool { return p.name == s })
	}
	for n, try := 2, name; ; n++ {
		if !taken(try) {
			return try
		}
		suffix := fmt.Sprintf(" (%d)", n)
		base := []rune(name)
		base = base[:min(len(base), plain.MaxName-len(suffix))]
		try = strings.TrimRight(string(base), " \u200c\u200d") + suffix
	}
}

func (r *Room) find(id ParticipantID) *participant {
	for _, p := range r.everyone() {
		if p.id == id {
			return p
		}
	}
	return nil
}

func (r *Room) colorOf(id ParticipantID) (chess.Color, bool) {
	for c, s := range r.seats {
		if s != nil && s.id == id {
			return chess.Color(c), true
		}
	}
	return 0, false
}

// Disconnect marks a participant as away. The place stays theirs, and in a running game the
// clock runs on.
func (r *Room) Disconnect(now time.Time, id ParticipantID) {
	r.Tick(now)
	p := r.find(id)
	if p == nil || !p.connected {
		return
	}
	c, seated := r.colorOf(id)
	if seated && r.seats[c].bot > 0 {
		return
	}
	p.connected = false
	if seated {
		r.system(now, p.name+" disconnected")
		if o := r.offers[offerRematch]; o != nil && *o == c {
			r.offers[offerRematch] = nil
		}
	} else {
		r.system(now, p.name+" left")
	}
	r.changed(now)
}

// Leave removes a spectator. A player who leaves is only away: resigning is what ends a game.
func (r *Room) Leave(now time.Time, id ParticipantID) {
	r.Disconnect(now, id)
	r.spectators = slices.DeleteFunc(r.spectators, func(p *participant) bool { return p.id == id })
}

// Start starts or resumes the game now, also when a player is away: the clock of an absent
// player runs. Both seats have to be claimed. It does nothing in a game that has started.
func (r *Room) Start(now time.Time) error {
	if r.seats[0] == nil || r.seats[1] == nil {
		return ErrNotStarted
	}
	if r.phase == PhaseWaiting {
		r.start(now)
	}
	return nil
}

// maybeStart starts or resumes the game when both players are here. A tournament game waits
// for its director.
func (r *Room) maybeStart(now time.Time) {
	if r.phase != PhaseWaiting || r.tourney {
		return
	}
	for _, s := range r.seats {
		if s == nil || !s.connected {
			return
		}
	}
	r.start(now)
}

func (r *Room) start(now time.Time) {
	r.phase = PhasePlaying
	r.turnStarted = now
	r.turnGen++
	if r.started.IsZero() {
		r.started = stamp(now)
		r.system(now, fmt.Sprintf("the game starts: %s plays white, %s plays black", r.seats[chess.White].name, r.seats[chess.Black].name))
	} else {
		r.system(now, "the game goes on")
	}
	r.changed(now)
}

// elapsed is the time the side to move has used since its clock was last settled.
func (r *Room) elapsed(now time.Time) time.Duration {
	if !r.clockRunning() {
		return 0
	}
	return max(now.Sub(r.turnStarted), 0)
}

func (r *Room) clockRunning() bool { return r.phase == PhasePlaying && r.tc.Timed() }

func (r *Room) turn() chess.Color { return r.game.Position().Turn }

// clock is both sides' remaining time at now.
func (r *Room) clock(now time.Time) [2]time.Duration {
	c := r.remaining
	c[r.turn()] = max(c[r.turn()]-r.elapsed(now), 0)
	return c
}

// Tick ends the game when the side to move has no time left. It reports whether it did. Every
// other method that takes a time calls it first.
func (r *Room) Tick(now time.Time) bool {
	if !r.clockRunning() || r.elapsed(now) < r.remaining[r.turn()] {
		return false
	}
	winner := r.turn().Other()
	result := chess.Win(winner)
	if r.game.InsufficientMaterial(winner) {
		result = chess.Draw
	}
	r.finish(now, result, chess.Timeout)
	return true
}

// NextDeadline is when the running clock reaches zero.
func (r *Room) NextDeadline(now time.Time) (time.Time, bool) {
	if !r.clockRunning() {
		return time.Time{}, false
	}
	return now.Add(r.clock(now)[r.turn()]), true
}

func (r *Room) finish(now time.Time, result chess.Result, reason chess.Reason) {
	r.remaining = r.clock(now)
	r.phase, r.result, r.reason = PhaseOver, result, reason
	r.offers = [offerKinds]*chess.Color{}
	for _, s := range r.seats {
		s.offered = [offerKinds]offerMark{}
	}
	if w, ok := result.Winner(); ok {
		r.seats[w].half += 2
	} else if result == chess.Draw {
		r.seats[0].half++
		r.seats[1].half++
	}
	r.turnGen++
	r.system(now, r.outcomeText())
	r.changed(now)
}

func (r *Room) outcomeText() string {
	return OutcomeText(r.result, r.reason, r.turn(), [2]string{r.nameAt(chess.White), r.nameAt(chess.Black)})
}

func (r *Room) nameAt(c chess.Color) string {
	if r.seats[c] == nil {
		return ""
	}
	return r.seats[c].name
}

// OutcomeText is the ending of a game in words: "eva wins by checkmate". turn is the side to move
// in the last position, and names are the players by chess.Color. It is "" for chess.NoReason.
func OutcomeText(result chess.Result, reason chess.Reason, turn chess.Color, names [2]string) string {
	w, won := result.Winner()
	switch {
	case reason == chess.NoReason:
		return ""
	case reason == chess.Abandoned && !won:
		return "the game was aborted"
	case reason == chess.Timeout && won:
		return fmt.Sprintf("%s ran out of time, %s wins", names[w.Other()], names[w])
	case reason == chess.Timeout:
		return fmt.Sprintf("draw: %s ran out of time, %s cannot mate", names[turn], names[turn.Other()])
	case reason == chess.Resignation && won:
		return fmt.Sprintf("%s resigned, %s wins", names[w.Other()], names[w])
	case won:
		return fmt.Sprintf("%s wins by %s", names[w], reason)
	}
	return "draw by " + reason.String()
}

func (r *Room) system(now time.Time, text string) {
	r.addChat(ChatLine{Text: text, At: stamp(now), System: true})
}

func (r *Room) addChat(l ChatLine) {
	r.chat = append(r.chat, l)
	if n := len(r.chat) - chatKept; n > 0 {
		r.chat = slices.Delete(r.chat, 0, n)
	}
}

// Do runs a command of a participant. A refusal is an *Error and changes nothing, except that
// a clock that has run out ends the game first.
func (r *Room) Do(now time.Time, id ParticipantID, cmd Command) error {
	r.Tick(now)
	p := r.find(id)
	if p == nil {
		return ErrUnknown
	}
	if cmd.Op == OpChat {
		return r.say(now, p, cmd.Text)
	}
	if cmd.Op.Lobby() {
		return ErrNotInTournament
	}
	c, ok := r.colorOf(id)
	if !ok {
		return ErrNotPlayer
	}
	if r.tourney {
		switch cmd.Op {
		case OpAbort, OpRequestTakeback, OpAcceptTakeback, OpDeclineTakeback, OpOfferRematch, OpAcceptRematch, OpDeclineRematch:
			return ErrTournament
		}
	}
	switch cmd.Op {
	case OpMove:
		return r.move(now, c, cmd.Text)
	case OpResign:
		if err := r.endable(); err != nil {
			return err
		}
		r.finish(now, chess.Win(c.Other()), chess.Resignation)
		return nil
	case OpAbort:
		if err := r.endable(); err != nil {
			return err
		}
		if r.game.Ply() >= 2 {
			return ErrTooLate
		}
		r.finish(now, chess.InProgress, chess.Abandoned)
		return nil
	case OpClaimDraw:
		if err := r.playing(); err != nil {
			return err
		}
		can, reason := r.game.CanClaimDraw()
		if !can {
			return ErrCannotClaim
		}
		r.finish(now, chess.Draw, reason)
		return nil
	case OpOfferDraw, OpAcceptDraw, OpDeclineDraw:
		return r.offer(now, c, offerDraw, cmd.Op)
	case OpRequestTakeback, OpAcceptTakeback, OpDeclineTakeback:
		return r.offer(now, c, offerTakeback, cmd.Op)
	case OpOfferRematch, OpAcceptRematch, OpDeclineRematch:
		return r.offer(now, c, offerRematch, cmd.Op)
	}
	return ErrBadCommand
}

func (r *Room) playing() error {
	switch r.phase {
	case PhasePlaying:
		return nil
	case PhaseOver:
		return ErrGameOver
	}
	return ErrNotStarted
}

// endable is playing, or paused in a restored room: a player can give up a game that the
// opponent never comes back to.
func (r *Room) endable() error {
	if r.phase == PhaseWaiting && !r.tourney && r.seats[0] != nil && r.seats[1] != nil {
		return nil
	}
	return r.playing()
}

func (r *Room) say(now time.Time, p *participant, text string) error {
	text = plain.Chat(text)
	if text == "" {
		return ErrChatEmpty
	}
	p.said = slices.DeleteFunc(p.said, func(t time.Time) bool { return now.Sub(t) >= chatWindow })
	if len(p.said) >= chatBurst {
		return ErrChatFast
	}
	p.said = append(p.said, now)
	r.addChat(ChatLine{From: p.name, Text: text, At: stamp(now)})
	r.changed(now)
	return nil
}

func (r *Room) move(now time.Time, c chess.Color, text string) error {
	if err := r.playing(); err != nil {
		return err
	}
	if r.turn() != c {
		return ErrNotYourTurn
	}
	m, err := r.game.Position().ParseSAN(text)
	if err == nil {
		err = r.game.Push(m)
	}
	if err != nil {
		kind := ErrIllegalMove
		switch {
		case errors.Is(err, chess.ErrAmbiguousMove):
			kind = ErrAmbiguousMove
		case errors.Is(err, chess.ErrNeedsPromotion):
			kind = ErrNeedsPromotion
		}
		return &Error{kind.Code, err.Error()}
	}
	if r.tc.Timed() {
		r.remaining[c] += r.tc.Increment - r.elapsed(now)
		r.clocks = append(r.clocks, r.remaining)
	}
	r.turnStarted = now
	r.lastMove = stamp(now)
	r.offers = [offerKinds]*chess.Color{} // a move answers what was open, and withdraws one's own
	r.turnGen++
	r.changed(now)
	if result, reason := r.game.Outcome(); result != chess.InProgress {
		r.finish(now, result, reason)
	}
	return nil
}

var offerTexts = [offerKinds]struct{ offers, declines string }{
	{"offers a draw", "declines the draw"},
	{"asks to take a move back", "declines the takeback"},
	{"offers a rematch", "declines the rematch"},
}

// offer handles the three commands of one kind of offer.
func (r *Room) offer(now time.Time, c chess.Color, kind int, op Op) error {
	if kind == offerRematch {
		if r.phase != PhaseOver {
			return ErrNotOver
		}
	} else if err := r.playing(); err != nil {
		return err
	}
	me, other := r.seats[c], r.seats[c.Other()]
	open := r.offers[kind]
	theirs := open != nil && *open != c
	switch op {
	case OpAcceptDraw, OpAcceptTakeback, OpAcceptRematch:
		if !theirs {
			return ErrNoOffer
		}
		r.accept(now, kind, *open)
		return nil
	case OpDeclineDraw, OpDeclineTakeback, OpDeclineRematch:
		if !theirs {
			return ErrNoOffer
		}
		r.decline(now, kind, me)
		return nil
	}

	switch {
	case theirs && kind != offerTakeback: // both want it
		r.accept(now, kind, *open)
		return nil
	case open != nil && !theirs:
		return ErrOfferPending
	case open != nil:
		return &Error{ErrOfferPending.Code, "answer your opponent's request first"}
	case kind == offerRematch && !other.connected:
		return ErrOpponentAway
	case kind == offerTakeback && r.takebackPlies(c) > r.game.Ply():
		return ErrNoTakeback
	}
	if other.bot > 0 && kind != offerDraw {
		r.accept(now, kind, c)
		return nil
	}
	if last := me.offered[kind]; last.set && r.game.Ply()-last.ply < offerPlies && now.Sub(last.at) < offerWait {
		return ErrTooSoon
	}
	me.offered[kind] = offerMark{now, r.game.Ply(), true}
	r.system(now, me.name+" "+offerTexts[kind].offers)
	r.offers[kind] = &c
	r.changed(now)
	if other.bot > 0 {
		if p := r.game.Position(); p.Fullmove > 40 && p.Material(chess.White) == p.Material(chess.Black) {
			r.accept(now, kind, c)
		} else {
			r.decline(now, kind, other)
		}
	}
	return nil
}

func (r *Room) decline(now time.Time, kind int, who *player) {
	r.offers[kind] = nil
	r.system(now, who.name+" "+offerTexts[kind].declines)
	r.changed(now)
}

// takebackPlies is how many plies undo c's last move.
func (r *Room) takebackPlies(c chess.Color) int {
	if r.turn() == c {
		return 2
	}
	return 1
}

// accept does what the side by offered.
func (r *Room) accept(now time.Time, kind int, by chess.Color) {
	switch kind {
	case offerDraw:
		r.finish(now, chess.Draw, chess.Agreement)
	case offerTakeback:
		for range r.takebackPlies(by) {
			r.game.Pop()
		}
		if r.tc.Timed() {
			r.clocks = r.clocks[:r.game.Ply()+1]
			r.remaining = r.clocks[r.game.Ply()]
		}
		r.turnStarted = now
		r.offers = [offerKinds]*chess.Color{}
		r.seats[by].offered[offerTakeback] = offerMark{}
		r.turnGen++
		r.system(now, r.seats[by].name+" takes a move back")
		r.changed(now)
	case offerRematch:
		r.rematch(now)
	}
}

func (r *Room) rematch(now time.Time) {
	r.seats[0], r.seats[1] = r.seats[1], r.seats[0]
	r.host = r.host.Other()
	for _, s := range r.seats {
		s.offered = [offerKinds]offerMark{}
	}
	r.gameNo++
	for r.game.Pop() {
	}
	r.offers = [offerKinds]*chess.Color{}
	r.result, r.reason = chess.InProgress, chess.NoReason
	r.started, r.lastMove = time.Time{}, time.Time{}
	r.resetClocks()
	r.phase = PhaseWaiting
	r.changed(now)
	r.maybeStart(now)
}

// botToMove is the bot's participant and level while it is its turn.
func (r *Room) botToMove() (id ParticipantID, level int, ok bool) {
	if r.phase != PhasePlaying {
		return 0, 0, false
	}
	s := r.seats[r.turn()]
	return s.id, s.bot, s.bot > 0
}
