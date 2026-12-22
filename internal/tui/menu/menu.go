// Package menu is the launcher: the full screen that a bare `tchess` opens to host a game,
// find one on the tailnet, continue a saved one, play the computer or change the settings.
//
// The launcher never runs a game. It quits with an Action. The caller does what the Action says
// and opens a new launcher, with a Notice about how it went and the same Session, so nothing is
// asked twice. In internal/session, one program holds the launcher and the game.
package menu

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"tailchess/internal/app"
	"tailchess/internal/config"
	"tailchess/internal/doctor"
	"tailchess/internal/kit/install"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/version"
	"tailchess/internal/tailnet"
)

// Game is one game that a scan of the tailnet found.
type Game struct {
	// Host is the name of the machine, and Addr where to reach it: a name or an address, with
	// or without a port. Port is used when Addr has none.
	Host, Addr string
	Port       int
	// White and Black are the players, "" for an empty seat.
	White, Black string
	Mode, Status string
	// Ply is the number of half moves played.
	Ply, Spectators int
	Ping            time.Duration
	// Path is how packets get there, in words: "direct", "DERP fra", "local".
	Path string
	// SeatFree says that a player can join; without it, the launcher offers to watch.
	SeatFree bool
	// Err is why the game cannot be joined, for instance another protocol version.
	Err string

	// Format is "single" or "" for one game, or the kind of tournament as in config.Formats.
	// The rest counts for a tournament: its players, and the round it is in, 0 before the
	// start.
	Format                 string
	Players, Round, Rounds int
}

// Target is the address to dial, host:port when the port is known.
func (g Game) Target() string {
	if _, _, err := net.SplitHostPort(g.Addr); err == nil || g.Port == 0 {
		return g.Addr
	}
	return net.JoinHostPort(g.Addr, strconv.Itoa(g.Port))
}

// Saved is one saved game.
type Saved struct {
	ID, White, Black, Mode string
	// Result is the score of a finished game, "1-0". Turn is the side to move, "white" or
	// "black".
	Result, Turn    string
	Ply             int
	Updated         time.Time
	Finished, VsBot bool

	// Format is "single" or "" for one game, or the kind of tournament as in config.Formats. A
	// tournament has no White, Black, Turn and Ply. Its Result is one short text: who won.
	Format                 string
	Round, Rounds, Players int
}

// ActionKind is what the launcher asks its caller to do.
type ActionKind int

const (
	// Quit leaves the tool.
	Quit ActionKind = iota
	// Host hosts what Action.Cfg says: a game, or the lobby of a tournament when its Format is
	// not "single". The computer takes the other seat of a game when Action.Bot is set.
	Host
	// Join joins the game or the tournament at Action.Addr, to watch when Action.Spectate is
	// set.
	Join
	// Solo plays the computer with the settings in Action.Cfg.
	Solo
	// Resume goes on with the unfinished saved game or tournament Action.SavedID.
	Resume
	// Review opens the finished saved game Action.SavedID.
	Review
	// Highlights plays the best moves of the saved game Action.SavedID.
	Highlights
	// Update runs the update in the foreground.
	Update
	// Restart starts the installed binary in place of this process: a background update
	// replaced it.
	Restart
	// Uninstall removes the installed tool, which the user has confirmed. With Action.Purge,
	// the settings and the saved games go too.
	Uninstall
)

// Action is the launcher's answer.
type Action struct {
	Kind     ActionKind
	Addr     string // Join: host, host:port or an address
	Spectate bool   // Join
	SavedID  string // Resume, Review, Highlights
	Bot      bool   // Host: the computer sits in the other seat
	Purge    bool   // Uninstall
	// Cfg is the configuration as the launcher leaves it. Options.Cfg does not see the
	// changes that the user made here.
	Cfg *config.Config
}

// Options are one launcher run.
type Options struct {
	// Cfg is the configuration to start from. Nil loads it.
	Cfg *config.Config
	// Session is what outlives one launcher run. Nil makes one that knows of no install.
	Session *Session
	// Scan finds the games on the tailnet that listen on port. It is called off the update
	// loop, again and again while the join screen is open, and stops when ctx is done.
	Scan func(ctx context.Context, port int) ([]Game, error)
	// Saved lists the saved games, finished and not, in any sequence.
	Saved func() ([]Saved, error)
	// DeleteSaved removes one saved game.
	DeleteSaved func(id string) error
	// Doctor runs the checks. Nil runs those of `tchess doctor`.
	Doctor func(ctx context.Context, cfg *config.Config) doctor.Report
	// Changelog reads the latest changes. Nil asks the source repository with git.
	Changelog func(ctx context.Context) (Changelog, error)
	// Notice is one line about the game that just ended, and NoticeBad says it is an error.
	Notice    string
	NoticeBad bool
	NoSplash  bool
	// Version and Date are the build shown in the header. Empty means this build.
	Version, Date string
	// At is the moment that Frame draws: of the splash, or of the mark above the menu.
	At time.Duration
}

// Session is what outlives one launcher run: the answer of tailscale, the state of the update,
// the changelog and the doctor's report. A check can answer after the launcher closed for a
// game, so the answers live here, under a lock.
type Session struct {
	// Updates checks for a newer build. Nil never asks.
	Updates *install.AutoUpdater
	// Installed says that this is the installed copy, which the menu offers to uninstall.
	Installed bool

	splashed bool // the splash plays once in a session
	bot      bool // the host screen's opponent is the computer

	mu         sync.Mutex
	self       tailnet.Self
	tailErr    error
	tailLoaded bool

	checked bool
	update  updateState
	start   tea.Cmd // a background update that was decided and not started yet

	log        *Changelog
	logErr     error
	logLoading bool

	doc        []string
	docOK      bool
	docRunning bool

	saved []Saved
}

type updateState struct {
	status  selfcheck.Status
	running bool
	after   string // the build that a background update installed
	failed  string
}

// offered says that an update waits for the user to start it.
func (u updateState) offered() bool {
	return u.status.State == selfcheck.Behind && !u.running && u.after == ""
}

// NewSession is the session of a real run. It looks at the install record. The first launcher
// that uses it asks for updates, and installs them when autoupdate is set.
func NewSession(autoupdate bool) *Session {
	s := &Session{Installed: install.IsInstalled()}
	if s.Installed {
		s.Updates = install.NewAutoUpdater(autoupdate)
	}
	return s
}

func (s *Session) with(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *Session) tailnet() (self tailnet.Self, loaded bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.self, s.tailLoaded, s.tailErr
}

func (s *Session) updates() updateState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.update
}

func (s *Session) changelog() (*Changelog, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log, s.logLoading, s.logErr
}

func (s *Session) doctor() (lines []string, ok, running bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.doc, s.docOK, s.docRunning
}

func (s *Session) savedGames() []Saved {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved
}

// runDoctor is the default of Options.Doctor.
func runDoctor(ctx context.Context, cfg *config.Config) doctor.Report {
	return doctor.Run(app.New(ctx, app.IO{}, app.Flags{}, cfg), doctor.Options{})
}

func buildVersion() string {
	if r := version.Release(); r != "" {
		return r + " · " + version.Current()
	}
	return version.Current()
}

func buildDate() string {
	d := version.BuildDate()
	return d[:min(len(d), len("2006-01-02"))]
}
