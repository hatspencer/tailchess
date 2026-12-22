package menu

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"tailchess/internal/kit/install"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/version"
	"tailchess/internal/plain"
)

// Commit is one line of the changelog.
type Commit struct {
	Hash, Date, Subject string
}

// Changelog is the latest commits on the branch that updates follow.
type Changelog struct {
	Source  string // the branch
	Commits []Commit
	// Local is the index of the commit that this build is, or -1 when it is not among them.
	Local int
}

// changelogDepth is how many commits the changelog reads.
const changelogDepth = 40

// ReadChangelog asks the source repository for its latest commits. A bare clone without files
// is sufficient, in a temporary directory that is gone when the log is read.
func ReadChangelog(ctx context.Context) (Changelog, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return Changelog{}, errors.New("git is not installed, and the changelog is read with it")
	}
	repo, err := install.RepoURL()
	if err != nil {
		return Changelog{}, err
	}
	if repo == "" {
		return Changelog{}, errors.New("no source repository is recorded")
	}
	branch := ""
	if p, err := install.Resolve(); err == nil {
		branch = p.Branch()
	}
	dir, err := os.MkdirTemp("", "tchess-changelog-*")
	if err != nil {
		return Changelog{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	args := []string{"clone", "--quiet", "--bare", "--filter=blob:none", "--single-branch",
		"--depth", strconv.Itoa(changelogDepth)}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	if _, err := git(ctx, append(args, "--", repo, dir)...); err != nil {
		return Changelog{}, err
	}
	out, err := git(ctx, "-C", dir, "log", "--no-merges", "--format=%h%x1f%cs%x1f%s")
	if err != nil {
		return Changelog{}, err
	}
	return parseChangelog(install.SourceName(branch), out, version.Current()), nil
}

// git runs git without a prompt: it runs behind a full screen, where a question for a password
// has nothing to say what asked it. The error is git's last line.
func git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -oBatchMode=yes -oConnectTimeout=5")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err == nil {
		return string(out), nil
	}
	if ctx.Err() != nil {
		return "", errors.New("the source repository does not answer")
	}
	lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	if last := plain.Line(strings.TrimPrefix(lines[len(lines)-1], "fatal: ")); last != "" {
		return "", errors.New(last)
	}
	return "", err
}

// parseChangelog reads the lines of git log. A subject is anybody's text, so each field is
// cleaned here.
func parseChangelog(source, log, local string) Changelog {
	c := Changelog{Source: source, Local: -1}
	for _, line := range strings.Split(log, "\n") {
		f := strings.SplitN(line, "\x1f", 3)
		if len(f) != 3 || plain.Line(f[0]) == "" {
			continue
		}
		hash := plain.Line(f[0])
		if c.Local < 0 && selfcheck.Same(hash, local) {
			c.Local = len(c.Commits)
		}
		c.Commits = append(c.Commits, Commit{Hash: hash, Date: plain.Line(f[1]), Subject: plain.Line(f[2])})
	}
	return c
}
