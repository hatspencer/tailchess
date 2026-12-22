package match

import (
	"encoding/json"
	"errors"
	"slices"
)

// Op is what a participant asks the room to do.
type Op string

// The commands of a game. Only OpChat is open to spectators.
const (
	OpMove            Op = "move" // Text is the move, UCI or SAN
	OpResign          Op = "resign"
	OpOfferDraw       Op = "offer_draw" // accepts the draw that the opponent offers, if there is one
	OpAcceptDraw      Op = "accept_draw"
	OpDeclineDraw     Op = "decline_draw"
	OpClaimDraw       Op = "claim_draw" // threefold repetition or the 50-move rule
	OpRequestTakeback Op = "request_takeback"
	OpAcceptTakeback  Op = "accept_takeback"
	OpDeclineTakeback Op = "decline_takeback"
	OpOfferRematch    Op = "offer_rematch" // accepts the rematch that the opponent offers, if there is one
	OpAcceptRematch   Op = "accept_rematch"
	OpDeclineRematch  Op = "decline_rematch"
	OpAbort           Op = "abort" // before each side has moved
	OpChat            Op = "chat"  // Text is the line
)

// The commands of a tournament. Its director answers them; a Room refuses them with
// ErrNotInTournament.
const (
	OpLobbyStart    Op = "lobby_start" // the host only
	OpLobbyReady    Op = "lobby_ready" // Ready says whether
	OpLobbyWatch    Op = "lobby_watch" // Room is the game to watch
	OpLobbyBack     Op = "lobby_back"  // from a game to the lobby
	OpLobbyWithdraw Op = "lobby_withdraw"
	OpLobbyChat     Op = "lobby_chat" // Text is the line
)

var gameOps = []Op{OpMove, OpResign, OpOfferDraw, OpAcceptDraw, OpDeclineDraw, OpClaimDraw, OpRequestTakeback,
	OpAcceptTakeback, OpDeclineTakeback, OpOfferRematch, OpAcceptRematch, OpDeclineRematch, OpAbort, OpChat}

var lobbyOps = []Op{OpLobbyStart, OpLobbyReady, OpLobbyWatch, OpLobbyBack, OpLobbyWithdraw, OpLobbyChat}

// Lobby says whether op belongs to a tournament and not to a game.
func (op Op) Lobby() bool { return slices.Contains(lobbyOps, op) }

// Command is one request, and its own wire form: Op tells the kinds apart, and the fields that
// the kind does not use are left out. Decoding an unknown Op is an error.
type Command struct {
	Op    Op     `json:"op"`
	Text  string `json:"text,omitempty"`
	Room  string `json:"room,omitempty"`
	Ready bool   `json:"ready,omitempty"`
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *Command) UnmarshalJSON(b []byte) error {
	type bare Command
	var v bare
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if !slices.Contains(gameOps, v.Op) && !v.Op.Lobby() {
		return ErrBadCommand
	}
	*c = Command(v)
	return nil
}

// LobbyReady tells the lobby whether you are ready for the next round.
func LobbyReady(ready bool) Command { return Command{Op: OpLobbyReady, Ready: ready} }

// LobbyWatch goes to a running game of the tournament.
func LobbyWatch(room string) Command { return Command{Op: OpLobbyWatch, Room: room} }

// LobbySay writes a line in the chat of the lobby.
func LobbySay(text string) Command { return Command{Op: OpLobbyChat, Text: text} }

// Move is the command that plays a move, in UCI ("e7e8q") or as a person types it ("Nf3").
func Move(move string) Command { return Command{Op: OpMove, Text: move} }

// Say is the command that writes a chat line.
func Say(text string) Command { return Command{Op: OpChat, Text: text} }

// Do is a command that has no text, such as Do(OpResign).
func Do(op Op) Command { return Command{Op: op} }

// Error is a refusal of the room. Code is stable and Msg is for a person. It has a JSON form,
// and errors.Is compares the codes, so an error that crossed the network still matches.
type Error struct {
	Code string `json:"code"`
	Msg  string `json:"msg"`
}

func (e *Error) Error() string { return e.Msg }

// Is reports whether target is the same kind of refusal.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// AsError is err as an *Error, for the wire. An error of another type gets the code "error".
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{"error", err.Error()}
}

// The refusals. Compare with errors.Is: some carry a message of their own.
var (
	ErrFull            = &Error{"full", "the room has no place left for a spectator"}
	ErrUnknown         = &Error{"unknown_participant", "you are not in this room"}
	ErrNotPlayer       = &Error{"not_a_player", "spectators only watch and chat"}
	ErrBadCommand      = &Error{"bad_command", "unknown command"}
	ErrNotInTournament = &Error{"not_in_tournament", "that is for a tournament, and this is a single game"}
	ErrTournament      = &Error{"tournament", "a tournament game has no rematch, takeback or abort"}
	ErrNotHost         = &Error{"not_host", "only the host can do that"}
	ErrNotStarted      = &Error{"not_started", "the game waits for both players"}
	ErrGameOver        = &Error{"game_over", "the game is over"}
	ErrNotOver         = &Error{"not_over", "the game is not over yet"}
	ErrNotYourTurn     = &Error{"not_your_turn", "it is not your turn"}
	ErrIllegalMove     = &Error{"illegal_move", "illegal move"}
	ErrAmbiguousMove   = &Error{"ambiguous_move", "more than one piece can make that move"}
	ErrNeedsPromotion  = &Error{"needs_promotion", "the pawn needs a promotion piece"}
	ErrNoOffer         = &Error{"no_offer", "there is no offer to answer"}
	ErrOfferPending    = &Error{"offer_pending", "your offer is still open"}
	ErrTooSoon         = &Error{"too_soon", "you asked for that a moment ago, wait a little"}
	ErrCannotClaim     = &Error{"cannot_claim", "a draw needs a threefold repetition or 50 moves without progress"}
	ErrNoTakeback      = &Error{"no_takeback", "you have no move to take back"}
	ErrTooLate         = &Error{"too_late", "both sides have moved, resign instead"}
	ErrOpponentAway    = &Error{"opponent_away", "your opponent is not here"}
	ErrChatEmpty       = &Error{"chat_empty", "there is nothing to say in that"}
	ErrChatFast        = &Error{"chat_fast", "too many messages, wait a little"}
	ErrClosed          = &Error{"closed", "the connection to the game is closed"}
	ErrRoomClosed      = &Error{"room_closed", "the host closed the game"}
	ErrReplaced        = &Error{"replaced", "you joined this game from somewhere else"}
)
