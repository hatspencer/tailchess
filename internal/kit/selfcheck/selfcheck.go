// Package selfcheck answers "am I behind?": whether the installed tool is behind the tip of the
// branch it follows, asked of the remote with `git ls-remote` and never with a prompt. It keeps
// that answer cached between runs, so many sessions ask the remote once an interval, and holds
// the lock that keeps two updates from running at once.
//
// Rules it encodes:
//
//   - A tool that ships prebuilt binaries (tool.Releases) is compared, on its default branch,
//     with its latest release and not with the tip of the branch: a commit that is not
//     released yet is not an update.
//
//   - An unreachable remote is Unknown, never Current: offline is not up to date.
//
//   - A followed branch that the remote no longer has is BranchGone, a state of its own, so
//     the tool can say "return to the default branch" rather than "could not check".
//
//   - An install pinned to a commit is Pinned and the remote is not asked: being behind is
//     what a pin is for, so there is nothing to tell. The caller decides that, before Check.
//
//   - The check is bounded (Timeout) and non-interactive: no credential or host-key prompt can
//     appear behind a full-screen session where nobody would know what asked.
//
//   - The snapshot is written atomically; a corrupt one reads as never-fresh, so the worst a
//     bad file costs is one extra check.
//
//   - The update lock is a kernel lock (flock): released when the holder exits, crash included,
//     so it is never stale and a slow build is never broken into.
//
//     snap := selfcheck.Load(dir)
//     if !snap.Fresh(time.Hour, time.Now()) {
//     snap.Status = selfcheck.Check(ctx, repo, version.Current(), followedBranch)
//     snap.CheckedAt = time.Now()
//     _ = selfcheck.Save(dir, snap)
//     }
package selfcheck

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"tailchess/internal/kit/fsx"
	"tailchess/internal/kit/release"
	"tailchess/internal/kit/tool"
)

// State is the answer to "is the install up to date".
type State string

const (
	// Current is installed at the tip of the branch it follows.
	Current State = "current"
	// Behind is installed, and the branch it follows has moved on.
	Behind State = "behind"
	// Unknown is the remote not answering: offline, or a private host out of reach. Never
	// read as current.
	Unknown State = "unknown"
	// BranchGone is following a branch the remote no longer has.
	BranchGone State = "branch-gone"
	// Pinned is pinned to a commit by `<tool> update -c`: never asked about, never told.
	Pinned State = "pinned"
)

// Status is the install record and, when the remote answered, how it compares.
type Status struct {
	Version string `json:"version"`
	// Branch is "" for the default branch. A branch is somebody's choice, so nothing updates
	// it in the background; a session only says it has moved.
	Branch string `json:"branch,omitempty"`
	// Pin is the commit a Pinned install is pinned to.
	Pin    string `json:"pin,omitempty"`
	Remote string `json:"remote,omitempty"`
	State  State  `json:"state"`
	Error  string `json:"error,omitempty"`
}

// Following reports whether the install is on a branch rather than the default one.
func (s Status) Following() bool { return s.Branch != "" }

// Timeout bounds the remote question, so a hung SSH connection to an unreachable git host costs
// a background session five seconds and nothing more.
const Timeout = 5 * time.Second

// Check compares the installed version with the tip of the branch it follows: branch, or the
// tool's default branch when branch is "".
//
// The branch is asked for by its full ref, refs/heads/<name>, so a tag of the same name cannot
// answer for it, and an empty answer means the branch is gone rather than "ask HEAD instead".
func Check(ctx context.Context, repo, installed, branch string) Status {
	s := Status{Version: installed, Branch: branch, State: Unknown}
	if base := tool.Releases(); base != "" && branch == "" {
		return checkRelease(ctx, base, s)
	}
	if repo == "" {
		s.Error = "no source repository recorded"
		return s
	}
	ref := "refs/heads/" + tool.Branch()
	if branch != "" {
		ref = "refs/heads/" + branch
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-remote", repo, ref)
	// No prompt may appear: this runs behind a full-screen session, where a host-key or
	// credential question would have nothing to say what asked it.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -oBatchMode=yes -oConnectTimeout=5")
	out, err := cmd.Output()
	switch {
	case ctx.Err() != nil:
		s.Error = ctx.Err().Error()
	case err != nil:
		s.Error = err.Error()
	default:
		fields := strings.Fields(string(out))
		switch {
		case len(fields) == 0 && branch != "":
			s.State = BranchGone
		case len(fields) == 0:
			s.Error = "the remote has no " + tool.Branch()
		case Same(installed, fields[0]):
			s.Remote, s.State = fields[0], Current
		default:
			s.Remote, s.State = fields[0], Behind
		}
	}
	return s
}

// checkRelease is Check for a tool that ships prebuilt binaries, on its default branch: the
// newest version is the latest release, not the tip of the branch, so the release is asked
// which commit it was built from. It needs no git.
func checkRelease(ctx context.Context, base string, s Status) Status {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	commit, err := release.Commit(ctx, base)
	switch {
	case err != nil:
		s.Error = err.Error()
	case Same(s.Version, commit):
		s.Remote, s.State = commit, Current
	default:
		s.Remote, s.State = commit, Behind
	}
	return s
}

// Same reports whether two hashes name one commit, on the first seven characters, so an
// abbreviation of a different length or a -dirty suffix does not read as a new commit.
func Same(a, b string) bool {
	a = strings.TrimSuffix(strings.TrimSpace(a), "-dirty")
	b = strings.TrimSuffix(strings.TrimSpace(b), "-dirty")
	if len(a) < 7 || len(b) < 7 {
		return false
	}
	return strings.EqualFold(a[:7], b[:7])
}

// Short is a hash cut to seven characters for display.
func Short(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// Snapshot is the last check, cached so opening several sessions asks the remote once an
// interval, and the last background update, so one that keeps failing is not retried on every
// session.
type Snapshot struct {
	CheckedAt   time.Time `json:"checkedAt"`
	Status      Status    `json:"status"`
	AttemptedAt time.Time `json:"attemptedAt,omitzero"`
}

// Fresh reports whether the snapshot was taken within maxAge.
func (s Snapshot) Fresh(maxAge time.Duration, now time.Time) bool {
	return !s.CheckedAt.IsZero() && now.Sub(s.CheckedAt) < maxAge
}

// SnapshotFile, LogFile and LockFile are the names inside the cache directory.
const (
	SnapshotFile = "self-update.json"
	LogFile      = "self-update.log"
	LockFile     = "self-update.lock"
)

// Load reads the snapshot in dir. A missing or corrupt one is the zero snapshot, which is never
// fresh, so the worst it costs is one check.
func Load(dir string) Snapshot {
	var s Snapshot
	b, err := os.ReadFile(filepath.Join(dir, SnapshotFile))
	if err != nil || json.Unmarshal(b, &s) != nil {
		return Snapshot{}
	}
	return s
}

// Save writes the snapshot through a temp file and a rename, so two sessions writing at once
// leave one whole file.
func Save(dir string, s Snapshot) error {
	if err := cacheDir(dir); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return fsx.WriteFile(filepath.Join(dir, SnapshotFile), append(b, '\n'), 0o600)
}

// ErrLocked is another update already running. Lock returns an error that errors.Is matches
// against it and whose message names the tool.
var ErrLocked = errors.New("another update is already running")

type lockedError struct{ name string }

func (e lockedError) Error() string        { return "another " + e.name + " update is already running" }
func (e lockedError) Is(target error) bool { return target == ErrLocked }

// Lock takes the update lock in dir and returns the function that releases it. `<tool> update`
// takes it, however it was started, so a background update from a session and one typed by
// hand never build and install over each other.
//
// The lock is a kernel lock on LockFile, held for the whole update and dropped by the kernel
// when the process exits, crash included, so it is never stale and a long build is never
// broken into. It does not wait: a second update reports ErrLocked at once.
func Lock(dir string) (func(), error) {
	if err := cacheDir(dir); err != nil {
		return nil, err
	}
	release, err := fsx.Lock(filepath.Join(dir, LockFile))
	if errors.Is(err, fsx.ErrLocked) {
		return nil, lockedError{name: tool.Name()}
	}
	if err != nil {
		return nil, err
	}
	return release, nil
}

// Locked reports whether an update holds the lock in dir now, without taking it. A background
// start asks first, so it does not open the shared log over a running update's output.
func Locked(dir string) bool {
	return fsx.Held(filepath.Join(dir, LockFile))
}

// cacheDir makes dir, 0700 when it is missing: the cache holds logs and the update lock, and
// nothing in it is anybody else's business. An existing directory is left as it is; one set
// through <PREFIX>_CACHE_DIR is the user's choice.
func cacheDir(dir string) error {
	return os.MkdirAll(dir, 0o700)
}
