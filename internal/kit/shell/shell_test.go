package shell

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/prompt"
	"tailchess/internal/kit/registry"
	"tailchess/internal/kit/ui"
)

// tctx is the fixture tool's command context: what the wiring in a real tool builds from IO.
type tctx struct {
	ctx context.Context
	io  IO
}

func (c *tctx) printf(format string, a ...any) { _, _ = fmt.Fprintf(c.io.Stdout, format, a...) }

// fixtureTable is a small tool: a greeting with a dynamic positional and flags, a widgets
// command with subcommands one of which writes, a command that asks every kind of question,
// one that waits for its context, and a few that print awkward output.
func fixtureTable() *registry.Table[*tctx] {
	t := registry.New[*tctx]()
	t.SetAliases(map[string]string{"hi": "hello"})
	names := []string{"alpha", "beta", "betamax"}
	t.Register(registry.Command[*tctx]{Name: "hello", Summary: "Say hello",
		Pos:   []registry.Arg{{Name: "name", Optional: true, Values: func() []string { return names }}},
		Flags: []registry.Flag{{Long: "loud", Short: "l", Help: "shout"}, {Long: "times", Arg: "n", Help: "repeat"}},
		Run: func(c *tctx, args []string) int {
			name := "world"
			for _, a := range args {
				if !strings.HasPrefix(a, "-") {
					name = a
				}
			}
			c.printf("hello, %s\n", name)
			return 0
		}})
	t.Register(registry.Command[*tctx]{Name: "widgets", Summary: "List or delete widgets",
		Subcommands: map[string]string{"list": "widgets-list", "delete": "widgets-delete"},
		Run:         func(c *tctx, _ []string) int { c.printf("widgets: list or delete\n"); return 2 }})
	t.Register(registry.Command[*tctx]{Name: "widgets-list", Hidden: true, Summary: "List widgets",
		Run: func(c *tctx, _ []string) int { c.printf("alpha\nbeta\n"); return 0 }})
	t.Register(registry.Command[*tctx]{Name: "widgets-delete", Hidden: true, Summary: "Delete a widget", Writes: true,
		Pos: []registry.Arg{{Name: "widget", Values: registry.Static("alpha", "beta")}},
		Run: func(c *tctx, args []string) int {
			c.printf("deleted %s (confirmed %v)\n", strings.Join(args, " "), c.io.Confirmed)
			return 0
		}})
	t.Register(registry.Command[*tctx]{Name: "quiz", Summary: "Ask every kind of question",
		Run: func(c *tctx, _ []string) int {
			c.printf("starting the quiz\n")
			name, err := c.io.Ask.Ask("Your name?", "nobody")
			if err != nil {
				c.printf("quiz: %v\n", err)
				return 130
			}
			secret, err := c.io.Ask.AskSecret("A secret?", "")
			if err != nil {
				return 130
			}
			ok, err := c.io.Ask.YesNo("Proceed?", false)
			if err != nil {
				return 130
			}
			gate, err := c.io.Ask.Gate("Type the name to confirm:", name)
			if err != nil {
				return 130
			}
			c.printf("name=%s secret-len=%d proceed=%v gate=%v\n", name, len(secret), ok, gate)
			return 0
		}})
	t.Register(registry.Command[*tctx]{Name: "wait", Summary: "Wait until stopped",
		Run: func(c *tctx, _ []string) int {
			c.printf("working 50%%")
			<-c.ctx.Done()
			c.printf("\ncancelled\n")
			return 130
		}})
	t.Register(registry.Command[*tctx]{Name: "wide", Summary: "Print wide runes",
		Run: func(c *tctx, _ []string) int {
			c.printf("\x1b[32m名前\x1b[0m alpha 日本語 beta\n")
			c.printf("%s\n", "long:"+strings.Repeat("x", 300)+":end")
			return 0
		}})
	t.Register(registry.Command[*tctx]{Name: "copy", Summary: "Copy a value",
		Run: func(c *tctx, _ []string) int {
			c.printf("%s", ui.ClipboardSequence("value-42"))
			c.printf("copied it\n")
			return 0
		}})
	t.Register(registry.Command[*tctx]{Name: "boom", Summary: "Panic",
		Run: func(*tctx, []string) int { panic("kaboom") }})
	t.Register(registry.Command[*tctx]{Name: "shell", Summary: "Open the shell",
		Run: func(*tctx, []string) int { return 0 }})
	return t
}

func fixtureSpec() Spec {
	t := fixtureTable()
	run := func(ctx context.Context, cmd *registry.Command[*tctx], args []string, io IO) int {
		return cmd.Run(&tctx{ctx: ctx, io: io}, args)
	}
	return Spec{
		Word: "TAILCHESS", Short: "MT", Tagline: "an example tool",
		Commands: FromTable(t, run, "shell"),
		Quick:    []string{"hello", "widgets"},
		History:  "-",
		Status: func() Status {
			return Status{
				Header:  []string{ui.StyleBold.Render("3 widgets"), "store ready"},
				Verdict: ui.StylePass.Render("● ready"),
				Facts:   []string{"last run 2h ago"},
				Cards:   []Card{{Title: "STATS", Tag: "3 runs", Lines: []string{"widgets 3", "runs 12"}}},
			}
		},
		Art: func(w, h int, _ time.Duration) []string {
			out := make([]string, h)
			for i := range out {
				out[i] = strings.Repeat("▀", w)
			}
			return out
		},
	}
}

func harness(t *testing.T) *Harness {
	t.Helper()
	h := NewHarness(fixtureSpec(), 120, 40)
	h.Press("alt+2")
	return h
}

func transcript(h *Harness) string { return strings.Join(h.Transcript(h.m.name), "\n") }

func TestEveryLetterHasAGlyphAndRowsAreEqualWidth(t *testing.T) {
	for _, w := range []string{"ABCDEFGHIJKLMNOPQRSTUVWXYZ", "TAILCHESS", "WIDGETS"} {
		if !Spells(w) {
			t.Fatalf("%s: a letter has no glyph", w)
		}
		rows := Mark(w)
		if len(rows) != 3 {
			t.Fatalf("%s: %d rows", w, len(rows))
		}
		for _, r := range rows {
			if ansi.StringWidth(r) != ansi.StringWidth(rows[0]) {
				t.Fatalf("%s: rows differ in width: %q", w, rows)
			}
		}
	}
	if Spells("M!") {
		t.Fatal("! has no glyph")
	}
}

func TestTheFrameIsExactlyTheTerminal(t *testing.T) {
	for _, size := range [][2]int{{160, 48}, {200, 60}, {120, 30}, {90, 24}, {60, 16}, {48, 12}, {30, 8}} {
		out := Frame(fixtureSpec(), size[0], size[1], 9*time.Second)
		rows := strings.Split(out, "\n")
		if len(rows) != size[1] {
			t.Fatalf("%dx%d: %d rows", size[0], size[1], len(rows))
		}
		for i, r := range rows {
			if w := ansi.StringWidth(r); w > size[0] {
				t.Fatalf("%dx%d: row %d is %d wide", size[0], size[1], i, w)
			}
		}
	}
	// And with the menu open, a question asked, and a tab in front.
	h := harness(t)
	h.Type("hello b")
	h.Press("tab")
	for _, f := range []string{h.Frame()} {
		if n := len(strings.Split(f, "\n")); n != 40 {
			t.Fatalf("with the menu open the frame is %d rows", n)
		}
	}
}

func TestHomeCarriesTheToolsWords(t *testing.T) {
	out := ansi.Strip(Frame(fixtureSpec(), 160, 48, 0))
	for _, want := range []string{Mark("TAILCHESS")[0], "3 widgets", "1 home", spaced("TAILCHESS"), "● ready", "STATS", "SESSION", "TRANSCRIPT", "every command and key", "hello"} {
		if !strings.Contains(out, want) {
			t.Fatalf("frame lacks %q:\n%s", want, out)
		}
	}
}

func TestANarrowHeaderTakesTheShortMark(t *testing.T) {
	out := ansi.Strip(Frame(fixtureSpec(), 60, 20, 0))
	if strings.Contains(out, Mark("TAILCHESS")[0]) || !strings.Contains(out, Mark("MT")[0]) {
		t.Fatalf("narrow frame should carry the short mark:\n%s", out)
	}
}

// The home page is one band: the wordmark once, beside the art, with the header facts next to
// it, and no spaced title saying the name a second time. A narrow or short terminal keeps the
// header and the hero apart.
func TestHomeIsOneBandWithASingleMark(t *testing.T) {
	s := fixtureSpec()
	s.OneBand = true
	out := ansi.Strip(Frame(s, 160, 48, 0))
	if n := strings.Count(out, Mark("TAILCHESS")[0]); n != 1 {
		t.Fatalf("the mark appears %d times:\n%s", n, out)
	}
	if strings.Contains(out, spaced("TAILCHESS")) {
		t.Fatalf("the band still spells the title out:\n%s", out)
	}
	rows := strings.Split(out, "\n")
	if !strings.Contains(rows[BandRows(160, 48)], "1 home") {
		t.Fatalf("the tab strip is not right under the band:\n%s", out)
	}
	if BandRows(60, 20) != 0 || BandRows(160, 20) != 0 {
		t.Fatal("a small terminal should keep the header and hero apart")
	}
}

func TestSplitQuotesAndEscapes(t *testing.T) {
	got, err := Split(`hello --times "2, 7" a\ b ''`)
	if err != nil || strings.Join(got, "|") != "hello|--times|2, 7|a b|" {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := Split(`"open`); err != ErrQuote {
		t.Fatalf("want ErrQuote, got %v", err)
	}
	for _, w := range []string{"plain", "two words", "it's", `back\slash`, ""} {
		if got, err := Split(quoteWord(w)); err != nil || len(got) != 1 || got[0] != w {
			t.Fatalf("quoteWord(%q) does not come back: %q %v", w, got, err)
		}
	}
}

func TestKeepColorDropsCursorMovesAndKeepsColourAndLinks(t *testing.T) {
	in := "\x1b[2K\x1b[31mred\x1b[0m\t\x1b]8;;https://example.com\x07x\x1b]8;;\x07\x1b[1A\x1b[38:2:1:2:3mtc"
	if got := keepColor(in); got != "\x1b[31mred\x1b[0m    \x1b]8;;https://example.com\x07x\x1b]8;;\x07\x1b[38:2:1:2:3mtc" {
		t.Fatalf("got %q", got)
	}
}

func TestTheClipboardSequenceIsPickedOutOfALine(t *testing.T) {
	rest, clips := takeClipboard("before" + ui.ClipboardSequence("one") + "mid\x1b]52;c;" + "dHdv" + "\x1b\\after")
	if rest != "beforemidafter" || len(clips) != 2 || clips[0] != "one" || clips[1] != "two" {
		t.Fatalf("rest %q clips %q", rest, clips)
	}
}

func TestTheSplitterKeepsLinesLiveTextAndOverlongLines(t *testing.T) {
	var got []event
	emit := func(ev event) bool { got = append(got, ev); return true }
	var sp splitter
	sp.feed([]byte("one\r\ntw"), emit)
	sp.feed([]byte("o\nstep 1\rstep 2"), emit)
	sp.feed([]byte("\r\n"), emit)
	sp.feed([]byte(strings.Repeat("x", maxLine+10)+"\nnext\n"), emit)
	sp.feed([]byte("last"), emit)
	sp.flush(emit)
	var lines, live []string
	for _, ev := range got {
		if ev.partial {
			live = append(live, ev.live)
		} else {
			lines = append(lines, ev.line)
		}
	}
	if len(lines) != 6 || lines[0] != "one" || lines[1] != "two" || lines[2] != "step 2" {
		t.Fatalf("a carriage return rewrites the line: %q", short(lines))
	}
	if len(lines[3]) != maxLine || lines[4] != "next" || lines[5] != "last" {
		t.Fatalf("an overlong line keeps its head, the next line follows, the last is flushed: %q", short(lines))
	}
	if len(live) < 2 || live[0] != "tw" || live[1] != "step 2" {
		t.Fatalf("live %q", short(live))
	}
}

func short(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		if len(s) > 20 {
			s = s[:20] + "…"
		}
		out[i] = s
	}
	return out
}

func TestCompletionNamesSubcommandsFlagsAndValues(t *testing.T) {
	h := harness(t)
	h.Type("hell")
	h.Press("tab")
	if h.Line() != "hello " {
		t.Fatalf("one candidate is applied with a space: %q", h.Line())
	}
	h.Press("tab")
	if !strings.Contains(h.Frame(), "alpha") || !strings.Contains(h.Frame(), "betamax") {
		t.Fatalf("the positional values are offered in the menu:\n%s", h.Frame())
	}
	h.Type("b")
	h.Press("tab")
	if h.Line() != "hello beta" {
		t.Fatalf("several candidates extend to what they share: %q", h.Line())
	}
	h.Press("tab")
	if h.Line() != "hello beta" || h.m.menu.sel != 0 {
		t.Fatalf("tab again walks the menu: %q sel %d", h.Line(), h.m.menu.sel)
	}
	h.Press("tab")
	if h.Line() != "hello betamax" {
		t.Fatalf("and on: %q", h.Line())
	}
	h.Press("shift+tab")
	if h.Line() != "hello beta" {
		t.Fatalf("shift+tab walks back: %q", h.Line())
	}
	h.Press("ctrl+u")
	h.Type("hello --")
	h.Press("tab")
	if !strings.Contains(h.Frame(), "--loud") || !strings.Contains(h.Frame(), "--times") {
		t.Fatalf("a dash offers the flags:\n%s", h.Frame())
	}
	h.Press("esc", "ctrl+u")
	h.Type("hello --times ")
	h.Press("tab")
	if h.Line() != "hello --times " || h.m.menu.open() {
		t.Fatalf("a flag's value completes nothing: %q", h.Line())
	}
	h.Press("ctrl+u")
	h.Type("widgets d")
	h.Press("tab")
	h.Press("tab")
	if h.Line() != "widgets delete alpha" && h.Line() != "widgets delete " {
		t.Fatalf("subcommand then its positional: %q", h.Line())
	}
	h.Press("ctrl+u")
	h.Type("h")
	h.Press("tab")
	for _, want := range []string{"hello", "help", "hi", "history"} {
		if !contains(h.m.menu.cands, want) {
			t.Fatalf("the first word completes commands, aliases and builtins: %q", h.m.menu.cands)
		}
	}
	if contains(h.m.menu.cands, "widgets-list") {
		t.Fatal("hidden commands are not offered")
	}
}

func TestAnUnknownWordIsRefusedNotRun(t *testing.T) {
	h := harness(t)
	h.Run("frobnicate now")
	if !strings.Contains(transcript(h), "frobnicate is not a tchess command") {
		t.Fatalf("got %q", transcript(h))
	}
	if h.Tab() != h.m.name {
		t.Fatal("the answer is in the tool tab, in front")
	}
}

func TestHelpListsEveryCommandAndBuiltin(t *testing.T) {
	h := harness(t)
	h.Run("help")
	got := transcript(h)
	for _, want := range []string{"hello [name]", "Say hello", "widgets", "quiz", "clear", "close", "mouse", "history", "exit"} {
		if !strings.Contains(got, want) {
			t.Fatalf("help lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "widgets-delete") || strings.Contains(got, "Open the shell") {
		t.Fatalf("hidden and skipped commands are not listed:\n%s", got)
	}
}

func TestAnInProcessCommandStreamsIntoTheTab(t *testing.T) {
	h := harness(t)
	h.Run("hello alpha")
	h.Run("hi")
	got := transcript(h)
	if !strings.Contains(got, "❯ hello alpha\nhello, alpha\n✔ hello done") || !strings.Contains(got, "hello, world") {
		t.Fatalf("got %q", got)
	}
	if h.Err() != nil {
		t.Fatal(h.Err())
	}
}

func TestAPanickingCommandFailsAndTheShellStays(t *testing.T) {
	h := harness(t)
	h.Run("boom")
	if !strings.Contains(transcript(h), "✘ boom: panic: kaboom") || h.Quit() {
		t.Fatalf("got %q", transcript(h))
	}
}

func TestEveryKindOfQuestionIsAnsweredOnThePromptLine(t *testing.T) {
	dir := t.TempDir()
	s := fixtureSpec()
	s.History = filepath.Join(dir, "history")
	h := NewHarness(s, 120, 40)
	h.Run("quiz")
	if h.Asking() != "Your name?" || !strings.Contains(h.Frame(), "? Your name? [nobody]") {
		t.Fatalf("the question takes the prompt line:\n%s", h.Frame())
	}
	if !strings.Contains(h.Frame(), "starting the quiz") {
		t.Fatal("what the command printed before asking is in view")
	}
	h.Run("widget")
	if h.Asking() != "A secret?" {
		t.Fatalf("next question: %q", h.Asking())
	}
	h.Type("hunter2")
	if strings.Contains(h.Frame(), "hunter2") {
		t.Fatal("a secret is not echoed")
	}
	h.Press("enter")
	h.Run("y")
	h.Run("widget")
	got := transcript(h)
	if !strings.Contains(got, "name=widget secret-len=7 proceed=true gate=true") {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(got, "? Your name? widget") || !strings.Contains(got, "? A secret? ••••••") || !strings.Contains(got, "? Proceed? yes") {
		t.Fatalf("questions and answers stay in the transcript: %q", got)
	}
	data, _ := os.ReadFile(s.History)
	if strings.Contains(string(data), "hunter2") || strings.Contains(string(data), "widget") || !strings.Contains(string(data), "quiz") {
		t.Fatalf("answers never reach the history: %q", data)
	}
}

func TestRefusingAQuestionCancelsTheCommand(t *testing.T) {
	h := harness(t)
	h.Type("half typed")
	h.Run("quiz")
	if h.Asking() == "" {
		// The line typed before enter was "half typedquiz"; start clean.
		h.Press("ctrl+u")
		h.Run("quiz")
	}
	h.Press("esc")
	got := transcript(h)
	if !strings.Contains(got, "quiz: "+prompt.ErrInterrupted.Error()) || !strings.Contains(got, "exited 130") {
		t.Fatalf("got %q", got)
	}
	if h.Asking() != "" {
		t.Fatal("the question is gone")
	}
}

func TestAMutatingCommandAsksFirst(t *testing.T) {
	h := harness(t)
	h.Run("widgets list")
	if h.Asking() != "" {
		t.Fatal("a command that only reads runs at once")
	}
	h.Run("widgets delete alpha")
	if !strings.HasPrefix(h.Asking(), "widgets: ") {
		t.Fatalf("a writer asks first: %q", h.Asking())
	}
	h.Run("n")
	if got := transcript(h); !strings.Contains(got, "nothing ran") || strings.Contains(got, "deleted") {
		t.Fatalf("no means nothing ran: %q", got)
	}
	h.Run("widgets delete beta")
	h.Run("y")
	if got := transcript(h); !strings.Contains(got, "deleted beta (confirmed true)") {
		t.Fatalf("yes runs it, confirmed: %q", got)
	}
	h.Run("widgets delete alpha --yes")
	if h.Asking() != "" || !strings.Contains(transcript(h), "deleted alpha --yes") {
		t.Fatalf("--yes on the line is the confirmation: %q", transcript(h))
	}
}

func TestTheFirstCtrlCStopsTheJobTheSecondLeaves(t *testing.T) {
	h := harness(t)
	// The job never goes idle on its own, so the harness's wait is short here.
	h.Timeout = 100 * time.Millisecond
	h.Run("wait")
	if !errors.Is(h.Err(), ErrNotIdle) {
		t.Fatalf("a job that only waits leaves the harness busy: %v", h.Err())
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(h.Frame(), "working 50%") && time.Now().Before(deadline) {
		h.Send(nil)
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(h.Frame(), "working 50%") {
		t.Fatalf("the line being written shows live:\n%s", h.Frame())
	}
	h.Timeout = 10 * time.Second
	h.Press("ctrl+c")
	if h.Quit() {
		t.Fatal("the first ctrl+c stops the job, not the shell")
	}
	got := transcript(h)
	if !strings.Contains(got, "cancelled") || !strings.Contains(got, "■ wait stopped") {
		t.Fatalf("got %q", got)
	}
	h.Press("ctrl+c")
	if !h.Quit() {
		t.Fatal("the second ctrl+c leaves")
	}
}

func TestCtrlDOnAnEmptyLineLeaves(t *testing.T) {
	h := harness(t)
	h.Type("x")
	h.Press("ctrl+d")
	if h.Quit() || h.Line() != "x" {
		t.Fatal("ctrl+d with text on the line deletes, it does not leave")
	}
	h.Press("ctrl+u", "ctrl+d")
	if !h.Quit() {
		t.Fatal("ctrl+d on an empty line leaves")
	}
	h = harness(t)
	h.Press("ctrl+c")
	if h.Quit() {
		t.Fatal("one ctrl+c on an idle shell only warns")
	}
	h.Press("ctrl+c")
	if !h.Quit() {
		t.Fatal("two leave")
	}
}

func TestHistoryPersistsAndSearchesByPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "shell-history")
	s := fixtureSpec()
	s.History = path
	h := NewHarness(s, 120, 40)
	h.Run("hello alpha")
	h.Run("widgets list")
	h.Run("hello beta")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("history file: %v %v", info, err)
	}
	h = NewHarness(s, 120, 40)
	h.Press("up")
	if h.Line() != "hello beta" {
		t.Fatalf("history survives the session: %q", h.Line())
	}
	h.Press("ctrl+u")
	h.Type("w")
	h.Press("up")
	if h.Line() != "widgets list" {
		t.Fatalf("up walks the lines with the typed prefix: %q", h.Line())
	}
	h.Press("down")
	if h.Line() != "w" {
		t.Fatalf("down comes back to the draft: %q", h.Line())
	}
	h.Press("ctrl+u", "ctrl+r")
	h.Type("hello")
	if !strings.Contains(h.Frame(), "→  hello beta") {
		t.Fatalf("ctrl+r finds the newest match:\n%s", h.Frame())
	}
	h.Press("ctrl+r")
	if !strings.Contains(h.Frame(), "→  hello alpha") {
		t.Fatalf("ctrl+r again finds an older one:\n%s", h.Frame())
	}
	h.Press("right")
	if h.Line() != "hello alpha" {
		t.Fatalf("a motion key takes the match into the line: %q", h.Line())
	}
}

func TestDraggingCopiesTheCellsUnderTheMouse(t *testing.T) {
	h := harness(t)
	h.Run("wide")
	y := h.Row("名前 alpha")
	if y < 0 {
		t.Fatalf("no row:\n%s", h.Frame())
	}
	x := h.Col(y, "alpha")
	h.Drag(x, y, x+4, y)
	if c := h.Copied(); len(c) != 1 || c[0] != "alpha" {
		t.Fatalf("copied %q", c)
	}
	if !strings.Contains(h.Styled(), reverse+"alpha"+resetSGR) {
		t.Fatal("the selection is painted in reverse video")
	}
	// Starting on the right half of a wide rune takes the whole rune.
	x0 := h.Col(y, "名前")
	h.Drag(x0+1, y, x0+2, y)
	if c := h.Copied(); c[len(c)-1] != "名前" {
		t.Fatalf("wide runes are copied whole: %q", c[len(c)-1])
	}
	h.DoubleClick(h.Col(y, "日本語")+2, y)
	if c := h.Copied(); c[len(c)-1] != "日本語" {
		t.Fatalf("double-click takes the word: %q", c[len(c)-1])
	}
	ly := h.Row("long:xxx")
	h.TripleClick(3, ly)
	if c := h.Copied(); c[len(c)-1] != "long:"+strings.Repeat("x", 300)+":end" {
		t.Fatalf("triple-click takes the whole line, past the edge: %q", short(c[len(c)-1:]))
	}
	before := len(h.Copied())
	h.Click(x, y)
	if n := len(h.Copied()); n != before {
		t.Fatalf("a click copies nothing: %d copies", n)
	}
	// Across rows: the end of the first, the start of the second.
	h.Drag(h.Col(y, "beta"), y, 4, ly)
	if c := h.Copied(); c[len(c)-1] != "beta\nlong" {
		t.Fatalf("a drag over two rows: %q", c[len(c)-1])
	}
}

func TestMouseCaptureTurnsOff(t *testing.T) {
	h := harness(t)
	h.Run("wide")
	y := h.Row("名前 alpha")
	h.Press("alt+m")
	if h.m.View().MouseMode != 0 {
		t.Fatal("alt+m turns mouse reporting off")
	}
	h.Drag(2, y, 10, y)
	if len(h.Copied()) != 0 {
		t.Fatal("with reporting off the terminal selects, not the shell")
	}
	h.Run("mouse on")
	if h.m.View().MouseMode == 0 {
		t.Fatal("mouse on turns it back on")
	}
}

func TestACommandsClipboardWriteIsForwarded(t *testing.T) {
	h := harness(t)
	h.Run("copy")
	if c := h.Copied(); len(c) != 1 || c[0] != "value-42" {
		t.Fatalf("copied %q", c)
	}
	if strings.Contains(transcript(h), "52;") {
		t.Fatal("the sequence does not reach the transcript")
	}
}

func TestTheWheelScrollsTheTranscript(t *testing.T) {
	h := harness(t)
	for i := 0; i < 30; i++ {
		h.Run("hello")
	}
	h.Wheel(2)
	if h.m.tabs[1].off != 2*wheelLines || !strings.Contains(h.Frame(), "scrolled back") {
		t.Fatalf("off %d", h.m.tabs[1].off)
	}
	h.Wheel(-5)
	if h.m.tabs[1].off != 0 {
		t.Fatal("the wheel comes back to the bottom")
	}
}

func TestKeysSwitchTabs(t *testing.T) {
	h := NewHarness(fixtureSpec(), 120, 40)
	h.Press("tab")
	if h.m.active != 1 {
		t.Fatal("tab on an empty line moves to the next tab")
	}
	h.Press("alt+1")
	if h.m.active != 0 {
		t.Fatal("alt+1 is home")
	}
}

func TestRunRefusesWithoutATerminal(t *testing.T) {
	defer platform.SetTTYForTest(false)()
	if err := Run(fixtureSpec()); !errors.Is(err, ErrNoTerminal) {
		t.Fatalf("got %v", err)
	}
}

func TestAChildJobStreamsIntoItsTabAndEndsWithItsExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	m := newModel(fixtureSpec())
	r, err := startRunner([]string{"/bin/sh", "-c", "printf 'one\\ntwo\\r2\\n'; exit 3"}, childEnv(nil, 100), 100)
	if err != nil {
		t.Fatal(err)
	}
	tb := &tab{name: "job", job: r, command: "job", started: time.Now(), state: tabRunning}
	m.tabs = append(m.tabs, tb)
	for cmd := wait(tb); cmd != nil; {
		jm, ok := cmd().(jobMsg)
		if !ok {
			break
		}
		cmd = m.onJob(jm)
		if jm.ev.done {
			break
		}
	}
	got := ansi.Strip(strings.Join(tb.lines, "\n"))
	if !strings.Contains(got, "one\n2\n✘ job exited 3") || tb.state != tabFailed {
		t.Fatalf("got %q state %d", got, tb.state)
	}
}

func TestAJobEndsWhenItExitsEvenIfAGrandchildHoldsTheTerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	r, err := startRunner([]string{"/bin/sh", "-c", "sleep 20 & echo started"}, childEnv(nil, 100), 100)
	if err != nil {
		t.Fatal(err)
	}
	defer r.stop()
	got := make(chan event, 1)
	go func() {
		for {
			if ev := r.next(); ev.done {
				got <- ev
				return
			}
		}
	}()
	select {
	case ev := <-got:
		if ev.code != 0 {
			t.Fatalf("exit %d", ev.code)
		}
	case <-time.After(drainGrace + 5*time.Second):
		t.Fatal("the job still runs after its process exited")
	}
}

// A screen command that refuses to start prints why on stderr, and the alt screen comes back over
// it: the tab keeps the last lines, colour stripped, blank lines dropped.
func TestTailBufferKeepsTheLastLinesOfStderr(t *testing.T) {
	tb := &tailBuffer{max: 2}
	_, _ = tb.Write([]byte("\x1b[31mERROR\x1b[0m one\n\n  two\nthree\n"))
	got := tb.lines()
	if len(got) != 2 || got[0] != "  two" || got[1] != "three" {
		t.Fatalf("lines = %q", got)
	}
}

func TestTheEditorKillsWordsAndSplices(t *testing.T) {
	var e Editor
	e.Set("hello big   ")
	e.Key("ctrl+w")
	if e.Text() != "hello " {
		t.Fatalf("ctrl+w takes the word and the spaces after it: %q", e.Text())
	}
	e.Set("hello wor rest")
	e.cur = 9
	e.Splice(6, 9, "world")
	if e.Text() != "hello world rest" || e.Cursor() != 11 {
		t.Fatalf("splice: %q %d", e.Text(), e.Cursor())
	}
	e.Insert("a\tb\nc\x07")
	if !strings.Contains(e.Text(), "a b c") {
		t.Fatalf("pasted control characters: %q", e.Text())
	}
}

// ctrl+z suspends an idle shell and refuses while a job runs: Bubble Tea stops the whole
// process group, so the job would stop with it.
func TestCtrlZSuspendsOnlyWhenIdle(t *testing.T) {
	h := harness(t)
	cmd := h.m.key(tea.Key(KeyPress("ctrl+z")))
	if cmd == nil {
		t.Fatal("ctrl+z on an idle shell did nothing")
	}
	if _, ok := cmd().(tea.SuspendMsg); !ok {
		t.Fatal("ctrl+z on an idle shell does not suspend")
	}
	h.Timeout = 100 * time.Millisecond
	h.Run("wait")
	if cmd := h.m.key(tea.Key(KeyPress("ctrl+z"))); cmd != nil {
		t.Fatal("ctrl+z suspended with a job running")
	}
	if !strings.Contains(h.m.toast, "only when nothing runs") {
		t.Errorf("the refusal says nothing: %q", h.m.toast)
	}
	h.Timeout = 10 * time.Second
	h.Press("ctrl+c")
	h.Send(tea.ResumeMsg{})
	if h.Quit() {
		t.Fatal("resuming left the shell")
	}
}

// The shell asks for focus reports and rests its animation while the window is in the
// background.
func TestFocusPausesTheAnimation(t *testing.T) {
	h := harness(t)
	if !h.m.View().ReportFocus {
		t.Fatal("the view does not ask for focus reports")
	}
	h.Send(tea.BlurMsg{})
	if !h.m.blurred || h.m.moving() {
		t.Fatal("a blurred shell still animates")
	}
	h.Send(tea.FocusMsg{})
	if h.m.blurred {
		t.Fatal("focus did not come back")
	}
}

// The harness runs tea.Sequence's commands, in order, as Bubble Tea does.
func TestTheHarnessRunsASequence(t *testing.T) {
	h := harness(t)
	paste := func(s string) tea.Cmd { return func() tea.Msg { return tea.PasteMsg{Content: s} } }
	h.Send(tea.Sequence(paste("one "), paste("two"))())
	if h.Line() != "one two" {
		t.Fatalf("the sequence typed %q", h.Line())
	}
}

// A full theme's colours travel in the View, where the renderer sets and resets them; a
// theme that follows the terminal sets none.
func TestAFullThemePaintsThroughTheView(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv(ui.EnvForceColor, "1")
	t.Setenv(ui.EnvColorProfile, "")
	t.Setenv(ui.EnvNoBg, "")
	t.Cleanup(platform.SetTTYForTest(true))
	ui.InitColor(false)
	t.Cleanup(func() {
		_ = ui.SetTheme(ui.DefaultTheme)
		ui.ResetTerminal()
		ui.InitColor(false)
	})
	ui.SetViewPaints(true)
	t.Cleanup(func() { ui.SetViewPaints(false) })
	if err := ui.SetTheme("forest"); err != nil {
		t.Fatal(err)
	}
	h := harness(t)
	v := h.m.View()
	if v.BackgroundColor == nil || v.ForegroundColor == nil {
		t.Fatal("forest's colours are not in the view")
	}
	if err := ui.SetTheme(ui.DefaultTheme); err != nil {
		t.Fatal(err)
	}
	if v := h.m.View(); v.BackgroundColor != nil {
		t.Error("a terminal-following theme paints the background")
	}
}

// A tool's own mark takes the place of the box font: its art, one row with the plain name, or
// an empty row for no mark at all. The frame is still exactly the terminal, and a mark with
// fewer rows than facts keeps every fact.
func TestTheHeaderDrawsTheToolsOwnMark(t *testing.T) {
	marks := map[string][]string{
		"art":   {"▛▀▜ ▛▀▜", "▌ ▐ ▌ ▐", "▙▄▟ ▙▄▟"},
		"plain": {"TAILCHESS"},
		"none":  {""},
		"tall":  {"1111", "2222", "3333", "4444", "5555"},
	}
	for name, logo := range marks {
		for _, band := range []bool{false, true} {
			s := fixtureSpec()
			s.Logo, s.OneBand = logo, band
			for _, size := range [][2]int{{160, 48}, {120, 30}, {90, 24}, {60, 16}, {48, 12}} {
				out := Frame(s, size[0], size[1], 9*time.Second)
				rows := strings.Split(out, "\n")
				if len(rows) != size[1] {
					t.Fatalf("%s band=%v %dx%d: %d rows", name, band, size[0], size[1], len(rows))
				}
				for i, r := range rows {
					if w := ansi.StringWidth(r); w > size[0] {
						t.Fatalf("%s band=%v %dx%d: row %d is %d wide", name, band, size[0], size[1], i, w)
					}
				}
			}
			out := ansi.Strip(Frame(s, 160, 48, 0))
			if strings.Contains(out, Mark("TAILCHESS")[0]) {
				t.Fatalf("%s band=%v: the box font is still drawn:\n%s", name, band, out)
			}
			for _, want := range []string{"3 widgets", "store ready", "job"} {
				if !strings.Contains(out, want) {
					t.Fatalf("%s band=%v: the header lost the fact %q:\n%s", name, band, want, out)
				}
			}
			if name == "tall" && strings.Contains(out, "4444") {
				t.Fatalf("a mark is at most three rows:\n%s", out)
			}
		}
	}
	s := fixtureSpec()
	s.Logo, s.ShortLogo = []string{"A VERY LONG MARK THAT NEEDS ROOM"}, []string{"AV"}
	if out := ansi.Strip(Frame(s, 60, 20, 0)); strings.Contains(out, "A VERY LONG") || !strings.Contains(out, "AV") {
		t.Fatalf("a narrow header takes the short rows:\n%s", out)
	}
}
