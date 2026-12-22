package game

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/board"
	"tailchess/internal/chess"
	"tailchess/internal/config"
	"tailchess/internal/kit/ui"
	"tailchess/internal/match"
	"tailchess/internal/plain"
)

const (
	breathTick = 100 * time.Millisecond
	// tenthsBelow is the time from which a clock shows tenths of a second.
	tenthsBelow = 20 * time.Second
	urgentBelow = 10 * time.Second
	toastTime   = 4 * time.Second
	flashTime   = 600 * time.Millisecond
	// typeWait is how long the first letter of a move that is also a key waits for the rest.
	typeWait  = 600 * time.Millisecond
	partyTime = 6 * time.Second
	// partyStep is how long the confetti of the lobby keeps its picture.
	partyStep = 150 * time.Millisecond
	chatLimit = plain.MaxChat
)

// live is the value of Model.ply that follows the game.
const live = -1

type dialog int

const (
	noDialog dialog = iota
	askResign
	askLeave
	askPromotion
	showHelp
)

// Seams for tests: what reaches outside the process.
var clipboardTool = ui.RunClipboardTool

// Model is the screen. A test can drive Update with messages and read Frame, with no program
// and no terminal.
type Model struct {
	o    Options
	cfg  *config.Config
	w, h int

	clock   func() time.Time
	started time.Time
	now     time.Time
	tickAt  time.Time // when the tick that is under way arrives, zero for none
	tickGen int
	blurred bool
	pace    pacer
	paced   bool // pieces move: a frame now is one that the pace measures

	you     match.You
	snap    *match.Snapshot // nil while no game is on the screen
	last    *match.Snapshot // the newest game, also after it left the screen
	game    *chess.Game     // the game of snap
	pending *chess.Move     // a move of ours that the host has not confirmed
	info    string          // what the connection says about itself
	ended   error           // the connection is over
	quit    bool

	anims   []board.Anim
	ply     int  // the position on the board, or live
	turned  bool // the user turned the board round
	checkAt time.Duration
	overAt  time.Duration

	cursor     chess.Square
	keyboard   bool // the cursor shows: the mouse hides it
	selected   chess.Square
	selectedAt time.Duration
	drag       chess.Square // where the mouse button went down on a piece
	wasPicked  bool         // that piece was the selected one already
	typed      string
	typedAt    time.Time
	beforeH    *chess.Square // the cursor before an h that may begin a move

	chatting bool
	input    lineInput

	dialog     dialog
	promoting  chess.Move
	promoPick  int
	helpScroll int

	toast    string
	toastBad bool
	toastEnd time.Time

	lobby     *match.LobbySnapshot
	inLobby   bool
	round     int    // the round shown, 0 for the current one
	watch     string // the room picked in the lobby
	wonAt     time.Duration
	withdrawn bool
	enrolled  bool // the user plays in the tournament, also while watching another game
}

type (
	tickMsg   struct{ gen int }
	updateMsg struct {
		u  match.Update
		ok bool
	}
	doneMsg struct {
		cmd match.Command
		err error
	}
)

// never is a moment on the clock of the screen that is long past.
const never = -time.Hour

// New is the screen, before its program runs.
func New(o Options) *Model { return newModel(o, time.Now) }

func newModel(o Options, clock func() time.Time) *Model {
	if o.Cfg == nil {
		o.Cfg = config.Load("", nil)
	}
	o.Title, o.Join = plain.Line(o.Title), plain.Line(o.Join)
	now := clock()
	m := &Model{o: o, cfg: o.Cfg, w: 80, h: 24, clock: clock, started: now, now: now, keyboard: true}
	m.pace.fps = o.FPS
	m.pace.resize(m.w, m.h)
	m.resetGame()
	m.wonAt = never
	return m
}

// resetGame forgets all that belongs to one game.
func (m *Model) resetGame() {
	m.anims, m.pending, m.ply, m.turned = nil, nil, live, false
	m.cursor, m.drag = chess.NoSquare, chess.NoSquare
	m.checkAt, m.overAt = never, never
	m.letGo()
	if m.dialog == askResign || m.dialog == askPromotion {
		m.dialog = noDialog
	}
}

// letGo clears the picked piece and the typed move.
func (m *Model) letGo() {
	m.selected, m.typed, m.beforeH = chess.NoSquare, "", nil
	if m.dialog == askPromotion {
		m.dialog = noDialog
	}
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd { return tea.Batch(m.wait(), m.ensureTick()) }

// wait reads the next update.
func (m *Model) wait() tea.Cmd {
	if m.o.Conn == nil {
		return nil
	}
	updates := m.o.Conn.Updates()
	return func() tea.Msg {
		u, ok := <-updates
		return updateMsg{u, ok}
	}
}

// elapsed is the clock of the scene.
func (m *Model) elapsed() time.Duration { return m.now.Sub(m.started) }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.now = m.clock()
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.pace.resize(m.w, m.h)
	case tickMsg:
		if msg.gen != m.tickGen {
			return m, nil
		}
		m.tickAt = time.Time{}
		m.anims = board.Prune(m.anims, m.elapsed())
		cmd = m.typedTimeout()
	case updateMsg:
		if !msg.ok {
			if m.ended == nil {
				m.end(match.ErrClosed)
			}
			break
		}
		cmd = tea.Batch(m.apply(msg.u), m.wait())
	case doneMsg:
		cmd = m.done(msg)
	case tea.FocusMsg:
		m.blurred = false
	case tea.BlurMsg:
		m.blurred = true
	case tea.KeyPressMsg:
		cmd = m.key(msg)
	case tea.PasteMsg:
		if m.chatting {
			m.input.insert(msg.Content)
		}
	case tea.MouseClickMsg:
		if ms := msg.Mouse(); ms.Button == tea.MouseLeft {
			cmd = m.press(ms.X, ms.Y)
		}
	case tea.MouseMotionMsg:
		m.motion(msg.Mouse().X, msg.Mouse().Y)
	case tea.MouseReleaseMsg:
		cmd = m.release(msg.Mouse().X, msg.Mouse().Y)
	}
	return m, tea.Batch(cmd, m.ensureTick())
}

// interval is how long the picture stays as it is, 0 for until something happens.
func (m *Model) interval() time.Duration {
	next := time.Duration(0)
	within := func(d time.Duration) {
		if d = max(d, time.Millisecond); next == 0 || d < next {
			next = d
		}
	}
	at := m.elapsed()
	m.paced = false
	if left := m.toastEnd.Sub(m.now); m.toast != "" && left > 0 {
		within(left)
	}
	if m.typed == "f" || m.typed == "c" {
		within(m.typedAt.Add(typeWait).Sub(m.now))
	}
	if m.inLobby {
		if d := at - m.wonAt; m.o.Animations && d < partyTime && !m.blurred {
			within(partyStep - max(d, 0)%partyStep)
		}
		if m.lobby != nil && m.lobby.Phase == match.LobbyBreak && m.ended == nil {
			if left := m.lobby.NextRoundAt.Sub(m.now); left > 0 {
				within((left-1)%time.Second + 1)
			}
		}
		return next
	}
	if m.snap == nil {
		return next
	}
	if m.o.Animations {
		s := m.scene()
		switch {
		case s.Moving():
			m.paced = true
			within(m.pace.interval())
		case s.Breathing() && !m.blurred, at < m.checkAt+flashTime, at < m.overAt+flashTime:
			within(max(breathTick, m.pace.interval()))
		}
	}
	if m.snap.ClockRunning && m.ended == nil {
		if left := m.snap.Remaining(m.snap.TurnColor(), m.now); left > tenthsBelow {
			within((left-1)%time.Second + 1)
		} else if left > 0 {
			within(breathTick)
		}
	}
	return next
}

// ensureTick keeps one tick under way while the picture changes by itself. A tick that is
// needed earlier than the one under way takes its place.
func (m *Model) ensureTick() tea.Cmd {
	every := m.interval()
	if every == 0 {
		return nil
	}
	at := m.now.Add(every)
	if !m.tickAt.IsZero() && !m.tickAt.After(at) {
		return nil
	}
	m.tickGen++
	m.tickAt = at
	gen := m.tickGen
	return tea.Tick(every, func(time.Time) tea.Msg { return tickMsg{gen} })
}

func (m *Model) say(bad bool, text string) {
	m.toast, m.toastBad, m.toastEnd = plain.Line(text), bad, m.now.Add(toastTime)
}

// end is the end of the connection. The clocks stop where they are.
func (m *Model) end(err error) {
	m.ended, m.info = err, ""
	m.letGo()
	m.chatting = false
	if m.snap != nil && m.snap.ClockRunning {
		s := *m.snap
		for c := range s.Seats {
			s.Seats[c].ClockMs = m.snap.Remaining(chess.Color(c), m.now).Milliseconds()
		}
		s.ClockRunning = false
		m.snap, m.last = &s, &s
	}
}

// apply takes in what the connection says.
func (m *Model) apply(u match.Update) tea.Cmd {
	m.info = plain.Line(u.Info)
	var cmd tea.Cmd
	// An update can be about the connection alone. What was on the screen stays then.
	if u.Snap != nil || u.Lobby != nil {
		m.you = u.You
		m.you.Name = plain.Line(m.you.Name)
		inLobby := u.Lobby != nil && (u.You.InLobby || u.Snap == nil)
		if u.Lobby != nil {
			m.lobbyNews(u.Lobby)
		}
		if inLobby != m.inLobby {
			m.inLobby, m.chatting, m.dialog = inLobby, false, noDialog
			m.toast = ""
		}
		if inLobby || u.You.Role == match.RolePlayer {
			m.enrolled = u.You.Role == match.RolePlayer
		}
		if inLobby {
			m.snap, m.game = nil, nil
			m.resetGame()
		} else if u.Snap != nil {
			cmd = m.gameNews(u.Snap)
		}
	}
	if u.Err != nil {
		m.end(u.Err)
	}
	return cmd
}

func (m *Model) gameNews(s *match.Snapshot) tea.Cmd {
	old, was := m.snap, m.game
	fresh := old == nil || s.ID != old.ID || s.GameNo != old.GameNo || s.StartFEN != old.StartFEN
	g := was
	if fresh || !slices.Equal(s.Moves, old.Moves) {
		var err error
		if g, err = s.Game(); err != nil {
			m.say(true, "the host sent a game that is not chess: "+err.Error())
			return nil
		}
	}
	m.snap, m.last, m.game = s, s, g
	if fresh {
		m.resetGame()
		m.cursor = chess.Sq(4, 1)
		if m.flipped() {
			m.cursor = chess.Sq(4, 6)
		}
		return nil
	}

	var bell tea.Cmd
	now := m.elapsed()
	if g != was {
		bell = m.moved(was, g)
	}
	if m.pending == nil && g != was && g.Position().InCheck() {
		m.checkAt = now
	}
	if s.Phase == match.PhaseOver && old.Phase != match.PhaseOver {
		m.ply, m.overAt = live, now
		m.letGo()
		if m.dialog == askResign || m.dialog == askLeave {
			m.dialog = noDialog
		}
		if w, ok := s.Result.Winner(); ok {
			start := now
			for _, a := range m.anims {
				if a, ok := a.(board.MoveAnim); ok {
					start = max(start, a.End())
				}
			}
			m.anims = append(slices.Clip(m.anims), board.Celebrate(g.Position().Board, w, start))
		}
	}
	if n := len(s.Chat); n > 0 && !planFor(m.w, m.h, m.style()).chat {
		l := s.Chat[n-1]
		seen := len(old.Chat) > 0 && old.Chat[len(old.Chat)-1] == l
		if !seen && !l.System && l.From != m.you.Name {
			m.say(false, l.From+": "+l.Text)
		}
	}
	return bell
}

// moved shows the way from the game was to the game g, which has other moves.
func (m *Model) moved(was, g *chess.Game) (bell tea.Cmd) {
	before, after := was.Moves(), g.Moves()
	common := 0
	for common < len(before) && common < len(after) && before[common] == after[common] {
		common++
	}
	now := m.elapsed()
	shown := m.pending
	m.pending = nil
	m.letGo()
	switch {
	case common == len(before):
		n := len(after)
		mv, from := after[n-1], g.PositionAt(n-1)
		if m.ply == live && (shown == nil || n != len(before)+1 || *shown != mv) {
			m.anims = board.Then(m.anims, board.Animate(from.Board, g.Position().Board, mv, m.animStart(), m.tempo()), now)
		}
		if c, ok := m.you.Side(); ok && from.Turn != c && m.cfg.Sound() {
			bell = tea.Raw("\a")
		}
	case common == len(after):
		if m.ply != live && m.ply < len(after) {
			break
		}
		m.ply = live
		var back []board.Anim
		for n := len(before); n > common; n-- {
			back = append(back, board.AnimateBack(was.PositionAt(n).Board, was.PositionAt(n-1).Board, before[n-1], m.animStart(), m.tempo())...)
		}
		m.anims = board.Then(nil, back, now)
	default:
		m.anims, m.ply = nil, live
	}
	return bell
}

// do sends a command, off the update loop: over a network it takes a while.
func (m *Model) do(c match.Command) tea.Cmd {
	if m.ended != nil || m.o.Conn == nil {
		m.say(true, "the connection is closed")
		return nil
	}
	conn := m.o.Conn
	return func() tea.Msg { return doneMsg{c, conn.Do(c)} }
}

func (m *Model) done(d doneMsg) tea.Cmd {
	if d.err == nil {
		if d.cmd.Op == match.OpLobbyWithdraw {
			m.withdrawn = true
			return tea.Quit
		}
		return nil
	}
	m.say(true, errText(d.err))
	switch d.cmd.Op {
	case match.OpMove:
		if m.pending != nil && m.game != nil && m.pending.UCI() == d.cmd.Text {
			with, mv := m.position().Board, *m.pending
			m.pending = nil
			m.anims = board.Then(nil, board.AnimateBack(with, m.position().Board, mv, m.animStart(), m.tempo()), m.elapsed())
		}
	case match.OpChat, match.OpLobbyChat:
		// The line comes back to be sent again.
		if m.chatting && m.input.value() == "" {
			m.input.insert(d.cmd.Text)
		}
	}
	return nil
}

// side is the colour the user plays; ok is false for a spectator.
func (m *Model) side() (chess.Color, bool) { return m.you.Side() }

func (m *Model) flipped() bool {
	c, ok := m.side()
	return (ok && c == chess.Black) != m.turned
}

// playing says that the user plays and the game goes on.
func (m *Model) playing() bool {
	_, ok := m.side()
	return ok && m.ended == nil && m.snap != nil && m.snap.Phase == match.PhasePlaying
}

// canType says that a letter can begin a move.
func (m *Model) canType() bool { return m.playing() && m.ply == live }

// myTurn says that the user can move now.
func (m *Model) myTurn() bool {
	c, _ := m.side()
	return m.canType() && m.pending == nil && m.game.Position().Turn == c
}

// shownPly is the number of moves on the board.
func (m *Model) shownPly() int {
	if m.ply == live {
		return m.game.Ply()
	}
	return m.ply
}

// position is what the board shows.
func (m *Model) position() chess.Position {
	if m.ply == live && m.pending != nil {
		return m.game.Position().Make(*m.pending)
	}
	return m.game.PositionAt(m.shownPly())
}

// lastMove is the move that led to the position on the board.
func (m *Model) lastMove() *chess.Move {
	if m.ply == live && m.pending != nil {
		return m.pending
	}
	if n := m.shownPly(); n > 0 {
		mv := m.game.Moves()[n-1]
		return &mv
	}
	return nil
}

// targets are the moves of the picked piece.
func (m *Model) targets() []chess.Move {
	if m.selected == chess.NoSquare || m.game == nil {
		return nil
	}
	return m.game.Position().LegalFrom(m.selected)
}

func (m *Model) style() board.Style { return board.Style(m.cfg.Pieces()) }

// scene is the board as it is now.
func (m *Model) scene() board.Scene {
	pos := m.position()
	s := board.NewScene(pos.Board)
	s.Theme, s.Style = board.Theme(m.cfg.BoardTheme()), m.style()
	s.Blocks = board.Blocks(m.cfg.Blocks())
	s.Flip, s.Now, s.Still, s.Anims = m.flipped(), m.elapsed(), !m.o.Animations, m.anims
	s.Tempo = m.tempo()
	s.LastMove = m.lastMove()
	if m.canType() && (m.keyboard || m.drag != chess.NoSquare) {
		s.Cursor = m.cursor
	}
	s.Selected, s.SelectedAt = m.selected, m.selectedAt
	for _, mv := range m.targets() {
		// A promotion is four moves to one square.
		if mv.Promo == chess.NoType || mv.Promo == chess.Queen {
			s.Targets = append(s.Targets, board.Target{Square: mv.To, Capture: pos.IsCapture(mv)})
		}
	}
	if pos.InCheck() {
		s.Check = pos.KingSquare(pos.Turn)
		// The pieces that can stop the check have the mark of a target. Without colours this
		// mark is that of a capture, so the words alone help there.
		if m.myTurn() && m.selected == chess.NoSquare && ui.ColorEnabled() {
			s.SelectedAt = never
			for _, mv := range pos.LegalMoves() {
				s.Targets = append(s.Targets, board.Target{Square: mv.From, Capture: true})
			}
		}
	}
	if m.ply == live && m.snap.Phase == match.PhaseOver {
		if w, ok := m.snap.Result.Winner(); ok {
			s.Won, s.Winner = true, w
			s.Mate, s.Check = pos.KingSquare(w.Other()), chess.NoSquare
		}
	}
	return s
}
