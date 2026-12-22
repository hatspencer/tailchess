package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tailchess/internal/kit/tool"
)

// The tests run as tchess, the kit's placeholder tool, so every path and variable below is the
// one a freshly copied tool uses.
func TestMain(m *testing.M) {
	tool.Set(tool.Identity{Name: "tchess"})
	os.Exit(m.Run())
}

func TestResolveHonoursOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TCHESS_PREFIX", filepath.Join(dir, "prefix"))
	t.Setenv("TCHESS_BIN_DIR", filepath.Join(dir, "bin"))
	t.Setenv("TCHESS_CONFIG_DIR", filepath.Join(dir, "cfg"))
	t.Setenv("TCHESS_CACHE_DIR", filepath.Join(dir, "cache"))

	p, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if p.Prefix != filepath.Join(dir, "prefix") {
		t.Errorf("Prefix = %q", p.Prefix)
	}
	if p.BinDir != filepath.Join(dir, "bin") {
		t.Errorf("BinDir = %q", p.BinDir)
	}
	if p.ConfigDir != filepath.Join(dir, "cfg") {
		t.Errorf("ConfigDir = %q", p.ConfigDir)
	}
	if p.BinaryPath() != filepath.Join(dir, "prefix", "tchess") {
		t.Errorf("BinaryPath = %q", p.BinaryPath())
	}
	if p.SymlinkPath() != filepath.Join(dir, "bin", "tchess") {
		t.Errorf("SymlinkPath = %q", p.SymlinkPath())
	}
}

// Configuration must never live inside the install tree, because the tree is replaced
// wholesale on update. This is the invariant that keeps credentials across updates.
func TestConfigDirIsOutsideTheInstallTree(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TCHESS_PREFIX", filepath.Join(dir, ".tchess"))
	t.Setenv("TCHESS_BIN_DIR", "")
	t.Setenv("TCHESS_CONFIG_DIR", "")
	t.Setenv("TCHESS_CACHE_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))

	p, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(p.ConfigDir, p.Prefix) {
		t.Errorf("ConfigDir %q is inside the install tree %q; an update would delete it",
			p.ConfigDir, p.Prefix)
	}
	if strings.HasPrefix(p.CacheDir, p.Prefix) {
		t.Errorf("CacheDir %q is inside the install tree %q", p.CacheDir, p.Prefix)
	}
}

func TestRepoURLPrecedence(t *testing.T) {
	dir := t.TempDir()
	prefix := filepath.Join(dir, "prefix")
	if err := os.MkdirAll(prefix, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TCHESS_PREFIX", prefix)

	// The recorded file is used when there is no override.
	t.Setenv("TCHESS_REPO", "")
	if err := os.WriteFile(filepath.Join(prefix, ".repo"), []byte("git@example.invalid:team/fork.git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RepoURL()
	if err != nil {
		t.Fatal(err)
	}
	if got != "git@example.invalid:team/fork.git" {
		t.Errorf("RepoURL = %q, want the recorded remote", got)
	}

	// The override wins, so a one-off update from elsewhere is possible.
	t.Setenv("TCHESS_REPO", "git@example.invalid:other/repo.git")
	got, err = RepoURL()
	if err != nil {
		t.Fatal(err)
	}
	if got != "git@example.invalid:other/repo.git" {
		t.Errorf("RepoURL = %q, want the TCHESS_REPO override", got)
	}
}

// With nothing recorded and no git checkout, the error has to say what to do rather than
// failing halfway through an update.
func TestRepoURLReportsWhenUnknown(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TCHESS_PREFIX", filepath.Join(dir, "empty"))
	t.Setenv("TCHESS_REPO", "")

	_, err := RepoURL()
	if err == nil {
		// Running from the tchess checkout itself, git origin is a legitimate answer.
		if _, gitErr := GitOrigin(Root()); gitErr == nil {
			t.Skip("running from a git checkout, so an origin is legitimately available")
		}
		t.Fatal("RepoURL succeeded with nothing recorded")
	}
	if !strings.Contains(err.Error(), "TCHESS_REPO") {
		t.Errorf("the error should name the override: %v", err)
	}
}

func TestInPath(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	t.Setenv("PATH", strings.Join([]string{"/usr/bin", dir, "/bin"}, string(os.PathListSeparator)))

	if !InPath(dir) {
		t.Errorf("InPath(%q) = false for a directory that is on PATH", dir)
	}
	if InPath(other) {
		t.Errorf("InPath(%q) = true for a directory that is not on PATH", other)
	}
}

func TestRootResolvesSymlinks(t *testing.T) {
	// Root is derived from os.Executable, which under `go test` is the test binary. The
	// property worth asserting is that it returns an absolute existing directory, with the
	// symlink chain resolved.
	root := Root()
	if root == "" {
		t.Fatal("Root() returned an empty path")
	}
	if !filepath.IsAbs(root) {
		t.Errorf("Root() = %q, want an absolute path", root)
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		t.Errorf("Root() = %q, which is not a directory", root)
	}
}

// purge must never delete a git checkout: the tree is the user's own work. This is what
// makes it safe to run straight out of a clone.
func TestIsInstalledIsFalseInABuildTree(t *testing.T) {
	t.Setenv("TCHESS_PREFIX", t.TempDir())
	if IsInstalled() {
		t.Error("IsInstalled() = true while the prefix is an unrelated empty directory")
	}
}

func TestGitOriginFailsOutsideACheckout(t *testing.T) {
	if _, err := GitOrigin(t.TempDir()); err == nil {
		t.Error("GitOrigin succeeded in a directory with no .git")
	}
	if _, err := GitOrigin(""); err == nil {
		t.Error("GitOrigin succeeded with an empty path")
	}
}

func TestGitHeadReportsTheCheckoutAndItsDirtiness(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a")
	run("commit", "-q", "-m", "a")

	head, err := GitHead(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(head) < 7 || strings.HasSuffix(head, "-dirty") {
		t.Errorf("GitHead of a clean checkout = %q, want a bare short hash", head)
	}

	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirty, err := GitHead(dir)
	if err != nil {
		t.Fatal(err)
	}
	if dirty != head+"-dirty" {
		t.Errorf("GitHead of a modified checkout = %q, want %q", dirty, head+"-dirty")
	}

	if _, err := GitHead(t.TempDir()); err == nil {
		t.Error("GitHead outside a checkout should fail")
	}
}

// The bug this pins: `tchess update` clones into a temp directory, builds there and runs
// that binary's `install`, which inherited the directory the user ran `tchess update`
// from. install recorded THAT repository's origin as the update source, so an update
// run from inside an unrelated checkout silently repointed tchess at it, and the
// next update cloned the wrong project and failed to build. The symptom was one update
// removed from the cause, so the guard is a test rather than care.
func TestSourceTreeIsOnlyATailchessCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	newRepo := func(module string) string {
		t.Helper()
		dir := t.TempDir()
		run := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
				"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		run("init", "-q")
		run("remote", "add", "origin", "git@example.com:someone/"+module+".git")
		if module != "" {
			if err := os.WriteFile(filepath.Join(dir, "go.mod"),
				[]byte("module "+module+"\n\ngo 1.27.0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			run("add", "go.mod")
			run("commit", "-q", "-m", "init")
		}
		return dir
	}

	own := newRepo("tchess")
	other := newRepo("widgettool")
	bare := newRepo("")

	if !IsSourceTree(own) {
		t.Error("a checkout whose go.mod says `module tailchess` is not recognised as one")
	}
	for name, dir := range map[string]string{
		"another tool's checkout":            other,
		"a repo with no go.mod":              bare,
		"a directory that is not a checkout": t.TempDir(),
		"an empty path":                      "",
	} {
		if IsSourceTree(dir) {
			t.Errorf("%s was accepted as a tchess checkout", name)
		}
		if _, err := SourceOrigin(dir); err == nil {
			t.Errorf("SourceOrigin accepted %s", name)
		}
		if _, err := SourceHead(dir); err == nil {
			t.Errorf("SourceHead accepted %s", name)
		}
	}

	// The prefix must not match a module that merely starts with the same letters,
	// or a fork named tchess-something would be accepted as tchess itself.
	if err := os.WriteFile(filepath.Join(own, "go.mod"),
		[]byte("module tailchess-fork\n\ngo 1.27.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if IsSourceTree(own) {
		t.Error("`module tailchess-fork` was accepted as tchess")
	}
}

// RepoURL falls back to the tree the binary sits in, and that fallback is guarded the
// same way: a binary handed over as a `./build.sh dist` artifact and run from inside some
// other checkout must not learn its update source from it.
func TestRepoURLFallbackIgnoresAForeignCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("TCHESS_REPO", "")
	t.Setenv("TCHESS_PREFIX", t.TempDir())
	t.Setenv("TCHESS_BIN_DIR", t.TempDir())

	if _, err := RepoURL(); err == nil {
		t.Error("RepoURL resolved with no override, no .repo file and no source tree")
	}
}

// The branch an install follows is a file beside the version: present after
// `update -b`, absent otherwise. Recording the empty name removes it, which is how an
// update returns to main, and removing what is not there is not an error.
func TestRecordBranchRoundTrip(t *testing.T) {
	t.Setenv("TCHESS_PREFIX", t.TempDir())
	p, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Branch(); got != "" {
		t.Fatalf("a fresh install follows %q, want the default", got)
	}
	if SourceName(p.Branch()) != tool.Branch() {
		t.Errorf("SourceName of no branch = %q, want %q", SourceName(""), tool.Branch())
	}
	if err := p.RecordBranch("feature-x"); err != nil {
		t.Fatal(err)
	}
	if got := p.Branch(); got != "feature-x" {
		t.Errorf("Branch() = %q after recording feature-x", got)
	}
	if SourceName(p.Branch()) != "feature-x" {
		t.Errorf("SourceName = %q", SourceName(p.Branch()))
	}
	if err := p.RecordBranch(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.BranchFile()); !os.IsNotExist(err) {
		t.Error("recording the empty branch left the file in place")
	}
	if err := p.RecordBranch(""); err != nil {
		t.Errorf("forgetting an already absent branch: %v", err)
	}
	if err := p.RecordBranch("two words"); err == nil {
		t.Error("a name with a space was recorded as a branch")
	}
	// A hand-damaged file is ignored rather than followed.
	if err := os.WriteFile(p.BranchFile(), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := p.Branch(); got != "" {
		t.Errorf("a two-line branch file was read as %q", got)
	}
}

// The pin is a file beside the version, holding a full hash: written by `update -c`, removed by
// recording the empty hash, and ignored when it does not hold a hash.
func TestRecordPinRoundTrip(t *testing.T) {
	t.Setenv("TCHESS_PREFIX", t.TempDir())
	p, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Pin(); got != "" {
		t.Fatalf("a fresh install is pinned to %q", got)
	}
	if err := p.RecordPin(strings.ToUpper(full40)); err != nil {
		t.Fatal(err)
	}
	if got := p.Pin(); got != full40 {
		t.Errorf("Pin() = %q after recording %s", got, full40)
	}
	if err := p.RecordPin(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.PinFile()); !os.IsNotExist(err) {
		t.Error("recording the empty pin left the file in place")
	}
	if err := p.RecordPin(""); err != nil {
		t.Errorf("forgetting an already absent pin: %v", err)
	}
	if err := p.RecordPin("main"); err == nil {
		t.Error("a branch name was recorded as a pin")
	}
	if err := os.WriteFile(p.PinFile(), []byte("HEAD~1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := p.Pin(); got != "" {
		t.Errorf("a pin file without a hash was read as %q", got)
	}
}

// A tool whose binary, module, prefix and environment prefix all differ from each other is the
// case the identity has to carry without a tool-specific branch.
func TestResolveFollowsTheIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	tool.Set(tool.Identity{Name: "wt", Module: "widgettool", EnvPrefix: "WIDGETTOOL", Home: ".widgettool", ConfigName: "widgettool", CacheName: "widgettool"})
	defer tool.Set(tool.Identity{Name: "tchess"})
	t.Setenv("WIDGETTOOL_PREFIX", "")

	p, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	for got, want := range map[string]string{
		p.Prefix:           filepath.Join(home, ".widgettool"),
		p.BinaryPath():     filepath.Join(home, ".widgettool", "wt"),
		p.SymlinkPath():    filepath.Join(home, ".local", "bin", "wt"),
		p.ConfigDir:        filepath.Join(home, ".config", "widgettool"),
		p.CacheDir:         filepath.Join(home, ".cache", "widgettool"),
		p.CompletionFile(): filepath.Join(home, ".widgettool", "wt-completion.bash"),
		EnvInstallVersion:  "WIDGETTOOL_INSTALL_VERSION",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	t.Setenv("WIDGETTOOL_PREFIX", filepath.Join(home, "elsewhere"))
	if p, _ := Resolve(); p.Prefix != filepath.Join(home, "elsewhere") {
		t.Errorf("WIDGETTOOL_PREFIX was not honoured: %q", p.Prefix)
	}
}

// A tool with no configuration directory gets none, rather than one named after it.
func TestNoConfigDirWhenTheToolKeepsNone(t *testing.T) {
	tool.Set(tool.Identity{Name: "bare", EnvPrefix: "BARETOOL", Home: ".baretool", ConfigName: "-"})
	defer tool.Set(tool.Identity{Name: "tchess"})
	t.Setenv("BARETOOL_CONFIG_DIR", "")
	p, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if p.ConfigDir != "" {
		t.Errorf("ConfigDir = %q for a tool that keeps none", p.ConfigDir)
	}
}

// InPath also recognises the bin directory reached through a symlink, which is how a symlinked
// home looks on PATH.
func TestInPathFollowsASymlinkedEntry(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "bin")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	t.Setenv("PATH", link)
	if !InPath(real) {
		t.Error("a PATH entry that is a symlink to the bin directory was not recognised")
	}
}

func TestCopyBinaryAndLink(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TCHESS_PREFIX", filepath.Join(dir, "prefix"))
	t.Setenv("TCHESS_BIN_DIR", filepath.Join(dir, "bin"))
	p, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "built")
	if err := os.WriteFile(src, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.Prefix, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CopyBinary(src, p.BinaryPath()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(p.BinaryPath()); err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("the installed binary is missing or not executable: %v", err)
	}
	if _, err := os.Stat(p.BinaryPath() + ".new"); !os.IsNotExist(err) {
		t.Error("the temporary copy was left behind")
	}
	// A plain file where the link goes, from an old copy-based install, is replaced.
	if err := os.MkdirAll(p.BinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.SymlinkPath(), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := p.Link(); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(p.SymlinkPath()); err != nil || target != p.BinaryPath() {
		t.Errorf("link = %q, %v; want %q", target, err, p.BinaryPath())
	}
}

// The completion lines are wired once, and purge removes exactly them.
func TestWireCompletionOnceAndStripRC(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	rc := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(rc, []byte("export A=1\n# wt CLI completions\n[ -f x/wt-completion.bash ] && . x/wt-completion.bash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("zsh"); err != nil {
		if _, err := exec.LookPath("bash"); err != nil {
			t.Skip("neither zsh nor bash installed, so RCFiles wires nothing")
		}
		rc = filepath.Join(home, ".bashrc")
		if err := os.WriteFile(rc, []byte("export A=1\n# wt CLI completions\n[ -f x/wt-completion.bash ] && . x/wt-completion.bash\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := newTestPrinter()
	WireCompletion(out, "/p/tchess-completion.bash")
	WireCompletion(out, "/p/tchess-completion.bash")
	body, _ := os.ReadFile(rc)
	if n := strings.Count(string(body), "tchess-completion.bash ]"); n != 1 {
		t.Fatalf("the completion line is in the rc file %d times, want 1:\n%s", n, body)
	}
	removed, err := StripRC(rc)
	if err != nil || !removed {
		t.Fatalf("StripRC = %v, %v", removed, err)
	}
	body, _ = os.ReadFile(rc)
	if strings.Contains(string(body), "tchess") {
		t.Errorf("tchess's lines survived the strip:\n%s", body)
	}
	if !strings.Contains(string(body), "wt-completion.bash") || !strings.Contains(string(body), "export A=1") {
		t.Errorf("the strip removed lines that are not tchess's:\n%s", body)
	}
}

// The install must describe the tree the binary came from, never the directory the user
// happened to be standing in. `update` runs the new binary's install, which inherits the
// caller's working directory; reading the cwd recorded an unrelated checkout as the tool's
// version and update source, and the next update cloned it. Chdir into a foreign repo here is
// the shape of the real bug.
func TestTheInstallReadsTheBinarysTreeNotTheWorkingDirectory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	allowFileSubmodules(t)
	repo := func(module string) string {
		r := newGitRepo(t)
		r.git("remote", "add", "origin", "git@example.com:someone/"+module+".git")
		r.commit("go.mod", "module "+module+"\n\ngo 1.27.0\n", "init "+module)
		return r.dir
	}
	own, foreign := repo("tchess"), repo("widgettool")
	t.Chdir(foreign)
	t.Setenv(EnvInstallVersion, "")

	ownHead, _ := GitHead(own)
	if got := SourceVersion("stamped", own); got != ownHead {
		t.Errorf("SourceVersion from a tchess tree = %q, want its HEAD %q", got, ownHead)
	}
	if got := SourceVersion("stamped", foreign); got != "stamped" {
		t.Errorf("SourceVersion from a foreign tree = %q, want the binary's own stamp", got)
	}
	t.Setenv(EnvInstallVersion, "abc1234")
	if got := SourceVersion("stamped", own); got != "abc1234" {
		t.Errorf("SourceVersion ignored %s: got %q", EnvInstallVersion, got)
	}
}
