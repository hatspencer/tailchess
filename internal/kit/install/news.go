package install

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

// News is what an update says after installing: the commit subjects between the build that was
// installed and the one that replaced it, read from the update's own clone, and for every
// submodule the clone pins differently, the same for the submodule. An update to an older
// commit (`update -c`) lists the commits it took out instead.
//
// The clone is shallow, so it is deepened first, blobs left out: commit messages are all this
// needs, and a few hundred of them cost about a second even on a slow link. Everything here is
// best-effort. A fetch that fails, or an installed commit that is not in the deepened history
// (a local dirty build, a branch switch, an install older than NewsDepth), still shows the most
// recent commits rather than nothing, and says that is what they are.
const (
	NewsDepth        = 200
	NewsShown        = 15
	newsSubjectWidth = 96
)

// Change is one commit.
type Change struct {
	Hash    string
	Subject string
}

// Bump is a submodule pinned at a different commit by the new build: a vendored library
// moving from one tag to the next, usually.
type Bump struct {
	Path string
	// From and To are short hashes; FromTag and ToTag the tags at them, when there are.
	From, To       string
	FromTag, ToTag string
	// Added is a submodule the old build did not have.
	Added   bool
	Changes []Change
}

// News is the whole report.
type News struct {
	From  string
	To    string
	Found bool
	// Back is an update that went back to an older commit: Changes are then the commits it
	// took out, From's history that To does not have.
	Back    bool
	Changes []Change
	Bumps   []Bump
}

func gitIn(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	return string(out), err
}

// ReadNews reads what changed in the clone in dir between the installed version and to.
func ReadNews(dir, installed, to string) News {
	n := News{From: BaseCommit(installed), To: to}
	_, _ = gitIn(dir, "fetch", "--quiet", "--deepen", strconv.Itoa(NewsDepth), "--filter=blob:none")
	var paths []string
	if s := tool.Subdir(); s != "" {
		paths = []string{"--", s}
	}
	logOf := func(rev ...string) []Change {
		args := append(append([]string{"log", "--no-merges", "--format=%h%x1f%s"}, rev...), paths...)
		out, err := gitIn(dir, args...)
		if err != nil {
			return nil
		}
		return ParseLog(out)
	}
	if n.From != "" {
		if _, err := gitIn(dir, "rev-parse", "--verify", "--quiet", n.From+"^{commit}"); err == nil {
			n.Found = true
		}
	}
	switch {
	case !n.Found:
		n.Changes = logOf("-n", strconv.Itoa(NewsShown))
	default:
		n.Changes = logOf(n.From + "..HEAD")
		if len(n.Changes) == 0 {
			n.Changes = logOf("HEAD.." + n.From)
			n.Back = len(n.Changes) > 0
		}
	}
	if n.Found {
		n.Bumps = readBumps(dir, n.From)
	}
	return n
}

// readBumps compares every submodule's pinned commit at from with HEAD's.
func readBumps(dir, from string) []Bump {
	out, err := gitIn(dir, "config", "--file", ".gitmodules", "--get-regexp", `^submodule\..*\.path$`)
	if err != nil {
		return nil
	}
	var bumps []Bump
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		path := fields[1]
		was, now := gitlink(dir, from, path), gitlink(dir, "HEAD", path)
		if now == "" || was == now {
			continue
		}
		b := Bump{Path: path, To: short(now), Added: was == ""}
		if !b.Added {
			b.From = short(was)
		}
		sub := filepath.Join(dir, path)
		tags := remoteTags(sub)
		b.FromTag, b.ToTag = tags[was], tags[now]
		if !b.Added {
			_, _ = gitIn(sub, "fetch", "--quiet", "--deepen", strconv.Itoa(NewsDepth), "--filter=blob:none")
			if log, err := gitIn(sub, "log", "--no-merges", "--format=%h%x1f%s", was+".."+now); err == nil {
				b.Changes = ParseLog(log)
			}
		}
		bumps = append(bumps, b)
	}
	return bumps
}

// gitlink is the commit a tree pins a submodule path at, or "" when it has none there.
func gitlink(dir, rev, path string) string {
	out, err := gitIn(dir, "ls-tree", rev, "--", path)
	if err != nil {
		return ""
	}
	f := strings.Fields(out)
	if len(f) < 3 || f[1] != "commit" {
		return ""
	}
	return f[2]
}

// remoteTags maps a commit to the tag at it, read from the submodule's remote, which knows
// every tag whatever the shallow checkout fetched. Peeled entries win, so an annotated tag
// maps from its commit rather than from the tag object.
func remoteTags(dir string) map[string]string {
	tags := map[string]string{}
	out, err := gitIn(dir, "ls-remote", "--tags", "origin")
	if err != nil {
		return tags
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || !strings.HasPrefix(f[1], "refs/tags/") {
			continue
		}
		name := strings.TrimPrefix(f[1], "refs/tags/")
		if peeled, ok := strings.CutSuffix(name, "^{}"); ok {
			tags[f[0]] = peeled
			continue
		}
		if _, set := tags[f[0]]; !set {
			tags[f[0]] = name
		}
	}
	return tags
}

func short(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// BaseCommit is the commit an installed version was built from: the hash without a -dirty
// suffix, or "" for anything that is not a hash at all.
func BaseCommit(v string) string {
	v = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(v), "-dirty"))
	if len(v) < 7 {
		return ""
	}
	for _, r := range v {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return ""
		}
	}
	return v
}

// ParseLog reads `git log --format=%h%x1f%s`.
func ParseLog(out string) []Change {
	var cs []Change
	for _, line := range strings.Split(out, "\n") {
		hash, subject, ok := strings.Cut(strings.TrimSpace(line), "\x1f")
		if !ok || hash == "" {
			continue
		}
		cs = append(cs, Change{Hash: hash, Subject: clip(strings.TrimSpace(subject), newsSubjectWidth)})
	}
	return cs
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-3])) + "..."
}

// Headline is the line above the list, or "" when there is nothing to say: a forced
// reinstall of the same commit has no news.
func (n News) Headline(arrow, source string) string {
	count := len(n.Changes)
	switch {
	case n.Found && count == 0:
		return ""
	case n.Found && n.Back:
		return "went back  " + n.From + " " + arrow + " " + n.To + ", taking out " + plural(count, "commit")
	case n.Found:
		return "what's new  " + n.From + " " + arrow + " " + n.To + "  (" + plural(count, "commit") + ")"
	case count == 0:
		return ""
	case n.From != "":
		return "latest on " + source + "  (" + n.From + " is not in the last " + strconv.Itoa(NewsDepth) + " commits)"
	default:
		return "latest on " + source
	}
}

// Shown is the part of the list that is printed, and how many were left out.
func (n News) Shown() ([]Change, int) { return shown(n.Changes) }

func shown(cs []Change) ([]Change, int) {
	if len(cs) <= NewsShown {
		return cs, 0
	}
	return cs[:NewsShown], len(cs) - NewsShown
}

// Headline is the line for one submodule bump: "kit  v0.1.0 → v0.2.0  (3 commits)".
func (b Bump) Headline(arrow string) string {
	name := filepath.Base(b.Path)
	at := func(hash, tag string) string {
		if tag != "" {
			return tag
		}
		return hash
	}
	if b.Added {
		return name + "  added at " + at(b.To, b.ToTag)
	}
	line := name + "  " + at(b.From, b.FromTag) + " " + arrow + " " + at(b.To, b.ToTag)
	if len(b.Changes) > 0 {
		line += "  (" + plural(len(b.Changes), "commit") + ")"
	}
	return line
}

// PrintNews writes the report: the tool's own commits, then one block per submodule bump.
func PrintNews(p *ui.Printer, n News, source string) {
	if head := n.Headline("→", source); head != "" {
		p.Info("%s", head)
		printChanges(p, n.Changes)
	}
	for _, b := range n.Bumps {
		p.Info("%s", b.Headline("→"))
		printChanges(p, b.Changes)
	}
}

func printChanges(p *ui.Printer, cs []Change) {
	list, more := shown(cs)
	for _, c := range list {
		p.Detail("%s  %s", ui.StyleCyan.Render(c.Hash), c.Subject)
	}
	if more > 0 {
		p.Detail("%s", ui.StyleDim.Render("+ "+plural(more, "more commit")))
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
