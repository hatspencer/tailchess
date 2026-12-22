package ui

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/platform"
)

// fxHarness puts the package where a modern interactive terminal puts it, with a buffer
// standing in for that terminal, so the animated path is reachable from a test.
func fxHarness(t *testing.T) *bytes.Buffer {
	t.Helper()
	forceTruecolor(t)
	t.Setenv("CI", "")
	t.Setenv(EnvNoFx, "")
	t.Setenv(EnvNoAnim, "")
	t.Setenv("TCHESS_SHELL", "")
	t.Setenv("TERM", "xterm-256color")
	resetFx()
	buf := &bytes.Buffer{}
	prevTerm, prevSleep, prevKeys := fxTerm, fxSleep, fxKeyWatch
	fxTerm = buf
	fxSleep = func(time.Duration) { time.Sleep(2 * time.Millisecond) }
	fxKeyWatch = func() (func(), func() bool) { return func() {}, func() bool { return false } }
	t.Cleanup(func() {
		fxTerm, fxSleep, fxKeyWatch = prevTerm, prevSleep, prevKeys
		resetFx()
		SetJSON(false)
		SetQuiet(false)
		SetAnimate(true)
		fxCancel.Store(nil)
	})
	return buf
}

// screen replays what a terminal would do with the bytes and returns what it shows: enough
// of a VT100 for the sequences this package emits, carriage return, newline, cursor up,
// erase to end of line and of screen, and colour and cursor-visibility sequences ignored.
func screen(b []byte) string {
	lines := [][]rune{{}}
	row, col := 0, 0
	grow := func() {
		for len(lines) <= row {
			lines = append(lines, []rune{})
		}
	}
	rs := []rune(string(b))
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '\x1b' && i+1 < len(rs) && rs[i+1] == '[':
			j := i + 2
			for j < len(rs) && (rs[j] < '@' || rs[j] > '~') {
				j++
			}
			if j >= len(rs) {
				i = j
				continue
			}
			params := string(rs[i+2 : j])
			switch rs[j] {
			case 'A':
				n, err := strconv.Atoi(params)
				if err != nil {
					n = 1
				}
				row = max(0, row-n)
			case 'K':
				grow()
				if col < len(lines[row]) {
					lines[row] = lines[row][:col]
				}
			case 'J':
				grow()
				if col < len(lines[row]) {
					lines[row] = lines[row][:col]
				}
				lines = lines[:row+1]
			}
			i = j
		case r == '\x1b' && i+1 < len(rs) && rs[i+1] == ']':
			for i < len(rs) && rs[i] != '\x07' {
				i++
			}
		case r == '\r':
			col = 0
		case r == '\n':
			row++
			col = 0
			grow()
		default:
			grow()
			for len(lines[row]) < col {
				lines[row] = append(lines[row], ' ')
			}
			if col < len(lines[row]) {
				lines[row][col] = r
			} else {
				lines[row] = append(lines[row], r)
			}
			col++
		}
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimRight(string(l), " ")
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

var sampleRows = [][]string{
	{"sprocket", "9f3c2a1", "x2"},
	{"flange", "41be07d", "x2"},
	{"gasket", "0b9d4c2", "x1"},
}

// every effect, and the method a command would have called without it.
type fxCase struct {
	name      string
	animated  func(p *Printer)
	reference func(p *Printer)
}

var fxCases = []fxCase{
	{"burst", func(p *Printer) { p.HeadingVerdict(true, "RESULT: %s", StyleGreen.Render("ALL CHECKS PASSED")) },
		func(p *Printer) { p.Heading("RESULT: %s", StyleGreen.Render("ALL CHECKS PASSED")) }},
	{"glitch", func(p *Printer) { p.HeadingVerdict(false, "RESULT: %s", StyleRed.Render("2 CHECK(S) FAILED")) },
		func(p *Printer) { p.Heading("RESULT: %s", StyleRed.Render("2 CHECK(S) FAILED")) }},
	{"typewriter", func(p *Printer) { p.Typewriter("  " + StyleWhite.Render("the widget settled")) },
		func(p *Printer) { p.Plain("  %s", StyleWhite.Render("the widget settled")) }},
	{"cascade", func(p *Printer) { p.CascadeListing(sampleRows) }, func(p *Printer) { p.Listing(sampleRows) }},
	{"verdict wave", func(p *Printer) {
		p.VerdictLine(true, "  %s rolled out  %s", StylePass.Render("✔"), StyleDim.Render("12s · 4 readings"))
	}, func(p *Printer) { p.OK("rolled out  %s", StyleDim.Render("12s · 4 readings")) }},
	{"verdict glitch", func(p *Printer) {
		p.VerdictLine(false, "  %s timed out  %s", StyleFail.Render("✘"), StyleDim.Render("5m · 30 readings"))
	}, func(p *Printer) { p.Bad("timed out  %s", StyleDim.Render("5m · 30 readings")) }},
	{"gate verdict", func(p *Printer) { p.VerdictLine(true, "%s", "  "+StylePass.Render("PASS")+"  4 of 4  ·  31s") },
		func(p *Printer) { p.Plain("%s", "  "+StylePass.Render("PASS")+"  4 of 4  ·  31s") }},
}

// The non-negotiable one. Wherever an effect may not draw, it prints the very bytes the
// plain method prints, and not one more.
func TestEffectsAreByteIdenticalWhereTheyMayNotDraw(t *testing.T) {
	conditions := map[string]func(t *testing.T){
		"NO_COLOR": func(t *testing.T) {
			t.Setenv("NO_COLOR", "1")
			t.Setenv("TCHESS_FORCE_COLOR", "")
			InitColor(false)
		},
		"TERM=dumb":           func(t *testing.T) { t.Setenv("TERM", "dumb"); t.Setenv("TCHESS_FORCE_COLOR", ""); InitColor(false) },
		"--no-color":          func(t *testing.T) { t.Setenv("TCHESS_FORCE_COLOR", ""); InitColor(true) },
		"--json":              func(t *testing.T) { SetJSON(true) },
		"--quiet":             func(t *testing.T) { SetQuiet(true) },
		"CI":                  func(t *testing.T) { t.Setenv("CI", "true") },
		"pipe":                func(t *testing.T) { t.Cleanup(platform.SetTTYForTest(false)) },
		EnvNoAnim:             func(t *testing.T) { t.Setenv(EnvNoAnim, "1") },
		EnvNoFx:               func(t *testing.T) { t.Setenv(EnvNoFx, "1") },
		"animate off":         func(t *testing.T) { SetAnimate(false) },
		"ssh":                 func(t *testing.T) { t.Setenv("SSH_CONNECTION", "10.0.0.1 1 10.0.0.2 22") },
		"inside a shell pane": func(t *testing.T) { t.Setenv("TCHESS_SHELL", "1") },
	}
	for cname, apply := range conditions {
		for _, c := range fxCases {
			t.Run(cname+"/"+c.name, func(t *testing.T) {
				buf := fxHarness(t)
				apply(t)
				var ref bytes.Buffer
				c.reference(New(&ref))
				c.animated(New(buf))
				if buf.String() != ref.String() {
					t.Errorf("with %s the %s effect wrote\n%q\nwant the plain\n%q", cname, c.name, buf.String(), ref.String())
				}
			})
		}
	}
}

// A writer that is not the terminal, which is every Printer a test, a parallel worker or a
// capture hands in, never animates, whatever the environment says.
func TestEffectsNeverDrawOnAWriterThatIsNotTheTerminal(t *testing.T) {
	fxHarness(t)
	for _, c := range fxCases {
		var got, ref bytes.Buffer
		c.reference(New(&ref))
		c.animated(New(&got))
		if got.String() != ref.String() {
			t.Errorf("%s drew on a writer that is not the terminal: %q", c.name, got.String())
		}
	}
}

// Where it may draw, it draws, and what is left on screen is exactly the plain output. The
// cursor is hidden for the effect and shown again after it.
func TestEveryEffectSettlesOnThePlainOutput(t *testing.T) {
	for _, c := range fxCases {
		t.Run(c.name, func(t *testing.T) {
			buf := fxHarness(t)
			var ref bytes.Buffer
			ref.WriteString("above\n")
			c.reference(New(&ref))
			ref.WriteString("below\n")

			buf.WriteString("above\n")
			c.animated(New(buf))
			buf.WriteString("below\n")

			raw := buf.String()
			if !strings.Contains(raw, "\x1b[?25l") {
				t.Fatalf("%s did not animate: %q", c.name, raw)
			}
			if strings.LastIndex(raw, "\x1b[?25h") < strings.LastIndex(raw, "\x1b[?25l") {
				t.Errorf("%s left the cursor hidden", c.name)
			}
			if got, want := screen(buf.Bytes()), screen(ref.Bytes()); got != want {
				t.Errorf("%s left\n%s\nwant\n%s", c.name, got, want)
			}
		})
	}
}

// The budget is the whole run's, not each effect's. Three verdicts in a row add at most
// fxBudget between them, and whatever is past it prints plain.
func TestTheBudgetCapsTheTimeEffectsAddToARun(t *testing.T) {
	buf := fxHarness(t)
	p := New(buf)
	start := time.Now()
	for i := 0; i < 4; i++ {
		p.HeadingVerdict(true, "RESULT %d", i)
	}
	if took := time.Since(start); took > fxBudget+150*time.Millisecond {
		t.Errorf("four verdicts took %s, want at most about %s", took, fxBudget)
	}
	if fxSpent > fxBudget+50*time.Millisecond {
		t.Errorf("spent %s, budget %s", fxSpent, fxBudget)
	}
	tail := buf.String()[strings.LastIndex(buf.String(), "RESULT 2")-40:]
	if strings.Contains(tail[40:], "\x1b[?25l") {
		t.Errorf("an effect past the budget still animated")
	}
}

// Any key ends the effect on its settled frame and switches the rest off, and the key is
// only polled, so it is still there for whatever reads next.
func TestAKeySkipsToTheSettledFrameAndTheRest(t *testing.T) {
	buf := fxHarness(t)
	polls := 0
	restored := false
	fxKeyWatch = func() (func(), func() bool) {
		return func() { restored = true }, func() bool { polls++; return polls > 2 }
	}
	p := New(buf)
	start := time.Now()
	p.HeadingVerdict(true, "RESULT: done")
	if took := time.Since(start); took > 120*time.Millisecond {
		t.Errorf("a key took %s to end the effect", took)
	}
	if !restored {
		t.Errorf("the input mode was not handed back")
	}
	var ref bytes.Buffer
	New(&ref).Heading("RESULT: done")
	if screen(buf.Bytes()) != screen(ref.Bytes()) {
		t.Errorf("skipped effect left %q", screen(buf.Bytes()))
	}

	buf.Reset()
	p.HeadingVerdict(false, "RESULT: again")
	ref.Reset()
	New(&ref).Heading("RESULT: again")
	if buf.String() != ref.String() {
		t.Errorf("after a skip the next effect still animated: %q", buf.String())
	}
}

// The dispatcher's forced quit calls ResetTerminal and then os.Exit, which runs no defers.
// An effect caught mid-frame must still give the cursor and the input mode back.
func TestResetTerminalHandsBackAnEffectInFlight(t *testing.T) {
	buf := fxHarness(t)
	restored := false
	fxKeyWatch = func() (func(), func() bool) { return func() { restored = true }, func() bool { return false } }
	s := fxBegin(buf)
	_ = s
	ResetTerminal()
	if !restored || !strings.HasSuffix(buf.String(), "\x1b[?25h") {
		t.Errorf("ResetTerminal left the effect's terminal state: restored=%v out=%q", restored, buf.String())
	}
	if fxRestore.Load() != nil {
		t.Errorf("the hand-back stayed registered")
	}
	// And between effects it emits nothing, so a pipe is never written to.
	buf.Reset()
	ResetTerminal()
	if buf.Len() != 0 {
		t.Errorf("ResetTerminal with no effect wrote %q", buf.String())
	}
}

// The first Ctrl-C settles everything at once.
func TestAnInterruptSettlesAtOnce(t *testing.T) {
	buf := fxHarness(t)
	done := make(chan struct{})
	close(done)
	SetFxCancel(done)
	var ref bytes.Buffer
	New(&ref).Heading("RESULT: x")
	New(buf).HeadingVerdict(true, "RESULT: x")
	if buf.String() != ref.String() {
		t.Errorf("an interrupted run still animated: %q", buf.String())
	}
}

// ── frames ──────────────────────────────────────────────────────────────────

func TestTheCometIsAlwaysExactlyItsWidth(t *testing.T) {
	forceTruecolor(t)
	for ms := 0; ms < 6000; ms += 7 {
		got := cometAt(TrackWidth, time.Duration(ms)*time.Millisecond)
		if n := ansi.StringWidth(got); n != TrackWidth {
			t.Fatalf("at %dms the comet is %d cells, want %d: %q", ms, n, TrackWidth, got)
		}
		if !strings.Contains(got, "●") {
			t.Fatalf("at %dms the comet has no head", ms)
		}
	}
}

func TestTheStarsComeOutOnlyOnALongWait(t *testing.T) {
	forceTruecolor(t)
	for ms := 0; ms < int(starsAfter/time.Millisecond); ms += 50 {
		plain := ansi.Strip(cometAt(TrackWidth, time.Duration(ms)*time.Millisecond))
		if strings.ContainsAny(plain, "✧") {
			t.Fatalf("stars at %dms, before the wait was long", ms)
		}
	}
	seen := false
	for ms := int(starsAfter / time.Millisecond); ms < 20000; ms += 350 {
		if strings.ContainsAny(ansi.Strip(cometAt(TrackWidth, time.Duration(ms)*time.Millisecond)), "·✧") {
			seen = true
		}
	}
	if !seen {
		t.Errorf("no stars on a long wait")
	}
}

func TestTheBarIsItsWidthAndFillsMonotonically(t *testing.T) {
	forceTruecolor(t)
	prev := -1
	for i := 0; i <= 200; i++ {
		f := float64(i) / 200
		got := barAt(f, TrackWidth, time.Duration(i)*13*time.Millisecond)
		if n := ansi.StringWidth(got); n != TrackWidth {
			t.Fatalf("at %.3f the bar is %d cells", f, n)
		}
		filled := 0
		for _, r := range ansi.Strip(got) {
			if r != '─' && r != ' ' {
				filled++
			}
		}
		if filled < prev {
			t.Fatalf("the bar shrank at %.3f", f)
		}
		prev = filled
	}
	if prev != TrackWidth {
		t.Errorf("a full bar has %d filled cells, want %d", prev, TrackWidth)
	}
}

// The last frame of the burst is the heading, so the hand-over to the settled lines is
// invisible.
func TestTheBurstEndsOnTheHeading(t *testing.T) {
	forceTruecolor(t)
	lines := headingLines("RESULT: " + StyleGreen.Render("ALL CHECKS PASSED"))
	got := celebrateFrame(lines, 1)
	for i := range lines {
		if a, b := strings.TrimRight(ansi.Strip(got[i]), " "), ansi.Strip(lines[i]); a != b {
			t.Errorf("row %d ends as %q, want %q", i, a, b)
		}
	}
	mid := celebrateFrame(lines, 0.3)
	if ansi.Strip(mid[0]) == "" && !strings.ContainsAny(ansi.Strip(mid[2]), "✦✧·") {
		t.Errorf("no sparks mid-burst: %q", mid)
	}
}

func TestTheGlitchSettlesToTheLines(t *testing.T) {
	forceTruecolor(t)
	lines := headingLines("RESULT: " + StyleRed.Render("FAILED"))
	got := glitchFrame(lines, 1)
	for i := range lines {
		if got[i] != lines[i] {
			t.Errorf("row %d at the end is %q, want %q", i, got[i], lines[i])
		}
	}
	corrupted := false
	for k := 0; k < 10; k++ {
		f := glitchFrame(lines, float64(k)/40)
		if ansi.Strip(f[1]) != ansi.Strip(lines[1]) {
			corrupted = true
		}
	}
	if !corrupted {
		t.Errorf("the glitch never disturbed the title")
	}
}

func TestTheWordmarkMaterialisesIntoItself(t *testing.T) {
	forceTruecolor(t)
	for i, row := range WordmarkLarge() {
		if got := ansi.Strip(materialiseAt(row, i, 1)); got != strings.TrimRight(row, " ") {
			t.Errorf("row %d settles as %q", i, got)
		}
		for p := 0.0; p <= 1; p += 0.05 {
			if n := ansi.StringWidth(materialiseAt(row, i, p)); n > ansi.StringWidth(row) {
				t.Fatalf("row %d at %.2f is wider than the artwork", i, p)
			}
		}
	}
	if got := ansi.Strip(materialiseAt(WordmarkLarge()[0], 0, 0)); got != "" {
		t.Errorf("the first frame already shows %q", got)
	}
}

func TestTypewriterAndSparkDrawEndOnTheirLine(t *testing.T) {
	forceTruecolor(t)
	line := "  " + StyleWhite.Render("verdict")
	if got := ansi.Strip(typeFrame(line, 1)); !strings.HasPrefix(got, ansi.Strip(line)) {
		t.Errorf("typed line ends as %q", got)
	}
	samples := []int{1, 4, 2, 8, 5}
	if got := sparkDrawAt(20, samples, 1); got != Sparkline(20, samples) {
		t.Errorf("drawn-in sparkline ends as %q", got)
	}
}

// ── colour ──────────────────────────────────────────────────────────────────

// Every colour an effect draws a mark in clears the 3:1 mark ratio on every theme that
// paints its own background. The ramp's darkest stops do not, on a dark theme, which is
// why the effects use the filtered ramp: a tail fades through the shades a reader can see.
func TestEffectColoursAreLegibleOnEveryTheme(t *testing.T) {
	forceTruecolor(t)
	t.Cleanup(func() { _ = SetTheme(DefaultTheme) })
	for _, th := range Themes() {
		if !th.Full() {
			continue
		}
		if err := SetTheme(th.Name); err != nil {
			t.Fatal(err)
		}
		bg := th.Bg.Dark
		check := func(what, hex string) {
			if got := contrast(hex, bg); got < 3 {
				t.Errorf("%s: %s %s on %s is %.2f:1, want 3:1", th.Name, what, hex, bg, got)
			}
		}
		for _, c := range fxMarkColors {
			check("mark", c.Dark)
		}
		for _, c := range fxPartyColors {
			check("celebration", c.Dark)
		}
		check("glitch fail", ColorRed.Dark)
		check("glitch dim", ColorGray.Dark)
		if got := contrast(ColorText.Dark, bg); got < 4.5 {
			t.Errorf("%s: glitch text is %.2f:1, want 4.5:1", th.Name, got)
		}
		if len(fxMarkColors) < 3 {
			t.Errorf("%s: only %d ramp stops are legible, a tail needs at least 3", th.Name, len(fxMarkColors))
		}
	}
}

// Truecolor degrades through the colour profile like everything else: no 24-bit sequence
// reaches a 256 or a 16 colour terminal.
func TestEffectsDegradeWithTheColourProfile(t *testing.T) {
	forceTruecolor(t)
	for _, prof := range []string{"256", "16"} {
		t.Setenv(EnvColorProfile, prof)
		InitColor(false)
		frames := []string{cometAt(TrackWidth, 900*time.Millisecond), barAt(0.6, TrackWidth, 0)}
		frames = append(frames, celebrateFrame(headingLines("RESULT"), 0.4)...)
		for _, f := range frames {
			if strings.Contains(f, "38;2;") {
				t.Errorf("profile %s got a truecolor sequence: %q", prof, f)
			}
		}
	}
}

// ── waiting ─────────────────────────────────────────────────────────────────

// Off a terminal a Waiting line does not exist: no line, no fallback, nothing to stop.
func TestWaitingPrintsNothingOffATerminal(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	InitColor(false)
	t.Cleanup(func() { t.Setenv("NO_COLOR", ""); InitColor(false) })
	w := Waiting("reading")
	if w.live {
		t.Errorf("a waiting line went live with no terminal")
	}
	w.Stop()
	if waiter.Load() != nil {
		t.Errorf("an inert waiting line was registered")
	}
}

// The first thing any Printer writes ends a Waiting line, so it can never draw over output.
func TestAPrinterLineEndsTheWaitingLine(t *testing.T) {
	p := &Progress{done: make(chan struct{}), live: false}
	waiter.Store(p)
	var buf bytes.Buffer
	New(&buf).Plain("x")
	if waiter.Load() != nil || !p.stopped {
		t.Errorf("a printed line left the waiting line running")
	}
}

// The wave only recolours: at every instant the verdict line reads as itself.
func TestTheWaveNeverChangesTheVerdictText(t *testing.T) {
	fxHarness(t)
	initAnim()
	line := "  " + StylePass.Render("✔") + " rolled out  " + StyleDim.Render("12s")
	want := ansi.Strip(line)
	for i := 0; i <= 20; i++ {
		got := waveFrame(line, float64(i)/20)
		if len(got) != 1 || ansi.Strip(got[0]) != want {
			t.Fatalf("at %d/20 the wave read %q, want %q", i, ansi.Strip(got[0]), want)
		}
	}
}
