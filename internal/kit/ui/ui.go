package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"tailchess/internal/kit/platform"
)

// The palette.
//
// These are AdaptiveColor pairs rather than the eight ANSI indices, for two
// reasons that both showed up in practice.
//
// The first is contrast. ANSI colour 3 is "yellow", but on a light terminal theme it
// resolves to a muddy brown or, on some themes, to something close to the background;
// ANSI 7 is "white", which is invisible on a white background. An adaptive pair names
// a darker shade for light backgrounds and a brighter one for dark, so a warning is
// legible either way. This tool gets run in whatever terminal the person already had
// open, so "looks fine in mine" is not a standard.
//
// The second is that they degrade. InitColor decides what the terminal supports, and every
// style is built with its colours converted to that profile. A 16-colour terminal gets the
// index each colour names (the ANSI field), not the hex value's automatic conversion, which
// goes through the 256-colour cube and turns this yellow into bright red and this grey into
// blue. TestSixteenColourPicks pins every pick.
//
// The values are the Tailwind 600/400 pairs: a published, widely used scale, so two tools
// in the same workflow are likely to agree about what "warning yellow" means.
//
// The base* values are the shared palette: what a theme gets when it does not name a
// colour of its own, which is the case for every colour of the two terminal-following
// themes. They are separate variables rather than the exported ones because the exported
// ones are rebuilt from the active theme on every InitColor, and a theme table that
// referenced them directly would capture whatever the previous theme had left there.
var (
	baseGreen   = AdaptiveColor{Light: "#16a34a", Dark: "#4ade80", ANSI: "2"}
	baseRed     = AdaptiveColor{Light: "#dc2626", Dark: "#f87171", ANSI: "1"}
	baseYellow  = AdaptiveColor{Light: "#ca8a04", Dark: "#facc15", ANSI: "3"}
	baseCyan    = AdaptiveColor{Light: "#0891b2", Dark: "#22d3ee", ANSI: "6"}
	baseBlue    = AdaptiveColor{Light: "#2563eb", Dark: "#60a5fa", ANSI: "4"}
	baseGray    = AdaptiveColor{Light: "#6b7280", Dark: "#9ca3af", ANSI: "8"}
	baseText    = AdaptiveColor{Light: "#1f2937", Dark: "#f9fafb", ANSI: "0", ANSIDark: "15"}
	baseSurface = AdaptiveColor{Light: "#e5e7eb", Dark: "#1f2937", ANSI: "7", ANSIDark: "0"}
)

// The palette in force. Every one of these belongs to the active theme and is rebuilt by
// applyTheme, which falls back to the base value above for anything the theme leaves unset.
// Nothing else in the program has to know which theme is current. See theme.go.
var (
	ColorGreen  AdaptiveColor
	ColorRed    AdaptiveColor
	ColorYellow AdaptiveColor
	ColorCyan   AdaptiveColor
	ColorBlue   AdaptiveColor
	ColorGray   AdaptiveColor
	// ColorText is the high-contrast "plain but emphasised" colour: near-black on a
	// light theme, near-white on a dark one. It replaces ANSI 7, which was the one
	// genuinely unreadable choice in the old palette.
	ColorText AdaptiveColor

	// ColorAccent, ColorOnAccent and ColorLink are the brand colour, the text drawn on top
	// of a block of it, and the colour of a link label.
	ColorAccent   AdaptiveColor
	ColorOnAccent AdaptiveColor
	ColorLink     AdaptiveColor
	// ColorSurface is the background of the bars that frame a full-screen view: one
	// step off the background in either direction, so a bar reads as a bar without
	// needing a rule under it.
	ColorSurface AdaptiveColor
	// ColorBg is the background a full theme paints the terminal with, and the zero value
	// for a theme that follows the terminal's own. Read by background.go, and by the
	// full-screen views that have to fill a region rather than let it show through.
	ColorBg AdaptiveColor
)

// Styles are resolved once at startup. Exported so commands can compose their
// own lines without inventing new colours.
var (
	StylePass   lipgloss.Style
	StyleFail   lipgloss.Style
	StyleInfo   lipgloss.Style
	StyleNote   lipgloss.Style
	StyleWarn   lipgloss.Style
	StyleStep   lipgloss.Style
	StyleBold   lipgloss.Style
	StyleCyan   lipgloss.Style
	StyleGreen  lipgloss.Style
	StyleRed    lipgloss.Style
	StyleYellow lipgloss.Style
	StyleWhite  lipgloss.Style
	StyleDim    lipgloss.Style

	// StyleAccent is the brand colour on the terminal's own background; StyleBrand is
	// the same in bold, for the prompt glyph and the wordmark.
	StyleAccent lipgloss.Style
	// StyleAccentBold is the differing run inside a value printed next to another.
	StyleAccentBold lipgloss.Style
	StyleBrand      lipgloss.Style
	// StyleBadge is text on a block of accent colour: the brand segment of a bar, the
	// active tab. StyleSurface, StyleSurfaceDim and StyleSurfaceBold draw on the bar
	// background itself, so a bar can be assembled from segments that each carry the
	// background rather than relying on an outer style that an inner reset would cut
	// short.
	StyleBadge       lipgloss.Style
	StyleSurface     lipgloss.Style
	StyleSurfaceDim  lipgloss.Style
	StyleSurfaceBold lipgloss.Style
	// StyleSelected is the selected row of a list: reverse-video is what every terminal
	// since the VT100 understands as "this one", and it survives the loss of colour.
	StyleSelected lipgloss.Style
	// StyleLink is the label of a hyperlink: the theme's link colour and bold, so it reads as
	// a link before anyone hovers over it.
	StyleLink lipgloss.Style
)

// colorEnabled is read from every goroutine that draws (live boards, effects, the shell's job
// readers) and rewritten by a theme change inside a session, so it is atomic.
var colorEnabled atomic.Bool

// quietMode drops supporting detail (Info, Note, Detail) and keeps only findings, set by
// the global --quiet flag. jsonMode silences the Printer on stdout entirely, set by
// --json, so a command that still writes status lines cannot corrupt the single JSON
// document the caller is parsing; those lines move to stderr where progress belongs.
//
// Both are package-level rather than per-Printer because they are global flags: a
// parallel run gives each worker its own Printer, and all of them must honour the same
// decision. They are read under the Printer's own lock through the mode accessor.
var (
	quietMode bool
	jsonMode  bool
	modeMu    sync.RWMutex
)

// SetQuiet turns quiet mode on or off for every Printer. The dispatcher calls it once
// from the global flag before any command runs.
func SetQuiet(on bool) {
	modeMu.Lock()
	quietMode = on
	modeMu.Unlock()
}

// SetJSON turns JSON mode on or off. In JSON mode the Printer writes to stderr and drops
// everything but findings, so stdout carries only what a command hands to EmitJSON.
func SetJSON(on bool) {
	modeMu.Lock()
	jsonMode = on
	modeMu.Unlock()
}

// Quiet reports whether quiet mode is on.
func Quiet() bool {
	modeMu.RLock()
	defer modeMu.RUnlock()
	return quietMode
}

// JSONMode reports whether JSON mode is on.
func JSONMode() bool {
	modeMu.RLock()
	defer modeMu.RUnlock()
	return jsonMode
}

// suppressDetail reports whether supporting detail (Info, Note, Detail) should be dropped.
// Both --quiet and --json want findings only: quiet by intent, json because those lines
// would otherwise clutter the stderr channel a caller does not read.
func suppressDetail() bool {
	modeMu.RLock()
	defer modeMu.RUnlock()
	return quietMode || jsonMode
}

// lastNoColor is the flag InitColor was last called with, so SetTheme can rebuild the
// styles under the same colour decision.
var lastNoColor bool

// At package init the styles are built without ever asking the terminal anything: init runs
// in every process that links the package, tests and pipes included, and the background
// query is only safe once the dispatcher has decided this run owns a terminal. The
// dispatcher's own InitColor call is where that happens.
func init() { initColor(false, false) }

// InitColor decides whether ANSI escapes are emitted and builds the styles. The dispatcher
// calls it once, from the global --no-color flag, before any command runs, and in
// particular before any Bubble Tea program starts.
//
// The decision, in order:
//
//  1. NO_COLOR set (https://no-color.org): off.
//  2. TERM=dumb: off.
//  3. --no-color: off.
//  4. stdout not a terminal: off, so `tchess x | pbcopy` yields clean text.
//  5. <PREFIX>_FORCE_COLOR=1 overrides every one of the above, which is what makes
//     `tchess x | less -R` work.
//
// With colour on, the profile comes from colorprofile (TERM, COLORTERM, terminfo, tmux),
// at least sixteen colours, or from a parent that handed its own down (color.go). Whether the
// background is dark comes from, in order: a full theme (it paints its own), the parent, the
// COLORFGBG variable, and only then a query to the terminal, made only when stdin and stdout
// are both a real terminal and at most once per process.
//
// InitColor is the only entry point that may send that query. Configure, SetTheme and the
// identity hook rebuild the styles without it, because they run before the dispatcher has
// parsed --json and --no-color, and a query sent then would put an escape sequence and a raw
// read in front of a run that wanted none. With noColorFlag set the terminal is never asked,
// even when <PREFIX>_FORCE_COLOR turns colour back on.
func InitColor(noColorFlag bool) { initColor(noColorFlag, !noColorFlag) }

// InitColorNoQuery is InitColor without the terminal query: for a command that must never
// wait on the terminal (a prompt segment), the background is taken from what is already known
// (the environment, COLORFGBG) or assumed dark.
func InitColorNoQuery(noColorFlag bool) { initColor(noColorFlag, false) }

func initColor(noColorFlag, mayQuery bool) {
	lastNoColor = noColorFlag
	applyTheme()

	enabled := true
	switch {
	case os.Getenv("NO_COLOR") != "":
		enabled = false
	case os.Getenv("TERM") == "dumb":
		enabled = false
	case noColorFlag:
		enabled = false
	case !platform.IsTTY():
		enabled = false
	}
	forced := os.Getenv(EnvForceColor) == "1"
	if forced {
		enabled = true
	}
	colorEnabled.Store(enabled)

	// The background first: a full theme owns its background, so it, not the terminal,
	// decides what adaptive means, and this one value is what makes every AdaptiveColor in
	// the program resolve against the theme.
	dark, known := true, false
	switch {
	case active.Full():
		dark, known = active.Dark, true
	default:
		if d, ok := inheritedDarkBackground(); ok && enabled {
			dark, known = d, true
		} else if d, ok := colorFGBGDark(os.Getenv("COLORFGBG")); ok {
			// The terminal said it already: answering from COLORFGBG spares the OSC 11
			// query, which a terminal that does not answer it (tmux without passthrough,
			// some SSH hops) makes every command wait out.
			dark, known = d, true
		}
	}
	if !known && enabled {
		// Asked only on a real terminal at both ends: the reply arrives on stdin, so
		// with stdin a pipe there is nobody to answer and the query would only wait.
		// The file descriptors are checked directly rather than through the platform
		// test seam, so a test that pretends to have a terminal never sends a query.
		canQuery := mayQuery && term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
		dark = terminalDark(canQuery)
	}
	darkBG.Store(dark)

	if enabled {
		p := detectProfile(forced)
		// A child whose stdout is a pipe cannot detect any of this for itself; the
		// parent, which does have a terminal, passes down what it found (color.go).
		if inherited, ok := inheritedProfile(); ok {
			p = max(inherited, colorprofile.ANSI)
		}
		profile.Store(uint32(p))
	} else {
		profile.Store(uint32(colorprofile.NoTTY))
	}

	StylePass = PaletteStyle(ColorGreen, AdaptiveColor{}, true)
	StyleFail = PaletteStyle(ColorRed, AdaptiveColor{}, true)
	// Cyan, not yellow. INFO and WARN once differed only by bold, which is close to no
	// difference at all in a scrolling transcript — the one distinction that has to
	// survive is "here is a fact" versus "you should probably act on this".
	StyleInfo = PaletteStyle(ColorCyan, AdaptiveColor{}, false)
	// An explicit grey rather than Faint. Faint is widely ignored — several
	// terminals render it at full brightness — so dim text was not reliably dim,
	// which matters because it is what separates supporting detail from findings.
	StyleNote = PaletteStyle(ColorGray, AdaptiveColor{}, false)
	StyleWarn = PaletteStyle(ColorYellow, AdaptiveColor{}, true)
	StyleStep = PaletteStyle(ColorBlue, AdaptiveColor{}, true)
	StyleBold = PaletteStyle(AdaptiveColor{}, AdaptiveColor{}, true)
	StyleCyan = PaletteStyle(ColorCyan, AdaptiveColor{}, false)
	StyleGreen = PaletteStyle(ColorGreen, AdaptiveColor{}, false)
	StyleRed = PaletteStyle(ColorRed, AdaptiveColor{}, false)
	StyleYellow = PaletteStyle(ColorYellow, AdaptiveColor{}, false)
	StyleWhite = PaletteStyle(ColorText, AdaptiveColor{}, true)
	StyleDim = PaletteStyle(ColorGray, AdaptiveColor{}, false)

	StyleAccent = PaletteStyle(ColorAccent, AdaptiveColor{}, false)
	// StyleAccentBold marks the run inside a value that differs from the value beside it.
	// Bold as well as coloured, so the mark is not carried by colour alone.
	//
	// Not underlined: Lip Gloss styles an underlined string one character at a time to
	// control where the line stops, so `false` came out as five separate escape sequences
	// instead of one. Five times the bytes in every transcript, every `less -R` and every
	// copied line, for a second cue that bold already gives.
	StyleAccentBold = PaletteStyle(ColorAccent, AdaptiveColor{}, true)
	StyleBrand = PaletteStyle(ColorAccent, AdaptiveColor{}, true)
	StyleBadge = PaletteStyle(ColorOnAccent, ColorAccent, true)
	StyleSurface = PaletteStyle(ColorText, ColorSurface, false)
	StyleSurfaceDim = PaletteStyle(ColorGray, ColorSurface, false)
	StyleSurfaceBold = PaletteStyle(ColorText, ColorSurface, true)
	StyleSelected = lipgloss.NewStyle()
	if enabled {
		StyleSelected = StyleSelected.Reverse(true)
	}
	// The link colour is the theme's, and a theme whose accent is red moves it to blue: a
	// link label in red three lines above a green PASS reads as an error rather than as a
	// link. Bold, not underlined: a link label is a run inside a line, and Lip Gloss
	// underlines one character at a time, so a twelve-letter label became twelve escape
	// sequences in every transcript and copied line.
	StyleLink = PaletteStyle(ColorLink, AdaptiveColor{}, true)

	// The animation ramp is built from the accent, so it is rebuilt whenever the styles
	// are. A test that toggles colour would otherwise keep frames resolved against the
	// previous profile.
	initAnim()
	// Caches built from the palette outside this package compare against this number.
	paletteVersion.Add(1)

	if !enabled {
		// Colour has just been turned off — by --no-color, by --json, or by a session
		// rebuilding its styles — and a terminal already painted by a full theme has to be
		// handed back. Done here rather than at each call site because every one of them
		// would otherwise have to remember, and the one that forgot would leave a plain-text
		// run sitting on a coloured background.
		ResetTerminal()
	}
}

// PaletteStyle is a style built from palette colours the way every style in this package
// is: each colour converted to the profile in force, and with colour off an empty style that
// renders text unchanged, bold included. fg and bg may be zero for "not set".
//
// Use it, or the Style* values, rather than lipgloss.NewStyle().Foreground(c) for anything
// written outside a Bubble Tea program: Lip Gloss v2 renders full-fidelity escapes and
// leaves downsampling (and NO_COLOR) to the writer, and a plain fmt.Print is not one.
func PaletteStyle(fg, bg AdaptiveColor, bold bool) lipgloss.Style {
	s := lipgloss.NewStyle()
	if !colorEnabled.Load() {
		return s
	}
	if !fg.IsZero() {
		s = s.Foreground(fg.Color())
	}
	if !bg.IsZero() {
		s = s.Background(bg.Color())
	}
	if bold {
		s = s.Bold(true)
	}
	return s
}

// ColorEnabled reports whether escapes are being emitted. Used by the few places
// that need to know, such as whether to start a bubbletea program at all.
func ColorEnabled() bool { return colorEnabled.Load() }

// Printer accumulates a failure count while writing status lines.
type Printer struct {
	mu       sync.Mutex
	w        io.Writer
	failures int
}

// New returns a Printer writing to w.
func New(w io.Writer) *Printer { return &Printer{w: w} }

// Writer is where this Printer's lines go now, for a child process whose output has to land
// in the same place: a capture buffer, or stderr while stdout carries a JSON document.
func (p *Printer) Writer() io.Writer {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dest()
}

// Std is the default Printer, writing to stdout. The package-level functions all
// delegate to it, which keeps command code as terse as the bash it replaces.
var Std = New(os.Stdout)

func (p *Printer) printf(format string, a ...any) {
	haltWaiter()
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = fmt.Fprintf(Writer(p.dest()), format, a...)
}

// dest is where a line goes. In JSON mode the Printer's ordinary stdout writer is
// redirected to stderr, so stdout carries only the JSON document a command emits; a
// Printer explicitly pointed somewhere else (a test buffer, a shell pane) is left alone,
// because that writer is the capture the caller asked for.
func (p *Printer) dest() io.Writer {
	if jsonModeReadUnlocked() && p.w == io.Writer(os.Stdout) {
		return os.Stderr
	}
	return p.w
}

// jsonModeReadUnlocked reads jsonMode. Split out so dest can call it while already holding
// the Printer lock without taking a second lock ordering dependency: modeMu and the
// Printer mutex are independent, and this only ever read-locks modeMu.
func jsonModeReadUnlocked() bool {
	modeMu.RLock()
	defer modeMu.RUnlock()
	return jsonMode
}

// Pass records a check that held.
func (p *Printer) Pass(format string, a ...any) {
	p.printf("  %s %s\n", StylePass.Render("PASS"), fmt.Sprintf(format, a...))
}

// Fail records a check that did not hold and increments the failure count.
func (p *Printer) Fail(format string, a ...any) {
	p.mu.Lock()
	p.failures++
	p.mu.Unlock()
	p.printf("  %s %s\n", StyleFail.Render("FAIL"), fmt.Sprintf(format, a...))
}

// Info prints a fact that is not a verdict. Suppressed by --quiet and by --json, which
// both want findings only.
func (p *Printer) Info(format string, a ...any) {
	if suppressDetail() {
		return
	}
	p.printf("  %s %s\n", StyleInfo.Render("INFO"), fmt.Sprintf(format, a...))
}

// Note prints dimmed secondary detail. Suppressed by --quiet and --json.
func (p *Printer) Note(format string, a ...any) {
	if suppressDetail() {
		return
	}
	p.printf("  %s\n", StyleNote.Render(fmt.Sprintf(format, a...)))
}

// detailIndent is where a section's supporting detail sits: one step in from the
// status vocabulary, so a block reads as heading, findings, detail without needing
// a second colour to say so.
const detailIndent = "      "

// Detail prints an indented supporting line under a finding. Suppressed by --quiet and
// --json.
func (p *Printer) Detail(format string, a ...any) {
	if suppressDetail() {
		return
	}
	p.printf("%s%s\n", detailIndent, fmt.Sprintf(format, a...))
}

// Subhead labels a group of detail inside a section, one step left of the detail it
// introduces. A group label printed at the same indent as its own rows does not read as a label at all.
func (p *Printer) Subhead(format string, a ...any) {
	p.printf("    %s\n", StyleDim.Render(fmt.Sprintf(format, a...)))
}

// Fields prints aligned label/value detail under a section heading.
//
// Blocks that pad their own labels by hand never share a column, and renaming a
// field breaks the alignment of the block it is in without anything noticing. The
// width is measured here instead, and the labels are dimmed so the values are what
// the eye lands on.
func (p *Printer) Fields(rows [][2]string) {
	if len(rows) == 0 {
		return
	}
	tbl := make([][]string, 0, len(rows))
	for _, r := range rows {
		value := r[1]
		// An empty value gets a dash rather than nothing. A row that stops after its
		// label is indistinguishable from a rendering fault, and often empty is the
		// finding.
		if value == "" {
			value = StyleDim.Render("—")
		}
		tbl = append(tbl, []string{StyleDim.Render(r[0]), value})
	}
	p.Raw(Table(tbl, detailIndent))
}

// Listing prints an aligned multi-column table at the detail indent, which is where
// every listing belongs. Call sites that pass their own indent string produce two
// listings, printed one after the other, that do not share a left edge.
func (p *Printer) Listing(rows [][]string) {
	p.Raw(Table(rows, detailIndent))
}

// Row prints one item of a list: something found or enumerated, not judged.
//
// It exists because the status vocabulary does not cover listing. Every other marker carries a
// verdict, so a search result printed with Pass spends the one mark meaning "checked, and it
// held" on a file that was merely matched. The marker is dim and sits in the same column as
// PASS and FAIL, so a listing lines up with a report without claiming to be one.
func (p *Printer) Row(format string, a ...any) {
	p.printf("  %s %s\n", StyleDim.Render("  · "), fmt.Sprintf(format, a...))
}

// Warn prints something the user should probably act on.
func (p *Printer) Warn(format string, a ...any) {
	p.printf("  %s %s\n", StyleWarn.Render("▲"), fmt.Sprintf(format, a...))
}

// OK prints a tick.
func (p *Printer) OK(format string, a ...any) {
	p.printf("  %s %s\n", StylePass.Render("✔"), fmt.Sprintf(format, a...))
}

// Bad prints a cross without counting it: used where a failure is being reported
// by something else that owns the tally.
func (p *Printer) Bad(format string, a ...any) {
	p.printf("  %s %s\n", StyleFail.Render("✘"), fmt.Sprintf(format, a...))
}

// Plain writes a line with no decoration.
func (p *Printer) Plain(format string, a ...any) { p.printf(format+"\n", a...) }

// Raw writes exactly what it is given.
func (p *Printer) Raw(s string) { p.printf("%s", s) }

// Failures is the number of Fail calls so far.
func (p *Printer) Failures() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failures
}

// ResetFailures zeroes the counter, for a runner that reuses one Printer across items.
func (p *Printer) ResetFailures() {
	p.mu.Lock()
	p.failures = 0
	p.mu.Unlock()
}

// Section layout.
//
// Every block of output is introduced the same way: a blank line, a
// marker, the title, an optional dim caption, then a light rule. `== a section`
// was doing three jobs badly — it had no vertical space of its own, so a heading
// read as one more line of the block above it; it put the heading at column 0
// while every status line under it was indented, so the block had two left edges;
// and it had nowhere to put the "what this is" part of a title, which is why
// captions ended up as parentheses competing with the collection name for
// attention.
//
// The rule is a fixed width rather than the length of its own title. Ragged rules
// draw the eye along their right edge, which is where nothing is; a shared right
// edge makes six sections from six commands read as one document, and it means a
// short title like `auth` gets the same visual weight as a long one.
const (
	// gutter is the left margin every line in this package shares, status lines
	// included, so a section and its findings line up.
	gutter = "  "
	// sectionMark introduces a heading. Filled triangle rather than "==" because a
	// heading is a pointer into what follows, not a divider between equals.
	sectionMark = "▸ "
	// captionSep separates a title from its dim caption. The same `  ·  ` the
	// banners and the shell header use.
	captionSep = "  ·  "
	ruleChar   = "─"
	bannerChar = "━"
	// ruleWidth is the shared right edge. 56 columns fits an 80-column terminal
	// with room to spare.
	ruleWidth = 56
)

// rule returns a horizontal rule of at least width columns, never wider than the
// terminal. Narrow terminals shrink it instead of wrapping it, because a wrapped
// rule reads as two rules with a stray fragment.
func rule(char string, width int) string {
	if cols := platform.TermCols() - len([]rune(gutter)); cols > 0 && width > cols {
		width = cols
	}
	if width < 1 {
		width = 1
	}
	return strings.Repeat(char, width)
}

// visibleWidth measures a styled string in terminal cells: escape sequences count for
// nothing and a double-width rune counts for two, which is what a column of keys with
// the occasional CJK name needs.
func visibleWidth(s string) int { return ansi.StringWidth(s) }

// Section prints a section heading with a dim caption after the title.
//
// The caption is where "what this collection is" belongs: the title stays the
// thing you would grep for, and the explanation stops competing with it.
// An empty caption prints just the title.
func (p *Printer) Section(title, caption string) {
	head := StyleStep.Render(sectionMark) + StyleWhite.Render(title)
	if caption != "" {
		head += StyleDim.Render(captionSep + caption)
	}
	p.printf("\n%s%s\n%s%s\n", gutter, head, gutter, StyleDim.Render(rule(ruleChar, ruleWidth)))
}

// Step prints a section heading with no caption.
func (p *Printer) Step(format string, a ...any) {
	p.Section(fmt.Sprintf(format, a...), "")
}

// HR draws a horizontal rule at the shared left and right edges, for closing a
// report off.
func (p *Printer) HR() {
	p.printf("%s%s\n", gutter, StyleDim.Render(rule(ruleChar, ruleWidth)))
}

// Heading prints the banner a long-running command opens with.
//
// Two lines: the title, then a heavy rule under it. A three-line box — a heavy rule
// above and below the title — reads well once but repeats badly: a batch run or a shell
// opens a heading per item, and three lines of box drawing before any content is a lot
// to scroll past every time. The single heavy rule under the title still
// reads as heavier than a section heading (which uses a light rule and no leading blank of
// this weight), so the "this opens a report" signal survives at two thirds the height.
//
// The bar spans the title rather than a fixed width, because these lines usually carry a
// target and a timestamp and are longer than a section heading.
func (p *Printer) Heading(format string, a ...any) {
	lines := headingLines(fmt.Sprintf(format, a...))
	p.printf("%s\n%s\n%s\n", lines[0], lines[1], lines[2])
}

// Package-level shorthands over Std.

// Note prints dimmed secondary detail.
func Note(format string, a ...any) { Std.Note(format, a...) }

// Errorf prints an error line to stderr without exiting, for commands that
// return a non-zero code through the registry rather than calling os.Exit.
func Errorf(format string, a ...any) {
	haltWaiter()
	fmt.Fprintf(Writer(os.Stderr), "%s %s\n", StyleFail.Render("ERROR"), fmt.Sprintf(format, a...))
}

// Hint prints an indented suggestion to stderr, alongside an error.
func Hint(format string, a ...any) {
	haltWaiter()
	fmt.Fprintf(Writer(os.Stderr), "  %s\n", StyleDim.Render(fmt.Sprintf(format, a...)))
}
