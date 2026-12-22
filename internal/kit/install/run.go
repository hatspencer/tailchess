package install

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tailchess/internal/kit/fsx"
	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
	"tailchess/internal/kit/version"
)

// InstallOptions is what `<tool> install`'s flags asked for.
type InstallOptions struct {
	Force bool
	// NoRC leaves every shell rc file alone. <PREFIX>_NO_RC=1 sets it too.
	NoRC bool
	// Stamped is the version compiled into the running binary, the last resort for what the
	// install is recorded as. version.Stamped() when empty.
	Stamped string
}

// ParseInstallArgs reads -f/--force and --no-rc.
func ParseInstallArgs(args []string) (InstallOptions, error) {
	o := InstallOptions{NoRC: tool.Getenv("NO_RC") == "1"}
	for _, a := range args {
		switch a {
		case "-f", "--force":
			o.Force = true
		case "--no-rc":
			o.NoRC = true
		default:
			return o, fmt.Errorf("unknown argument: %s  (try: %s install --help)", a, tool.Name())
		}
	}
	return o, nil
}

// InstallDetails is the help body of `<tool> install`.
func InstallDetails() []string {
	name, id, o := tool.Name(), tool.Get(), current()
	lines := []string{
		name + " install          install or refresh this binary at ~/" + id.Home,
		name + " install -f       reinstall even when the version is unchanged",
		name + " install --no-rc  do not touch any shell rc file",
		"",
		"What it does:",
		"  copies this binary to ~/" + id.Home + "/" + name,
		"  symlinks ~/.local/bin/" + name + " into your PATH",
	}
	if o.Completion != nil {
		lines = append(lines, "  writes ~/"+id.Home+"/"+name+"-completion.bash and sources it from your rc files")
	}
	return append(lines,
		"  records the git origin so '"+name+" update' knows where to pull from",
		"  records the commit it was installed from, for the update check",
		"  records the branch '"+name+" update -b' asked for, so later updates follow it",
		"  records the commit '"+name+" update -c' pinned to, so later updates stay on it",
		"",
		"What it never touches: "+o.NeverTouches+". If ~/.local/bin is not on your PATH it",
		"tells you exactly what to add.",
		"",
		"Overrides: "+tool.Env("PREFIX")+", "+tool.Env("BIN_DIR")+", "+tool.Env("NO_RC")+"=1.",
	)
}

// Install is `<tool> install`: copy the running binary into the prefix, link it into PATH,
// record the version, the branch and the update source, and wire completion. It returns the
// process exit code.
func Install(out *ui.Printer, o InstallOptions) int {
	name, opt := tool.Name(), current()
	ui.Banner("installer")
	out.Info("os     : %s (%s)", platform.OS(), platform.Arch())

	self, err := os.Executable()
	if err != nil {
		return fail(fmt.Errorf("cannot locate the running binary: %w", err))
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	// The tree this binary came from, and the only git checkout this command reads. `update`
	// builds into its clone and runs the result, so for an update this is that clone; for
	// `./build.sh install` it is the developer's checkout.
	tree := filepath.Dir(self)

	source := SourceVersion(o.Stamped, tree)
	out.Info("version: %s", source)

	paths, err := Resolve()
	if err != nil {
		return fail(err)
	}

	// Refuse the case where the running binary IS the install target. Copying a file over
	// itself truncates it, which would leave no working binary at all.
	if self == paths.BinaryPath() && !o.Force {
		out.OK("already installed at %s", paths.BinaryPath())
		out.Note("run '%s install -f' to force a reinstall", name)
		return 0
	}

	if err := os.MkdirAll(paths.Prefix, 0o755); err != nil {
		return fail(err)
	}
	if err := CopyBinary(self, paths.BinaryPath()); err != nil {
		return fail(err)
	}
	out.OK("installed %s", paths.BinaryPath())
	if err := fsx.WriteFile(paths.VersionFile(), []byte(source+"\n"), 0o644); err != nil {
		return fail(err)
	}
	if tool.Subdir() != "" {
		tr := strings.TrimSpace(os.Getenv(EnvInstallTree))
		if tr == "" {
			tr = treeOfCheckout(tree)
		}
		if tr != "" {
			_ = fsx.WriteFile(paths.TreeFile(), []byte(tr+"\n"), 0o644)
		} else {
			_ = os.Remove(paths.TreeFile())
		}
	}
	// The branch this install follows, as the updater says. Unset means the default branch,
	// and any record from an earlier `update -b` goes: an install from a checkout of the
	// default branch is a return to it, however the binary got here.
	branch := strings.TrimSpace(os.Getenv(EnvInstallBranch))
	if err := paths.RecordBranch(branch); err != nil {
		return fail(err)
	}
	if branch != "" {
		out.OK("following branch %s", branch)
	}
	// Only the updater pins: any other install, a forced one included, is a return to the
	// default branch and leaves no pin behind.
	pin := strings.TrimSpace(os.Getenv(EnvInstallPin))
	if err := paths.RecordPin(pin); err != nil {
		return fail(err)
	}
	if pin != "" {
		out.OK("pinned to %s", short(pin))
	}

	if err := paths.Link(); err != nil {
		return fail(err)
	}
	out.OK("linked %s", paths.SymlinkPath())

	// Record the update source from the checkout this binary was built in, so a fork updates
	// from the fork. The tree is the one the binary sits in, NOT the working directory: reading
	// the cwd meant that running an update from inside any other git checkout recorded THAT
	// repository here, and the next update cloned the wrong project.
	if origin, err := SourceOrigin(tree); err == nil && origin != "" {
		if err := fsx.WriteFile(paths.RepoFile(), []byte(origin+"\n"), 0o644); err == nil {
			out.OK("update source: %s", origin)
		}
	} else if _, err := os.Stat(paths.RepoFile()); err != nil && tool.Releases() == "" {
		out.Note("no git origin recorded: '%s update' will need %s set", name, tool.Env("REPO"))
	}

	if opt.Completion != nil {
		if err := fsx.WriteFile(paths.CompletionFile(), []byte(opt.Completion()), 0o644); err != nil {
			return fail(err)
		}
		out.OK("wrote %s", paths.CompletionFile())
		if o.NoRC {
			out.Info("skipping shell rc files")
			out.Note("add this yourself: . %s", paths.CompletionFile())
		} else {
			WireCompletion(out, paths.CompletionFile())
		}
	}

	// The config directory is created but never written to, so a wizard has somewhere to put
	// a file with the right mode already set.
	if paths.ConfigDir != "" {
		_ = os.MkdirAll(paths.ConfigDir, 0o700)
	}
	if opt.AfterInstall != nil {
		opt.AfterInstall(out, paths)
	}

	_, _ = fmt.Fprintln(destOf(out))
	if InPath(paths.BinDir) {
		out.OK("run %s from anywhere", ui.StyleCyan.Render(name))
		if opt.Completion != nil {
			out.Note("open a new shell, or source your rc file, to pick up completions")
		}
		return 0
	}
	out.Warn("%s is not on your PATH.", paths.BinDir)
	out.Plain("  add this to your shell profile:\n")
	out.Plain("    export PATH=\"%s:$PATH\"\n", paths.BinDir)
	out.Note("meanwhile the full path works: %s", paths.BinaryPath())
	return 0
}

func destOf(p *ui.Printer) *os.File {
	if f, ok := p.Writer().(*os.File); ok {
		return f
	}
	return os.Stdout
}

// SourceVersion is the commit an install is recorded as, in order of who knows best: the
// updater, which says which commit it cloned; the checkout the binary came from, whose HEAD is
// the tree it was built from; and finally the version stamped into the binary.
//
// tree is the binary's own directory, not the working directory, and is only believed when it
// really is a checkout of the tool.
func SourceVersion(stamped, tree string) string {
	if v := strings.TrimSpace(os.Getenv(EnvInstallVersion)); v != "" {
		return v
	}
	if head, err := SourceHead(tree); err == nil {
		return head
	}
	if stamped == "" {
		return version.Stamped()
	}
	return stamped
}

// rcMarker is what identifies the tool's completion line in a shell rc file.
func rcMarker() string { return tool.Name() + "-completion.bash" }

// rcComment is the comment line written above it.
func rcComment() string { return "# " + tool.Name() + " CLI completions" }

// WireCompletion adds the completion source line to the shell rc files that exist, once.
func WireCompletion(out *ui.Printer, completionFile string) {
	line := fmt.Sprintf("[ -f %s ] && . %s", completionFile, completionFile)
	for _, rc := range RCFiles() {
		body, err := os.ReadFile(rc)
		if err != nil {
			continue
		}
		if strings.Contains(string(body), rcMarker()) {
			out.Note("completions already wired into %s", filepath.Base(rc))
			continue
		}
		f, err := os.OpenFile(rc, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			out.Warn("could not write %s: %v", rc, err)
			continue
		}
		_, err = fmt.Fprintf(f, "\n%s\n%s\n", rcComment(), line)
		_ = f.Close()
		if err != nil {
			out.Warn("could not write %s: %v", rc, err)
			continue
		}
		out.OK("added completions to %s", filepath.Base(rc))
	}
}

// StripRC removes the tool's completion lines from a shell rc file, and reports whether there
// were any. Another tool's lines in the same file are that tool's to remove.
//
// Written through a temp file and renamed, so an interrupted purge cannot leave a truncated
// shell rc file, which would be a genuinely bad way to lose a login shell.
func StripRC(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	var kept []string
	removed := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.Contains(line, rcMarker()) || strings.TrimSpace(line) == rcComment() {
			removed = true
			continue
		}
		kept = append(kept, line)
	}
	scanErr := sc.Err()
	_ = f.Close()
	if scanErr != nil {
		return false, scanErr
	}
	if !removed {
		return false, nil
	}
	perm := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	if err := fsx.WriteFile(path, []byte(strings.Join(kept, "\n")+"\n"), perm); err != nil {
		return false, err
	}
	return true, nil
}
