// The generic checks every tool built from this template starts with: the build and its
// update status, the install and PATH, the configuration, the terminal, the tools an update
// needs, the directories the tool writes, and shell completion. The checks of the game itself
// (tailscale, the port, the saved games) are in game.go.
//
// External probes are package variables so tests can stub
// them; keep network checks behind Options.Offline.
package doctor

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"tailchess/internal/app"
	"tailchess/internal/cli"
	"tailchess/internal/config"
	"tailchess/internal/kit/install"
	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/selfcheck"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/version"
)

// Options changes what Run does.
type Options struct {
	// Offline skips every check that needs the network.
	Offline bool
}

// Seams for tests: the probes that reach outside the process.
var (
	lookPath        = platform.LookPath
	containerEngine = platform.ContainerEngine
	remoteCheck     = selfcheck.Check
	engineHint      = platform.InstallHint
)

// Run performs every check and returns the report. The one network check, the update status,
// starts first and runs while the local checks do.
func Run(ctx *app.Context, o Options) Report {
	start := time.Now()
	upd := make(chan UpdateInfo, 1)
	go func() { upd <- CheckUpdate(ctx.Ctx, ctx.Cfg, o.Offline) }()

	var r Report
	add := func(title string, f func() []Result) {
		t := time.Now()
		r.Sections = append(r.Sections, Section{Title: title, Results: f(), Took: time.Since(t)})
	}
	name := app.Identity.Name
	add("Install", func() []Result { return installChecks(name) })
	add("Configuration", func() []Result { return configChecks(name, ctx.Cfg) })
	add("Terminal", func() []Result { return terminalChecks(ctx) })
	add("Tools", func() []Result { return toolChecks() })
	add("Directories", func() []Result { return dirChecks(ctx.Cfg) })
	t := time.Now()
	network, game := gameChecks(ctx.Ctx, ctx.Cfg)
	r.Sections = append(r.Sections, Section{Title: "Tailscale", Results: network, Took: time.Since(t)},
		Section{Title: "Game", Results: game})

	t = time.Now()
	u := <-upd
	build := Section{Title: "This build", Results: []Result{
		pass("version", "%s", versionText()),
		u.Result(name),
	}, Took: time.Since(t)}
	r.Sections = append([]Section{build}, r.Sections...)
	r.Took = time.Since(start)
	return r
}

func versionText() string {
	v := version.Current()
	if v == "dev" {
		return "dev (not stamped: built without build.sh)"
	}
	return v
}

// UpdateInfo is the update status of this build, shared by doctor and `version`.
type UpdateInfo struct {
	// Checked is false when the remote was not asked; Reason says why.
	Checked bool   `json:"checked"`
	Reason  string `json:"reason,omitempty"`
	Repo    string `json:"repo,omitempty"`
	// Branch is the branch followed; "" is the default branch.
	Branch string `json:"branch,omitempty"`
	// Pin is the commit `update -c` pinned the install to; the remote is then not asked.
	Pin string `json:"pin,omitempty"`
	// State is current, behind, branch-gone, pinned or unknown.
	State  string `json:"state,omitempty"`
	Remote string `json:"remote,omitempty"`
	Error  string `json:"error,omitempty"`
	// Release is true when the latest release was asked, not a branch: Repo is then the
	// release address.
	Release bool `json:"-"`
}

// CheckUpdate asks the recorded source repository whether this build is behind. It never asks
// when offline, when git is missing, or when no source is recorded (a binary that was neither
// installed from a checkout nor run from one).
func CheckUpdate(ctx context.Context, cfg *config.Config, offline bool) UpdateInfo {
	var u UpdateInfo
	if paths, err := install.Resolve(); err == nil {
		u.Branch, u.Pin = paths.Branch(), paths.Pin()
	}
	if u.Pin != "" {
		// A pin outranks the branch setting, as it does for `update`, and needs no network.
		u.State, u.Reason = string(selfcheck.Pinned), "pinned to "+selfcheck.Short(u.Pin)
		return u
	}
	if b := cfg.Get("branch"); b != "" {
		u.Branch = b
	}
	if offline {
		u.Reason = "offline"
		return u
	}
	if base := tool.Releases(); base != "" && u.Branch == "" {
		// A tool that ships prebuilt binaries asks its latest release, without git.
		if Placeholder(base) {
			u.Repo, u.Reason = base, "the release address is still the template's placeholder (set Releases in internal/app/identity.go)"
			return u
		}
		u.Repo, u.Checked, u.Release = base, true, true
		st := remoteCheck(ctx, "", version.Current(), "")
		u.State, u.Remote, u.Error = string(st.State), st.Remote, st.Error
		return u
	}
	if _, ok := lookPath("git"); !ok {
		u.Reason = "git is not installed"
		return u
	}
	repo, err := install.RepoURL()
	if err != nil || repo == "" {
		u.Reason = "no source repository recorded"
		return u
	}
	if Placeholder(repo) {
		// Asking a reserved example domain only ever times out, and says nothing true.
		u.Repo, u.Reason = repo, "the source repository is still the template's placeholder (set Origin in internal/app/identity.go)"
		return u
	}
	u.Repo, u.Checked = repo, true
	st := remoteCheck(ctx, repo, version.Current(), u.Branch)
	u.State, u.Remote, u.Error = string(st.State), st.Remote, st.Error
	return u
}

// Result is the update status as a doctor finding.
func (u UpdateInfo) Result(name string) Result {
	src := install.SourceName(u.Branch)
	switch {
	case u.Release && u.State == string(selfcheck.Current):
		return pass("updates", "up to date with the latest release")
	case u.Release && u.State == string(selfcheck.Behind):
		return warn("updates", "a newer release is out: %s", selfcheck.Short(u.Remote)).WithFix("%s update", name)
	case u.State == string(selfcheck.Pinned):
		return pass("updates", "pinned to %s, not checked", selfcheck.Short(u.Pin)).
			WithHint("no update moves a pinned install; back to %s: %s update -f", tool.Branch(), name)
	case !u.Checked:
		return skip("updates", "not checked: %s", u.Reason)
	case u.State == string(selfcheck.Current):
		return pass("updates", "up to date with %s", src)
	case u.State == string(selfcheck.Behind):
		return warn("updates", "%s has moved on to %s", src, selfcheck.Short(u.Remote)).WithFix("%s update", name)
	case u.State == string(selfcheck.BranchGone):
		return warn("updates", "branch %s no longer exists on the remote", u.Branch).
			WithFix("%s update -f", name)
	}
	return warn("updates", "could not ask %s", u.Repo).WithHint("%s", u.Error)
}

func installChecks(name string) []Result {
	paths, err := install.Resolve()
	if err != nil {
		return []Result{fail("install", "%v", err)}
	}
	var out []Result
	if install.IsInstalled() {
		out = append(out, pass("install", "%s", paths.Prefix))
	} else {
		out = append(out, warn("install", "running from %s, not installed", install.Root()).
			WithHint("an installed copy updates itself and is on your PATH").WithFix("%s install", name))
	}
	if install.InPath(paths.BinDir) {
		out = append(out, pass("PATH", "%s is on PATH", paths.BinDir))
	} else {
		out = append(out, warn("PATH", "%s is not on PATH", paths.BinDir).
			WithHint("add to your shell rc file: export PATH=\"%s:$PATH\"", paths.BinDir))
	}
	out = append(out, completionCheck(name, paths))
	return out
}

func completionCheck(name string, paths *install.Paths) Result {
	if _, err := os.Stat(paths.CompletionFile()); err == nil {
		return pass("completion", "%s", paths.CompletionFile())
	}
	for _, sh := range cli.Shells {
		if t, err := cli.CompletionPath(sh); err == nil {
			if _, err := os.Stat(t.Path); err == nil {
				return pass("completion", "%s (%s)", t.Path, sh)
			}
		}
	}
	shell := filepath.Base(os.Getenv("SHELL"))
	if shell == "" || shell == "." {
		shell = "bash"
	}
	return warn("completion", "not installed").WithFix("%s completion install %s", name, shell)
}

func configChecks(name string, cfg *config.Config) []Result {
	var out []Result
	switch {
	case cfg.Err() != nil:
		out = append(out, fail("config file", "cannot read %s: %v", cfg.FilePath(), cfg.Err()).
			WithHint("the defaults are in force until it is readable"))
	case !cfg.Exists():
		out = append(out, pass("config file", "none yet, defaults in force").WithFix("%s setup", name))
	default:
		out = append(out, pass("config file", "%s", cfg.FilePath()))
	}
	if probs := cfg.Problems(); len(probs) > 0 {
		r := warn("settings", "%d value(s) ignored as invalid", len(probs))
		for _, p := range probs {
			r = r.WithHint("%s", p)
		}
		out = append(out, r.WithFix("%s config show", name))
	} else {
		out = append(out, pass("settings", "%d keys valid", len(config.Keys)))
	}
	au := cfg.Value("autoupdate")
	out = append(out, pass("autoupdate", "%s (%s)", au.Value, au.Source))
	return out
}

func terminalChecks(ctx *app.Context) []Result {
	var out []Result
	if platform.IsTTY() {
		out = append(out, pass("stdout", "a terminal"))
	} else {
		out = append(out, skip("stdout", "not a terminal (piped or captured): plain output"))
	}
	if platform.IsStdinTTY() {
		out = append(out, pass("stdin", "a terminal"))
	} else {
		out = append(out, skip("stdin", "not a terminal: questions cannot be asked"))
	}
	out = append(out, colourCheck(ctx))
	if w, ok := platform.TermWidth(); ok {
		r := pass("size", "%d×%d", w, platform.TermRows())
		if w < 80 {
			r = warn("size", "%d columns; listings are laid out for 80", w)
		}
		out = append(out, r)
	} else {
		out = append(out, skip("size", "unknown (no terminal)"))
	}
	out = append(out, unicodeCheck())
	return out
}

// colourCheck says whether colour is on, and if not, which rule turned it off, because "why is
// my output grey" has five possible answers.
func colourCheck(ctx *app.Context) Result {
	switch {
	case os.Getenv(tool.Env("FORCE_COLOR")) == "1":
		return pass("colour", "forced on by %s", tool.Env("FORCE_COLOR"))
	case os.Getenv("NO_COLOR") != "":
		return skip("colour", "off: NO_COLOR is set")
	case os.Getenv("TERM") == "dumb":
		return skip("colour", "off: TERM=dumb")
	case ctx.Flags.NoColor || ctx.Flags.JSON:
		return skip("colour", "off for this run (--no-color or --json)")
	case !platform.IsTTY():
		return skip("colour", "off: not a terminal")
	}
	ct, term := os.Getenv("COLORTERM"), os.Getenv("TERM")
	switch {
	case ct == "truecolor" || ct == "24bit":
		return pass("colour", "truecolor (COLORTERM=%s)", ct)
	case strings.Contains(term, "256color"):
		return pass("colour", "256 colours (TERM=%s)", term)
	}
	return pass("colour", "16 colours (TERM=%s)", term)
}

func unicodeCheck() Result {
	loc := os.Getenv("LC_ALL")
	if loc == "" {
		loc = os.Getenv("LC_CTYPE")
	}
	if loc == "" {
		loc = os.Getenv("LANG")
	}
	if runtime.GOOS == "windows" {
		return skip("unicode", "not checked on Windows")
	}
	l := strings.ToLower(loc)
	if strings.Contains(l, "utf-8") || strings.Contains(l, "utf8") {
		return pass("unicode", "%s", loc)
	}
	if loc == "" {
		loc = "unset"
	}
	return warn("unicode", "locale %s is not UTF-8; symbols may show as ?", loc).
		WithHint("export LANG=en_US.UTF-8 (or any UTF-8 locale)")
}

func toolChecks() []Result {
	var out []Result
	if p, ok := lookPath("git"); ok {
		v := "present"
		if b, err := exec.Command(p, "--version").Output(); err == nil {
			v = strings.TrimPrefix(strings.TrimSpace(string(b)), "git version ")
		}
		out = append(out, pass("git", "%s", v))
	} else {
		out = append(out, missingTool("git", "not installed; update needs it").WithHint("%s", packageHint("git")))
	}
	out = append(out, engineCheck())
	return out
}

// missingTool is the finding for a program that only a build from source needs. A tool that
// ships prebuilt binaries updates without it, so there it is a note and not a warning.
func missingTool(label, value string) Result {
	if tool.Releases() != "" {
		return skip(label, "%s", strings.Replace(value, "update", "only 'update -b' and 'update -c'", 1))
	}
	return warn(label, "%s", value)
}

// engineCheck distinguishes "no engine" from "installed but not running", because the fixes
// differ and a stopped Docker daemon is the ordinary case on a laptop.
func engineCheck() Result {
	if name, ok := containerEngine(); ok {
		return pass("container", "%s is running", name)
	}
	for _, name := range []string{"docker", "podman"} {
		if _, ok := lookPath(name); ok {
			return missingTool("container", name+" is installed but not answering; update builds in a container").
				WithHint("%s", engineHint())
		}
	}
	return missingTool("container", "no Docker or Podman; update builds in a container").
		WithHint("%s", engineHint())
}

// packageHint is how to install a command-line program on this OS, as one line. The container
// engine has its own (platform.InstallHint), because it needs a daemon or VM as well.
func packageHint(pkg string) string {
	switch runtime.GOOS {
	case "darwin":
		return "install with: brew install " + pkg
	case "linux":
		return "install with your package manager, e.g. sudo apt install " + pkg + " or sudo dnf install " + pkg
	}
	return "install " + pkg + " and make sure it is on PATH"
}

func dirChecks(cfg *config.Config) []Result {
	return []Result{
		writable("config dir", filepath.Dir(cfg.FilePath())),
		writable("cache dir", tool.CacheDir()),
		writable("state dir", tool.StateDir()),
	}
}

// writable checks a directory the tool writes to. A directory that does not exist yet is fine
// when its nearest existing parent is writable, since it will be created on first use; doctor
// itself creates nothing.
func writable(label, dir string) Result {
	d := dir
	for {
		st, err := os.Stat(d)
		if err == nil {
			if !st.IsDir() {
				return fail(label, "%s is not a directory", d)
			}
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			return fail(label, "no existing parent for %s", dir)
		}
		d = parent
	}
	f, err := os.CreateTemp(d, ".doctor-*")
	if err != nil {
		return fail(label, "%s is not writable", d).WithHint("%v", err)
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	if d != dir {
		return pass(label, "%s (created on first use)", dir)
	}
	return pass(label, "%s", dir)
}

// Placeholder reports whether repo points at a reserved example host (example.com, .org, .net
// and their subdomains, or the .example, .invalid, .test and .localhost names): the template's
// placeholder origin, not a repository anyone can answer for.
func Placeholder(repo string) bool {
	host := repo
	if u, err := url.Parse(repo); err == nil && u.Host != "" {
		host = u.Hostname()
	} else if at := strings.Index(repo, "@"); at >= 0 {
		// scp-style: git@host:path
		host = repo[at+1:]
		if c := strings.IndexAny(host, ":/"); c >= 0 {
			host = host[:c]
		}
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range []string{"example.com", "example.org", "example.net"} {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	for _, tld := range []string{".example", ".invalid", ".test", ".localhost"} {
		if strings.HasSuffix(host, tld) {
			return true
		}
	}
	return false
}
