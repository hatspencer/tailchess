// Package version reports which build this is: a short commit hash, "-dirty" when the build
// came from a modified tree, or "dev" when nothing is knowable; and beside it, for people, the
// release tag (Release) and the commit's date (BuildDate).
//
// Three sources, best first:
//
//  1. RecordFile beside the installed binary, written by the installer with the commit an
//     update cloned. It wins because the updater knows exactly what it built.
//  2. The stamp in Commit/Dirty, set with -ldflags by build.sh (with Version and Date).
//  3. The VCS metadata Go embeds in a plain `go build` from a checkout (debug.ReadBuildInfo).
//
// Comparison helpers (Matches, MatchesVersion) work on the shorter of two hashes, because
// `git ls-remote` answers with a full hash while the version is abbreviated.
//
//	fmt.Println(version.Current())        // "3f9c2a1" or "3f9c2a1-dirty" or "dev"
//	if !version.Matches(remoteHash) { ... } // an update is available
package version

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
)

// Commit is stamped at build time with
// -ldflags "-X tailchess/internal/kit/version.Commit=<hash>", by the tool's build.sh.
//
// Stamping makes the version travel with the binary, so a copy separated from its install
// tree still knows what it is.
var Commit string

// Dirty is set to "true" at build time when the working tree had uncommitted
// changes, so a locally built binary cannot be mistaken for a released one.
var Dirty string

// Version is the release this build is, stamped by build.sh from the newest v* tag reachable
// from the commit (`git describe --tags --abbrev=0`), or from <PREFIX>_VERSION. Empty for a
// build of an untagged history. It is a label for people; updates compare commits, never this.
var Version string

// Date is when the stamped commit was made, in UTC RFC 3339 ("2026-03-01T09:30:00Z"). The
// commit's date rather than the build's, so two builds of one commit are byte for byte the
// same binary, whoever builds them and whenever.
var Date string

var (
	once    sync.Once
	current string
)

// RecordFile is the file the installer writes beside the binary with the commit the
// install came from. It takes precedence over the stamped Commit.
//
// The two can legitimately differ. A build inside a container has no git, so the stamp is
// whatever the host passed in, or nothing at all; a build in a checkout with local changes
// stamps -dirty. The updater, though, knows exactly which commit it cloned and built, so it
// hands that to the installer, and the installer records it here. An install that trusted a
// missing or wrong stamp instead would report an update available forever.
//
// A binary separated from its install tree — a bare download, a build in a checkout —
// has no record beside it and falls back to the stamp, so it still knows what it is.
const RecordFile = ".version"

// Current is the version string: a short commit hash, with -dirty appended when the
// build came from a modified tree, or "dev" when neither is knowable.
func Current() string {
	once.Do(func() { current = resolve() })
	return current
}

func resolve() string {
	if v := recorded(); v != "" {
		return v
	}
	return Stamped()
}

// Stamped is the version compiled into this binary, ignoring any install record.
func Stamped() string {
	if Commit != "" {
		return decorate(Commit, Dirty == "true")
	}
	// Go embeds VCS metadata automatically for a build from a repository, so a plain
	// `go build` still produces a meaningful version without any ldflags.
	if info, ok := debug.ReadBuildInfo(); ok {
		var revision string
		var modified bool
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				revision = s.Value
			case "vcs.modified":
				modified = s.Value == "true"
			}
		}
		if revision != "" {
			return decorate(revision, modified)
		}
	}
	return "dev"
}

// Release is the stamped release label, "" when the build has none.
func Release() string { return Version }

// BuildDate is the date of the commit this binary was built from, "" when unknown: the stamp,
// else the commit time Go embeds in a plain `go build` from a checkout.
func BuildDate() string {
	if Date != "" {
		return Date
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.time" {
				return s.Value
			}
		}
	}
	return ""
}

// recorded reads RecordFile from the directory of the running binary, with any
// symlink resolved, because the entrypoint is normally reached through ~/.local/bin.
func recorded() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return ReadRecord(filepath.Dir(exe))
}

// ReadRecord returns the version recorded in dir, or "" when there is none or the
// content is not a version. A file someone edited into two lines, or into prose, is
// ignored rather than shown as the version.
func ReadRecord(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, RecordFile))
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(b))
	if v == "" || len(v) > 64 || strings.ContainsAny(v, " \t\r\n") {
		return ""
	}
	return v
}

func decorate(commit string, dirty bool) string {
	if len(commit) > 7 {
		commit = commit[:7]
	}
	if dirty {
		return commit + "-dirty"
	}
	return commit
}

// Matches reports whether a remote commit hash is the one this binary was built
// from. Comparison is on the shortest of the two, because git ls-remote returns a
// full hash while this reports an abbreviated one.
func Matches(remote string) bool { return MatchesVersion(Current(), remote) }

// MatchesVersion is Matches against an explicit local version, for a caller comparing an
// install record rather than the running binary. A -dirty build matches the commit it was
// built from: the tree is that commit with changes on top, and the caller says so.
func MatchesVersion(local, remote string) bool {
	local = strings.TrimSuffix(local, "-dirty")
	if local == "dev" || remote == "" {
		return false
	}
	n := min(len(local), len(remote))
	if n < 7 {
		return false
	}
	return strings.EqualFold(local[:n], remote[:n])
}
