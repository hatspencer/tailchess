// Package install is a tool's self-management: `install`, `update`, `purge`, a background
// autoupdate for a long-lived interactive surface, and the "what's new" list an update prints.
// Paths are derived from tool.Get(), so the tool sets its identity before calling anything
// here.
//
// The install layout:
//
//	~/.tchess/tchess                  the binary (<PREFIX>_PREFIX overrides ~/.tchess)
//	~/.tchess/.version                the commit it was built from
//	~/.tchess/.repo                   where `update` clones from
//	~/.tchess/.branch                 the branch `update -b` asked for, when not the default
//	~/.tchess/.pin                    the commit `update -c` pinned the install to, when pinned
//	~/.tchess/tchess-completion.bash  the generated completion script
//	~/.local/bin/tchess               a symlink onto PATH (<PREFIX>_BIN_DIR overrides)
//
// The update model is build-from-source: shallow-clone the tool's repository into a scratch
// directory under $HOME, build it inside a container (Docker or Podman) with the clone's own
// build.sh, then run the freshly built binary's own `install -f`. No host Go toolchain is
// used, so everyone updating to a commit gets the same binary, and the knowledge of how to
// install travels with the new tree rather than living in the old binary.
//
// Rules it encodes:
//
//   - Every file the install writes is replaced atomically (fsx): an interrupted install never
//     leaves a truncated binary, a missing PATH entry or a torn shell rc file.
//   - The update source is recorded from the checkout the binary was built in, never the
//     working directory, and only when that checkout's go.mod names the tool's module.
//   - One update at a time, under a kernel lock; Ctrl-C, SIGTERM and SIGHUP stop the running
//     step cleanly and the scratch tree is always removed.
//   - Every step has a timeout, and git can never prompt: a background update has nobody to
//     answer.
//   - A failed update always leaves the previous version in place, and says so.
//   - Configuration is never touched by install or update, and purge never deletes a checkout.
//
// Wiring, in the tool's commands:
//
//	install.Configure(install.Options{Completion: func() string { return completion.Bash(spec) }})
//	o, err := install.ParseUpdateArgs(args)
//	if err != nil { ... }
//	return install.Update(out, o)
package install

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"tailchess/internal/kit/fsx"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/version"
)

// Paths are the install locations, all overridable so a test or an unusual setup
// never has to touch the real ones.
type Paths struct {
	// Prefix is the install directory, ~/.<tool> by default.
	Prefix string
	// BinDir is where the symlink goes, ~/.local/bin by default.
	BinDir string
	// ConfigDir holds credentials and is never touched by an install or an update. Empty for
	// a tool that keeps no configuration.
	ConfigDir string
	// CacheDir holds the update lock, the self-update snapshot and its log.
	CacheDir string
}

// Resolve returns the install paths: <PREFIX>_PREFIX, <PREFIX>_BIN_DIR, <PREFIX>_CONFIG_DIR and
// <PREFIX>_CACHE_DIR override the defaults.
func Resolve() (*Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	id := tool.Get()
	return &Paths{
		Prefix:    envOr(tool.Env("PREFIX"), filepath.Join(home, id.Home)),
		BinDir:    envOr(tool.Env("BIN_DIR"), filepath.Join(home, ".local", "bin")),
		ConfigDir: tool.ConfigDir(),
		CacheDir:  tool.CacheDir(),
	}, nil
}

// BinaryPath is the installed binary's location.
func (p *Paths) BinaryPath() string { return filepath.Join(p.Prefix, tool.Name()) }

// SymlinkPath is the PATH entry pointing at the installed binary.
func (p *Paths) SymlinkPath() string { return filepath.Join(p.BinDir, tool.Name()) }

// RepoFile records where `update` pulls from.
func (p *Paths) RepoFile() string { return filepath.Join(p.Prefix, ".repo") }

// VersionFile records which commit the install came from; see version.RecordFile.
func (p *Paths) VersionFile() string { return filepath.Join(p.Prefix, version.RecordFile) }

// BranchFile records the branch `update` follows, when it is not the default one.
//
// Absent on almost every machine. It exists after `<tool> update -b <branch>`, so that a
// plain `<tool> update` keeps following that branch and `<tool> version` compares against
// it rather than nagging about the default branch; `<tool> update -f` removes it and returns
// to the default branch.
func (p *Paths) BranchFile() string { return filepath.Join(p.Prefix, ".branch") }

// EnvInstallBranch is how `update -b` tells the installer which branch it cloned, so
// the installer records it beside the version. Empty or unset means the default
// branch, and the installer removes any record. An environment variable for the same
// reason EnvInstallVersion is one: an installer from a branch that predates this
// ignores it, and the updater then writes the record itself.
var EnvInstallBranch = tool.Env("INSTALL_BRANCH")

// Branch is the branch the install follows, or "" for the default.
func (p *Paths) Branch() string {
	b, err := os.ReadFile(p.BranchFile())
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(string(b))
	if strings.ContainsAny(name, " \t\r\n") {
		return ""
	}
	return name
}

// RecordBranch remembers the branch the install follows. Empty forgets it, which is
// how an update returns to the default branch.
func (p *Paths) RecordBranch(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		err := os.Remove(p.BranchFile())
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if strings.ContainsAny(name, " \t\r\n") {
		return fmt.Errorf("refusing to record %q as a branch", name)
	}
	return fsx.WriteFile(p.BranchFile(), []byte(name+"\n"), 0o644)
}

// SourceName is how the two commands name where a build came from: the branch when
// one is recorded, otherwise the default branch by name.
func SourceName(branch string) string {
	if branch == "" {
		return tool.Branch()
	}
	return branch
}

// EnvInstallVersion is how `update` tells the installer which commit it cloned.
//
// The updater execs the installer of the *new* binary, which was built in a container
// without git and so may carry no stamp, or a wrong one (see version.RecordFile). Only the
// updater knows the clone's HEAD for certain, so it passes it here. An environment
// variable rather than a flag, so an old installer that predates this simply
// ignores it instead of rejecting an unknown argument.
var EnvInstallVersion = tool.Env("INSTALL_VERSION")

// PinFile records the commit of the default branch the install is pinned to.
//
// Absent unless `<tool> update -c <commit>` put it there. A pinned install stays on that
// commit: a plain `<tool> update` leaves it, the update check does not ask the remote, and a
// surface never updates it in the background. Being behind is what a pin is for. `-c` with
// another commit moves it; `-f` and `-b` remove it.
func (p *Paths) PinFile() string { return filepath.Join(p.Prefix, ".pin") }

// EnvInstallPin is how `update -c` tells the installer the full hash it pinned to. Unset or
// empty means no pin, and the installer removes any record: only the updater pins.
var EnvInstallPin = tool.Env("INSTALL_PIN")

// Pin is the full hash the install is pinned to, or "" when it is not pinned.
func (p *Paths) Pin() string {
	h := strings.ToLower(readWord(p.PinFile()))
	if !IsCommitHash(h) {
		return ""
	}
	return h
}

// RecordPin pins the install to a commit. Empty forgets the pin.
func (p *Paths) RecordPin(hash string) error {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" {
		err := os.Remove(p.PinFile())
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if !IsCommitHash(hash) {
		return fmt.Errorf("refusing to record %q as a commit", hash)
	}
	return fsx.WriteFile(p.PinFile(), []byte(hash+"\n"), 0o644)
}

// IsCommitHash reports whether s is a commit hash, full or abbreviated: 7 to 40 hex digits.
// A ref name (main, HEAD~1, a tag) is not one, so `update -c` cannot be handed a moving target.
func IsCommitHash(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

func init() {
	tool.OnSet(func() {
		EnvInstallBranch = tool.Env("INSTALL_BRANCH")
		EnvInstallPin = tool.Env("INSTALL_PIN")
		EnvInstallVersion = tool.Env("INSTALL_VERSION")
		EnvInstallTree = tool.Env("INSTALL_TREE")
	})
}

// CompletionFile is the generated completion script.
func (p *Paths) CompletionFile() string {
	return filepath.Join(p.Prefix, tool.Name()+"-completion.bash")
}

// Root is the directory holding the running binary, with any symlink resolved.
//
// The entrypoint is normally reached through a symlink in ~/.local/bin, so os.Args[0] is
// not where the code lives. filepath.EvalSymlinks resolves the chain portably, where a
// shell script would need `readlink -f`, which BSD readlink on macOS long lacked.
func Root() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe)
}

// IsInstalled reports whether the running binary is the installed copy rather than
// one built in a checkout. `purge` uses this to refuse to delete someone's source
// tree, which is what makes it safe to run straight out of a clone.
func IsInstalled() bool {
	paths, err := Resolve()
	if err != nil {
		return false
	}
	return sameDir(Root(), paths.Prefix)
}

// sameDir compares two directories after resolving symlinks, so ~/.tchess reached through a
// symlinked home is still the install.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA == nil && errB == nil {
		return ra == rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// RepoURL is where `update` fetches from, highest precedence first: the <PREFIX>_REPO
// override, the .repo file recorded at install time, the origin remote of the checkout the
// binary is sitting in, and last the Origin the tool's identity declares.
//
// The recorded origin outranks the declared one, which is what makes a fork update from the
// fork; the declared one is what lets a binary installed without a checkout still update.
func RepoURL() (string, error) {
	if v := tool.Getenv("REPO"); v != "" {
		return v, nil
	}
	if paths, err := Resolve(); err == nil {
		if b, err := os.ReadFile(paths.RepoFile()); err == nil {
			if url := strings.TrimSpace(string(b)); url != "" {
				return url, nil
			}
		}
	}
	if url, err := SourceOrigin(Root()); err == nil && url != "" {
		return url, nil
	}
	if url := strings.TrimSpace(tool.Origin()); url != "" {
		return url, nil
	}
	return "", fmt.Errorf("no source repository recorded. Set %s, or reinstall from a checkout", tool.Env("REPO"))
}

// IsSourceTree reports whether dir is a checkout of the running tool, rather than merely some
// git repository that happens to be nearby.
//
// This is the guard that keeps `update` pointed at the tool. Both the update source
// and the installed version are read out of a git tree, and a binary can be run from
// anywhere — handed over as a `./build.sh dist` artifact, or sitting in an unrelated
// checkout. Answering from whatever repository is in reach aims the next update at a
// tree that cannot build the tool. Requiring the module line means the answer only
// ever comes from this program's own source.
func IsSourceTree(dir string) bool {
	if dir == "" {
		return false
	}
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	return bytes.HasPrefix(mod, []byte("module "+tool.Get().Module+"\n"))
}

// SourceOrigin is the origin remote of dir, when dir is a checkout of the tool.
func SourceOrigin(dir string) (string, error) {
	if !IsSourceTree(dir) {
		return "", fmt.Errorf("%s is not a %s checkout", dir, tool.Name())
	}
	return GitOrigin(dir)
}

// SourceHead is the short HEAD of dir, when dir is a checkout of the tool.
func SourceHead(dir string) (string, error) {
	if !IsSourceTree(dir) {
		return "", fmt.Errorf("%s is not a %s checkout", dir, tool.Name())
	}
	return GitHead(dir)
}

// GitOrigin reads the origin remote of a git checkout, from its root or from any directory in
// it: a tool with a Subdir sits below the root.
func GitOrigin(dir string) (string, error) {
	if err := inGitTree(dir); err != nil {
		return "", err
	}
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// inGitTree reports, as an error, whether dir is inside a git working tree.
func inGitTree(dir string) error {
	if dir == "" {
		return fmt.Errorf("no directory")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	} else if tool.Subdir() == "" {
		return err
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--is-inside-work-tree").Output()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		return fmt.Errorf("%s is not in a git checkout", dir)
	}
	return nil
}

// GitHead is the short HEAD of a git checkout, with -dirty appended when the tree has
// uncommitted changes — the same spelling the build stamps into a binary. For a tool with a
// Subdir only changes inside dir count, so an edit elsewhere in the repository does not make
// the tool's build dirty.
func GitHead(dir string) (string, error) {
	if err := inGitTree(dir); err != nil {
		return "", err
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "", err
	}
	head := strings.TrimSpace(string(out))
	if head == "" {
		return "", fmt.Errorf("no HEAD in %s", dir)
	}
	args := []string{"-C", dir, "status", "--porcelain"}
	if tool.Subdir() != "" {
		args = append(args, "--", ".")
	}
	status, err := exec.Command("git", args...).Output()
	if err == nil && len(strings.TrimSpace(string(status))) > 0 {
		head += "-dirty"
	}
	return head, nil
}

// TreeFile records the git tree the install was built from, for a tool with a Subdir: the
// hash of that directory alone, so an update can tell "the repository moved" from "the tool
// changed". Absent for a tool at its repository's root, whose commit already says it.
func (p *Paths) TreeFile() string { return filepath.Join(p.Prefix, ".tree") }

// EnvInstallTree is how `update` tells the installer the tree hash of the clone it built.
var EnvInstallTree = tool.Env("INSTALL_TREE")

// RecordedTree is the tree the install was built from, or "".
func (p *Paths) RecordedTree() string { return readWord(p.TreeFile()) }

// SubdirTree is the hash of the tool's directory at HEAD in the repository at root, or "" for
// a tool without a Subdir or when git cannot say. A gitlink inside it, the kit's submodule, is
// part of the hash, so a submodule bump is a change.
func SubdirTree(root string) string {
	s := tool.Subdir()
	if s == "" {
		return ""
	}
	out, err := exec.Command("git", "-C", root, "rev-parse", "HEAD:"+s).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// treeOfCheckout is the Subdir tree of the checkout dir sits in, when that directory is clean:
// a dirty tree was not built from HEAD, so its hash would claim a build that never happened.
func treeOfCheckout(dir string) string {
	if tool.Subdir() == "" {
		return ""
	}
	head, err := GitHead(dir)
	if err != nil || strings.HasSuffix(head, "-dirty") {
		return ""
	}
	top, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return ""
	}
	return SubdirTree(strings.TrimSpace(string(top)))
}

func readWord(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	w := strings.TrimSpace(string(b))
	if strings.ContainsAny(w, " \t\r\n") {
		return ""
	}
	return w
}

// InPath reports whether a directory is on PATH, by name or by identity, so the installer can
// tell the user exactly what to add rather than leaving them to work it out.
func InPath(dir string) bool {
	target, targetErr := os.Stat(dir)
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p == dir {
			return true
		}
		// A PATH entry written with a trailing slash or as a relative path is still
		// the same directory.
		if abs, err := filepath.Abs(p); err == nil && abs == dir {
			return true
		}
		// And so is one reached through a symlink.
		if targetErr != nil || p == "" {
			continue
		}
		if info, err := os.Stat(p); err == nil && os.SameFile(info, target) {
			return true
		}
	}
	return false
}

// CopyBinary copies src to dst through a temporary name and a rename, so an interrupted copy
// never leaves a truncated binary where a working one used to be, and a running one is
// replaced rather than overwritten. The rename is atomic because both paths are on the same
// filesystem.
//
// The temporary name is unique per call, so two installs at once never write into one file, and
// the copy is synced before the rename, so a power loss cannot leave an empty binary behind.
func CopyBinary(src, dst string) error {
	return fsx.CopyFile(src, dst, 0o755)
}

// Link points the PATH symlink at the installed binary, replacing whatever was there, a
// plain file someone copied in included. os.Symlink fails on an existing path, and an
// existing symlink pointing at an old location is exactly what needs replacing.
func (p *Paths) Link() error {
	if err := os.MkdirAll(p.BinDir, 0o755); err != nil {
		return err
	}
	// Made beside it and renamed over it, so the command is never missing from PATH, not even
	// for the moment between removing the old link and making the new one.
	return fsx.Symlink(p.BinaryPath(), p.SymlinkPath())
}

// RCFiles are the shell startup files worth wiring completion into: only those that
// exist, and only for shells that are installed.
func RCFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var out []string
	add := func(name string) {
		p := filepath.Join(home, name)
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	if _, err := exec.LookPath("bash"); err == nil {
		add(".bashrc")
		// On macOS an interactive login bash reads .bash_profile, not .bashrc.
		add(".bash_profile")
	}
	if _, err := exec.LookPath("zsh"); err == nil {
		add(".zshrc")
	}
	return out
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
