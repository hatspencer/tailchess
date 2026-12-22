package install

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseUpdateArgs(t *testing.T) {
	for _, c := range []struct {
		args []string
		want UpdateOptions
		err  bool
	}{
		{nil, UpdateOptions{}, false},
		{[]string{"-f"}, UpdateOptions{Force: true}, false},
		{[]string{"-b", "feature/x"}, UpdateOptions{Branch: "feature/x", BranchSet: true}, false},
		{[]string{"--branch=feature/x"}, UpdateOptions{Branch: "feature/x", BranchSet: true}, false},
		{[]string{"-b", "main"}, UpdateOptions{BranchSet: true}, false},
		{[]string{"-b"}, UpdateOptions{}, true},
		{[]string{"-b", "-f"}, UpdateOptions{}, true},
		{[]string{"--branch= "}, UpdateOptions{}, true},
		{[]string{"--what"}, UpdateOptions{}, true},
		{[]string{"-c", "451fa65"}, UpdateOptions{Commit: "451fa65"}, false},
		{[]string{"--commit", "451FA65D0E"}, UpdateOptions{Commit: "451fa65d0e"}, false},
		{[]string{"--commit=" + full40}, UpdateOptions{Commit: full40}, false},
		{[]string{"-c", "451fa65", "-f"}, UpdateOptions{Commit: "451fa65", Force: true}, false},
		{[]string{"-c"}, UpdateOptions{}, true},
		{[]string{"-c", "-f"}, UpdateOptions{}, true},
		{[]string{"-c", "451fa6"}, UpdateOptions{}, true},
		{[]string{"-c", full40 + "a"}, UpdateOptions{}, true},
		{[]string{"-c", "main"}, UpdateOptions{}, true},
		{[]string{"-c", "451fa65~1"}, UpdateOptions{}, true},
		{[]string{"--commit="}, UpdateOptions{}, true},
		{[]string{"-c", "451fa65", "-b", "f/x"}, UpdateOptions{}, true},
		{[]string{"-b", "main", "--commit=451fa65"}, UpdateOptions{}, true},
	} {
		got, err := ParseUpdateArgs(c.args)
		if (err != nil) != c.err {
			t.Errorf("ParseUpdateArgs(%v) error = %v, want error %v", c.args, err, c.err)
			continue
		}
		if !c.err && got != c.want {
			t.Errorf("ParseUpdateArgs(%v) = %+v, want %+v", c.args, got, c.want)
		}
	}
}

const full40 = "451fa65d0e1c2b3a4f5e6d7c8b9a0f1e2d3c4b5a"

func TestTargetFollowsTheRecordUnlessTold(t *testing.T) {
	for _, c := range []struct {
		o        UpdateOptions
		recorded string
		pinned   string
		want     UpdateTarget
	}{
		{UpdateOptions{}, "", "", UpdateTarget{}},
		{UpdateOptions{}, "f/x", "", UpdateTarget{Branch: "f/x"}},
		{UpdateOptions{Force: true}, "f/x", "", UpdateTarget{Force: true}},
		{UpdateOptions{Branch: "f/y", BranchSet: true}, "f/x", "", UpdateTarget{Branch: "f/y", Force: true}},
		{UpdateOptions{BranchSet: true}, "f/x", "", UpdateTarget{Force: true}},
		// -c always reinstalls, forgets a followed branch, and moves a pin.
		{UpdateOptions{Commit: "451fa65"}, "f/x", "", UpdateTarget{Commit: "451fa65", Force: true}},
		{UpdateOptions{Commit: "abcdef1"}, "", full40, UpdateTarget{Commit: "abcdef1", Force: true}},
		// A plain update stays on the pin; -f and -b leave it.
		{UpdateOptions{}, "", full40, UpdateTarget{Commit: full40}},
		{UpdateOptions{Force: true}, "", full40, UpdateTarget{Force: true}},
		{UpdateOptions{Branch: "f/y", BranchSet: true}, "", full40, UpdateTarget{Branch: "f/y", Force: true}},
	} {
		if got := Target(c.o, c.recorded, c.pinned); got != c.want {
			t.Errorf("Target(%+v, %q, %q) = %+v, want %+v", c.o, c.recorded, c.pinned, got, c.want)
		}
	}
}

func TestAPlainUpdateOnThePinnedCommitHasNothingToDo(t *testing.T) {
	pinned := Target(UpdateOptions{}, "", full40)
	if !PinHolds(pinned, "451fa65") {
		t.Error("the pinned commit is installed: nothing to do")
	}
	if PinHolds(pinned, "abcdef1") || PinHolds(pinned, "451fa65-dirty") {
		t.Error("an install that is not the pinned commit should be rebuilt at it")
	}
	if PinHolds(Target(UpdateOptions{Commit: "451fa65"}, "", full40), "451fa65") {
		t.Error("-c always reinstalls")
	}
	if PinHolds(Target(UpdateOptions{}, "", ""), "451fa65") {
		t.Error("an install that is not pinned has no pin to hold")
	}
}

// -c takes a commit of the default branch only, found in a history clone by a short hash, and
// says which of the ways it can be wrong a hash is.
func TestResolveCommitTakesOnlyCommitsOfTheDefaultBranch(t *testing.T) {
	allowFileSubmodules(t)
	r := newGitRepo(t)
	old := r.commit("a.txt", "a\n", "one")
	tip := r.commit("a.txt", "b\n", "two")
	r.git("checkout", "-q", "-b", "feature/x")
	side := r.commit("a.txt", "c\n", "off main")
	r.git("checkout", "-q", "main")

	dir := filepath.Join(t.TempDir(), "clone")
	ctx := context.Background()
	if err := CloneHistoryContext(ctx, r.url(), dir); err != nil {
		t.Fatal(err)
	}
	full, err := ResolveCommit(ctx, dir, old)
	if err != nil || len(full) != 40 || !strings.HasPrefix(full, old) {
		t.Fatalf("an older commit of main: %q, %v", full, err)
	}
	if err := CheckoutContext(ctx, dir, full); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(b) != "a\n" {
		t.Errorf("the checkout is not the commit asked for: %q, %v", b, err)
	}
	// Going back, what's new lists what the older commit takes out.
	if n := ReadNews(dir, tip, old); !n.Back || len(n.Changes) != 1 || n.Changes[0].Subject != "two" {
		t.Errorf("news going back = %+v, want the one commit taken out", n)
	}
	for commit, want := range map[string]string{
		side:      "is not a commit of main",
		"7777777": "is not a commit of main",
	} {
		if _, err := ResolveCommit(ctx, dir, commit); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", commit, err, want)
		}
	}
}

func TestKnowsPinsReadsTheClonesInstaller(t *testing.T) {
	dir := t.TempDir()
	if KnowsPins(dir) {
		t.Error("an empty tree knows nothing")
	}
	src := filepath.Join(dir, "internal", "kit", "install")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(src, "install.go"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`var EnvInstallBranch = tool.Env("INSTALL_BRANCH")`)
	if KnowsPins(dir) {
		t.Error("an installer from before pins")
	}
	write(`var EnvInstallPin = tool.Env("INSTALL_PIN")`)
	if !KnowsPins(dir) {
		t.Error("an installer that reads the pin")
	}
}

// RemoveScratch is the reliability fix for the update wedge: the in-container build writes a Go
// module cache into the tree read-only (files 0444, dirs 0555), and a bare RemoveAll cannot
// unlink a file from a directory it cannot write.
func TestRemoveScratchClearsAReadOnlyCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission model")
	}
	tree := filepath.Join(t.TempDir(), "clone")
	cache := filepath.Join(tree, ".gocache", "mod", "example.com", "pkg@v1.0.0")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "go.mod"), []byte("module example.com/pkg\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cache, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := RemoveScratch(tree); err != nil {
		t.Fatalf("RemoveScratch left the read-only tree behind: %v", err)
	}
	if _, err := os.Stat(tree); !os.IsNotExist(err) {
		t.Errorf("tree still present after RemoveScratch: stat err = %v", err)
	}
}

func TestRemoveScratchOnAbsentPathIsFine(t *testing.T) {
	if err := RemoveScratch(filepath.Join(t.TempDir(), "never-made")); err != nil {
		t.Errorf("RemoveScratch on an absent path errored: %v", err)
	}
	if err := RemoveScratch(""); err != nil {
		t.Errorf("RemoveScratch on an empty path errored: %v", err)
	}
}

// The scratch directory must sit under $HOME, because the container engines that share only
// $HOME with their VM cannot mount a clone from anywhere else, and be unique per run.
func TestScratchDirIsUniqueUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a, err := ScratchDir()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ScratchDir()
	defer func() { _ = RemoveScratch(a) }()
	defer func() { _ = RemoveScratch(b) }()
	if !strings.HasPrefix(a, filepath.Join(home, ".cache", "tchess-update-")) {
		t.Errorf("ScratchDir = %q, not ~/.cache/tchess-update-*", a)
	}
	if a == b {
		t.Error("two updates share a scratch directory")
	}
}

func TestHelpNamesTheContract(t *testing.T) {
	Configure(Options{Surface: "tchess shell", AutoupdateSwitch: "tchess config set autoupdate off"})
	defer Configure(Options{})
	text := strings.Join(UpdateDetails(), "\n")
	for _, want := range []string{"container", "lock", "tchess shell", "tchess config set autoupdate off", "submodule", "TCHESS_REPO", "update -c", ".pin"} {
		if !strings.Contains(text, want) {
			t.Errorf("update help does not mention %q", want)
		}
	}
	Configure(Options{Surface: "tchess shell"})
	if text := strings.Join(UpdateDetails(), "\n"); strings.Contains(text, "autoupdate off") {
		t.Errorf("with no switch configured, the help still names one:\n%s", text)
	}
	if !strings.Contains(strings.Join(InstallDetails(), "\n"), "TCHESS_PREFIX") {
		t.Error("install help does not name the prefix override")
	}
}

// A followed branch the remote no longer has is told apart from a remote that does not answer,
// so the update can say "return to the default branch" instead of a bare clone failure.
func TestBranchGoneOnlyWhenTheRemoteAnswers(t *testing.T) {
	allowFileSubmodules(t)
	r := newGitRepo(t)
	r.commit("a.txt", "a\n", "one")
	r.git("branch", "feature/x")
	ctx := context.Background()
	if branchGone(ctx, r.url(), "feature/x") {
		t.Error("an existing branch reads as gone")
	}
	if !branchGone(ctx, r.url(), "feature/merged") {
		t.Error("a missing branch does not read as gone")
	}
	if branchGone(ctx, "file://"+filepath.Join(t.TempDir(), "nowhere"), "feature/x") {
		t.Error("an unreachable remote reads as a gone branch")
	}
}
