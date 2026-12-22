package guide

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/tool"
	"tailchess/internal/kit/ui"
)

const manual = `# tchess guide

The whole manual, in one page.

## Install

Run **this** once:

` + "```bash\ntchess install\ntchess doctor\n```" + `

## Infra

- widget
  - kv
    - deep
- gizmo
* gadget

1. first
2. second

| Service | Port | State |
|:--|--:|:-:|
| widget | 8500 | up |
| gizmo-db | 27017 | down |

> a quote
> continued

---

See [the docs](https://example.com/docs) and ` + "`tchess up`" + `.

### Ports

Details here.

## Infra tips

` + "```mermaid\nflowchart LR\n  A[Laptop] -->|https| B(Server)\n  B --> C{Store}\n  A -- seeds --> C((Queue))\n  A -->|https| B\n  C -.-> D\n  B ==> D[Done]\n```" + `

` + "```mermaid\nsequenceDiagram\n  participant A as Alice\n  A->>Bob: hello there\n  Bob-->>A: hi\n```" + `

` + "```mermaid\npie\n  \"a\" : 1\n```" + `
`

func TestMain(m *testing.M) {
	_ = os.Setenv("NO_COLOR", "1")
	tool.Set(tool.Identity{Name: "tchess"})
	ui.InitColor(false)
	os.Exit(m.Run())
}

func render(t *testing.T, md string) string {
	t.Helper()
	return ansi.Strip(Render(md, 80))
}

func lineWith(t *testing.T, out, needle string) string {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, needle) {
			return l
		}
	}
	t.Fatalf("no line with %q in:\n%s", needle, out)
	return ""
}

func TestHeadings(t *testing.T) {
	out := render(t, "# Title\n\n## Section ##\n\n### Sub\n\n#### Deep\n\n#nothash")
	lines := strings.Split(out, "\n")
	if lines[0] != "Title" || lines[1] != strings.Repeat("━", 80) {
		t.Errorf("h1: %q %q", lines[0], lines[1])
	}
	if lines[3] != "Section" || lines[4] != strings.Repeat("─", 80) {
		t.Errorf("h2: %q %q", lines[3], lines[4])
	}
	if !strings.Contains(out, "\nSub\n") || !strings.Contains(out, "\nDeep\n") || !strings.Contains(out, "#nothash") {
		t.Errorf("h3 h4 or not a heading:\n%s", out)
	}
}

func TestListNesting(t *testing.T) {
	out := render(t, manual)
	for _, want := range []string{"• widget", "  ◦ kv", "    ▪ deep", "• gizmo", "• gadget", "1. first", "2. second"} {
		if l := lineWith(t, out, strings.TrimLeft(want, " ")); l != want {
			t.Errorf("got %q, want %q", l, want)
		}
	}
}

func TestListWraps(t *testing.T) {
	out := ansi.Strip(Render("- "+strings.Repeat("word ", 30), 40))
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 3 || !strings.HasPrefix(lines[1], "  word") {
		t.Fatalf("hanging indent:\n%s", out)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 40 {
			t.Errorf("too wide: %q", l)
		}
	}
}

func TestTableAlignment(t *testing.T) {
	out := render(t, manual)
	head := lineWith(t, out, "Service")
	rows := []string{lineWith(t, out, "widget  "), lineWith(t, out, "gizmo-db")}
	if head != "  Service  │  Port │ State" {
		t.Errorf("header %q", head)
	}
	if rows[0] != "  widget   │  8500 │  up" || rows[1] != "  gizmo-db │ 27017 │ down" {
		t.Errorf("rows %q", rows)
	}
	if rule := lineWith(t, out, "┼"); rule != "  ─────────┼───────┼──────" {
		t.Errorf("rule %q", rule)
	}
}

func TestTableShrinksToWidth(t *testing.T) {
	md := "| a | b |\n|---|---|\n| " + strings.Repeat("long ", 20) + "| x |\n"
	out := ansi.Strip(Render(md, 40))
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if ansi.StringWidth(l) > 40 {
			t.Errorf("too wide: %q", l)
		}
	}
}

func TestCodeBlock(t *testing.T) {
	out := render(t, manual)
	if !strings.Contains(out, "  bash\n  │ tchess install\n  │ tchess doctor") {
		t.Errorf("code block:\n%s", out)
	}
	if !strings.Contains(out, "Run this once:") {
		t.Errorf("bold markers kept:\n%s", out)
	}
}

func TestLinkAndInlineCode(t *testing.T) {
	out := render(t, manual)
	if l := lineWith(t, out, "See"); l != "See the docs https://example.com/docs and tchess up." {
		t.Errorf("link %q", l)
	}
	if got := render(t, "<https://example.com>"); got != "https://example.com\n" {
		t.Errorf("autolink %q", got)
	}
}

func TestQuoteAndRule(t *testing.T) {
	out := render(t, manual)
	if !strings.Contains(out, "│ a quote continued") {
		t.Errorf("quote:\n%s", out)
	}
	if !strings.Contains(out, "\n"+strings.Repeat("─", 80)+"\n\nSee") {
		t.Errorf("rule:\n%s", out)
	}
}

func TestMermaidFlowchart(t *testing.T) {
	out := render(t, manual)
	want := []string{
		"diagram, as text",
		"  Laptop  ->  Server  (https)",
		"  Server  ->  Store",
		"  Laptop  ->  Store  (seeds)",
		"  Store   ->  Done",
		"  Server  ->  Done",
	}
	if !strings.Contains(out, strings.Join(want, "\n")+"\n") {
		t.Errorf("flowchart:\n%s", out)
	}
	if strings.Count(out, "Laptop  ->  Server") != 1 || strings.Contains(out, "-->") {
		t.Errorf("not deduplicated or raw:\n%s", out)
	}
}

func TestMermaidSequenceAndOther(t *testing.T) {
	out := render(t, manual)
	if !strings.Contains(out, "  Alice -> Bob: hello there\n  Bob -> Alice: hi") {
		t.Errorf("sequence:\n%s", out)
	}
	if !strings.Contains(out, "diagram, as text\n  pie\n    \"a\" : 1") {
		t.Errorf("other diagram:\n%s", out)
	}
}

// The diagram note points at --web only for a manual that has a web guide.
func TestDiagramNoteMentionsTheWebGuideOnlyWhenThereIsOne(t *testing.T) {
	var plain, web strings.Builder
	if err := Run(&plain, Options{Text: manual, Name: "tchess"}, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), "--web") {
		t.Errorf("a manual without a web guide mentions --web:\n%s", plain.String())
	}
	if err := Run(&web, Options{Text: manual, Name: "tchess", WebURL: "https://example.com/guide"}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(web.String(), "the drawing: tchess guide --web") {
		t.Errorf("a manual with a web guide does not point at it:\n%s", web.String())
	}
}

func TestTopics(t *testing.T) {
	got := strings.Join(Topics(manual), "|")
	if got != "Install|Infra|Infra tips" {
		t.Errorf("topics %q", got)
	}
}

func TestSection(t *testing.T) {
	cases := map[string]string{
		"infra":   "## Infra\n",
		"INSTALL": "## Install\n",
		"inst":    "## Install\n",
		"tips":    "## Infra tips\n",
		"3":       "## Infra tips\n",
		"1":       "## Install\n",
	}
	for q, prefix := range cases {
		s, ok := Section(manual, q)
		if !ok || !strings.HasPrefix(s, prefix) {
			t.Errorf("%q: %v %q", q, ok, firstLine(s))
		}
		if strings.Contains(s, "# tchess guide") {
			t.Errorf("%q carries the title", q)
		}
	}
	s, _ := Section(manual, "infra")
	if !strings.Contains(s, "### Ports") || strings.Contains(s, "## Infra tips") {
		t.Errorf("section bounds:\n%s", s)
	}
	for _, q := range []string{"nope", "0", "4", ""} {
		if _, ok := Section(manual, q); ok {
			t.Errorf("%q matched", q)
		}
	}
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

func TestRunRaw(t *testing.T) {
	var b bytes.Buffer
	if err := Run(&b, Options{Text: manual}, []string{"--raw"}); err != nil {
		t.Fatal(err)
	}
	if b.String() != strings.TrimRight(manual, "\n")+"\n" {
		t.Errorf("raw changed the text")
	}
	b.Reset()
	if err := Run(&b, Options{Text: manual}, []string{"--raw", "ports"}); err == nil {
		t.Errorf("an h3 is not a topic")
	}
	if err := Run(&b, Options{Text: manual}, []string{"--raw", "infra", "tips"}); err != nil || !strings.HasPrefix(b.String(), "## Infra tips\n") {
		t.Errorf("raw section: %v %q", err, b.String())
	}
}

func TestRunList(t *testing.T) {
	var b bytes.Buffer
	if err := Run(&b, Options{Text: manual}, []string{"--list"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.String(), "  1  Install\n  2  Infra\n  3  Infra tips\n") || !strings.Contains(b.String(), "tchess guide <topic>") {
		t.Errorf("list:\n%s", b.String())
	}
	var c bytes.Buffer
	if err := Run(&c, Options{Text: manual}, []string{"topics"}); err != nil || c.String() != b.String() {
		t.Errorf("topics differs: %v", err)
	}
}

func TestRunSectionAndErrors(t *testing.T) {
	var b bytes.Buffer
	if err := Run(&b, Options{Text: manual}, []string{"2"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.String(), "Infra\n") || strings.Contains(b.String(), "Infra tips") {
		t.Errorf("section:\n%s", b.String())
	}
	err := Run(&b, Options{Text: manual}, []string{"nope"})
	if err == nil || !strings.Contains(err.Error(), "Install, Infra, Infra tips") {
		t.Errorf("unknown topic: %v", err)
	}
	if err := Run(&b, Options{Text: manual}, []string{"--web"}); err == nil {
		t.Errorf("--web without a url")
	}
	if err := Run(&b, Options{Text: manual}, []string{"--bogus"}); err == nil {
		t.Errorf("unknown flag accepted")
	}
	if err := Run(&b, Options{}, nil); err == nil {
		t.Errorf("empty guide accepted")
	}
}

func TestDetails(t *testing.T) {
	text := strings.Join(Details(Options{}), "\n")
	if !strings.Contains(text, "tchess guide --list") || strings.Contains(text, "--web") || !strings.Contains(text, "TCHESS_NO_PAGER") {
		t.Errorf("details:\n%s", text)
	}
	if !strings.Contains(strings.Join(Details(Options{WebURL: "https://x", Name: "othertool"}), "\n"), "othertool guide --web") {
		t.Errorf("details with web")
	}
}

func TestLoadAssemblesPagesInOrder(t *testing.T) {
	pages := fstest.MapFS{
		"guide/02-configuration.md":   {Data: []byte("# Configuration\n\nFiles.\n\n## Precedence\n\n```md\n# not a heading\n```\n")},
		"guide/01-getting-started.md": {Data: []byte("# Getting started\r\n\r\nHello.\r\n")},
		"guide/03-shell-mode.md":      {Data: []byte("No title here.\n")},
		"guide/notes.txt":             {Data: []byte("# ignored\n")},
		"guide/04-empty.md":           {Data: []byte("\n")},
	}
	md, err := Load(pages, "tchess guide")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(Topics(md), "|"); got != "Getting started|Configuration|Shell mode" {
		t.Errorf("topics %q\n%s", got, md)
	}
	if !strings.HasPrefix(md, "# tchess guide\n") || !strings.Contains(md, "### Precedence") || !strings.Contains(md, "\n# not a heading\n") {
		t.Errorf("headings not demoted outside fences only:\n%s", md)
	}
	if empty, err := Load(fstest.MapFS{}, "x"); err != nil || empty != "" {
		t.Errorf("no pages = %q, %v", empty, err)
	}
}

func TestRunFromFS(t *testing.T) {
	pages := fstest.MapFS{
		"01-getting-started.md": {Data: []byte("# Getting started\n\nRun `tchess hello`.\n")},
		"02-updating.md":        {Data: []byte("# Updating\n\nRun `tchess update`.\n")},
	}
	var b bytes.Buffer
	if err := Run(&b, Options{FS: pages}, []string{"getting-started"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.String(), "Getting started\n") || strings.Contains(b.String(), "Updating") {
		t.Errorf("section from FS:\n%s", b.String())
	}
	b.Reset()
	if err := Run(&b, Options{FS: pages}, []string{"--list"}); err != nil || !strings.Contains(b.String(), "2  Updating") {
		t.Errorf("list from FS: %v\n%s", err, b.String())
	}
	if err := Run(&b, Options{FS: fstest.MapFS{}}, nil); err == nil {
		t.Errorf("an empty FS is a guide")
	}
}

func TestNoEscapesWithoutColour(t *testing.T) {
	out := Render(manual+"\n***bold italic*** ~~gone~~ `code`\n", 80)
	if strings.Contains(out, "\x1b") {
		t.Errorf("escape in plain output: %q", out)
	}
}

// The sample manual the kit ships renders within its width, and every page is a topic.
func TestShippedManual(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "docs", "guide")
	if _, err := os.Stat(dir); err != nil {
		t.Skip("no docs/guide in this tree")
	}
	md, err := Load(os.DirFS(dir), "tchess guide")
	if err != nil {
		t.Fatal(err)
	}
	if len(Topics(md)) < 3 {
		t.Fatalf("topics %q", Topics(md))
	}
	for _, w := range []int{60, 100} {
		for _, l := range strings.Split(Render(md, w), "\n") {
			if ansi.StringWidth(l) > w {
				t.Errorf("width %d exceeded: %q", w, l)
			}
		}
	}
}
