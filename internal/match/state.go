package match

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/plain"
)

const (
	stateVersion = 1
	// The 75-move rule ends any game before this.
	maxPlies = 12000
)

// SeatState is a saved seat. Name is "" for a seat that nobody has claimed.
type SeatState struct {
	Name  string `json:"name,omitempty"`
	Asked string `json:"asked,omitempty"` // the name before it was made unique, when that differs
	Login string `json:"login,omitempty"`
	Token string `json:"token,omitempty"`
	Bot   int    `json:"bot,omitempty"` // the level of the computer, 0 for a human
	Half  int    `json:"half_points,omitempty"`
}

// State is all of a room that outlives the process. It holds the players' tokens: keep the
// file private. Times on the clock are in milliseconds.
type State struct {
	Version    int          `json:"version"`
	ID         string       `json:"id"`
	Site       string       `json:"site,omitempty"`
	TC         TimeControl  `json:"time_control"`
	Host       string       `json:"host"` // the host's colour in this game
	Seats      [2]SeatState `json:"seats"`
	GameNo     int          `json:"game_no"`
	Tournament bool         `json:"tournament,omitempty"`
	StartFEN   string       `json:"start_fen"`
	Moves      []string     `json:"moves"`            // UCI
	Clocks     [][2]int64   `json:"clocks,omitempty"` // white's and black's time before each ply, and after the last
	Remaining  [2]int64     `json:"remaining_ms"`
	Result     chess.Result `json:"result"`
	Reason     chess.Reason `json:"reason"` // "" while the game is not over
	Chat       []ChatLine   `json:"chat,omitempty"`
	Seq        uint64       `json:"seq"`
	Created    time.Time    `json:"created"`
	Started    time.Time    `json:"started,omitzero"`
	LastMove   time.Time    `json:"last_move,omitzero"`
	Updated    time.Time    `json:"updated"`
}

// Over says whether the game has ended.
func (s State) Over() bool { return s.Reason != chess.NoReason }

// Begun says whether there is anything to come back to: a move, or an earlier game.
func (s State) Begun() bool { return len(s.Moves) > 0 || s.GameNo > 1 }

// GameID names the current game among the games of the room: "<room>-<number>".
func (s State) GameID() string { return fmt.Sprintf("%s-%d", s.ID, s.GameNo) }

// Game rebuilds the chess game.
func (s State) Game() (*chess.Game, error) { return replay(s.StartFEN, s.Moves) }

// HostToken reclaims the host's seat after Restore, "" when there was no host yet.
func (s State) HostToken() string {
	c, _ := ParseColor(s.Host)
	return s.Seats[c].Token
}

func millis(c [2]time.Duration) [2]int64 {
	return [2]int64{c[0].Milliseconds(), c[1].Milliseconds()}
}

func fromMillis(c [2]int64) [2]time.Duration {
	return [2]time.Duration{time.Duration(c[0]) * time.Millisecond, time.Duration(c[1]) * time.Millisecond}
}

// State is the room as it has to be saved at now: the time that the side to move has used so
// far counts.
func (r *Room) State(now time.Time) State {
	r.Tick(now)
	s := State{
		Version: stateVersion, ID: r.id, Site: r.site, TC: r.tc, Host: r.host.String(), GameNo: r.gameNo, Tournament: r.tourney,
		StartFEN: r.game.PositionAt(0).FEN(), Moves: r.uciMoves(), Remaining: millis(r.clock(now)),
		Result: r.result, Reason: r.reason, Chat: slices.Clone(r.chat), Seq: r.seq,
		Created: r.created, Started: r.started, LastMove: r.lastMove, Updated: r.updated,
	}
	for _, c := range r.clocks {
		s.Clocks = append(s.Clocks, millis(c))
	}
	for c, p := range r.seats {
		if p == nil {
			continue
		}
		s.Seats[c] = SeatState{Name: p.name, Login: p.login, Token: p.token, Bot: p.bot, Half: p.half}
		if p.asked != p.name {
			s.Seats[c].Asked = p.asked
		}
	}
	return s
}

// Restore is the room of a saved state. Its seats are reserved for their players and the clocks
// stand still until both are back. The state can come from a damaged or hostile file: Restore
// replays and checks all of it, and cleans the texts.
func Restore(s State) (*Room, error) {
	r, err := restore(s)
	if err != nil {
		return nil, fmt.Errorf("saved game: %w", err)
	}
	return r, nil
}

func restore(s State) (*Room, error) {
	if s.Version != stateVersion {
		return nil, fmt.Errorf("version %d is not %d", s.Version, stateVersion)
	}
	if !ValidID(s.ID) {
		return nil, errors.New("the id is not valid")
	}
	tc, err := checkTC(s.TC)
	if err != nil {
		return nil, err
	}
	host, ok := ParseColor(s.Host)
	if !ok {
		return nil, errors.New("the host has no colour")
	}
	if s.GameNo < 1 || s.GameNo > maxGames {
		return nil, errors.New("the game number is out of range")
	}
	if len(s.Moves) > maxPlies {
		return nil, errors.New("too many moves")
	}
	r := &Room{id: s.ID, site: plain.Chat(s.Site), tc: tc, tourney: s.Tournament, created: stamp(s.Created), random: rand.Reader,
		host: host, nextID: 1, phase: PhaseWaiting, gameNo: s.GameNo, started: stamp(s.Started),
		result: s.Result, reason: s.Reason, lastMove: stamp(s.LastMove), seq: s.Seq, updated: stamp(s.Updated)}
	if r.game, err = s.Game(); err != nil {
		return nil, err
	}
	for _, t := range []time.Time{r.created, r.started, r.lastMove, r.updated} {
		if y := t.Year(); y < 0 || y > 9999 { // JSON has no form for these
			return nil, errors.New("a date is out of range")
		}
	}
	if s.Over() {
		r.phase = PhaseOver
	}
	if err := r.restoreSeats(s); err != nil {
		return nil, err
	}
	if err := checkEnding(r.game, tc, s.Result, s.Reason); err != nil {
		return nil, err
	}
	if err := r.restoreClocks(s); err != nil {
		return nil, err
	}
	for _, l := range s.Chat[max(len(s.Chat)-chatKept, 0):] {
		if y := l.At.UTC().Year(); y < 0 || y > 9999 {
			return nil, errors.New("a date is out of range")
		}
		l = ChatLine{From: l.From, Text: plain.Chat(l.Text), At: stamp(l.At), System: l.System}
		if l.From != "" {
			l.From = plain.Name(l.From)
		}
		if l.Text != "" {
			r.chat = append(r.chat, l)
		}
	}
	return r, nil
}

func (r *Room) restoreSeats(s State) error {
	for i, seat := range s.Seats {
		c := chess.Color(i)
		if seat.Half < 0 || seat.Half > 2*s.GameNo {
			return errors.New("the score is not possible")
		}
		switch {
		case seat.Bot != 0:
			p, err := r.botPlayer(plain.Name(seat.Name), seat.Bot)
			if err != nil {
				return err
			}
			r.seats[c] = p
		case seat.Name == "":
			if seat != (SeatState{}) {
				return errors.New("a seat has no name")
			}
			if len(s.Moves) > 0 || s.GameNo > 1 || s.Over() || s.Tournament || c == r.host && s.Seats[c.Other()].Name != "" && s.Seats[c.Other()].Bot == 0 {
				return errors.New("a player is missing")
			}
			continue
		default:
			p, err := r.reservedPlayer(seat.Name, seat.Login, seat.Token)
			if err != nil {
				return err
			}
			if seat.Asked != "" {
				p.asked = plain.Name(seat.Asked)
			}
			r.seats[c] = p
		}
		r.seats[c].half = seat.Half
	}
	return r.checkSeats()
}

// checkEnding refuses a result that the moves contradict.
func checkEnding(g *chess.Game, tc TimeControl, result chess.Result, reason chess.Reason) error {
	turn := g.Position().Turn
	winner, won := result.Winner()
	ok := false
	if boardResult, boardReason := g.Outcome(); boardResult != chess.InProgress {
		ok = result == boardResult && reason == boardReason
	} else {
		switch reason {
		case chess.NoReason:
			ok = result == chess.InProgress
		case chess.Abandoned:
			ok = result == chess.InProgress && g.Ply() < 2
		case chess.Resignation:
			ok = won
		case chess.Agreement:
			ok = result == chess.Draw
		case chess.ThreefoldRepetition, chess.FiftyMoves:
			_, claim := g.CanClaimDraw()
			ok = result == chess.Draw && claim == reason
		case chess.Timeout:
			ok = tc.Timed() && (won && winner == turn.Other() || result == chess.Draw) &&
				won != g.InsufficientMaterial(turn.Other())
		}
	}
	if !ok {
		return fmt.Errorf("the result %s (%s) does not follow from the moves", result, reason)
	}
	return nil
}

func (r *Room) restoreClocks(s State) error {
	bad := errors.New("the clocks do not fit the game")
	if !r.tc.Timed() {
		if len(s.Clocks) > 0 || s.Remaining != [2]int64{} {
			return bad
		}
		return nil
	}
	if len(s.Clocks) != len(s.Moves)+1 {
		return bad
	}
	most := (r.tc.Initial + time.Duration(len(s.Moves))*r.tc.Increment).Milliseconds()
	for _, c := range s.Clocks {
		if min(c[0], c[1]) < 0 || max(c[0], c[1]) > most {
			return bad
		}
		r.clocks = append(r.clocks, fromMillis(c))
	}
	last := s.Clocks[len(s.Clocks)-1]
	if min(s.Remaining[0], s.Remaining[1]) < 0 || s.Remaining[0] > last[0] || s.Remaining[1] > last[1] {
		return bad
	}
	r.remaining = fromMillis(s.Remaining)
	return nil
}
