package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"tailchess/internal/kit/fsx"
	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/release"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
	"tailchess/internal/kit/version"
)

// UpdateOptions is what `<tool> update`'s flags asked for.
type UpdateOptions struct {
	Force bool
	// Branch is the -b value; BranchSet tells "-b was given" from "-b was not", since the two
	// cases mean different things when a branch is already recorded.
	Branch    string
	BranchSet bool
	// Commit is the -c value in lower case: a commit of the default branch to install and pin
	// the install to, "" for none.
	Commit string
}

// ParseUpdateArgs reads -f/--force, -b/--branch NAME and -c/--commit HASH. -b and -c take their
// value as the next word or after an equals sign, and need one: a bare -b is an error rather
// than a silent main. -c takes a hash only, never a ref, and does not go with -b.
func ParseUpdateArgs(args []string) (UpdateOptions, error) {
	var o UpdateOptions
	name := tool.Name()
	commitSet := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-f" || a == "--force":
			o.Force = true
		case a == "-b" || a == "--branch":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return o, fmt.Errorf("%s needs a branch name  (try: %s update --help)", a, name)
			}
			i++
			o.Branch, o.BranchSet = args[i], true
		case strings.HasPrefix(a, "--branch="):
			o.Branch, o.BranchSet = strings.TrimPrefix(a, "--branch="), true
		case a == "-c" || a == "--commit":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return o, fmt.Errorf("%s needs a commit hash  (try: %s update --help)", a, name)
			}
			i++
			o.Commit, commitSet = args[i], true
		case strings.HasPrefix(a, "--commit="):
			o.Commit, commitSet = strings.TrimPrefix(a, "--commit="), true
		default:
			return o, fmt.Errorf("unknown argument: %s  (try: %s update --help)", a, name)
		}
	}
	if commitSet {
		o.Commit = strings.ToLower(strings.TrimSpace(o.Commit))
		if !IsCommitHash(o.Commit) {
			return o, fmt.Errorf("%q is not a commit hash: give 7 to 40 hex digits of a commit of %s", o.Commit, tool.Branch())
		}
		if o.BranchSet {
			return o, fmt.Errorf("-c and -b do not go together: -c names a commit of %s", tool.Branch())
		}
	}
	if o.BranchSet {
		o.Branch = strings.TrimSpace(o.Branch)
		if o.Branch == "" || strings.ContainsAny(o.Branch, " \t\r\n") {
			return o, fmt.Errorf("%q is not a branch name", o.Branch)
		}
		if o.Branch == tool.Branch() {
			// Asking for main by name is asking for the default: nothing to remember.
			o.Branch = ""
		}
	}
	return o, nil
}

// UpdateTarget is what an update builds: a branch's tip, or one commit of the default branch
// to pin the install to.
type UpdateTarget struct {
	Branch string // "" is the default branch
	Commit string // a commit of the default branch, as given or as pinned; "" builds a tip
	Force  bool   // reinstall even when the build is already installed
}

// Target decides what to clone, given the flags, the branch the install follows and the commit
// it is pinned to, and whether to force the reinstall.
//
// -c names a commit and always reinstalls, moving any pin and forgetting a followed branch. -b
// names a branch and always reinstalls: someone asking for a branch wants that branch's build,
// whatever is installed. -f alone returns to main, forgetting a recorded branch. -b and -f both
// remove a pin. No flag follows the record: the pinned commit when there is one, else the
// followed branch, so an install stays where it was put until told otherwise.
func Target(o UpdateOptions, recorded, pinned string) UpdateTarget {
	switch {
	case o.Commit != "":
		return UpdateTarget{Commit: o.Commit, Force: true}
	case o.BranchSet:
		return UpdateTarget{Branch: o.Branch, Force: true}
	case o.Force:
		return UpdateTarget{Force: true}
	case pinned != "":
		return UpdateTarget{Commit: pinned}
	default:
		return UpdateTarget{Branch: recorded}
	}
}

// PinHolds reports whether a plain update has nothing to do because the install is the commit
// it is pinned to. It needs no network, lock or engine, so a pinned install says so at once. A
// -dirty build is not the pinned commit, so it is rebuilt at it.
func PinHolds(t UpdateTarget, installed string) bool {
	return t.Commit != "" && !t.Force && !strings.HasSuffix(installed, "-dirty") &&
		version.MatchesVersion(installed, t.Commit)
}

// UpdateDetails is the help body of `<tool> update`, the same text for every tool.
func UpdateDetails() []string {
	name, o := tool.Name(), current()
	id := tool.Get()
	b := tool.Branch()
	lines := []string{
		name + " update                update if the branch this install follows has moved on",
		name + " update -f             rebuild and reinstall from " + b + ", even if already up to date",
		name + " update -b <branch>    install that branch, and keep following it",
		name + " update -c <commit>    install that commit of " + b + ", and stay pinned to it",
		"",
		"It shallow-clones the tool's repository into a unique ~/.cache/" + name + "-update-*,",
		"checks out its submodules shallowly, builds the clone with the clone's own build.sh,",
		"and runs the freshly built binary's own install, so an update also picks up changes",
		"to the installer itself. The scratch tree is removed afterwards.",
		"",
		"Normally the clone is of " + b + ". -b clones a branch instead, to try a change before it",
		"is merged, and remembers it in ~/" + id.Home + "/.branch: from then on a plain",
		"'" + name + " update' follows that branch and '" + name + " version' compares against it.",
		"-b always reinstalls. '" + name + " update -f' returns to " + b + " and forgets the branch.",
		"",
		"-c installs one commit of " + b + ", older or newer than this one (7 to 40 hex digits,",
		"never a branch or tag name): to find the commit that broke something, or to stay on",
		"a known good build. It fetches " + b + "'s history without file contents to find and",
		"check the commit, and pins the install to it in ~/" + id.Home + "/.pin. A plain",
		"'" + name + " update' then stays, '" + name + " version' does not ask the remote, and",
		"nothing updates it in the background. -c with another commit moves the pin; -f or -b",
		"removes it.",
		"",
		"The binary is built in a container, Docker or Podman, by the clone's build.sh. That is",
		"the only route: a Go toolchain installed here is not used even if you have one, so",
		"everyone updating to a commit gets the same binary. Docker or Podman is therefore a",
		"requirement of updating. Dependencies come from the module cache build.sh mounts.",
		"",
		"It never touches " + o.NeverTouches + ". The remote comes from ~/" + id.Home + "/.repo,",
		"recorded at install time from the checkout's origin, so a fork updates from the fork;",
		"without one it is the repository the tool declares. Override with " + tool.Env("REPO") + ".",
		"",
		"One update runs at a time, under a lock in ~/.cache/" + id.CacheName + ". Ctrl-C stops it",
		"cleanly and leaves the previous version in place. After installing it lists the",
		"commits it brought in, and any submodule bump.",
	}
	if base := tool.Releases(); base != "" {
		lines = append([]string{
			name + " update                update if there is a newer release",
			name + " update -f             download and reinstall the latest release",
			name + " update -b <branch>    build that branch from source, and keep following it",
			name + " update -c <commit>    build that commit of " + b + " from source, and stay pinned to it",
			"",
			"A plain update downloads this machine's binary from the latest release,",
			base + ",",
			"checks it against the release's SHA256SUMS and runs its own install. It needs no git",
			"and no container. A commit that is not released yet is not an update.",
			"",
			"-b and -c build from source instead, as described below, and need git and Docker or",
			"Podman. '" + name + " update -f' returns to the latest release.",
			"Override the address with " + tool.Env("RELEASES") + ".",
			"",
			"Building from source:",
		}, lines[4:]...)
	}
	if o.Surface != "" {
		lines = append(lines,
			"",
			o.Surface+" runs this in the background when "+b+" has moved on, checking at most once",
			"an hour, never while following a branch or pinned to a commit.")
		if o.AutoupdateSwitch != "" {
			lines = append(lines, "'"+o.AutoupdateSwitch+"' keeps the notice and drops the install.")
		}
	}
	return lines
}

// Update is `<tool> update`: shallow-clone the recorded origin, check out its submodules,
// build the clone with its own build.sh in a container, run the new binary's install, and say
// what changed. It returns the process exit code, 130 when interrupted.
//
// Nothing outlives it. The scratch clone is removed and the lock released on every return,
// including after Ctrl-C, SIGTERM or a closed terminal: those are caught while it runs, the
// child it is waiting on gets SIGINT so build.sh can remove its container, and the function
// then returns through its deferred cleanup instead of the process dying with the tree on disk.
// A run killed outright is cleaned up by the next one, which sweeps stale scratch trees under
// the lock.
func Update(out *ui.Printer, o UpdateOptions) int {
	name := tool.Name()
	ui.Banner("update")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	installing := false
	failed := func(err error) int {
		if ctx.Err() == nil {
			return fail(err)
		}
		if installing {
			ui.Errorf("update interrupted while installing; '%s version' says which build is in place", name)
		} else {
			ui.Errorf("update interrupted; the previous version is still in place")
		}
		return 130
	}

	paths, err := Resolve()
	if err != nil {
		return fail(err)
	}
	recorded, pinned := paths.Branch(), paths.Pin()
	t := Target(o, recorded, pinned)
	branch, force := t.Branch, t.Force
	source := SourceName(branch)
	// Before git, the network or the lock: a pinned install on its pin has nothing to do.
	if PinHolds(t, version.Current()) {
		out.OK("pinned to %s, which is installed: a plain update does not move it", ui.StyleCyan.Render(short(pinned)))
		out.Note("another commit: %[1]s update -c <commit>   ·   back to %[2]s: %[1]s update -f", name, tool.Branch())
		return 0
	}
	// A tool that ships prebuilt binaries downloads its default branch's build. A branch or a
	// commit is somebody asking for source that no release holds, so those are still built.
	if base := tool.Releases(); base != "" && t.Branch == "" && t.Commit == "" {
		unlock, ok := lockUpdate(out, paths)
		if !ok {
			return 1
		}
		defer unlock()
		return updateFromRelease(ctx, out, paths, base, t.Force, recorded, pinned, failed, &installing)
	}
	if _, ok := platform.LookPath("git"); !ok {
		ui.Errorf("git is not installed. Install git to use `%s update`", name)
		return 1
	}
	repo, err := RepoURL()
	if err != nil {
		return fail(err)
	}
	unlock, ok := lockUpdate(out, paths)
	if !ok {
		return 1
	}
	defer unlock()
	switch {
	case t.Commit != "" && pinned != "" && !selfcheck.Same(t.Commit, pinned):
		out.Info("commit  %s of %s  %s", ui.StyleYellow.Render(short(t.Commit)), source, ui.StyleDim.Render("(moving the pin from "+short(pinned)+")"))
	case t.Commit != "" && pinned != "":
		out.Info("commit  %s of %s  %s", ui.StyleYellow.Render(short(t.Commit)), source, ui.StyleDim.Render("(pinned)"))
	case t.Commit != "" && recorded != "":
		out.Info("commit  %s of %s  %s", ui.StyleYellow.Render(short(t.Commit)), source, ui.StyleDim.Render("(leaving "+recorded+")"))
	case t.Commit != "":
		out.Info("commit  %s of %s", ui.StyleYellow.Render(short(t.Commit)), source)
	case pinned != "":
		out.Info("branch  %s  %s", ui.StyleBold.Render(source), ui.StyleDim.Render("(leaving the pin on "+short(pinned)+")"))
	case branch != "" && branch != recorded:
		out.Info("branch  %s", ui.StyleYellow.Render(branch))
	case branch != "":
		out.Info("branch  %s  %s", ui.StyleYellow.Render(branch), ui.StyleDim.Render("(following)"))
	case recorded != "":
		out.Info("branch  %s  %s", ui.StyleBold.Render(source), ui.StyleDim.Render("(leaving "+recorded+")"))
	default:
		out.Info("branch  %s", ui.StyleBold.Render(source))
	}

	engine, ok := platform.ContainerEngine()
	if !ok {
		ui.Errorf("no container engine: an update builds in Docker or Podman, and neither is " +
			"installed with a reachable daemon")
		out.Note("%s", platform.InstallHint())
		return 1
	}

	// The clone goes in a fresh, unique directory under $HOME, not under $TMPDIR: colima, Lima
	// and Rancher Desktop share only $HOME with their VM, and Docker Desktop's default temp on
	// macOS is outside it, so a clone there mounts as an empty directory. Unique per run, so a
	// run that died cannot leave a tree the next one nests into.
	tmp, err := ScratchDir()
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := RemoveScratch(tmp); err != nil {
			out.Warn("could not remove %s: %v; the next update removes it", tmp, err)
		}
	}()

	// The default branch is cloned by name rather than as whatever the remote's HEAD points
	// at, so the clone and the update check (which asks for refs/heads/<default>) agree.
	label := "fetching " + repo
	clone := func() error { return CloneContext(ctx, repo, SourceName(branch), tmp) }
	if t.Commit != "" {
		label = "fetching " + source + "'s history from " + repo
		clone = func() error { return CloneHistoryContext(ctx, repo, tmp) }
	}
	prog := ui.StartProgress(label)
	err = clone()
	prog.Stop()
	if err != nil {
		if branch != "" && ctx.Err() == nil && branchGone(ctx, repo, branch) {
			ui.Errorf("branch %s no longer exists on %s; the previous version is still in place", branch, repo)
			out.Note("return to %[2]s with: %[1]s update -f   ·   or pick another with: %[1]s update -b <branch>", name, tool.Branch())
			return 1
		}
		return failed(fmt.Errorf("failed to fetch from %s: %w", repo, err))
	}
	pin := ""
	if t.Commit != "" {
		if pin, err = ResolveCommit(ctx, tmp, t.Commit); err != nil {
			if ctx.Err() == nil {
				ui.Errorf("%v; the previous version is still in place", err)
				out.Note("'%s update -c' takes a commit of %s; 'git log %s' in a checkout lists them", name, source, source)
				return 1
			}
			return failed(err)
		}
		if err := CheckoutContext(ctx, tmp, pin); err != nil {
			return failed(fmt.Errorf("could not check out %s: %w", short(pin), err))
		}
	}

	remote, err := shortHead(tmp)
	if err != nil {
		return failed(err)
	}

	if !force && version.Matches(remote) {
		out.OK("already up to date with %s (%s)", source, ui.StyleCyan.Render(version.Current()))
		if t.Commit != "" {
			out.Note("pinned to %[2]s   ·   back to %[3]s with: %[1]s update -f", name, short(remote), tool.Branch())
		} else if branch != "" {
			out.Note("reinstall anyway with: %[1]s update -b %[2]s   ·   back to %[3]s with: %[1]s update -f", name, branch, tool.Branch())
		} else {
			out.Note("reinstall anyway with: %s update -f", name)
		}
		return 0
	}
	// A tool in a Subdir of a larger repository: the repository moving is not the tool
	// changing. When the tool's own tree is the one installed, record the new commit and stop,
	// so the update check is satisfied without a rebuild of identical source.
	remoteTree := SubdirTree(tmp)
	if !force && remoteTree != "" && remoteTree == paths.RecordedTree() {
		if err := fsx.WriteFile(paths.VersionFile(), []byte(remote+"\n"), 0o644); err != nil {
			return fail(err)
		}
		out.OK("already up to date with %s: nothing changed in %s since %s", source, tool.Subdir(), ui.StyleCyan.Render(version.Current()))
		out.Note("recorded %s as the installed version  ·  reinstall anyway with: %s update -f", remote, name)
		return 0
	}
	installed := version.Current()
	out.Info("updating %s → %s from %s", ui.StyleYellow.Render(installed), ui.StyleGreen.Render(remote), source)

	// The clone is shallow and so are its submodules. build.sh runs the same step on the host
	// before its container starts; doing it here too means a clone whose build.sh predates
	// submodules still builds, and the container, which has no SSH, never needs the network.
	if err := InitSubmodulesContext(ctx, tmp); err != nil {
		return failed(fmt.Errorf("could not check out the submodules of %s: %w", source, err))
	}

	prog = ui.StartProgress("building with " + engine)
	built, err := BuildContext(ctx, tmp, engine)
	prog.Stop()
	if err != nil {
		return failed(fmt.Errorf("%w; the previous version is still in place", err))
	}
	out.Info("built with %s", engine)

	// In the clone rather than wherever the user stood, so nothing about an update depends on
	// the caller's working directory.
	installing = true
	if err := runInstaller(ctx, out, built, tool.InTree(tmp), remote, branch, remoteTree, pin); err != nil {
		return failed(err)
	}
	installing = false
	// The installer records the branch too, but only an installer that knows about branches
	// does. Writing it here as well means the record is right either way.
	if err := paths.RecordBranch(branch); err != nil {
		return fail(err)
	}
	// The same for the pin: an installer from a commit older than pinning knows nothing of it,
	// and would leave a stale pin or none.
	if err := paths.RecordPin(pin); err != nil {
		return fail(err)
	}
	PrintNews(out, ReadNews(tmp, installed, remote), source)
	switch {
	case pin != "" && !KnowsPins(tmp):
		out.Warn("%s is older than pinning: its own update and autoupdate go to the tip of %s", short(pin), tool.Branch())
		if sw := current().AutoupdateSwitch; sw != "" {
			out.Note("to stay on it, run '%s' and no plain '%s update'", sw, name)
		} else {
			out.Note("to stay on it, run no plain '%s update'", name)
		}
	case pin != "":
		out.Note("pinned to %[2]s: a plain '%[1]s update' stays on it, '%[1]s update -f' returns to %[3]s", name, short(pin), tool.Branch())
	case branch != "":
		out.Note("following branch %[2]s: a plain '%[1]s update' stays on it, '%[1]s update -f' returns to %[3]s", name, branch, tool.Branch())
	}
	return 0
}

// lockUpdate takes the update lock and, holding it, removes the scratch trees dead updates
// left. One update runs at a time, however it was started: typed, or from a session in the
// background. Two at once would build twice and install over each other. It reports the
// failure itself; the caller releases the lock.
func lockUpdate(out *ui.Printer, paths *Paths) (unlock func(), ok bool) {
	unlock, err := selfcheck.Lock(paths.CacheDir)
	if errors.Is(err, selfcheck.ErrLocked) {
		ui.Errorf("%v; try again when it finishes", err)
		return nil, false
	}
	if err != nil {
		// Never build unlocked: a lock that cannot be taken is no proof nobody else is building.
		ui.Errorf("could not take the update lock in %s: %v", paths.CacheDir, err)
		return nil, false
	}
	// Only under the lock: holding it means no other update of this tool is running, so any
	// scratch tree left over belongs to one that died.
	removed, err := SweepScratch(time.Now())
	for _, dir := range removed {
		out.Note("removed %s, left by an update that did not finish", dir)
	}
	if err != nil {
		out.Warn("could not remove a scratch tree an earlier update left: %v", err)
	}
	return unlock, true
}

// runInstaller runs the `install -f` of the binary an update just got, in dir, and tells it
// what it is: the commit, the followed branch, the tree of a Subdir tool and the pin.
//
// The new binary runs its own install, so an update picks up changes to the installer as well
// as to the commands. As long as an old binary can fetch and exec, it can reach any future
// version, because the knowledge of how to install lives in the new build rather than in the
// old binary.
func runInstaller(ctx context.Context, out *ui.Printer, built, dir, commit, branch, tree, pin string) error {
	ctx, cancel := context.WithTimeout(ctx, InstallTimeout)
	defer cancel()
	inst := interruptible(ctx, built, "install", "-f")
	inst.Stdout, inst.Stderr, inst.Stdin = os.Stdout, os.Stderr, os.Stdin
	if w := out.Writer(); w != nil {
		inst.Stdout, inst.Stderr = w, w
	}
	inst.Dir = dir
	inst.Env = append(os.Environ(),
		EnvInstallVersion+"="+commit,
		EnvInstallBranch+"="+branch,
		EnvInstallTree+"="+tree,
		EnvInstallPin+"="+pin,
		ui.EnvNoBanner+"=1")
	if err := inst.Run(); err != nil {
		err = timedOut(ctx, "the installer", InstallTimeout, err)
		return fmt.Errorf("the installer failed; the previous version is still in place: %w", err)
	}
	return nil
}

// updateFromRelease is an update of a tool that ships prebuilt binaries, on its default
// branch: ask the release which commit it is, download this machine's binary, check it against
// the release's checksums and run its install. It needs no git and no container engine. The
// caller holds the update lock.
func updateFromRelease(ctx context.Context, out *ui.Printer, paths *Paths, base string, force bool,
	recorded, pinned string, failed func(error) int, installing *bool) int {
	name := tool.Name()
	switch {
	case pinned != "":
		out.Info("release %s  %s", ui.StyleBold.Render(base), ui.StyleDim.Render("(leaving the pin on "+short(pinned)+")"))
	case recorded != "":
		out.Info("release %s  %s", ui.StyleBold.Render(base), ui.StyleDim.Render("(leaving "+recorded+")"))
	default:
		out.Info("release %s", ui.StyleBold.Render(base))
	}
	prog := ui.StartProgress("asking " + base)
	remote, err := release.Commit(ctx, base)
	prog.Stop()
	if err != nil {
		return failed(fmt.Errorf("%w; the previous version is still in place", err))
	}
	// The length build.sh stamps, so the record reads like every other install's.
	if len(remote) > 12 {
		remote = remote[:12]
	}
	if !force && version.Matches(remote) {
		out.OK("already up to date with the latest release (%s)", ui.StyleCyan.Render(version.Current()))
		out.Note("reinstall anyway with: %s update -f", name)
		return 0
	}
	installed := version.Current()
	if version.Matches(remote) {
		out.Info("installing %s again from the latest release", ui.StyleGreen.Render(remote))
	} else {
		out.Info("updating %s → %s from the latest release", ui.StyleYellow.Render(installed), ui.StyleGreen.Render(remote))
	}

	tmp, err := ScratchDir()
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := RemoveScratch(tmp); err != nil {
			out.Warn("could not remove %s: %v; the next update removes it", tmp, err)
		}
	}()
	prog = ui.StartProgress("downloading " + release.Asset())
	built, err := release.Download(ctx, base, tmp)
	prog.Stop()
	if err != nil {
		return failed(fmt.Errorf("%w; the previous version is still in place", err))
	}
	out.Info("downloaded %s, checksum ok", release.Asset())

	*installing = true
	if err := runInstaller(ctx, out, built, tmp, remote, "", "", ""); err != nil {
		return failed(err)
	}
	*installing = false
	// As after a build: an installer older than these records would leave a stale one.
	if err := paths.RecordBranch(""); err != nil {
		return fail(err)
	}
	if err := paths.RecordPin(""); err != nil {
		return fail(err)
	}
	return 0
}

// KnowsPins reports whether the tree in dir builds a tool that reads the pin, by looking for
// EnvInstallPin's name in the clone's installer. A commit from before pinning installs fine,
// but its update and autoupdate know no pin and would take it back to the tip.
func KnowsPins(dir string) bool {
	b, err := os.ReadFile(filepath.Join(tool.InTree(dir), "internal", "kit", "install", "install.go"))
	return err == nil && strings.Contains(string(b), `"INSTALL_PIN"`)
}

func fail(err error) int {
	ui.Errorf("%v", err)
	return 1
}

// StaleScratch is how old a scratch tree must be before an update takes it for one a dead run
// left behind. Sweeping happens only under the update lock, but the lock lives in the cache
// directory, which <PREFIX>_CACHE_DIR can move (a test, a second install) while scratch trees
// always share ~/.cache: the age keeps one update from removing another's live clone.
const StaleScratch = 30 * time.Minute

// CancelGrace is how long an interrupted step has to stop after its SIGINT before it is
// killed. git spends it removing its partial clone, build.sh removing its container.
var CancelGrace = 15 * time.Second

func scratchBase() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot locate a home directory to build in: %w", err)
	}
	return filepath.Join(home, ".cache"), nil
}

func scratchPrefix() string { return tool.Name() + "-update-" }

// ScratchDir is a fresh, unique ~/.cache/<tool>-update-* for one update's clone.
func ScratchDir() (string, error) {
	base, err := scratchBase()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(base, scratchPrefix()+"*")
}

// SweepScratch removes the ~/.cache/<tool>-update-* trees older than StaleScratch, left by
// updates that were killed before their own cleanup ran, and says which it removed. Call it
// only while holding the update lock. Another tool's trees are not this tool's to remove.
func SweepScratch(now time.Time) ([]string, error) {
	base, err := scratchBase()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var removed []string
	var errs []error
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), scratchPrefix()) {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < StaleScratch {
			continue
		}
		dir := filepath.Join(base, e.Name())
		if err := RemoveScratch(dir); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dir, err))
			continue
		}
		removed = append(removed, dir)
	}
	return removed, errors.Join(errs...)
}

// RemoveScratch deletes a build tree, restoring write permission on its directories first.
//
// The in-container build writes its Go build and module caches into the clone, and Go writes
// a module cache read-only: files 0444, directories 0555. os.RemoveAll cannot unlink an entry
// from a directory it may not write to, so on its own it fails partway and leaves the tree
// behind. Only directories need the bit (unlinking a read-only file is a write to its
// directory), and doing it here rather than with `chmod -R` needs no external command.
func RemoveScratch(dir string) error {
	if dir == "" {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// interruptible is a step that, when ctx ends, gets SIGINT rather than SIGKILL, and is killed
// only if it is still running CancelGrace later. git then removes its partial clone, as it does
// for a Ctrl-C typed at it.
//
// It stays in this process's group and so keeps the terminal: a clone over SSH may need to ask
// for a key's passphrase on /dev/tty, and a process outside the terminal's foreground group
// that reads it is stopped (SIGTTIN) instead. The cost is that a typed Ctrl-C reaches it twice,
// once from the terminal and once forwarded, which git handles.
func interruptible(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = CancelGrace
	return cmd
}

// interruptibleGroup is interruptible for a step that needs no terminal, run in a process group
// of its own: a Ctrl-C at the terminal no longer reaches it directly, and when ctx ends the
// SIGINT is forwarded to the whole group, once.
//
// That is what a containerised build needs. `sh build.sh` waits for the engine client before it
// runs its trap, and only the client tells the container to stop: a Ctrl-C that reached sh and
// the client separately, twice, interrupts the trap's own cleanup. Run it with runGroup, which
// also kills whatever is left of the group once the step has been waited for.
func interruptibleGroup(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	ownGroup(cmd)
	cmd.WaitDelay = CancelGrace
	return cmd
}

// runGroup runs a step made by interruptibleGroup and, when it was interrupted, kills any member
// of its group still alive after the leader is gone, so nothing it started outlives the update.
func runGroup(ctx context.Context, cmd *exec.Cmd) error {
	err := cmd.Run()
	if ctx.Err() != nil && cmd.Process != nil {
		killGroup(cmd.Process.Pid)
	}
	return err
}

// gitEnv is the environment of every git call an update makes: no prompt, because a remote
// that wants a password would otherwise hang an update, often a background one, on a question
// nobody sees.
//
// SSH gets a connect timeout and keepalives unless the caller set its own GIT_SSH_COMMAND, so
// a network that drops mid-clone ends the clone instead of holding it open. BatchMode is set
// only when stdin is not a terminal: a typed update may still need the passphrase of a key that
// is not in an agent, but a background update has nobody to type it, and an ssh that opened
// /dev/tty from a background process group would be stopped by the terminal and hold the
// update lock for as long as nobody noticed.
func gitEnv() []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if os.Getenv("GIT_SSH_COMMAND") == "" {
		ssh := "ssh -oConnectTimeout=15 -oServerAliveInterval=15 -oServerAliveCountMax=4"
		if !platform.IsStdinTTY() {
			ssh += " -oBatchMode=yes"
		}
		env = append(env, "GIT_SSH_COMMAND="+ssh)
	}
	return env
}

// The longest each step of an update may take. Generous, because a cold module cache and a
// first pull of the golang image are honest and slow; finite, because a hung SSH session or a
// stalled container daemon would otherwise hold the update, and its lock, for ever. A step
// past its limit is interrupted the same way a Ctrl-C interrupts it.
const (
	CloneTimeout     = 5 * time.Minute
	SubmoduleTimeout = 5 * time.Minute
	BuildTimeout     = 30 * time.Minute
	InstallTimeout   = 5 * time.Minute
	gitQuickTimeout  = 30 * time.Second
)

// timedOut words a step that ran past its own limit, or returns err as it was. An interrupt
// from outside is left for the caller to report.
func timedOut(ctx context.Context, step string, limit time.Duration, err error) error {
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s ran past %s and was stopped", step, limit)
	}
	return err
}

// Clone shallow-clones repo into dir, a branch by name or the remote's HEAD when branch is "".
// The clone is a single branch, so nothing else is fetched.
func Clone(repo, branch, dir string) error {
	return CloneContext(context.Background(), repo, branch, dir)
}

// CloneContext is Clone, interrupted when ctx ends.
func CloneContext(ctx context.Context, repo, branch, dir string) error {
	args := []string{"clone", "--quiet", "--depth", "1"}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	ctx, cancel := context.WithTimeout(ctx, CloneTimeout)
	defer cancel()
	cmd := interruptible(ctx, "git", append(args, repo, dir)...)
	cmd.Env = gitEnv()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		err = timedOut(ctx, "the clone", CloneTimeout, err)
		if d := strings.TrimSpace(stderr.String()); d != "" {
			return fmt.Errorf("%w\n%s", err, d)
		}
		return err
	}
	return nil
}

// CloneHistoryContext clones the default branch's history into dir with no file contents and
// no checkout, for `update -c`: an older commit is found by a short hash and checked against
// the default branch only with the history at hand. Leaving blobs out makes that commits and
// trees alone; CheckoutContext then fetches the files of the one commit built. An ordinary
// update never pays for it and stays one commit deep.
func CloneHistoryContext(ctx context.Context, repo, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, CloneTimeout)
	defer cancel()
	cmd := interruptible(ctx, "git", "clone", "--quiet", "--filter=blob:none", "--no-checkout",
		"--single-branch", "--branch", tool.Branch(), repo, dir)
	cmd.Env = gitEnv()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		err = timedOut(ctx, "the clone", CloneTimeout, err)
		if d := strings.TrimSpace(stderr.String()); d != "" {
			return fmt.Errorf("%w\n%s", err, d)
		}
		return err
	}
	return nil
}

// ResolveCommit turns the hash given to -c into the full hash of a commit of the default
// branch, in a clone made by CloneHistoryContext, whose HEAD is that branch's tip. A hash that
// names nothing, names something off the branch, or is ambiguous fails here, before a build.
func ResolveCommit(ctx context.Context, dir, commit string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitQuickTimeout)
	defer cancel()
	run := func(args ...string) (string, string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = gitEnv()
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), stderr.String(), err
	}
	notOnBranch := fmt.Errorf("%s is not a commit of %s", commit, tool.Branch())
	full, stderr, err := run("rev-parse", "--verify", commit+"^{commit}")
	var ee *exec.ExitError
	switch {
	case err != nil && strings.Contains(stderr, "ambiguous"):
		return "", fmt.Errorf("%s is ambiguous: more than one commit starts with it; give more of the hash", commit)
	case errors.As(err, &ee):
		return "", notOnBranch
	case err != nil:
		return "", err
	}
	_, stderr, err = run("merge-base", "--is-ancestor", full, "HEAD")
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return "", notOnBranch
	}
	if err != nil {
		if d := strings.TrimSpace(stderr); d != "" {
			return "", fmt.Errorf("%w\n%s", err, d)
		}
		return "", err
	}
	return full, nil
}

// CheckoutContext checks out commit, detached, in the clone in dir, fetching its files.
func CheckoutContext(ctx context.Context, dir, commit string) error {
	ctx, cancel := context.WithTimeout(ctx, CloneTimeout)
	defer cancel()
	cmd := interruptible(ctx, "git", "-C", dir, "checkout", "--quiet", "--detach", commit)
	cmd.Env = gitEnv()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		err = timedOut(ctx, "the checkout", CloneTimeout, err)
		if d := strings.TrimSpace(stderr.String()); d != "" {
			return fmt.Errorf("%w\n%s", err, d)
		}
		return err
	}
	return nil
}

// InitSubmodules checks out every submodule of the clone in dir at the commit the clone pins,
// shallowly. A tree without .gitmodules has nothing to do.
//
// --depth 1 asks for the pinned commit alone. A server that refuses to serve a commit that is
// not a branch tip by hash answers that with an error, so the shallow attempt falls back to a
// full fetch of the submodule rather than failing the update: slower, never wrong.
func InitSubmodules(dir string) error {
	return InitSubmodulesContext(context.Background(), dir)
}

// InitSubmodulesContext is InitSubmodules, interrupted when ctx ends. An interrupted shallow
// attempt is not retried in full.
func InitSubmodulesContext(ctx context.Context, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, SubmoduleTimeout)
	defer cancel()
	run := func(args ...string) (string, error) {
		cmd := interruptible(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = gitEnv()
		b, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(b)), timedOut(ctx, "the submodule checkout", SubmoduleTimeout, err)
	}
	_, err := run("submodule", "update", "--init", "--depth", "1", "--recursive")
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return err
	}
	if out, err := run("submodule", "update", "--init", "--recursive"); err != nil {
		if out != "" {
			return fmt.Errorf("%w\n%s", err, out)
		}
		return err
	}
	return nil
}

// Build runs the clone's own build.sh build with the engine chosen, and returns the binary.
// For a tool with a Subdir, dir is the clone's root and the build runs in the Subdir.
//
// The clone's build.sh rather than a `docker run` written here, so there is exactly one
// description of how the tool is built in a container and it travels with the tree.
func Build(dir, engine string) (string, error) {
	return BuildContext(context.Background(), dir, engine)
}

// BuildContext is Build, interrupted when ctx ends: build.sh's process group gets SIGINT, once,
// and its trap removes the build container.
func BuildContext(ctx context.Context, dir, engine string) (string, error) {
	dir = tool.InTree(dir)
	ctx, cancel := context.WithTimeout(ctx, BuildTimeout)
	defer cancel()
	cmd := interruptibleGroup(ctx, "sh", "./build.sh", "build")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), platform.EnvContainerEngine+"="+engine)
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := runGroup(ctx, cmd); err != nil {
		detail := strings.TrimSpace(output.String())
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			detail = strings.TrimSpace(detail + "\nthe build ran past " + BuildTimeout.String() + " and was stopped")
		}
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("the %s build failed:\n%s", engine, detail)
	}
	built := filepath.Join(dir, tool.Name())
	if _, err := os.Stat(built); err != nil {
		return "", fmt.Errorf("the %s build reported success but produced no binary", engine)
	}
	return built, nil
}

// branchGone reports whether the remote answers but has no branch of that name: a followed
// branch merged and deleted, the common reason a clone of it fails. An unreachable remote is
// not "gone", so the caller reports the clone's own error instead.
func branchGone(ctx context.Context, repo, branch string) bool {
	ctx, cancel := context.WithTimeout(ctx, gitQuickTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-remote", repo, "refs/heads/"+branch)
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == ""
}

func shortHead(dir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitQuickTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
