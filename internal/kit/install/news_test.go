package install

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/kit/ui"
)

func TestBaseCommitStripsDirtyAndRefusesNonHashes(t *testing.T) {
	for in, want := range map[string]string{
		"abc1234":       "abc1234",
		"ABC1234-dirty": "abc1234",
		" abc1234\n":    "abc1234",
		"dev":           "",
		"abc":           "",
		"":              "",
		"main":          "",
		"zzz1234":       "",
	} {
		if got := BaseCommit(in); got != want {
			t.Errorf("BaseCommit(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseLogKeepsHashAndSubjectAndSkipsJunk(t *testing.T) {
	out := "def5678\x1ffeat(x): add a thing\n\nnot a log line\nabc1234\x1f fix: tabs\tstay \n"
	got := ParseLog(out)
	if len(got) != 2 || got[0] != (Change{"def5678", "feat(x): add a thing"}) || got[1] != (Change{"abc1234", "fix: tabs\tstay"}) {
		t.Fatalf("got %#v", got)
	}
}

func TestClipShortensLongSubjectsInRunes(t *testing.T) {
	long := strings.Repeat("ä", newsSubjectWidth+10)
	got := clip(long, newsSubjectWidth)
	if !strings.HasSuffix(got, "...") || len([]rune(got)) != newsSubjectWidth {
		t.Errorf("got %d runes: %q", len([]rune(got)), got)
	}
	if clip("short", newsSubjectWidth) != "short" {
		t.Error("a short subject must be left alone")
	}
}

func TestHeadlineSaysWhatTheListIs(t *testing.T) {
	one := []Change{{"def5678", "x"}}
	cases := []struct {
		n    News
		want string
	}{
		{News{From: "abc1234", To: "def5678", Found: true, Changes: one}, "what's new  abc1234 → def5678  (1 commit)"},
		{News{From: "abc1234", To: "abc1234", Found: true}, ""},
		{News{From: "abc1234", To: "def5678", Changes: one}, "latest on main  (abc1234 is not in the last 200 commits)"},
		{News{To: "def5678", Changes: one}, "latest on main"},
		{News{From: "abc1234", To: "def5678"}, ""},
		{News{From: "def5678", To: "abc1234", Found: true, Back: true, Changes: one}, "went back  def5678 → abc1234, taking out 1 commit"},
	}
	for _, c := range cases {
		if got := c.n.Headline("→", "main"); got != c.want {
			t.Errorf("Headline(%+v) = %q, want %q", c.n, got, c.want)
		}
	}
}

func TestShownCapsTheListAndCountsTheRest(t *testing.T) {
	n := News{Changes: make([]Change, NewsShown+4)}
	list, more := n.Shown()
	if len(list) != NewsShown || more != 4 {
		t.Errorf("got %d shown, %d more", len(list), more)
	}
	n.Changes = n.Changes[:3]
	if list, more := n.Shown(); len(list) != 3 || more != 0 {
		t.Errorf("got %d shown, %d more", len(list), more)
	}
}

func TestBumpHeadlineNamesTagsWhenThereAreSome(t *testing.T) {
	for _, c := range []struct {
		b    Bump
		want string
	}{
		{Bump{Path: "third_party/kit", From: "1111111", To: "2222222", FromTag: "v0.1.0", ToTag: "v0.2.0", Changes: make([]Change, 3)}, "kit  v0.1.0 → v0.2.0  (3 commits)"},
		{Bump{Path: "third_party/kit", From: "1111111", To: "2222222"}, "kit  1111111 → 2222222"},
		{Bump{Path: "third_party/kit", To: "2222222", ToTag: "v0.1.0", Added: true}, "kit  added at v0.1.0"},
	} {
		if got := c.b.Headline("→"); got != c.want {
			t.Errorf("Headline = %q, want %q", got, c.want)
		}
	}
}

// gitRepo is a throwaway repository with an identity, and git allowed to use file:// URLs for
// submodules, which git refuses by default since 2.38.
type gitRepo struct {
	t   *testing.T
	dir string
}

func allowFileSubmodules(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "protocol.file.allow")
	t.Setenv("GIT_CONFIG_VALUE_0", "always")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
}

func newGitRepo(t *testing.T) *gitRepo {
	t.Helper()
	r := &gitRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	return r
}

func (r *gitRepo) git(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", r.dir}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *gitRepo) commit(file, body, subject string) string {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, file), []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", file)
	r.git("commit", "-q", "-m", subject)
	return r.git("rev-parse", "--short", "HEAD")
}

func (r *gitRepo) url() string { return "file://" + r.dir }

// The whole path a tool's update takes with the kit as a submodule: a shallow clone, the
// shallow submodule checkout, and a what's new that reports the kit's tag bump and its commits.
func TestReadNewsReportsASubmoduleBump(t *testing.T) {
	allowFileSubmodules(t)
	kit := newGitRepo(t)
	kit.commit("a.go", "package a\n", "feat(ui): the first kit")
	kit.git("tag", "-a", "v0.1.0", "-m", "v0.1.0")
	kit.commit("b.go", "package a\n", "feat(install): submodules")
	kit.commit("c.go", "package a\n", "fix(ui): contrast")
	kit.git("tag", "v0.2.0")

	app := newGitRepo(t)
	app.commit("main.go", "package main\n", "feat: the tool")
	app.git("submodule", "add", "-q", kit.url(), "third_party/kit")
	app.git("-C", "third_party/kit", "checkout", "-q", "v0.1.0")
	app.git("add", "third_party/kit")
	app.git("commit", "-q", "-m", "chore: the kit at v0.1.0")
	installed := app.git("rev-parse", "--short", "HEAD")
	app.git("-C", "third_party/kit", "checkout", "-q", "v0.2.0")
	app.git("add", "third_party/kit")
	app.git("commit", "-q", "-m", "chore: the kit at v0.2.0")
	app.commit("main.go", "package main\n\n", "feat: a command")

	clone := filepath.Join(t.TempDir(), "clone")
	if err := Clone(app.url(), "", clone); err != nil {
		t.Fatal(err)
	}
	if err := InitSubmodules(clone); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(clone, "third_party", "kit", "c.go")); err != nil {
		t.Fatal("the submodule was not checked out at its pinned commit")
	}

	to, _ := shortHead(clone)
	n := ReadNews(clone, installed, to)
	if !n.Found || len(n.Changes) != 2 {
		t.Fatalf("news = %+v, want the two commits after the install", n)
	}
	if len(n.Bumps) != 1 {
		t.Fatalf("bumps = %+v, want the kit", n.Bumps)
	}
	b := n.Bumps[0]
	if b.FromTag != "v0.1.0" || b.ToTag != "v0.2.0" || len(b.Changes) != 2 {
		t.Fatalf("bump = %+v, want v0.1.0 → v0.2.0 with two commits", b)
	}

	var buf bytes.Buffer
	PrintNews(ui.New(&buf), n, "main")
	for _, want := range []string{"what's new", "kit  v0.1.0 → v0.2.0  (2 commits)", "fix(ui): contrast"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("the report lacks %q:\n%s", want, buf.String())
		}
	}
}

func TestInitSubmodulesIsANoOpWithoutGitmodules(t *testing.T) {
	if err := InitSubmodules(t.TempDir()); err != nil {
		t.Fatalf("a tree with no submodules failed: %v", err)
	}
}
