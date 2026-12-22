package guide

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/term"

	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

// Options is one tool's manual.
type Options struct {
	// Text is the whole manual as one Markdown document: an H1 title, then one H2 per topic.
	Text string
	// FS holds the manual as one Markdown file per topic, used when Text is empty: every
	// *.md file in it, in path order, assembled by Load. Name the files with a numeric
	// prefix (01-getting-started.md) to order them.
	FS fs.FS
	// Title heads a manual assembled from FS. Empty means "<Name> guide".
	Title string
	// WebURL is where `guide --web` sends the reader; empty hides the flag.
	WebURL string
	// Name is the command name used in hints and errors; empty means tool.Name().
	Name string
}

const (
	minWidth     = 60
	maxWidth     = 110
	defaultWidth = 100
)

func (o Options) name() string {
	if o.Name != "" {
		return o.Name
	}
	return tool.Name()
}

// text is the manual's Markdown: Text, or the pages in FS assembled under the title.
func (o Options) text() (string, error) {
	if o.Text != "" || o.FS == nil {
		return o.Text, nil
	}
	title := o.Title
	if title == "" {
		title = o.name() + " guide"
	}
	return Load(o.FS, title)
}

// Details is the help text for the guide command itself, one line per entry, for a command
// table's long help.
func Details(opts Options) []string {
	name := opts.name()
	lines := []string{
		name + " guide                 the whole manual, paged when it is taller than the terminal",
		name + " guide --list          the topics, numbered",
		name + " guide <topic>         one topic, by number or name; a prefix or a word will do",
		name + " guide --raw [topic]   the Markdown as written, for a pipe or an editor",
	}
	if opts.WebURL != "" {
		lines = append(lines, name+" guide --web           open the manual in a browser")
	}
	return append(lines,
		"",
		"A long page goes through $PAGER, else less -R. Set NO_PAGER or "+tool.Env("NO_PAGER")+" to print it",
		"straight to the terminal.",
	)
}

// Run is the guide command: args are what followed `guide` on the command line (a topic,
// --list, --raw, --web). Rendered output goes to w, paged when w is a terminal and the text
// is taller than it.
func Run(w io.Writer, opts Options, args []string) error {
	name := opts.name()
	text, err := opts.text()
	if err != nil {
		return err
	}
	opts.Text = text
	var raw, list, web bool
	var words []string
	for _, a := range args {
		switch a {
		case "--raw":
			raw = true
		case "--list", "-l", "topics":
			list = true
		case "--web":
			web = true
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("unknown argument: %s  (try: %s help guide)", a, name)
			}
			words = append(words, a)
		}
	}
	if web {
		if opts.WebURL == "" {
			return fmt.Errorf("%s has no web guide", name)
		}
		_, _ = fmt.Fprintln(w, opts.WebURL)
		if err := platform.OpenURL(opts.WebURL); err != nil {
			_, _ = fmt.Fprintln(w, ui.StyleDim.Render("could not open a browser, follow the link above"))
		}
		return nil
	}
	if strings.TrimSpace(opts.Text) == "" {
		return fmt.Errorf("%s has no guide", name)
	}
	if list {
		_, _ = fmt.Fprint(w, topicList(opts.Text, name))
		return nil
	}
	md := opts.Text
	if len(words) > 0 {
		query := strings.Join(words, " ")
		section, ok := Section(md, query)
		if !ok {
			return fmt.Errorf("no topic %q in the %s guide, the topics are: %s", query, name, strings.Join(Topics(md), ", "))
		}
		md = section
	}
	if raw {
		_, err := io.WriteString(w, strings.TrimRight(md, "\n")+"\n")
		return err
	}
	tty := isTerminal(w)
	out := Render(md, width(tty))
	if opts.WebURL != "" {
		out = strings.ReplaceAll(out, diagramNote, webNote(name))
	}
	return page(w, out, tty)
}

func topicList(md, name string) string {
	topics := Topics(md)
	if len(topics) == 0 {
		return ui.StyleDim.Render("the guide has no topics, "+name+" guide prints all of it") + "\n"
	}
	var b strings.Builder
	digits := len(strconv.Itoa(len(topics)))
	for i, t := range topics {
		fmt.Fprintf(&b, "  %s  %s\n", ui.StyleAccent.Render(fmt.Sprintf("%*d", digits, i+1)), t)
	}
	b.WriteString("\n" + ui.StyleDim.Render("  "+name+" guide <topic>   one topic, by number or name") + "\n")
	return b.String()
}

func width(tty bool) int {
	if !tty {
		return defaultWidth
	}
	w, ok := platform.TermWidth()
	if !ok {
		return defaultWidth
	}
	return min(max(w, minWidth), maxWidth)
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func page(w io.Writer, text string, tty bool) error {
	if tty && platform.IsStdinTTY() && os.Getenv("NO_PAGER") == "" && tool.Getenv("NO_PAGER") == "" &&
		strings.Count(text, "\n") >= platform.TermRows() {
		if argv, ok := pager(); ok {
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Stdin = strings.NewReader(text)
			cmd.Stdout = w
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err == nil {
				return nil
			}
		}
	}
	_, err := io.WriteString(w, text)
	return err
}

func pager() ([]string, bool) {
	if p := strings.Fields(os.Getenv("PAGER")); len(p) > 0 {
		if bin, ok := platform.LookPath(p[0]); ok {
			if filepath.Base(bin) == "less" && len(p) == 1 && os.Getenv("LESS") == "" {
				p = append(p, "-R")
			}
			return append([]string{bin}, p[1:]...), true
		}
	}
	if bin, ok := platform.LookPath("less"); ok {
		return []string{bin, "-R"}, true
	}
	return nil, false
}

// Load assembles one manual from a directory of Markdown pages: every *.md file under fsys,
// in path order (none gives an empty manual), each page's headings moved one level down so its H1 becomes a topic (H2)
// under a new H1 title. A page without an H1 is headed by its file name, numeric prefix
// dropped ("02-configuration.md" is "Configuration").
//
// fsys can be an embed.FS as declared (paths keep their directory, which only affects the
// order) or an fs.Sub of one.
func Load(fsys fs.FS, title string) (string, error) {
	var paths []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(path.Ext(p), ".md") {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("read the guide: %w", err)
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("# " + title + "\n")
	for _, p := range paths {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return "", fmt.Errorf("read the guide: %w", err)
		}
		page := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		if page == "" {
			continue
		}
		b.WriteString("\n")
		if !hasTitle(page) {
			b.WriteString("## " + pageName(p) + "\n\n")
		}
		b.WriteString(demote(page) + "\n")
	}
	return b.String(), nil
}

func hasTitle(md string) bool {
	for _, h := range headings(md) {
		if h.level == 1 {
			return true
		}
	}
	return false
}

// pageName turns "docs/02-shell-mode.md" into "Shell mode".
func pageName(p string) string {
	n := strings.TrimSuffix(path.Base(p), path.Ext(p))
	n = strings.TrimLeft(n, "0123456789")
	n = strings.TrimLeft(n, "-_. ")
	n = strings.NewReplacer("-", " ", "_", " ").Replace(n)
	if n == "" {
		return p
	}
	return strings.ToUpper(n[:1]) + n[1:]
}

// demote moves every ATX heading outside a code fence one level down (H6 stays H6).
func demote(md string) string {
	lines := strings.Split(md, "\n")
	for _, h := range headings(md) {
		if h.level < 6 {
			l := lines[h.line]
			i := strings.Index(l, "#")
			lines[h.line] = l[:i] + "#" + l[i:]
		}
	}
	return strings.Join(lines, "\n")
}

// Topics lists the manual's topics: its H2 headings, as plain text, in order.
func Topics(md string) []string {
	var out []string
	for _, h := range headings(md) {
		if h.level == 2 {
			out = append(out, h.text)
		}
	}
	return out
}

// Section returns one topic, from its H2 heading to the next H1 or H2. query is a topic
// number (1-based), or matched case-insensitively against the topic names: exact, then
// prefix, then substring, the first match winning. A hyphen matches a space, so a file name
// ("getting-started") finds its topic ("Getting started").
func Section(md, query string) (string, bool) {
	lines := strings.Split(md, "\n")
	var sections []heading
	for _, h := range headings(md) {
		if h.level == 2 {
			sections = append(sections, h)
		}
	}
	pick := match(sections, query)
	if pick < 0 {
		return "", false
	}
	start := sections[pick].line
	end := len(lines)
	for _, h := range headings(md) {
		if h.line > start && h.level <= 2 {
			end = h.line
			break
		}
	}
	return strings.TrimRight(strings.Join(lines[start:end], "\n"), "\n") + "\n", true
}

func match(sections []heading, query string) int {
	norm := strings.NewReplacer("-", " ", "_", " ")
	q := norm.Replace(strings.ToLower(strings.TrimSpace(query)))
	if q == "" {
		return -1
	}
	if n, err := strconv.Atoi(q); err == nil {
		if n >= 1 && n <= len(sections) {
			return n - 1
		}
		return -1
	}
	tests := []func(string) bool{
		func(s string) bool { return s == q },
		func(s string) bool { return strings.HasPrefix(s, q) },
		func(s string) bool { return strings.Contains(s, q) },
	}
	for _, test := range tests {
		for i, s := range sections {
			if test(norm.Replace(strings.ToLower(s.text))) {
				return i
			}
		}
	}
	return -1
}

type heading struct {
	level int
	text  string
	line  int
}

func headings(md string) []heading {
	var out []heading
	fence := ""
	for i, line := range strings.Split(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if f := fenceOpen(trimmed); f != "" {
			fence = f
			continue
		}
		if level, text, ok := atx(line); ok {
			out = append(out, heading{level: level, text: plain(text), line: i})
		}
	}
	return out
}
