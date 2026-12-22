package match

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/plain"
)

const (
	chatShown = 50
	// chatBytes bounds the chat of one snapshot, so that a snapshot stays a short message.
	chatBytes = 24 << 10
)

// Seat is one side of the board as everyone sees it. The seat nobody has claimed is Empty.
type Seat struct {
	ID        ParticipantID `json:"id"`
	Name      string        `json:"name"`
	Login     string        `json:"login,omitempty"`
	Connected bool          `json:"connected"`
	IsBot     bool          `json:"is_bot,omitempty"`
	BotLevel  int           `json:"bot_level,omitempty"`
	ClockMs   int64         `json:"clock_ms"`    // left at ServerTime; 0 in an untimed game
	Half      int           `json:"half_points"` // the score over all games of the room, in half points
}

// Empty says whether nobody has claimed the seat.
func (s Seat) Empty() bool { return s.Name == "" }

// Offers is who has an open offer, "white" or "black", and "" where there is none.
type Offers struct {
	Draw     string `json:"draw,omitempty"`
	Takeback string `json:"takeback,omitempty"`
	Rematch  string `json:"rematch,omitempty"`
}

// Snapshot is all a client needs to show the room. The Hub gives the same one to every
// connection: read it, do not change it.
type Snapshot struct {
	Seq          uint64       `json:"seq"`
	ID           string       `json:"id"`
	GameNo       int          `json:"game_no"` // from 1; a rematch adds one
	Phase        Phase        `json:"phase"`
	TC           TimeControl  `json:"time_control"`
	Host         string       `json:"host"` // the colour of the host
	Seats        [2]Seat      `json:"seats"`
	Tournament   bool         `json:"tournament,omitempty"` // no rematch, takeback or abort
	StartFEN     string       `json:"start_fen"`
	FEN          string       `json:"fen"`
	Turn         string       `json:"turn"`
	Moves        []string     `json:"moves"` // UCI
	SANs         []string     `json:"sans"`
	ClockRunning bool         `json:"clock_running"`
	ServerTime   time.Time    `json:"server_time"`
	LastMoveAt   time.Time    `json:"last_move_at,omitzero"`
	StartedAt    time.Time    `json:"started_at,omitzero"`
	Offers       Offers       `json:"offers"`
	Result       chess.Result `json:"result"`
	Reason       chess.Reason `json:"reason"`
	Outcome      string       `json:"outcome,omitempty"` // the ending in words: "eva wins by checkmate"
	Spectators   []string     `json:"spectators"`
	Chat         []ChatLine   `json:"chat"` // the newest last
}

// You is the part of an update that is for one recipient.
type You struct {
	ID    ParticipantID `json:"id"`
	Name  string        `json:"name"`
	Role  Role          `json:"role"`
	Color string        `json:"color,omitempty"` // "white" or "black"; "" for a spectator
	Token string        `json:"token,omitempty"` // reclaims this place; for the recipient alone

	Room    string `json:"room,omitempty"`     // the game you are in, as a player or a spectator
	InLobby bool   `json:"in_lobby,omitempty"` // you are in the lobby of a tournament and not in a game
	IsHost  bool   `json:"is_host,omitempty"`  // of the single game, or of the tournament
}

// Side is the colour you play; ok is false for a spectator.
func (y You) Side() (c chess.Color, ok bool) { return ParseColor(y.Color) }

// You is what the room knows of a participant.
func (r *Room) You(id ParticipantID) (You, bool) {
	p := r.find(id)
	if p == nil {
		return You{}, false
	}
	y := You{ID: id, Name: p.name, Role: RoleSpectator, Token: p.token, Room: r.id}
	if c, ok := r.colorOf(id); ok {
		y.Role, y.Color, y.IsHost = RolePlayer, c.String(), c == r.host && !r.tourney
	}
	return y, true
}

// Snapshot is the room as it is at now.
func (r *Room) Snapshot(now time.Time) Snapshot {
	r.Tick(now)
	s := Snapshot{
		Seq: r.seq, ID: r.id, GameNo: r.gameNo, Phase: r.phase, TC: r.tc, Host: r.host.String(), Tournament: r.tourney,
		StartFEN: r.game.PositionAt(0).FEN(), FEN: r.game.Position().FEN(), Turn: r.turn().String(),
		Moves: r.uciMoves(), SANs: append([]string{}, r.game.SANs()...),
		ClockRunning: r.clockRunning(), ServerTime: now, LastMoveAt: r.lastMove, StartedAt: r.started,
		Result: r.result, Reason: r.reason, Outcome: r.outcomeText(),
		Spectators: []string{},
	}
	clock := r.clock(now)
	for c, p := range r.seats {
		if p != nil {
			s.Seats[c] = Seat{ID: p.id, Name: p.name, Login: p.login, Connected: p.connected,
				IsBot: p.bot > 0, BotLevel: p.bot, Half: p.half}
		}
		s.Seats[c].ClockMs = clock[c].Milliseconds()
	}
	for kind, to := range []*string{&s.Offers.Draw, &s.Offers.Takeback, &s.Offers.Rematch} {
		if c := r.offers[kind]; c != nil {
			*to = c.String()
		}
	}
	for _, p := range r.spectators {
		if p.connected {
			s.Spectators = append(s.Spectators, p.name)
		}
	}
	first, size := len(r.chat), 0
	for first > 0 && len(r.chat)-first < chatShown {
		b, _ := json.Marshal(r.chat[first-1])
		if size += len(b) + 1; size > chatBytes {
			break
		}
		first--
	}
	s.Chat = append([]ChatLine{}, r.chat[first:]...)
	return s
}

func (r *Room) uciMoves() []string {
	out := make([]string, 0, r.game.Ply())
	for _, m := range r.game.Moves() {
		out = append(out, m.UCI())
	}
	return out
}

// Game rebuilds the chess game. It fails on a snapshot whose moves are not a legal game.
func (s *Snapshot) Game() (*chess.Game, error) { return replay(s.StartFEN, s.Moves) }

func replay(fen string, moves []string) (*chess.Game, error) {
	g := chess.NewGame()
	if fen != "" {
		var err error
		if g, err = chess.NewGameFEN(fen); err != nil {
			return nil, err
		}
	}
	for i, u := range moves {
		m, err := chess.ParseUCI(u)
		if err == nil {
			err = g.Push(m)
		}
		if err != nil {
			return nil, fmt.Errorf("ply %d: %w", i+1, err)
		}
	}
	return g, nil
}

// TurnColor is the side to move.
func (s *Snapshot) TurnColor() chess.Color {
	c, _ := ParseColor(s.Turn)
	return c
}

// Rebase says that the snapshot arrived at now by the clock of this machine, which need not
// agree with the host's. A network client calls it once on each snapshot it receives.
func (s *Snapshot) Rebase(now time.Time) { s.ServerTime = now }

// Remaining is c's time at now, never below zero: the clock of the side to move runs on from
// ServerTime. It is 0 in an untimed game.
func (s *Snapshot) Remaining(c chess.Color, now time.Time) time.Duration {
	d := time.Duration(s.Seats[c&1].ClockMs) * time.Millisecond
	if s.ClockRunning && c == s.TurnColor() {
		d -= max(now.Sub(s.ServerTime), 0)
	}
	return max(d, 0)
}

// SeatOf is the colour that the participant id plays; ok is false for anyone else.
func (s *Snapshot) SeatOf(id ParticipantID) (c chess.Color, ok bool) {
	return s.seat(func(p Seat) bool { return p.ID == id })
}

// SeatOfName is SeatOf by the name in the room.
func (s *Snapshot) SeatOfName(name string) (c chess.Color, ok bool) {
	return s.seat(func(p Seat) bool { return p.Name == name })
}

func (s *Snapshot) seat(is func(Seat) bool) (chess.Color, bool) {
	i := slices.IndexFunc(s.Seats[:], func(p Seat) bool { return !p.Empty() && is(p) })
	return chess.Color(max(i, 0)), i >= 0
}

// ScoreLine is the tally with the host first, "dan 1½ – ½ eva", and "" before a second player.
func (s *Snapshot) ScoreLine() string {
	h, _ := ParseColor(s.Host)
	a, b := s.Seats[h], s.Seats[h.Other()]
	if a.Empty() || b.Empty() {
		return ""
	}
	return fmt.Sprintf("%s %s – %s %s", a.Name, Points(a.Half), Points(b.Half), b.Name)
}

// Points writes half points as people do: "0", "½", "1", "1½".
func Points(half int) string {
	switch {
	case half == 1:
		return "½"
	case half%2 == 1:
		return fmt.Sprintf("%d½", half/2)
	}
	return fmt.Sprint(half / 2)
}

// Sanitize cleans every text of a snapshot that came over the network, so that a hostile host
// cannot drive the terminal, and bounds the lists. Game still has to be checked for an error.
func (s *Snapshot) Sanitize() {
	short := func(t *string) { *t = plain.Chat(*t) }
	short(&s.ID)
	short(&s.Host)
	short(&s.Turn)
	short(&s.FEN)
	short(&s.StartFEN)
	short((*string)(&s.Phase))
	short(&s.TC.Mode)
	short(&s.Offers.Draw)
	short(&s.Offers.Takeback)
	short(&s.Offers.Rematch)
	short(&s.Outcome)
	for i := range s.Seats {
		p := &s.Seats[i]
		p.Login = cleanLogin(p.Login)
		if p.Name != "" {
			p.Name = plain.Name(p.Name)
		}
		p.ClockMs = min(max(p.ClockMs, 0), (1000 * time.Hour).Milliseconds())
		p.Half = max(p.Half, 0)
	}
	for i := range s.SANs {
		short(&s.SANs[i])
	}
	s.Spectators = s.Spectators[:min(len(s.Spectators), MaxSpectators)]
	for i := range s.Spectators {
		s.Spectators[i] = plain.Name(s.Spectators[i])
	}
	s.Chat = cleanChat(s.Chat)
}

// Info describes a room, or a tournament, to someone who has not joined.
type Info struct {
	ID         string `json:"id"`
	Format     string `json:"format"`  // FormatSingle for a room
	Players    int    `json:"players"` // those who have a seat, the computer too
	Round      int    `json:"round,omitempty"`
	Rounds     int    `json:"rounds,omitempty"`
	Host       string `json:"host"` // the host's name, "" before the host joined
	White      string `json:"white,omitempty"`
	Black      string `json:"black,omitempty"`
	Mode       string `json:"mode"`
	Time       string `json:"time,omitempty"` // "10+5", "" when untimed
	Phase      Phase  `json:"phase"`          // of a tournament: waiting while it gathers, then playing, then over
	Ply        int    `json:"ply"`
	Spectators int    `json:"spectators"`
	SeatFree   bool   `json:"seat_free"` // a new player gets a seat
	VsBot      bool   `json:"vs_bot,omitempty"`
	BotLevel   int    `json:"bot_level,omitempty"`
}

// Info describes the room.
func (r *Room) Info() Info {
	i := Info{ID: r.id, Format: FormatSingle, Host: r.nameAt(r.host), White: r.nameAt(chess.White), Black: r.nameAt(chess.Black),
		Mode: r.tc.Mode, Time: r.tc.Clock(), Phase: r.phase, Ply: r.game.Ply(), SeatFree: r.openSeat() != nil}
	for _, s := range r.seats {
		if s == nil {
			continue
		}
		i.Players++
		if s.bot > 0 {
			i.VsBot, i.BotLevel = true, s.bot
		}
	}
	for _, p := range r.spectators {
		if p.connected {
			i.Spectators++
		}
	}
	return i
}
