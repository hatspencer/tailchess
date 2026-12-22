package game

import (
	"slices"
	"time"

	"tailchess/internal/chess"
	"tailchess/internal/match"
)

// Views are the names that Frame knows.
var Views = []string{"game", "black", "start", "waiting", "pick", "typing", "history", "check", "blocks", "low", "offer",
	"chat", "promotion", "resign", "leave", "over", "mated", "stalemate", "resigned", "draw", "lost", "watch", "keys",
	"gathering", "lobby", "break", "winner", "lobby-keys"}

// demoNow is the time in every invented frame, so that a frame is the same at each run.
var demoNow = time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)

var (
	demoGame = []string{"e2e4", "e7e5", "g1f3", "b8c6", "f1b5", "a7a6", "b5a4", "g8f6", "e1g1", "f6e4", "d2d4", "b7b5",
		"a4b3", "d7d5", "d4e5", "c8e6", "c2c3", "f8c5", "b1d2", "e8g8", "b3c2", "e4f2", "f1f2"}
	demoMate  = []string{"e2e4", "e7e5", "d1h5", "b8c6", "f1c4", "g8f6", "h5f7"}
	demoCheck = []string{"e2e4", "e7e5", "f1c4", "d7d6", "c4f7"}
	demoFool  = []string{"f2f3", "e7e5", "g2g4", "d8h4"}
	demoPromo = []string{"e2e4", "d7d5", "e4d5", "c7c6", "d5c6", "a7a6", "c6b7", "a6a5"}
)

// demoBlock is a check that only the bishop of White can stop. The king has no
// safe square, so it looks like a mate. demoStuck is a stalemate after g5g6.
const (
	demoBlock = "2kr1b1r/p4ppp/1pn5/1bp5/4nP2/3PBN2/2P1B1PP/q2K3R w - - 0 1"
	demoStuck = "7k/5K2/8/6Q1/8/8/8/8 w - - 0 1"
)

// Frame is one still frame of the screen, from invented data. It needs no game and no
// terminal, so a command can print it and a test can measure it. With Options.Animations, it is
// the moment Options.At after the last move. An unknown view is the game.
func Frame(o Options, w, h int, view string) string {
	return demo(o, w, h, view).Frame()
}

func demo(o Options, w, h int, view string) *Model {
	now := demoNow
	o.Conn = nil
	if o.Title == "" {
		o.Title = "box:6464"
	}
	if o.Join == "" {
		o.Join = "tchess join box"
	}
	m := newModel(o, func() time.Time { return now })
	m.w, m.h = w, h

	show := func(s *match.Snapshot, you match.You) {
		if n := len(s.Moves); n > 0 {
			// The game without its last move comes first, so that the move is on its way.
			before := *s
			before.Moves, before.Phase = s.Moves[:n-1], match.PhasePlaying
			before.Result, before.Reason = chess.InProgress, chess.NoReason
			m.apply(match.Update{Snap: &before, You: you})
		}
		m.apply(match.Update{Snap: s, You: you})
	}
	s := demoSnapshot(demoGame)
	you := match.You{ID: 1, Name: "Ada", Role: match.RolePlayer, Color: "white", Room: s.ID, IsHost: true}
	switch view {
	case "black":
		you = match.You{ID: 2, Name: "Grace", Role: match.RolePlayer, Color: "black", Room: s.ID}
		show(s, you)
	case "start":
		show(demoSnapshot(nil), you)
	case "waiting":
		s = demoSnapshot(nil)
		s.Phase, s.ClockRunning, s.Seats[1] = match.PhaseWaiting, false, match.Seat{ClockMs: s.Seats[1].ClockMs}
		s.Chat, s.Spectators = s.Chat[:1], nil
		show(s, you)
	case "pick":
		show(demoSnapshot(demoGame[:12]), you)
		m.pick(chess.Sq(0, 3), false)
	case "typing":
		show(demoSnapshot(demoGame[:12]), you)
		m.typed = "Bb3"
	case "history":
		show(s, you)
		m.stepTo(10)
	case "check":
		you = match.You{ID: 2, Name: "Grace", Role: match.RolePlayer, Color: "black", Room: s.ID}
		show(demoSnapshot(demoCheck), you)
	case "blocks":
		s = demoSnapshot(nil)
		s.StartFEN = demoBlock
		show(s, you)
	case "low":
		s = demoSnapshot(demoGame[:12])
		s.Seats[0].ClockMs, s.Seats[1].ClockMs = 7300, 41000
		show(s, you)
	case "offer":
		s.Offers.Draw = "black"
		show(s, you)
	case "chat":
		show(s, you)
		m.chatting = true
		m.input.insert("nice trade")
	case "promotion":
		show(demoSnapshot(demoPromo), you)
		m.askPromotion(chess.Move{From: chess.Sq(1, 6), To: chess.Sq(0, 7)})
	case "resign":
		show(s, you)
		m.dialog = askResign
	case "leave":
		show(s, you)
		m.dialog = askLeave
	case "over":
		s = demoSnapshot(demoMate)
		s.Phase, s.ClockRunning, s.Result, s.Reason = match.PhaseOver, false, chess.WhiteWins, chess.Checkmate
		s.Outcome = "Ada wins by checkmate"
		show(s, you)
	case "mated":
		s = demoSnapshot(demoFool)
		s.Phase, s.ClockRunning, s.Result, s.Reason = match.PhaseOver, false, chess.BlackWins, chess.Checkmate
		s.Outcome = "Grace wins by checkmate"
		show(s, you)
	case "stalemate":
		s = demoSnapshot([]string{"g5g6"})
		s.StartFEN = demoStuck
		s.Phase, s.ClockRunning, s.Result, s.Reason = match.PhaseOver, false, chess.Draw, chess.Stalemate
		s.Outcome = "draw by stalemate"
		show(s, you)
	case "resigned":
		s.Phase, s.ClockRunning, s.Result, s.Reason = match.PhaseOver, false, chess.WhiteWins, chess.Resignation
		s.Outcome = "Grace resigned, Ada wins"
		show(s, you)
	case "draw":
		s.Phase, s.ClockRunning, s.Result, s.Reason = match.PhaseOver, false, chess.Draw, chess.Agreement
		s.Outcome = "draw by agreement"
		show(s, you)
	case "lost":
		show(s, you)
		m.apply(match.Update{Snap: s, You: you, Err: match.ErrRoomClosed})
	case "watch":
		s.Tournament = true
		m.apply(match.Update{Lobby: demoLobby(match.LobbyRound), You: match.You{Name: "Ken", Role: match.RolePlayer, InLobby: true}})
		show(s, match.You{ID: 9, Name: "Ken", Role: match.RoleSpectator, Room: s.ID})
	case "gathering", "lobby", "lobby-keys", "break", "winner":
		phase := map[string]match.LobbyPhase{"gathering": match.LobbyGathering, "break": match.LobbyBreak,
			"winner": match.LobbyOver}[view]
		if phase == "" {
			phase = match.LobbyRound
		}
		you = match.You{ID: 1, Name: "Ada", Role: match.RolePlayer, InLobby: true, IsHost: true}
		if phase == match.LobbyOver {
			m.apply(match.Update{Lobby: demoLobby(match.LobbyRound), You: you})
		}
		m.apply(match.Update{Lobby: demoLobby(phase), You: you})
	default:
		show(s, you)
	}
	if view == "keys" || view == "lobby-keys" {
		m.dialog = showHelp
	}
	now = now.Add(o.At)
	m.now = now
	return m
}

func demoSnapshot(moves []string) *match.Snapshot {
	turn := "white"
	if len(moves)%2 == 1 {
		turn = "black"
	}
	line := func(from, text string) match.ChatLine {
		return match.ChatLine{From: from, Text: text, At: demoNow, System: from == ""}
	}
	return &match.Snapshot{
		Seq: 9, ID: "demo", GameNo: 1, Phase: match.PhasePlaying, TC: match.Resolve("rapid", "10+5"), Host: "white",
		Seats: [2]match.Seat{
			{ID: 1, Name: "Ada", Connected: true, ClockMs: 402_000},
			{ID: 2, Name: "Grace", Connected: true, ClockMs: 371_000},
		},
		StartFEN: chess.StartFEN, Turn: turn, Moves: slices.Clone(moves), ClockRunning: true, ServerTime: demoNow,
		StartedAt: demoNow.Add(-9 * time.Minute), Spectators: []string{"Linus"},
		Chat: []match.ChatLine{line("", "Ada joined"), line("", "Grace joined"),
			line("", "the game starts: Ada plays white, Grace plays black"), line("Grace", "good luck!"),
			line("Ada", "have fun"), line("", "Linus watches"), line("Linus", "a Spanish, how nice; I have not seen the open variation for a while")},
	}
}

func demoLobby(phase match.LobbyPhase) *match.LobbySnapshot {
	l := &match.LobbySnapshot{
		Seq: 4, ID: "demo", Name: "Friday night", Format: match.FormatRoundRobin, TC: match.Resolve("blitz", "3+2"),
		Phase: phase, Round: 2, Rounds: 5, Host: "Ada", ServerTime: demoNow,
		Players: []match.LobbyPlayer{
			{Name: "Grace", Connected: true, Ready: phase == match.LobbyBreak, Score2: 3, Tiebreak: 1.75, Played: 2, Wins: 1, Draws: 1, Rank: 1},
			{Name: "Ada", Connected: true, Score2: 2, Tiebreak: 1, Played: 1, Wins: 1, Rank: 2},
			{Name: "computer", Bot: true, BotLevel: 4, Connected: true, Score2: 2, Tiebreak: 0.5, Played: 2, Wins: 1, Losses: 1, Rank: 3},
			{Name: "Linus", Connected: true, Score2: 1, Tiebreak: 0.75, Played: 1, Draws: 1, Rank: 4},
			{Name: "Ken", Score2: 0, Played: 1, Losses: 1, Rank: 5},
			{Name: "Margaret", Withdrawn: true, Score2: 0, Played: 1, Losses: 1, Rank: 6},
		},
		Pairings: [][]match.LobbyPairing{
			{{Board: 1, White: "Ada", Black: "Ken", Result: "1-0", Ply: 52}, {Board: 2, White: "Grace", Black: "Linus", Result: "1/2-1/2", Ply: 88},
				{Board: 3, White: "Margaret", Black: "computer", Result: "0-1", Ply: 61}},
			{{Board: 1, Room: "r2b1", White: "Linus", Black: "Ada", Result: "*", Ply: 24, Live: true},
				{Board: 2, White: "computer", Black: "Grace", Result: "0-1", Ply: 47},
				{Board: 3, White: "Ken", Result: match.ResultBye}},
		},
		Chat: []match.ChatLine{{Text: "Ada opened the lobby", System: true, At: demoNow}, {From: "Ken", Text: "who has white first?", At: demoNow},
			{From: "Ada", Text: "the board says so", At: demoNow}},
	}
	switch phase {
	case match.LobbyGathering:
		l.Round, l.Pairings = 0, nil
		for i := range l.Players {
			p := &l.Players[i]
			*p = match.LobbyPlayer{Name: p.Name, Bot: p.Bot, BotLevel: p.BotLevel, Connected: true}
		}
	case match.LobbyBreak, match.LobbyOver:
		l.Pairings[1][0].Live, l.Pairings[1][0].Result = false, "0-1"
		l.NextRoundAt = demoNow.Add(14 * time.Second)
		if phase == match.LobbyOver {
			l.Round, l.Rounds, l.Winner, l.NextRoundAt = 2, 2, "Grace", time.Time{}
		}
	}
	return l
}
