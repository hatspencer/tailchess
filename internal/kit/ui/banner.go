package ui

import (
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"sync"

	"tailchess/internal/kit/platform"
	"tailchess/internal/kit/tool"
)

// Brand is a tool's own banner: its wordmark in two sizes, the strip under the full one, the
// slogans and the tagline. The tool passes it to SetBrand (or Options.Brand to Configure) before
// the first banner; everything that draws a wordmark, the banner, a shell header and the reveal,
// reads it from here. A tool that sets nothing gets its own name in the box font (see Mark).
type Brand struct {
	// Wordmark is the full wordmark, one string per row, unstyled. Rows are indented by the
	// two-space gutter the art is drawn with.
	Wordmark []string
	// WordmarkSmall is the narrow wordmark for terminals too small for the full one. Empty
	// means the full one is always used.
	WordmarkSmall []string
	// Strip is a line drawn under the full wordmark only, in the brand colour: a rule, a
	// row of ornaments. Empty for none. It must not be wider than the wordmark.
	Strip string
	// Slogans are the lines under the wordmark, one chosen per process. Empty for none.
	Slogans []string
	// Tagline is the dim line under the slogan saying what the tool is.
	Tagline string
	// NoWordmark draws no wordmark at all: the banner is its slogan, tagline and subtitle.
	// Without it, a brand with no Wordmark rows draws the tool's name in the box font.
	NoWordmark bool
}

// IsZero reports whether b sets nothing at all.
func (b Brand) IsZero() bool {
	return len(b.Wordmark) == 0 && len(b.WordmarkSmall) == 0 && b.Strip == "" &&
		len(b.Slogans) == 0 && b.Tagline == "" && !b.NoWordmark
}

var (
	brandArt      []string
	brandSmallArt []string
	brandStrip    string
	brandTagline  string
	// slogans is the slogan list in force, from the brand.
	slogans []string
)

// brandIsPlaceholder is true until a tool sets its brand: the wordmark is then the tool's name
// in the box font, and follows tool.Set.
var brandIsPlaceholder = true

// SetBrand makes b the banner. Rows are copied, so the caller may reuse its slices. A brand with
// no wordmark draws the tool's name in the box font, unless it sets NoWordmark.
func SetBrand(b Brand) {
	brandIsPlaceholder = false
	setBrand(b)
}

func setBrand(b Brand) {
	brandArt = append([]string(nil), b.Wordmark...)
	brandSmallArt = append([]string(nil), b.WordmarkSmall...)
	if b.NoWordmark {
		brandArt, brandSmallArt = nil, nil
	} else if len(brandArt) == 0 {
		// The default wordmark: the tool's name in the box font, and the name in plain
		// letters for a window too narrow for that. Any name spells: a rune the font has
		// no glyph for is a blank letter, never a panic.
		brandArt = indented(Mark(tool.Name()))
		if len(brandSmallArt) == 0 {
			brandSmallArt = []string{"  " + strings.ToUpper(tool.Name())}
		}
	}
	if len(brandSmallArt) == 0 {
		brandSmallArt = brandArt
	}
	brandStrip = b.Strip
	if b.NoWordmark {
		brandStrip = ""
	}
	brandTagline = b.Tagline
	slogans = append([]string(nil), b.Slogans...)
}

func init() {
	setBrand(Brand{})
	tool.OnSet(func() {
		if brandIsPlaceholder {
			setBrand(Brand{})
		}
	})
}

// WordmarkSmall returns the narrow wordmark unstyled, as three lines.
//
// Exported for a shell header, which composes it alongside other facts and so needs the
// rows rather than a finished block.
func WordmarkSmall() []string {
	return append([]string(nil), brandSmallArt...)
}

// WordmarkLarge returns the full wordmark unstyled, as six lines.
//
// Also for a shell header, which shows this one when the window can afford it. Two sizes
// of the same word rather than one compromise: a logo that has room to be a logo makes the
// header read as a title bar rather than as scrolled-past output.
func WordmarkLarge() []string {
	return append([]string(nil), brandArt...)
}

// WordmarkWidth is the width in cells of the widest row of a wordmark.
//
// Callers deciding whether one fits should ask rather than hard-code a number, because
// the answer changed the moment a missing letter was added back.
func WordmarkWidth(rows []string) int {
	w := 0
	for _, r := range rows {
		if n := visibleWidth(r); n > w {
			w = n
		}
	}
	return w
}

// Slogan is the line under the wordmark, exported so the shell header can use the
// same words as the banner. Empty when the slogans are switched off, and every caller
// drops the line rather than printing a blank one.
//
// A pinned <PREFIX>_SLOGAN still shows with the switch off: the environment wins over
// the file, as it does for the theme, and someone who pins the wording for a screenshot
// wants the line in the picture.
func Slogan() string {
	if !sloganPref && os.Getenv(EnvSlogan) == "" {
		return ""
	}
	return sloganOnce()
}

// sloganPref is the remembered choice: a preference keeps the wordmark and drops the line
// under it, for whoever would rather not read the same joke every time they open a shell.
var sloganPref = true

// SetSlogan records whether the slogans are wanted. The dispatcher calls it from the
// preferences file at startup; an interactive session calls it again when a command run
// inside it changes the file.
func SetSlogan(on bool) { sloganPref = on }

// SloganSetting reports the remembered choice alone, for `<tool> config slogan` to display.
func SloganSetting() bool { return sloganPref }

// The line under the wordmark is bold rather than coloured: yellow and cyan carry status
// meaning (WARN and INFO), and a slogan that borrows a status colour makes the status
// vocabulary mean less.
//
// One is chosen per process rather than per call. Two callers print it, the banner and a
// shell's greeting, and a shell prints its own banner on the way in, so a fresh draw per call
// would show two different slogans in one window and read as a rendering fault rather than as
// a joke.

// sloganOnce resolves the slogan for this process on first use.
//
// Chosen with math/rand, unlike everything in anim.go, and for the opposite reason: a
// banner should differ between runs, where an animation frame must not differ between two
// rows of the same frame. Go seeds the global generator itself, so there is nothing to seed
// here and nothing that would make two machines show the same line all day.
func sloganOnce() string {
	sloganPick.Do(func() {
		if v := os.Getenv(EnvSlogan); v != "" {
			chosen = v
			return
		}
		if len(slogans) == 0 {
			return
		}
		chosen = slogans[rand.IntN(len(slogans))]
	})
	return chosen
}

var (
	sloganPick sync.Once
	chosen     string
)

// Banner prints the wordmark plus a one line context strip. An empty subtitle
// omits the second line rather than printing a blank one.
//
// The wordmark is revealed rather than printed when this Printer is the terminal's own
// stdout and animation is allowed; see ui.Reveal. Everything under it prints normally,
// because those lines are words someone may want to read at their own speed, and a
// staggered fade on a sentence is an obstacle rather than a flourish.
//
// Under <PREFIX>_NO_BANNER it prints nothing. An update that runs the newly built binary's
// own install command, which opens with a banner too, sets it; without that, one update
// draws the wordmark twice.
func (p *Printer) Banner(subtitle string) {
	if BannerSuppressed() {
		return
	}
	p.printf("\n")
	rows := WordmarkRows()
	if len(rows) > 0 {
		p.Wordmark()
	}
	// Under the full wordmark only: on a terminal too narrow for it the strip would wrap.
	if brandStrip != "" && equalRows(rows, brandArt) {
		p.printf("%s\n", StyleBrand.Render(brandStrip))
	}
	if s := Slogan(); s != "" {
		p.printf("  %s\n", StyleBold.Render(s))
	}
	if brandTagline != "" {
		p.printf("  %s\n", StyleDim.Render(brandTagline))
	}
	if subtitle != "" {
		p.printf("  %s\n", StyleDim.Render(subtitle))
	}
	p.printf("\n")
}

// Wordmark draws the wordmark that fits the window on this Printer: revealed (see Reveal)
// when this Printer is the terminal's own stdout and animation is allowed, the settled
// wordmark in the brand colour otherwise, and plain text with colour off. Nothing else:
// no slogan, no tagline. Banner is the same plus those lines.
//
// The lock is held for the duration: parallel workers can each have a Printer on one
// shared writer, and an animation that interleaved with another goroutine's line would
// move the cursor up over that line and overwrite it.
func (p *Printer) Wordmark() {
	p.mu.Lock()
	defer p.mu.Unlock()
	Reveal(p.dest(), WordmarkRows())
}

// Wordmark draws the wordmark on w, animated when w is a terminal that allows it. See
// Printer.Wordmark.
func Wordmark(w io.Writer) { Reveal(w, WordmarkRows()) }

func equalRows(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// WordmarkRows is the wordmark that fits, as rows. Same choice Wordmark makes, unstyled,
// for callers that animate it a row at a time.
func WordmarkRows() []string {
	if platform.TermCols() >= WordmarkWidth(WordmarkLarge())+2 {
		return WordmarkLarge()
	}
	return WordmarkSmall()
}

// Banner prints the default Printer's banner.
func Banner(subtitle string) { Std.Banner(subtitle) }

// EnvNoBanner, declared in env.go, suppresses the banner in a child process. An update sets
// it on the installer it execs, so that an update prints one wordmark rather than
// one per process in the chain. An environment variable rather than a flag, so an older
// installer that predates this ignores it instead of rejecting an unknown argument.

// BannerSuppressed reports whether a caller has asked for no banner.
func BannerSuppressed() bool { return os.Getenv(EnvNoBanner) == "1" }

// ContextLine is the one line "who and where am I" strip under the wordmark.
func ContextLine(version string) string {
	return fmt.Sprintf("  %s  ·  %s  ·  %s",
		StyleAccent.Render(platform.OS()),
		platform.Arch(),
		StyleDim.Render("version "+version))
}

// Table renders aligned columns without a border, which is the shape almost every
// listing wants.
//
// Written by hand rather than with lipgloss/table because the output has to stay
// greppable and paste-friendly — box drawing characters around every cell would
// break `tchess widgets | grep sprocket`.
func Table(rows [][]string, indent string) string {
	if len(rows) == 0 {
		return ""
	}
	widths := make([]int, 0, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			w := visibleWidth(cell)
			if i >= len(widths) {
				widths = append(widths, w)
			} else if w > widths[i] {
				widths[i] = w
			}
		}
	}

	var b strings.Builder
	for _, row := range rows {
		var line strings.Builder
		line.WriteString(indent)
		for i, cell := range row {
			line.WriteString(cell)
			// No padding after the final column: trailing whitespace shows up in
			// diffs and in copied output for no benefit.
			if i < len(row)-1 {
				pad := widths[i] - visibleWidth(cell)
				line.WriteString(strings.Repeat(" ", pad+2))
			}
		}
		// An empty final cell leaves the previous column's padding at the end of the
		// line, which is the one case the rule above does not cover.
		b.WriteString(strings.TrimRight(line.String(), " "))
		b.WriteString("\n")
	}
	return b.String()
}
