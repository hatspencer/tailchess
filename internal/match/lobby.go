package match

import (
	"time"

	"tailchess/internal/plain"
)

// Host is what the network layer serves: a single game (*Hub) or a tournament.
type Host interface {
	Attach(JoinRequest) (Conn, error)
	Info() Info
	Close() error
}

var _ Host = (*Hub)(nil)

// The formats of what a host runs.
const (
	FormatSingle     = "single"
	FormatRoundRobin = "roundrobin"
	FormatKnockout   = "knockout"
	FormatSwiss      = "swiss"
)

// Formats lists the formats in the order a picker shows them.
var Formats = []string{FormatSingle, FormatRoundRobin, FormatKnockout, FormatSwiss}

// LobbyPhase is where a tournament is.
type LobbyPhase string

const (
	LobbyGathering LobbyPhase = "gathering" // players come in, the host has not started it
	LobbyRound     LobbyPhase = "round"
	LobbyBreak     LobbyPhase = "break" // until NextRoundAt, or until everyone is ready
	LobbyOver      LobbyPhase = "over"
)

// ResultBye is the Result of a pairing without an opponent.
const ResultBye = "bye"

// The bounds that Sanitize puts on a lobby from the network.
const (
	maxLobbyPlayers = 64
	maxLobbyRounds  = 64
	maxLobbyBoards  = 64
)

// LobbySnapshot is all a client needs to show the lobby of a tournament. It is shared between
// connections: read it, do not change it.
type LobbySnapshot struct {
	Seq         uint64           `json:"seq"`
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Format      string           `json:"format"`
	TC          TimeControl      `json:"time_control"`
	Phase       LobbyPhase       `json:"phase"`
	Round       int              `json:"round"` // from 1; 0 while gathering
	Rounds      int              `json:"rounds"`
	Host        string           `json:"host"` // the host's name
	Players     []LobbyPlayer    `json:"players"`
	Pairings    [][]LobbyPairing `json:"pairings"` // by round
	NextRoundAt time.Time        `json:"next_round_at,omitzero"`
	ServerTime  time.Time        `json:"server_time"`
	Chat        []ChatLine       `json:"chat"`
	Winner      string           `json:"winner,omitempty"`
}

// LobbyPlayer is one row of the standings.
type LobbyPlayer struct {
	Name       string  `json:"name"`
	Login      string  `json:"login,omitempty"`
	Bot        bool    `json:"bot,omitempty"`
	BotLevel   int     `json:"bot_level,omitempty"`
	Connected  bool    `json:"connected"`
	Ready      bool    `json:"ready,omitempty"`
	Withdrawn  bool    `json:"withdrawn,omitempty"`
	Eliminated bool    `json:"eliminated,omitempty"`
	Score2     int     `json:"score2"` // in half points, see Points
	Tiebreak   float64 `json:"tiebreak"`
	Played     int     `json:"played"`
	Wins       int     `json:"wins"`
	Draws      int     `json:"draws"`
	Losses     int     `json:"losses"`
	Rank       int     `json:"rank"`
}

// LobbyPairing is one board of a round.
type LobbyPairing struct {
	Board  int    `json:"board"`
	Room   string `json:"room,omitempty"` // the ID to watch
	White  string `json:"white"`
	Black  string `json:"black,omitempty"`
	Result string `json:"result"` // "*", "1-0", "0-1", "1/2-1/2" or ResultBye
	Ply    int    `json:"ply"`
	Live   bool   `json:"live,omitempty"`
}

// Rebase is Snapshot.Rebase for a lobby. NextRoundAt moves along.
func (l *LobbySnapshot) Rebase(now time.Time) {
	if !l.NextRoundAt.IsZero() {
		l.NextRoundAt = now.Add(l.NextRoundAt.Sub(l.ServerTime))
	}
	l.ServerTime = now
}

// Sanitize is Snapshot.Sanitize for a lobby.
func (l *LobbySnapshot) Sanitize() {
	name := func(s *string) {
		if *s != "" {
			*s = plain.Name(*s)
		}
	}
	for _, s := range []*string{&l.ID, &l.Name, &l.Format, (*string)(&l.Phase), &l.TC.Mode} {
		*s = plain.Chat(*s)
	}
	name(&l.Host)
	name(&l.Winner)
	l.Players = l.Players[:min(len(l.Players), maxLobbyPlayers)]
	for i := range l.Players {
		p := &l.Players[i]
		name(&p.Name)
		p.Login = cleanLogin(p.Login)
		p.Score2 = max(p.Score2, 0)
	}
	l.Pairings = l.Pairings[:min(len(l.Pairings), maxLobbyRounds)]
	for i, round := range l.Pairings {
		l.Pairings[i] = round[:min(len(round), maxLobbyBoards)]
		for j := range l.Pairings[i] {
			p := &l.Pairings[i][j]
			p.Room = plain.Chat(p.Room)
			name(&p.White)
			name(&p.Black)
			p.Result = plain.Chat(p.Result)
		}
	}
	l.Chat = cleanChat(l.Chat)
}

// cleanChat bounds and cleans the chat of a snapshot from the network, in place.
func cleanChat(chat []ChatLine) []ChatLine {
	chat = chat[max(len(chat)-chatShown, 0):]
	for i := range chat {
		l := &chat[i]
		l.Text = plain.Chat(l.Text)
		if l.From != "" {
			l.From = plain.Name(l.From)
		}
	}
	return chat
}
