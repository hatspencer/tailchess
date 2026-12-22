package match

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"tailchess/internal/chess"
)

var t0 = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// table is a room with dan (host, white) and eva (black), and a clock that a test moves.
type table struct {
	testing.TB
	r        *Room
	now      time.Time
	dan, eva ParticipantID
}

func newTable(t testing.TB, cfg Config) *table {
	t.Helper()
	cfg.ID, cfg.Created, cfg.HostColor = "room1", t0, "white"
	r, err := NewRoom(cfg)
	if err != nil {
		t.Fatal(err)
	}
	tb := &table{TB: t, r: r, now: t0}
	tb.dan = tb.join("dan", RolePlayer)
	if cfg.Bot == nil {
		tb.eva = tb.join("eva", RolePlayer)
	}
	return tb
}

func (t *table) join(name string, role Role) ParticipantID {
	t.Helper()
	id, _, err := t.r.Join(t.now, JoinRequest{Name: name, Role: role})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (t *table) you(id ParticipantID) You {
	t.Helper()
	y, ok := t.r.You(id)
	if !ok {
		t.Fatal("nobody has this id")
	}
	return y
}

func (t *table) wait(d time.Duration) { t.now = t.now.Add(d) }

func (t *table) do(id ParticipantID, cmd Command) {
	t.Helper()
	if err := t.r.Do(t.now, id, cmd); err != nil {
		t.Fatalf("%v: %v", cmd, err)
	}
}

func (t *table) refused(id ParticipantID, cmd Command, want *Error) {
	t.Helper()
	if err := t.r.Do(t.now, id, cmd); !errors.Is(err, want) {
		t.Fatalf("%v: got %v, want %v", cmd, err, want)
	}
}

// play makes the moves, each by whoever is to move.
func (t *table) play(moves string) {
	t.Helper()
	for _, m := range strings.Fields(moves) {
		t.do(t.r.seats[t.r.turn()].id, Move(m))
	}
}

func (t *table) ended(result chess.Result, reason chess.Reason) Snapshot {
	t.Helper()
	s := t.r.Snapshot(t.now)
	if s.Phase != PhaseOver || s.Result != result || s.Reason != reason {
		t.Fatalf("phase %s, result %s (%s), want %s (%s)", s.Phase, s.Result, s.Reason, result, reason)
	}
	t.roundTrip()
	return s
}

func (t *table) clocks(white, black time.Duration) {
	t.Helper()
	s := t.r.Snapshot(t.now)
	if w, b := s.Remaining(chess.White, t.now), s.Remaining(chess.Black, t.now); w != white || b != black {
		t.Fatalf("clocks %v %v, want %v %v", w, b, white, black)
	}
}

func (t *table) roundTrip() *Room {
	t.Helper()
	want := t.r.State(t.now)
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	r, err := Restore(s)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.State(t.now.Add(time.Hour)); !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, want)
	}
	return r
}

var fast = TimeControl{Mode: ModeCustom, Initial: time.Minute, Increment: 2 * time.Second}

func TestFoolsMate(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	tb.refused(tb.eva, Move("e5"), ErrNotYourTurn)
	tb.refused(tb.dan, Move("e5"), ErrIllegalMove)
	tb.play("f3 e7e5 g4 Qh4#")
	s := tb.ended(chess.BlackWins, chess.Checkmate)
	if s.Outcome != "eva wins by checkmate" || s.ScoreLine() != "dan 0 – 1 eva" {
		t.Errorf("%q, %q", s.Outcome, s.ScoreLine())
	}
	for _, c := range []Command{Move("e4"), Do(OpResign), Do(OpAbort), Do(OpOfferDraw), Do(OpClaimDraw), Do(OpRequestTakeback)} {
		tb.refused(tb.dan, c, ErrGameOver)
	}
	g, err := s.Game()
	if err != nil || g.Position().FEN() != s.FEN || !reflect.DeepEqual(g.SANs(), s.SANs) {
		t.Errorf("the snapshot does not rebuild the game: %v", err)
	}
}

func TestStalemateAndPromotion(t *testing.T) {
	tb := newTable(t, Config{StartFEN: "7k/5K2/8/6Q1/8/8/8/8 w - - 0 1"})
	tb.play("Qg6")
	tb.ended(chess.Draw, chess.Stalemate)
	tb = newTable(t, Config{StartFEN: "8/P6k/8/8/8/8/8/K7 w - - 0 1"})
	tb.refused(tb.dan, Move("a7a8"), ErrNeedsPromotion)
	tb.play("a8=N")
	tb.ended(chess.Draw, chess.InsufficientMaterial)
}

func TestResignAndAbort(t *testing.T) {
	tb := newTable(t, Config{})
	tb.do(tb.eva, Do(OpResign))
	tb.ended(chess.WhiteWins, chess.Resignation)

	tb = newTable(t, Config{})
	tb.play("e4")
	tb.do(tb.dan, Do(OpAbort))
	if s := tb.ended(chess.InProgress, chess.Abandoned); s.ScoreLine() != "dan 0 – 0 eva" {
		t.Error(s.ScoreLine())
	}
	tb = newTable(t, Config{})
	tb.play("e4 e5")
	tb.refused(tb.dan, Do(OpAbort), ErrTooLate)
}

func TestDrawOffer(t *testing.T) {
	tb := newTable(t, Config{})
	tb.refused(tb.dan, Do(OpAcceptDraw), ErrNoOffer)
	tb.do(tb.dan, Do(OpOfferDraw))
	tb.refused(tb.dan, Do(OpOfferDraw), ErrOfferPending)
	tb.refused(tb.dan, Do(OpAcceptDraw), ErrNoOffer)
	tb.do(tb.eva, Do(OpDeclineDraw))
	tb.refused(tb.dan, Do(OpOfferDraw), ErrTooSoon)
	tb.wait(offerWait)
	tb.do(tb.dan, Do(OpOfferDraw))
	tb.play("e4")
	if o := tb.r.Snapshot(tb.now).Offers; o != (Offers{}) {
		t.Errorf("a move left the offer open: %+v", o)
	}
	tb.play("e5 Nf3 Nf6 Ng1 Ng8 Nf3 Nf6 Ng1 Ng8")
	tb.do(tb.dan, Do(OpOfferDraw)) // ten plies later
	if o := tb.r.Snapshot(tb.now).Offers; o.Draw != "white" {
		t.Errorf("offers %+v", o)
	}
	tb.do(tb.eva, Do(OpAcceptDraw))
	if s := tb.ended(chess.Draw, chess.Agreement); s.ScoreLine() != "dan ½ – ½ eva" {
		t.Error(s.ScoreLine())
	}
}

func TestClaimDraw(t *testing.T) {
	tb := newTable(t, Config{})
	tb.play("Nf3 Nf6 Ng1 Ng8 Nf3 Nf6 Ng1")
	tb.refused(tb.dan, Do(OpClaimDraw), ErrCannotClaim)
	tb.play("Ng8")
	tb.do(tb.dan, Do(OpClaimDraw))
	tb.ended(chess.Draw, chess.ThreefoldRepetition)
}

func TestClock(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	tb.wait(10 * time.Second)
	tb.clocks(50*time.Second, time.Minute)
	tb.play("e4")
	tb.clocks(52*time.Second, time.Minute)
	tb.wait(5 * time.Second)
	tb.play("e5")
	tb.clocks(52*time.Second, 57*time.Second)
	tb.r.Disconnect(tb.now, tb.dan) // the clock runs on
	tb.wait(51 * time.Second)
	if at, ok := tb.r.NextDeadline(tb.now); !ok || !at.Equal(tb.now.Add(time.Second)) {
		t.Errorf("deadline %v %v", at, ok)
	}
	if tb.r.Tick(tb.now) {
		t.Error("the flag fell early")
	}
	tb.wait(time.Second)
	tb.refused(tb.dan, Move("d4"), ErrGameOver)
	if s := tb.ended(chess.BlackWins, chess.Timeout); s.Outcome != "dan ran out of time, eva wins" {
		t.Error(s.Outcome)
	}
	if _, ok := tb.r.NextDeadline(tb.now); ok {
		t.Error("a deadline after the end")
	}
}

func TestFlagAgainstBareKing(t *testing.T) {
	tb := newTable(t, Config{TC: fast, StartFEN: "7k/8/8/8/8/8/Q7/K7 w - - 0 1"})
	tb.wait(time.Hour)
	tb.r.Tick(tb.now)
	tb.ended(chess.Draw, chess.Timeout)
}

func TestTakeback(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	tb.refused(tb.dan, Do(OpRequestTakeback), ErrNoTakeback)
	tb.wait(10 * time.Second)
	tb.play("e4")
	tb.refused(tb.eva, Do(OpRequestTakeback), ErrNoTakeback)
	tb.wait(10 * time.Second)
	tb.play("e5")
	tb.wait(time.Second)
	tb.do(tb.dan, Do(OpRequestTakeback))
	tb.refused(tb.eva, Do(OpRequestTakeback), ErrOfferPending)
	tb.do(tb.eva, Do(OpDeclineTakeback))
	tb.refused(tb.dan, Do(OpRequestTakeback), ErrTooSoon)
	tb.play("d4")
	tb.do(tb.eva, Do(OpRequestTakeback)) // it is eva's turn: her move and dan's reply go
	tb.do(tb.dan, Do(OpAcceptTakeback))
	if s := tb.r.Snapshot(tb.now); len(s.Moves) != 1 || s.Turn != "black" {
		t.Fatalf("%v, %s to move", s.Moves, s.Turn)
	}
	tb.clocks(52*time.Second, time.Minute)
	tb.roundTrip()
}

func TestRematch(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	tb.refused(tb.dan, Do(OpOfferRematch), ErrNotOver)
	tb.wait(5 * time.Second)
	tb.do(tb.dan, Do(OpResign))
	tb.do(tb.dan, Do(OpOfferRematch))
	tb.do(tb.eva, Do(OpDeclineRematch))
	tb.do(tb.eva, Do(OpOfferRematch))
	tb.wait(time.Hour)
	tb.do(tb.dan, Do(OpAcceptRematch))
	tb.clocks(time.Minute, time.Minute)
	s := tb.r.Snapshot(tb.now)
	if s.Phase != PhasePlaying || s.GameNo != 2 || s.Seats[chess.White].Name != "eva" || s.Host != "black" || s.Result != chess.InProgress {
		t.Fatalf("%+v", s)
	}
	if c, ok := s.SeatOf(tb.dan); !ok || c != chess.Black {
		t.Error("dan did not change colour")
	}
	tb.play("e4 e5")
	tb.do(tb.eva, Do(OpOfferDraw))
	tb.do(tb.dan, Do(OpOfferDraw)) // the same as accepting
	if s := tb.ended(chess.Draw, chess.Agreement); s.ScoreLine() != "dan ½ – 1½ eva" {
		t.Error(s.ScoreLine())
	}
	tb.do(tb.dan, Do(OpOfferRematch))
	tb.r.Disconnect(tb.now, tb.dan)
	tb.refused(tb.eva, Do(OpAcceptRematch), ErrNoOffer)
	tb.refused(tb.eva, Do(OpOfferRematch), ErrOpponentAway)
}

func TestSeatsAndReconnect(t *testing.T) {
	r, err := NewRoom(Config{ID: "x", HostColor: "black", TC: fast})
	if err != nil {
		t.Fatal(err)
	}
	tb := &table{TB: t, r: r, now: t0}
	zoe := tb.join("zoe", RoleSpectator)
	if i := r.Info(); !i.SeatFree || i.Host != "" || i.Spectators != 1 || i.Players != 0 || i.Format != FormatSingle {
		t.Errorf("%+v", i)
	}
	dan, token, err := r.Join(t0, JoinRequest{Name: "dan\x1b[2J", Role: RolePlayer})
	if err != nil {
		t.Fatal(err)
	}
	tb.refused(dan, Move("e4"), ErrNotStarted)
	tb.wait(time.Hour)
	dan2 := tb.join("dan", RolePlayer)
	tb.clocks(time.Minute, time.Minute)
	if y := tb.you(dan); y.Color != "black" || y.Role != RolePlayer || y.Name != "dan" || !y.IsHost {
		t.Errorf("%+v", y)
	}
	if y := tb.you(dan2); y.Color != "white" || y.Name != "dan (2)" || y.IsHost {
		t.Errorf("%+v", y)
	}
	if y := tb.you(tb.join("mia", RolePlayer)); y.Role != RoleSpectator {
		t.Errorf("%+v", y)
	}
	tb.refused(zoe, Do(OpResign), ErrNotPlayer)
	tb.refused(99, Do(OpResign), ErrUnknown)
	tb.refused(dan, Command{Op: "junk"}, ErrBadCommand)
	tb.refused(dan, LobbyReady(true), ErrNotInTournament)

	r.Disconnect(tb.now, dan)
	if id := tb.join("dan", RolePlayer); id == dan {
		t.Error("a name took a seat in a live game")
	}
	id, again, err := r.Join(tb.now, JoinRequest{Name: "other", Role: RolePlayer, Token: token})
	if err != nil || id != dan || again != token {
		t.Errorf("reconnect: %v %v", id, err)
	}
	r.Leave(tb.now, zoe)
	tb.refused(zoe, Say("hi"), ErrUnknown)
}

func TestSpectatorCap(t *testing.T) {
	tb := newTable(t, Config{})
	var last ParticipantID
	for range MaxSpectators {
		last = tb.join(strings.Repeat("s", 24), RoleSpectator)
		if n := len(tb.you(last).Name); n > 24 {
			t.Errorf("a name of %d runes", n)
		}
	}
	if _, _, err := tb.r.Join(tb.now, JoinRequest{Name: "z", Role: RolePlayer}); !errors.Is(err, ErrFull) {
		t.Errorf("got %v", err)
	}
	for range 100 { // those who left do not pile up
		tb.r.Disconnect(tb.now, last)
		last = tb.join("z", RoleSpectator)
	}
	if n := len(tb.r.spectators); n > 2*MaxSpectators {
		t.Errorf("%d spectators kept", n)
	}
}

func TestChat(t *testing.T) {
	tb := newTable(t, Config{})
	zoe := tb.join("zoe", RoleSpectator)
	tb.do(zoe, Say("hello\x1b[2J\nthere"))
	tb.refused(zoe, Say(" \x07"), ErrChatEmpty)
	s := tb.r.Snapshot(tb.now)
	if l := s.Chat[len(s.Chat)-1]; l.From != "zoe" || l.Text != "hello there" || l.System {
		t.Errorf("%+v", l)
	}
	for range chatBurst - 1 {
		tb.do(zoe, Say("x"))
	}
	tb.refused(zoe, Say("x"), ErrChatFast)
	tb.do(tb.dan, Say("x"))
	for range 300 {
		tb.wait(chatWindow)
		tb.do(zoe, Say(strings.Repeat("<", 200)))
	}
	if len(tb.r.chat) != chatKept {
		t.Errorf("%d lines kept", len(tb.r.chat))
	}
	s = tb.r.Snapshot(tb.now)
	if b, _ := json.Marshal(s); len(b) > 32<<10 || len(s.Chat) == 0 {
		t.Errorf("%d bytes with %d lines", len(b), len(s.Chat))
	}
}

func TestRestoredRoom(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	tb.play("e4 e5")
	tb.wait(20 * time.Second)
	saved := tb.r.State(tb.now)
	tb.wait(24 * time.Hour)
	restored := func() {
		t.Helper()
		r, err := Restore(saved)
		if err != nil {
			t.Fatal(err)
		}
		tb.r = r
	}

	restored()
	id, _, err := tb.r.Join(tb.now, JoinRequest{Name: "dora", Role: RolePlayer, Token: saved.HostToken()})
	if err != nil {
		t.Fatal(err)
	}
	tb.refused(id, Move("d4"), ErrNotStarted)
	tb.wait(time.Hour)
	tb.clocks(42*time.Second, 62*time.Second)
	if y := tb.you(tb.join("stranger", RolePlayer)); y.Role != RoleSpectator {
		t.Errorf("a stranger got the seat: %+v", y)
	}
	if y := tb.you(tb.join("eva", RolePlayer)); y.Color != "black" {
		t.Errorf("eva did not get her seat: %+v", y)
	}
	tb.wait(2 * time.Second)
	tb.clocks(40*time.Second, 62*time.Second)

	// A login that differs from the saved one is someone else with the same name.
	saved.Seats[1].Login = "eva@example.com"
	restored()
	mallory, _, _ := tb.r.Join(tb.now, JoinRequest{Name: "eva", Role: RolePlayer, Login: "mallory@example.com"})
	if y := tb.you(mallory); y.Role != RoleSpectator {
		t.Errorf("%+v", y)
	}
	eva, _, _ := tb.r.Join(tb.now, JoinRequest{Name: "eva", Role: RolePlayer, Login: "eva@example.com"})
	if y := tb.you(eva); y.Color != "black" {
		t.Errorf("%+v", y)
	}
	// A player can give up a game that waits.
	tb.do(eva, Do(OpResign))
	tb.ended(chess.WhiteWins, chess.Resignation)

	// Someone who was renamed gets the seat back under the name asked for.
	saved.Seats[1] = SeatState{Name: "dan (2)", Asked: "dan", Token: saved.Seats[1].Token}
	restored()
	tb.join("dan", RolePlayer)
	if y := tb.you(tb.join("dan", RolePlayer)); y.Name != "dan (2)" || y.Color != "black" {
		t.Errorf("%+v", y)
	}
	if tb.r.Phase() != PhasePlaying {
		t.Error("the game did not go on")
	}
}

func TestStateRoundTrip(t *testing.T) {
	tb := newTable(t, Config{TC: fast, Site: "box"})
	tb.roundTrip()
	tb.wait(1234567 * time.Microsecond)
	tb.play("e4 c5 Nf3")
	tb.do(tb.dan, Say("hi"))
	tb.wait(1234567 * time.Microsecond)
	tb.roundTrip()
	tb.do(tb.eva, Do(OpResign))
	tb.roundTrip()
	tb.do(tb.eva, Do(OpOfferRematch))
	tb.do(tb.dan, Do(OpAcceptRematch))
	tb.play("d4")
	tb.roundTrip()

	alone, err := NewRoom(Config{ID: "a", Created: t0, HostColor: "white"})
	if err != nil {
		t.Fatal(err)
	}
	lone := &table{TB: t, r: alone, now: t0}
	lone.roundTrip()
	lone.join("dan", RolePlayer)
	lone.r = lone.roundTrip()
	if y := lone.you(lone.join("eva", RolePlayer)); y.Color != "black" {
		t.Errorf("the seat nobody claimed was not free: %+v", y)
	}
}

func TestRestoreRefuses(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	tb.play("e4 e5")
	for name, spoil := range map[string]func(*State){
		"version":       func(s *State) { s.Version = 2 },
		"id":            func(s *State) { s.ID = "../x" },
		"illegal move":  func(s *State) { s.Moves[1] = "e7e4" },
		"junk move":     func(s *State) { s.Moves[1] = "\x1b" },
		"fen":           func(s *State) { s.StartFEN = "8/8 w" },
		"clocks":        func(s *State) { s.Clocks = s.Clocks[1:] },
		"clock size":    func(s *State) { s.Clocks[1][0] = 1 << 40 },
		"negative":      func(s *State) { s.Remaining[0] = -1 },
		"more time":     func(s *State) { s.Remaining[0]++ },
		"host":          func(s *State) { s.Host = "green" },
		"no player":     func(s *State) { s.Seats[1] = SeatState{} },
		"same player":   func(s *State) { s.Seats[1] = s.Seats[0] },
		"token":         func(s *State) { s.Seats[1].Token = "" },
		"bot level":     func(s *State) { s.Seats[1].Bot = 9 },
		"score":         func(s *State) { s.Seats[1].Half = 3 },
		"result":        func(s *State) { s.Result, s.Reason = chess.WhiteWins, chess.Checkmate },
		"result only":   func(s *State) { s.Result = chess.Draw },
		"late abort":    func(s *State) { s.Reason = chess.Abandoned },
		"wrong flag":    func(s *State) { s.Result, s.Reason = chess.WhiteWins, chess.Timeout },
		"mode":          func(s *State) { s.TC.Mode = "x" },
		"game number":   func(s *State) { s.GameNo = 0 },
		"far date":      func(s *State) { s.Updated = time.Date(20000, 1, 1, 0, 0, 0, 0, time.UTC) },
		"big increment": func(s *State) { s.TC.Increment = 1 << 60 },
	} {
		s := tb.r.State(tb.now)
		spoil(&s)
		if _, err := Restore(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestBotOffers(t *testing.T) {
	tb := newTable(t, Config{TC: fast, Bot: &BotSeat{Level: 3}})
	if tb.r.Phase() != PhasePlaying {
		t.Fatal("the game against the computer did not start")
	}
	tb.do(tb.dan, Do(OpOfferDraw))
	if o := tb.r.Snapshot(tb.now).Offers; o.Draw != "" || tb.r.Phase() != PhasePlaying {
		t.Error("the computer did not decline")
	}
	tb.play("e4 e5")
	tb.do(tb.dan, Do(OpRequestTakeback))
	tb.play("e4")
	tb.do(tb.dan, Do(OpRequestTakeback)) // while the computer thinks
	if tb.r.game.Ply() != 0 {
		t.Errorf("ply %d", tb.r.game.Ply())
	}
	tb.roundTrip()
	tb.do(tb.dan, Do(OpResign))
	tb.do(tb.dan, Do(OpOfferRematch))
	if _, level, ok := tb.r.botToMove(); !ok || level != 3 {
		t.Error("the computer is not to move with white")
	}
	tb = newTable(t, Config{Bot: &BotSeat{Level: 1}, StartFEN: "7k/7p/8/8/8/8/7P/7K w - - 0 41"})
	tb.do(tb.dan, Do(OpOfferDraw))
	tb.ended(chess.Draw, chess.Agreement)
}

func TestTournamentRoom(t *testing.T) {
	token := strings.Repeat("ab", 16)
	cfg := Config{ID: "r1b1", TC: fast, Created: t0, Tournament: true, HostColor: "white"}
	if _, err := NewRoom(cfg); err == nil {
		t.Error("a tournament game without seats was accepted")
	}
	cfg.Seats = &[2]SeatSpec{{Name: "dan", Token: token}, {Name: "dan"}}
	if _, err := NewRoom(cfg); err == nil {
		t.Error("the same name twice was accepted")
	}
	cfg.Seats[1].Name = "eva"
	r, err := NewRoom(cfg)
	if err != nil {
		t.Fatal(err)
	}
	tb := &table{TB: t, r: r, now: t0}
	dan, _, err := r.Join(t0, JoinRequest{Name: "whoever", Role: RolePlayer, Token: token})
	if err != nil || tb.you(dan).Color != "white" || tb.you(dan).IsHost {
		t.Fatalf("%+v, %v", tb.you(dan), err)
	}
	if y := tb.you(tb.join("mia", RolePlayer)); y.Role != RoleSpectator {
		t.Errorf("%+v", y)
	}
	tb.refused(dan, Move("e4"), ErrNotStarted)
	tb.refused(dan, Do(OpResign), ErrNotStarted)
	if err := r.Start(t0); err != nil {
		t.Fatal(err)
	}
	for _, op := range []Op{OpAbort, OpRequestTakeback, OpOfferRematch} {
		tb.refused(dan, Do(op), ErrTournament)
	}
	tb.do(dan, Move("e4"))
	tb.r = tb.roundTrip() // the host stopped and continues: only Start resumes it
	dan, eva := tb.join("dan", RolePlayer), tb.join("eva", RolePlayer)
	if tb.r.Phase() != PhaseWaiting || tb.you(eva).Color != "black" {
		t.Error("the game started by itself")
	}
	_ = tb.r.Start(tb.now)
	tb.r.Disconnect(tb.now, eva) // an absent player loses on time
	tb.wait(time.Minute)
	tb.r.Tick(tb.now)
	tb.ended(chess.WhiteWins, chess.Timeout)
	tb.refused(dan, Do(OpOfferRematch), ErrTournament)

	cfg.Seats = &[2]SeatSpec{{Name: "deep", Bot: &BotSeat{Level: 1}}, {Name: "thought", Bot: &BotSeat{Level: 8}}}
	if tb.r, err = NewRoom(cfg); err != nil {
		t.Fatal(err)
	}
	tb.roundTrip()
}

func TestCommandWire(t *testing.T) {
	cmds := []Command{Move("Nf3"), Say("hi"), LobbyReady(true), LobbyReady(false), LobbyWatch("r1b2"), LobbySay("hi")}
	for _, op := range append(append([]Op{}, gameOps...), lobbyOps...) {
		cmds = append(cmds, Do(op))
	}
	for _, c := range cmds {
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var got Command
		if err := json.Unmarshal(b, &got); err != nil || got != c {
			t.Errorf("%s: %+v, %v", b, got, err)
		}
	}
	for _, s := range []string{`{"op":"junk"}`, `{}`, `[]`, `{"op":1}`, `{"op":"move","text":{}}`} {
		var c Command
		if err := json.Unmarshal([]byte(s), &c); err == nil {
			t.Errorf("%s: accepted", s)
		}
	}
}

func TestErrorOnTheWire(t *testing.T) {
	b, _ := json.Marshal(AsError(fmt.Errorf("wrapped: %w", &Error{ErrIllegalMove.Code, "Ke9"})))
	var e *Error
	if err := json.Unmarshal(b, &e); err != nil || !errors.Is(e, ErrIllegalMove) || errors.Is(e, ErrFull) || e.Error() != "Ke9" {
		t.Errorf("%s: %v", b, e)
	}
	if AsError(nil) != nil || AsError(errors.New("x")).Code != "error" {
		t.Error("AsError is wrong")
	}
}

func TestSnapshotSanitize(t *testing.T) {
	tb := newTable(t, Config{TC: fast})
	b, _ := json.Marshal(tb.r.Snapshot(tb.now))
	var clean Snapshot
	if err := json.Unmarshal(b, &clean); err != nil {
		t.Fatal(err)
	}
	clean.Sanitize()
	if again, _ := json.Marshal(clean); string(again) != string(b) {
		t.Errorf("a good snapshot changed:\n%s\n%s", b, again)
	}
	clean.Seats[0].Name = "a\x1b[2J\nb"
	clean.Outcome = "\x1b]0;x\x07won"
	clean.Seats[1].ClockMs = -5
	clean.Moves = []string{"zz"}
	clean.Sanitize()
	if clean.Seats[0].Name != "a b" || clean.Outcome != "won" || clean.Seats[1].ClockMs != 0 {
		t.Errorf("%+v", clean)
	}
	if _, err := clean.Game(); err == nil {
		t.Error("junk moves were accepted")
	}
}

func TestLobbySnapshot(t *testing.T) {
	l := LobbySnapshot{Host: "dan", ServerTime: t0, NextRoundAt: t0.Add(20 * time.Second), Winner: "\x1b[2Jeva",
		Players: make([]LobbyPlayer, 1000), Chat: []ChatLine{{From: "a\nb", Text: "c\x07"}},
		Pairings: [][]LobbyPairing{{{White: "x\x1b[1A", Result: ResultBye}}}}
	l.Players[0] = LobbyPlayer{Name: "dan\x1b[2J", Score2: 3}
	l.Sanitize()
	l.Rebase(t0.Add(time.Hour))
	if l.Winner != "eva" || len(l.Players) != maxLobbyPlayers || l.Players[0].Name != "dan" || l.Chat[0] != (ChatLine{From: "a b", Text: "c"}) ||
		l.Pairings[0][0].White != "x" || l.Pairings[0][0].Black != "" || !l.NextRoundAt.Equal(t0.Add(time.Hour+20*time.Second)) {
		t.Errorf("%+v", l)
	}
	b, err := json.Marshal(l)
	var got LobbySnapshot
	if err != nil || json.Unmarshal(b, &got) != nil || !reflect.DeepEqual(got, l) {
		t.Errorf("round trip: %v", err)
	}
}

func FuzzRestore(f *testing.F) {
	add := func(tb *table) {
		b, _ := json.Marshal(tb.r.State(tb.now))
		f.Add(b)
	}
	tb := newTable(f, Config{TC: fast})
	tb.play("e4 e5 Nf3")
	tb.do(tb.dan, Say("hi"))
	add(tb)
	tb.do(tb.dan, Do(OpResign))
	add(tb)
	add(newTable(f, Config{Bot: &BotSeat{Level: 3}}))
	f.Fuzz(func(t *testing.T, b []byte) {
		var s State
		if json.Unmarshal(b, &s) != nil {
			return
		}
		r, err := Restore(s)
		if err != nil {
			return
		}
		// What was accepted can be saved, and plays on.
		s = r.State(t0)
		if _, err := json.Marshal(s); err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(s); err != nil {
			t.Fatalf("not accepted again: %v", err)
		}
		for _, seat := range s.Seats {
			_, _, _ = r.Join(t0, JoinRequest{Name: seat.Name, Role: RolePlayer, Token: seat.Token})
		}
		_ = r.Start(t0)
		for id := range ParticipantID(4) {
			for _, op := range []Op{OpRequestTakeback, OpAcceptTakeback, OpOfferDraw, OpResign, OpOfferRematch, OpAcceptRematch} {
				_ = r.Do(t0, id, Do(op))
			}
		}
		_ = r.Snapshot(t0.Add(time.Hour))
	})
}
