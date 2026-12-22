package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
	"tailchess/internal/kit/version"
)

// Keeping a tool current from inside its long-lived interactive surface, the way an editor
// keeps itself current: at most once an interval the surface asks the remote whether the
// default branch has moved on, and when it has, runs `<tool> update` in the background and says what changed when
// it finishes.
//
// The update is the installed binary run as a child, not the update code called in-process. It
// takes the same lock a typed update does, writes its output to a log rather than over the
// surface, and is not cut off by the surface closing: an install is not something to stop half
// way because someone quit.
//
// An install that follows a branch is never updated here: a branch is somebody's choice, so the
// surface only says it has moved. One pinned to a commit is neither checked nor mentioned. An unreachable remote is not updated either: building on a
// guess is not worth it in the background.
//
// AutoUpdater holds the decisions and returns what to say as Notices, data rather than drawing,
// because each surface shows them its own way: a shell writes them into its transcript, a
// dashboard toasts them, a status bar puts them in its footer. The tui package wraps it in
// Bubble Tea commands, so the network is never touched on the UI goroutine.
//
// The cadence: the remote is asked at most once per CheckInterval (the answer is cached on disk
// and shared by every session), and a background update is started at most once per
// AttemptInterval, so one that keeps failing costs a few attempts a day, not one per session.

// CheckInterval is how old a cached answer may be before a surface asks the remote again.
const CheckInterval = time.Hour

// AttemptInterval is how soon after one background update another may start, so one that
// keeps failing (no container engine, a broken default branch) is tried a few times a day, not
// on every session.
const AttemptInterval = 6 * time.Hour

// Level is how a notice should be drawn.
type Level int

const (
	LevelInfo Level = iota
	LevelOK
	LevelWarn
	LevelError
)

// Notice is one line a surface shows about its own install. Hint is a second, dimmer line, or
// "".
type Notice struct {
	Level Level
	Text  string
	Hint  string
}

// AutoUpdater checks and updates one installed tool.
type AutoUpdater struct {
	// Dir is the cache directory with the snapshot, the log and the lock.
	Dir string
	// Prefix is the install directory, whose .version and .branch are the install record.
	Prefix string
	// Repo is the remote asked.
	Repo string
	// Install is whether a behind install is updated, or only reported. The tool's
	// autoupdate switch.
	Install bool
	// Start runs the update with its output in log. The installed binary by default.
	Start func(log string) error
	// Now is the clock.
	Now func() time.Time
	// Check asks the remote. selfcheck.Check by default.
	Check func(ctx context.Context, repo, installed, branch string) selfcheck.Status
}

// NewAutoUpdater is the surface's updater, or nil when the tool is not installed: a binary run
// from a build tree has no install to keep current, and updating the install behind its back
// would be a surprise. install says whether to update or only say so.
//
// A tool calls this only on a real interactive run: never for a demo, a frame or a test, which
// therefore never reach the network.
func NewAutoUpdater(install bool) *AutoUpdater {
	p, err := Resolve()
	if err != nil {
		return nil
	}
	if _, err := os.Stat(p.BinaryPath()); err != nil {
		return nil
	}
	repo, _ := RepoURL()
	bin := p.BinaryPath()
	return &AutoUpdater{
		Dir:     p.CacheDir,
		Prefix:  p.Prefix,
		Repo:    repo,
		Install: install,
		Start:   func(log string) error { return RunUpdate(bin, log, "an interactive session") },
		Now:     time.Now,
		Check:   selfcheck.Check,
	}
}

// Installed is the version recorded beside the installed binary, which is what an update moves.
func (u *AutoUpdater) Installed() string { return version.ReadRecord(u.Prefix) }

// Branch is the branch the install follows, "" for the default branch.
func (u *AutoUpdater) Branch() string { return (&Paths{Prefix: u.Prefix}).Branch() }

// Pin is the commit the install is pinned to, "" when it is not. Read afresh each time: an
// `update -c` in another terminal pins an install a session is already watching.
func (u *AutoUpdater) Pin() string { return (&Paths{Prefix: u.Prefix}).Pin() }

func (u *AutoUpdater) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

// Snapshot is the cached answer when it is fresh and still about the installed version, the
// remote's otherwise. It blocks on the network for at most selfcheck.Timeout; run it off the
// UI goroutine.
func (u *AutoUpdater) Snapshot() selfcheck.Snapshot {
	snap := selfcheck.Load(u.Dir)
	// Before the cache: an answer cached before the pin would still say behind.
	if pin := u.Pin(); pin != "" {
		if snap.Status.State != selfcheck.Pinned || snap.Status.Pin != pin {
			snap.Status = selfcheck.Status{Version: u.Installed(), Pin: pin, State: selfcheck.Pinned}
			snap.CheckedAt = u.now()
			_ = selfcheck.Save(u.Dir, snap)
		}
		return snap
	}
	if snap.Fresh(CheckInterval, u.now()) && selfcheck.Same(snap.Status.Version, u.Installed()) &&
		snap.Status.State != selfcheck.Pinned {
		return snap
	}
	check := u.Check
	if check == nil {
		check = selfcheck.Check
	}
	snap.Status = check(context.Background(), u.Repo, u.Installed(), u.Branch())
	snap.CheckedAt = u.now()
	_ = selfcheck.Save(u.Dir, snap)
	return snap
}

// Decide says what the surface shows about a snapshot, and whether to start the update now.
// Nothing when the install is current: a line on every session saying nothing is wrong is a
// line people learn to skip. When start is true the attempt is already recorded, and the
// caller runs Run off the UI goroutine.
func (u *AutoUpdater) Decide(snap selfcheck.Snapshot) (notices []Notice, start bool) {
	name, s := tool.Name(), snap.Status
	switch {
	case s.State == selfcheck.BranchGone:
		return []Notice{{Level: LevelWarn, Text: fmt.Sprintf("%[1]s follows branch %[2]s, which the remote no longer has  ·  %[1]s update -f returns to %[3]s", name, s.Branch, tool.Branch())}}, false
	case s.State != selfcheck.Behind:
		return nil, false
	case s.Following():
		return []Notice{{Level: LevelInfo, Text: fmt.Sprintf("%[1]s follows branch %[2]s, which has moved on to %[3]s  ·  %[1]s update", name, s.Branch, selfcheck.Short(s.Remote))}}, false
	case !u.Install:
		return []Notice{{Level: LevelInfo,
			Text: fmt.Sprintf("a newer %[1]s is %[4]s: %[2]s → %[3]s  ·  %[1]s update", name, selfcheck.Short(s.Version), selfcheck.Short(s.Remote), newerWhere()),
			Hint: autoupdateOffHint()}}, false
	case u.now().Sub(snap.AttemptedAt) < AttemptInterval:
		return []Notice{{Level: LevelInfo, Text: fmt.Sprintf("a newer %[1]s is %[4]s: %[2]s → %[3]s  ·  %[1]s update", name, selfcheck.Short(s.Version), selfcheck.Short(s.Remote), newerWhere())}}, false
	}
	snap.AttemptedAt = u.now()
	_ = selfcheck.Save(u.Dir, snap)
	return []Notice{{Level: LevelInfo, Text: fmt.Sprintf("updating %s %s → %s in the background  ·  log %s", name, selfcheck.Short(s.Version), selfcheck.Short(s.Remote), u.Log())}}, true
}

// newerWhere is where a newer build of the default branch is: released, for a tool that ships
// prebuilt binaries, else on the branch.
func newerWhere() string {
	if tool.Releases() != "" {
		return "released"
	}
	return "on " + tool.Branch()
}

// autoupdateOffHint is the line under "a newer version is available" when autoupdate is off:
// the switch's "on" spelling, derived from the configured "off" one, when the tool has one.
func autoupdateOffHint() string {
	off := current().AutoupdateSwitch
	if on, ok := strings.CutSuffix(off, " off"); ok && on != "" {
		return "autoupdate is off; " + on + " on updates in the background"
	}
	return "autoupdate is off"
}

// Log is the background update's log file.
func (u *AutoUpdater) Log() string { return filepath.Join(u.Dir, selfcheck.LogFile) }

// Run runs the background update and returns the versions before and after.
func (u *AutoUpdater) Run() (before, after string, err error) {
	before = u.Installed()
	start := u.Start
	if start == nil {
		return before, before, fmt.Errorf("no update runner")
	}
	err = start(u.Log())
	return before, u.Installed(), err
}

// Report is what the surface says when a background update ends. The surface is still the old
// binary, so it says the new one is used from the next session.
func (u *AutoUpdater) Report(before, after string, err error) Notice {
	name := tool.Name()
	switch {
	case errors.Is(err, selfcheck.ErrLocked):
		return Notice{Level: LevelInfo, Text: fmt.Sprintf("another %s update is already running  ·  log %s", name, u.Log())}
	case err != nil:
		return Notice{Level: LevelError, Text: fmt.Sprintf("the background %[1]s update failed: %[2]v  ·  log %[3]s  ·  %[1]s update shows why", name, err, u.Log())}
	case after == "" || selfcheck.Same(before, after):
		return Notice{Level: LevelWarn, Text: fmt.Sprintf("the background %s update installed nothing  ·  log %s", name, u.Log())}
	}
	return Notice{Level: LevelOK,
		Text: fmt.Sprintf("updated %s %s → %s", name, selfcheck.Short(before), selfcheck.Short(after)),
		Hint: "this session is still the old " + name + "; exit and start again to use the new one"}
}

// RunUpdate runs `<bin> update` with its output in log, in its own process group so a Ctrl-C
// at the surface does not reach it, with no stdin, and with plain output (no animation, no
// colour, no banner: it is a log file). by names who started it, for the first line of the log.
//
// An update already running owns the log: this asks the lock first and returns ErrLocked
// without opening it, so a second session cannot truncate the running update's output and
// leave only "already running" behind.
func RunUpdate(bin, log, by string) error {
	if selfcheck.Locked(filepath.Dir(log)) {
		return selfcheck.ErrLocked
	}
	f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_ = f.Chmod(0o600)
	_, _ = fmt.Fprintf(f, "%s update, started %s by %s\n\n", tool.Name(), time.Now().Format(time.RFC3339), by)
	cmd := exec.Command(bin, "update")
	cmd.Stdout, cmd.Stderr = f, f
	cmd.Env = append(os.Environ(), ui.EnvNoAnim+"=1", "NO_COLOR=1", ui.EnvNoBanner+"=1")
	detach(cmd)
	return cmd.Run()
}
