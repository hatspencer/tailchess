package match

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tailchess/internal/chess"
)

// The short games that end on the board. White has the first move in each one.
const (
	blackMates = "f3 e5 g4 Qh4"
	whiteMates = "e4 f6 d4 g5 Qh5"
	scholars   = "e4 e5 Bc4 Nc6 Qh5 Nf6 Qxf7"
	// loyd is the shortest known stalemate, by Sam Loyd: Black cannot move after ten moves.
	loyd = "e3 a5 Qh5 Ra6 Qxa5 h5 h4 Rah6 Qxc7 f6 Qxd7+ Kf7 Qxb7 Qd3 Qxb8 Qh7 Qxc8 Kg6 Qe6"
	// gundersen is Gundersen - Faul, 1928. The last move is a mate by an en passant capture.
	gundersen = "e4 e6 d4 d5 e5 c5 c3 cxd4 cxd4 Bb4+ Nc3 Nc6 Nf3 Nge7 Bd3 O-O Bxh7+ Kxh7 Ng5+ Kg6 h4 Nxd4 Qg4 f5 h5+ Kh6 Nxe6+ g5 hxg6"
)

var boardEndings = []struct {
	name, moves string
	result      chess.Result
	reason      chess.Reason
	outcome     string
	lastSAN     string
}{
	{"fool's mate", blackMates, chess.BlackWins, chess.Checkmate, "eva wins by checkmate", "Qh4#"},
	{"reversed fool's mate", whiteMates, chess.WhiteWins, chess.Checkmate, "dan wins by checkmate", "Qh5#"},
	{"scholar's mate", scholars, chess.WhiteWins, chess.Checkmate, "dan wins by checkmate", "Qxf7#"},
	{"stalemate", loyd, chess.Draw, chess.Stalemate, "draw by stalemate", "Qe6"},
	{"mate by en passant", gundersen, chess.WhiteWins, chess.Checkmate, "dan wins by checkmate", "hxg6#"},
}

// ends plays the moves, and checks that the game runs up to the last one and ends with it.
func (t *table) ends(moves string, result chess.Result, reason chess.Reason, outcome string) Snapshot {
	t.Helper()
	all := strings.Fields(moves)
	for i, m := range all {
		if s := t.r.Snapshot(t.now); s.Phase != PhasePlaying || s.Outcome != "" {
			t.Fatalf("before ply %d the game is %s, %q", i+1, s.Phase, s.Outcome)
		}
		t.play(m)
	}
	s := t.ended(result, reason)
	if s.Outcome != outcome || s.ClockRunning || s.Chat[len(s.Chat)-1].Text != outcome {
		t.Errorf("outcome %q, clock running: %v, chat %q, want %q", s.Outcome, s.ClockRunning, s.Chat[len(s.Chat)-1].Text, outcome)
	}
	return s
}

func TestTheBoardEndsTheGame(t *testing.T) {
	for _, c := range boardEndings {
		t.Run(c.name, func(t *testing.T) {
			tb := newTable(t, Config{TC: fast})
			s := tb.ends(c.moves, c.result, c.reason, c.outcome)
			if got := s.SANs[len(s.SANs)-1]; got != c.lastSAN {
				t.Errorf("the last move is %q, want %q", got, c.lastSAN)
			}
			want := map[chess.Result]string{chess.WhiteWins: "dan 1 – 0 eva", chess.BlackWins: "dan 0 – 1 eva", chess.Draw: "dan ½ – ½ eva"}[c.result]
			if s.ScoreLine() != want {
				t.Errorf("score %q, want %q", s.ScoreLine(), want)
			}
			// The loser's clock stands still: later time changes nothing.
			tb.wait(time.Hour)
			if tb.r.Tick(tb.now) {
				t.Error("the clock ended a game that was over")
			}
			tb.ended(c.result, c.reason)
			tb.refused(tb.eva, Move("a6"), ErrGameOver)
		})
	}
}

// The en passant capture takes the pawn off the board of the snapshot too.
func TestEnPassantInAGame(t *testing.T) {
	tb := newTable(t, Config{})
	tb.play("e4 a6 e5 d5 e5d6")
	s := tb.r.Snapshot(tb.now)
	if want := "rnbqkbnr/1pp1pppp/p2P4/8/8/8/PPPP1PPP/RNBQKBNR b KQkq - 0 3"; s.FEN != want || s.SANs[4] != "exd6" {
		t.Errorf("%s after %v, want %s", s.FEN, s.SANs, want)
	}
	if s.Phase != PhasePlaying {
		t.Errorf("phase %s", s.Phase)
	}
	tb.roundTrip()

	// The right to capture lasts for one move.
	tb = newTable(t, Config{})
	tb.play("e4 a6 e5 d5 h3 h6")
	tb.refused(tb.dan, Move("e5d6"), ErrIllegalMove)

	// It is a way out of a check that looks like mate: here it is the only legal move.
	tb = newTable(t, Config{StartFEN: "1r1r3k/3p4/8/4P3/2K5/8/5b2/1n2n3 b - - 0 1"})
	tb.play("d5")
	pos := tb.r.game.Position()
	if s := tb.r.Snapshot(tb.now); !pos.InCheck() || len(pos.LegalMoves()) != 1 || s.Phase != PhasePlaying {
		t.Errorf("in check: %v, %d legal moves, the game is %s, %q", pos.InCheck(), len(pos.LegalMoves()), s.Phase, s.Outcome)
	}
	tb.play("exd6")
	if s := tb.r.Snapshot(tb.now); s.Phase != PhasePlaying {
		t.Errorf("after the capture the game is %s, %q", s.Phase, s.Outcome)
	}
}

func TestAutomaticDraws(t *testing.T) {
	shuffle := strings.TrimSpace(strings.Repeat("Nf3 Nf6 Ng1 Ng8 ", 4))
	for _, c := range []struct {
		fen, moves string
		reason     chess.Reason
		outcome    string
	}{
		{"", shuffle, chess.FivefoldRepetition, "draw by fivefold repetition"},
		{"7k/8/8/8/8/8/8/KR6 w - - 149 100", "Rb2", chess.SeventyFiveMoves, "draw by 75-move rule"},
		{"7k/8/8/8/8/8/1r6/K7 w - - 0 1", "Kxb2", chess.InsufficientMaterial, "draw by insufficient material"},
	} {
		newTable(t, Config{StartFEN: c.fen}).ends(c.moves, chess.Draw, c.reason, c.outcome)
	}
	// A mate goes before the 75-move rule.
	newTable(t, Config{StartFEN: "7k/8/6K1/8/8/8/8/R7 w - - 149 100"}).ends("Ra8", chess.WhiteWins, chess.Checkmate, "dan wins by checkmate")
}

// A game ends on the board as well after a takeback, a rematch and a restore.
func TestTheBoardEndsTheGameAfterADetour(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	tb.play("f3 e5 g4 d6")
	tb.do(tb.eva, Do(OpRequestTakeback))
	tb.do(tb.dan, Do(OpAcceptTakeback))
	tb.ends("Qh4", chess.BlackWins, chess.Checkmate, "eva wins by checkmate")

	tb.do(tb.dan, Do(OpOfferRematch))
	tb.do(tb.eva, Do(OpAcceptRematch))
	s := tb.ends(blackMates, chess.BlackWins, chess.Checkmate, "dan wins by checkmate") // dan has Black now
	if s.GameNo != 2 || s.ScoreLine() != "dan 1 – 1 eva" {
		t.Errorf("game %d, %q", s.GameNo, s.ScoreLine())
	}

	tb = newTable(t, Config{TC: fast})
	tb.play("f3 e5 g4")
	tb.r = tb.roundTrip()
	tb.dan, tb.eva = tb.join("dan", RolePlayer), tb.join("eva", RolePlayer)
	tb.ends("Qh4", chess.BlackWins, chess.Checkmate, "eva wins by checkmate")

	// A file cannot say that a mated player still has the move.
	saved := tb.r.State(tb.now)
	saved.Result, saved.Reason = chess.InProgress, chess.NoReason
	if _, err := Restore(saved); err == nil {
		t.Error("a checkmate was restored as a game in progress")
	}
}

// A mate in the last moment of the clock is a mate. Without that moment it is a loss on time.
func TestMateAndTheFlag(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	tb.play("f3 e5 g4")
	tb.wait(62*time.Second - time.Nanosecond) // eva has a minute and one increment
	tb.ends("Qh4", chess.BlackWins, chess.Checkmate, "eva wins by checkmate")

	tb = newTable(t, Config{TC: fast})
	tb.play("f3 e5 g4")
	tb.wait(62 * time.Second)
	tb.refused(tb.eva, Move("Qh4"), ErrGameOver)
	if s := tb.ended(chess.WhiteWins, chess.Timeout); s.Outcome != "eva ran out of time, dan wins" {
		t.Errorf("%q", s.Outcome)
	}
}

// Everybody at a hub gets the end with the last move in one update, whether a player or the
// computer makes that move. No update has the last move without the end.
func TestHubEndsWithTheLastMove(t *testing.T) {
	for _, c := range boardEndings {
		moves := strings.Fields(c.moves)
		for _, side := range []string{"white", "black"} { // of dan; the computer has the other one
			t.Run(fmt.Sprintf("%s, dan is %s", c.name, side), func(t *testing.T) {
				bot := func(_ context.Context, g *chess.Game, _ int) (chess.Move, error) {
					if g.Ply() >= len(moves) {
						return chess.Move{}, errors.New("the game is over")
					}
					return g.Position().ParseSAN(moves[g.Ply()])
				}
				room, err := NewRoom(Config{ID: "hub", HostColor: side, TC: fast, Created: t0, Bot: &BotSeat{Level: 1}})
				must(t, err)
				h := NewHub(room, HubOptions{Bot: bot, BotDelay: func(int) time.Duration { return 0 }})
				t.Cleanup(func() { _ = h.Close() })
				watch := attach(t, h, JoinRequest{Name: "sam", Role: RoleSpectator})
				dan := attach(t, h, JoinRequest{Name: "dan", Role: RolePlayer})
				over := func(u Update) bool {
					s := u.Snap
					if (len(s.Moves) == len(moves)) != (s.Phase == PhaseOver) {
						t.Fatalf("ply %d with phase %s", len(s.Moves), s.Phase)
					}
					return s.Phase == PhaseOver
				}
				last := until(t, dan, func(u Update) bool {
					if u.Snap.Phase == PhasePlaying && u.Snap.Turn == side {
						must(t, dan.Do(Move(moves[len(u.Snap.Moves)])))
					}
					return over(u)
				})
				names := map[bool]string{true: "dan", false: "computer"}
				want := "draw by stalemate"
				if w, won := c.result.Winner(); won {
					want = names[w.String() == side] + " wins by checkmate"
				}
				for _, u := range []Update{last, until(t, watch, over)} {
					if u.Snap.Result != c.result || u.Snap.Reason != c.reason || u.Snap.Outcome != want {
						t.Errorf("%s: %s (%s) %q, want %q", u.You.Name, u.Snap.Result, u.Snap.Reason, u.Snap.Outcome, want)
					}
				}
			})
		}
	}
}
