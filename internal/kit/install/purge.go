package install

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

// PurgeDetails is the help body of `<tool> purge`.
func PurgeDetails() []string {
	id := tool.Get()
	return []string{
		"Removes the install tree, the PATH symlink and the completion lines from your shell",
		"rc files.",
		"",
		"It asks separately before removing your configuration, and keeps it by default.",
		"",
		"It refuses to delete a git checkout: if this binary is running from a build tree",
		"rather than from ~/" + id.Home + ", the tree is your own work and is left alone. That is",
		"what makes purge safe to run straight out of a clone.",
	}
}

// Purge is `<tool> purge`. Answers are read from in; a non-terminal stdin answers no to
// everything, so a purge can never say yes by accident. It returns the process exit code.
func Purge(out *ui.Printer, in io.Reader) int {
	name := tool.Name()
	paths, err := Resolve()
	if err != nil {
		return fail(err)
	}
	w := destOf(out)
	interactive := in == io.Reader(os.Stdin) && platform.IsStdinTTY()
	sc := bufio.NewScanner(in)
	confirm := func(prompt string) bool {
		_, _ = fmt.Fprint(w, prompt)
		if !interactive && in == io.Reader(os.Stdin) {
			_, _ = fmt.Fprintln(w, "n (not a terminal)")
			return false
		}
		if !sc.Scan() {
			return false
		}
		switch strings.ToLower(strings.TrimSpace(sc.Text())) {
		case "y", "yes":
			return true
		}
		return false
	}

	_, _ = fmt.Fprintln(w)
	out.Warn("this will remove %s:", name)
	out.Plain("    %s", paths.Prefix)
	out.Plain("    %s", paths.SymlinkPath())
	out.Plain("    the completion lines in your shell rc files")
	_, _ = fmt.Fprintln(w)
	out.Note("Your configuration and cache are kept unless you say otherwise below.")
	_, _ = fmt.Fprintln(w)

	if !confirm("  Are you sure? [y/N] ") {
		out.Info("aborted")
		return 0
	}

	if _, err := os.Lstat(paths.SymlinkPath()); err == nil {
		if err := os.Remove(paths.SymlinkPath()); err == nil {
			out.OK("removed %s", paths.SymlinkPath())
		}
	} else {
		out.Info("no symlink at %s", paths.SymlinkPath())
	}

	for _, rc := range RCFiles() {
		if removed, err := StripRC(rc); err != nil {
			out.Warn("could not clean %s: %v", filepath.Base(rc), err)
		} else if removed {
			out.OK("cleaned %s", filepath.Base(rc))
		}
	}

	if paths.ConfigDir != "" {
		if confirm(fmt.Sprintf("\n  Also remove your configuration (%s)? [y/N] ", paths.ConfigDir)) {
			if err := os.RemoveAll(paths.ConfigDir); err == nil {
				out.OK("removed %s", paths.ConfigDir)
			}
		} else {
			out.Info("keeping %s", paths.ConfigDir)
		}
	}

	if err := os.RemoveAll(paths.CacheDir); err == nil {
		out.OK("removed the cache")
	}

	// The install tree goes last, and only when this really is the installed copy. A build
	// tree is the user's own work and must never be deleted.
	if IsInstalled() {
		if err := os.RemoveAll(paths.Prefix); err == nil {
			out.OK("removed %s", paths.Prefix)
		}
	} else {
		out.Info("not removing %s: this binary is not the installed copy", Root())
	}

	_, _ = fmt.Fprintln(w)
	out.OK("%s has been uninstalled. Restart your shell to finish the cleanup.", name)
	return 0
}
