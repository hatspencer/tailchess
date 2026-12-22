package ui

import (
	"fmt"
	"strings"
	"testing"
)

// The bug this guards is easy to ship: a narrow wordmark a letter short misspells its own name
// on every terminal under the width threshold. Nobody spots a missing letter in box drawing
// characters by reading the source, so it is checked instead.
//
// The narrow font is a grid — three cells per letter — so the art can be cut into glyphs
// without knowing anything about the font. The assertion is then that two glyphs are
// identical exactly where the word repeats a letter. That catches a missing letter, a letter
// drawn as the wrong one, and two different letters drawn identically, without this test
// needing to carry a picture of every glyph.
//
// The full font is proportional and has no grid to cut on, so it is checked by
// TestLargeWordmarkSpellsTheWord instead.
func TestNarrowWordmarkGlyphsRepeatWhereTheWordDoes(t *testing.T) {
	const want = fixtureWord

	glyphs := cutGlyphs(wordmarkSmall, len(want))
	if len(glyphs) != len(want) {
		t.Fatalf("%d glyphs, want %d — it cannot spell %q", len(glyphs), len(want), want)
	}
	for i := range glyphs {
		for j := i + 1; j < len(glyphs); j++ {
			sameGlyph := glyphs[i] == glyphs[j]
			sameLetter := want[i] == want[j]
			if sameGlyph != sameLetter {
				switch {
				case sameGlyph:
					t.Errorf("glyphs %d and %d are identical, but %q and %q are not",
						i, j, want[i], want[j])
				default:
					t.Errorf("glyphs %d and %d differ, but both should be %q", i, j, want[i])
				}
			}
		}
	}
}

// largeFont is the full wordmark's alphabet, one entry per distinct letter.
//
// Writing the pictures down is the price of a proportional font. There is no grid to cut
// the art on, so the check below rebuilds the art from these glyphs and compares it
// literally. Each glyph must be rectangular; its width is whatever the picture is, which is
// the point — the O is nine cells and the H eight, and forcing them to a common width is
// what produces a wordmark with a gap in the middle of a word.
var largeFont = map[rune][]string{
	'h': {
		`██╗  ██╗`,
		`██║  ██║`,
		`███████║`,
		`██╔══██║`,
		`██║  ██║`,
		`╚═╝  ╚═╝`,
	},
	'e': {
		`███████╗`,
		`██╔════╝`,
		`█████╗  `,
		`██╔══╝  `,
		`███████╗`,
		`╚══════╝`,
	},
	'l': {
		`██╗     `,
		`██║     `,
		`██║     `,
		`██║     `,
		`███████╗`,
		`╚══════╝`,
	},
	'o': {
		` ██████╗ `,
		`██╔═══██╗`,
		`██║   ██║`,
		`██║   ██║`,
		`╚██████╔╝`,
		` ╚═════╝ `,
	},
}

// TestLargeWordmarkSpellsTheWord rebuilds the full wordmark from largeFont and compares it to
// the art cell for cell.
//
// Reconstruction rather than cutting, because the font is proportional. It is the stronger
// check of the two in this file: a wrong letter, a missing letter, a swapped pair and a
// stray space all fail it, where the narrow font's grid check only notices the ones that
// disturb where the word repeats a letter.
func TestLargeWordmarkSpellsTheWord(t *testing.T) {
	const want = fixtureWord
	const rows = 6

	built := make([]string, rows)
	for _, letter := range want {
		glyph, ok := largeFont[letter]
		if !ok {
			t.Fatalf("largeFont has no glyph for %q", letter)
		}
		if len(glyph) != rows {
			t.Fatalf("glyph %q is %d rows, want %d", letter, len(glyph), rows)
		}
		width := len([]rune(glyph[0]))
		for i, row := range glyph {
			// A proportional font still has to be rectangular, or every letter after a
			// ragged one lands in the wrong column on some rows only.
			if n := len([]rune(row)); n != width {
				t.Fatalf("glyph %q is ragged: row %d is %d cells, row 0 is %d",
					letter, i, n, width)
			}
			built[i] += row
		}
	}

	// The art carries a two-space left margin, which is layout rather than letterform and
	// so is not part of any glyph.
	expected := "  " + strings.Join(built, "\n  ")
	if wordmark != expected {
		t.Errorf("the full wordmark does not spell %q.\ngot:\n%s\nwant:\n%s",
			want, wordmark, expected)
	}
}

// TestNarrowWordmarkLetterByLetter reads the narrow font outright.
//
// The pattern check above cannot tell two swapped letters that each appear once apart,
// since that preserves every repetition. The narrow font is the box font Mark draws, so it is
// read back through Mark's own glyphs.
func TestNarrowWordmarkLetterByLetter(t *testing.T) {
	font := map[string]rune{}
	for r, g := range markGlyphs {
		font[strings.Join(g[:], "|")] = r
	}
	var got strings.Builder
	for i, g := range cutGlyphs(wordmarkSmall, len(fixtureWord)) {
		letter, ok := font[g]
		if !ok {
			t.Fatalf("glyph %d is not a letter the box font knows: %q", i, g)
		}
		got.WriteRune(letter)
	}
	if got.String() != strings.ToUpper(fixtureWord) {
		t.Errorf("the narrow wordmark spells %q, want %q", got.String(), strings.ToUpper(fixtureWord))
	}
	if want := strings.Join(indented(Mark(fixtureWord)), "\n"); wordmarkSmall != want {
		t.Errorf("the narrow fixture is not Mark(%q):\n%s\nwant:\n%s", fixtureWord, wordmarkSmall, want)
	}
}

// Every name a binary can have spells in the box font: letters, digits and - _ .
func TestMarkSpellsAnyToolName(t *testing.T) {
	for _, name := range []string{"tchess", "my-tool", "my_tool", "tool2", "v1.0", "abcdefghijklmnopqrstuvwxyz0123456789"} {
		if !Spells(name) {
			t.Errorf("Spells(%q) = false", name)
		}
		rows := Mark(name)
		if len(rows) != markRows {
			t.Fatalf("Mark(%q) is %d rows", name, len(rows))
		}
		w := visibleWidth(rows[0])
		for i, r := range rows {
			if visibleWidth(r) != w {
				t.Errorf("Mark(%q) row %d is %d cells, row 0 is %d", name, i, visibleWidth(r), w)
			}
		}
	}
	// A rune with no glyph is a blank letter, never a panic.
	if Spells("hé") {
		t.Error("Spells reported a glyph for é")
	}
	_ = Mark("hé")
}

// cutGlyphs slices fixed-width ASCII art into one string per glyph, rows joined by "|".
//
// The common indentation is removed first and short rows are padded, because the art is
// written without trailing whitespace — an editor that strips it must not change what
// this reads.
func cutGlyphs(art string, letters int) []string {
	rows := strings.Split(strings.Trim(art, "\n"), "\n")

	indent := -1
	width := 0
	for _, r := range rows {
		runes := []rune(r)
		if len(runes) > width {
			width = len(runes)
		}
		lead := len(runes) - len([]rune(strings.TrimLeft(r, " ")))
		if strings.TrimSpace(r) != "" && (indent < 0 || lead < indent) {
			indent = lead
		}
	}
	if indent < 0 {
		return nil
	}

	body := make([][]rune, len(rows))
	for i, r := range rows {
		runes := []rune(r)
		if len(runes) > indent {
			runes = runes[indent:]
		} else {
			runes = nil
		}
		body[i] = runes
	}
	span := width - indent

	// A font whose width is not a whole number of letters is not fixed width, and cutting
	// it would produce nonsense rather than a useful failure. This is also what a dropped
	// letter looks like: 27 cells does not divide by 10.
	if span%letters != 0 {
		return []string{fmt.Sprintf(
			"art is %d cells wide, which is not %d whole letters", span, letters)}
	}
	cell := span / letters

	glyphs := make([]string, 0, letters)
	for start := 0; start+cell <= span; start += cell {
		parts := make([]string, 0, len(body))
		for _, runes := range body {
			var chunk []rune
			if start < len(runes) {
				end := min(start+cell, len(runes))
				chunk = runes[start:end]
			}
			parts = append(parts, string(chunk)+strings.Repeat(" ", cell-len(chunk)))
		}
		glyphs = append(glyphs, strings.Join(parts, "|"))
	}
	return glyphs
}

func TestWordmarkRowCounts(t *testing.T) {
	// A shell header derives its height from these, so a row added to the art silently
	// changes the frame arithmetic.
	if got := len(WordmarkLarge()); got != 6 {
		t.Errorf("the large wordmark is %d rows, want 6", got)
	}
	if got := len(WordmarkSmall()); got != 3 {
		t.Errorf("the small wordmark is %d rows, want 3", got)
	}
}

func TestWordmarkRowsAreEqualWidth(t *testing.T) {
	// Ragged rows would put the header's right-hand column in a different place on each
	// row, since it is positioned from the measured width.
	for _, w := range []struct {
		name string
		rows []string
	}{
		{"large", WordmarkLarge()},
		{"small", WordmarkSmall()},
	} {
		want := WordmarkWidth(w.rows)
		for i, r := range w.rows {
			// Trailing blanks are invisible and harmless; only an over-long row matters.
			if n := len([]rune(r)); n > want {
				t.Errorf("%s row %d is %d cells, wider than the measured width %d",
					w.name, i, n, want)
			}
		}
	}
}

func TestWordmarkWidthIgnoresStyling(t *testing.T) {
	// The width is used for layout, so it must count cells rather than bytes.
	plain := WordmarkWidth([]string{"abc"})
	styled := WordmarkWidth([]string{"\x1b[31mabc\x1b[0m"})
	if plain != styled {
		t.Errorf("styling changed the measured width: %d vs %d", plain, styled)
	}
}

// The slogan is chosen once per process, not once per call.
//
// Two callers print it, the banner and the shell's greeting, and a shell prints a banner on
// the way in. A fresh draw per call would put two different slogans in one window, which
// reads as a rendering fault rather than as a joke.
func TestSloganIsStableWithinAProcess(t *testing.T) {
	first := Slogan()
	for i := 0; i < 50; i++ {
		if got := Slogan(); got != first {
			t.Fatalf("the slogan changed within one process: %q then %q", first, got)
		}
	}

	found := false
	for _, s := range slogans {
		if s == first {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("Slogan() returned %q, which is not in the list", first)
	}
}

// At least thirty, all distinct and none empty. A duplicate is invisible in a list this long
// and quietly makes one line twice as likely as the rest.
func TestSlogansAreDistinctAndNonEmpty(t *testing.T) {
	if len(slogans) < 30 {
		t.Errorf("only %d slogans", len(slogans))
	}
	seen := map[string]bool{}
	for i, s := range slogans {
		if strings.TrimSpace(s) == "" {
			t.Errorf("slogan %d is empty", i)
		}
		if seen[s] {
			t.Errorf("slogan %d is a duplicate: %q", i, s)
		}
		seen[s] = true

		// The banner and the shell header both print this on one row beside other text, so
		// a long one pushes the header's own facts off a narrow window.
		if n := len([]rune(s)); n > 56 {
			t.Errorf("slogan %d is %d characters, too long for the header: %q", i, n, s)
		}
	}
}

// The strip sits under the wordmark and must not be wider than it, or a terminal that just
// fits the wordmark wraps the strip.
func TestTheStripFitsUnderTheWordmark(t *testing.T) {
	if got, max := len([]rune(strip)), WordmarkWidth(WordmarkLarge()); got > max {
		t.Errorf("the strip is %d cells, the wordmark %d", got, max)
	}
}

// An update runs two programs that both open with a banner: `tchess update` and the
// `tchess install` it execs out of the fresh clone. The second one is suppressed, so
// that one command draws one wordmark.
func TestTheBannerIsSilentWhenSuppressed(t *testing.T) {
	t.Setenv(EnvNoBanner, "1")

	var buf strings.Builder
	New(&buf).Banner("installer")

	if buf.String() != "" {
		t.Errorf("Banner printed %q under %s; an update would draw two wordmarks",
			buf.String(), EnvNoBanner)
	}
}

func TestTheBannerPrintsWhenNotSuppressed(t *testing.T) {
	t.Setenv(EnvNoBanner, "")

	var buf strings.Builder
	New(&buf).Banner("installer")

	if !strings.Contains(buf.String(), "installer") {
		t.Error("Banner printed no subtitle with the suppression unset")
	}
}

// The slogan switch keeps the wordmark and drops the line under it. The banner prints no
// blank line in its place, and a pinned TCHESS_SLOGAN still shows, because
// the environment wins over the file for every appearance setting.
func TestTheSloganSwitchDropsTheLineAndOnlyTheLine(t *testing.T) {
	t.Setenv(EnvNoBanner, "")
	t.Setenv(EnvSlogan, "")
	t.Cleanup(func() { SetSlogan(true) })

	var on strings.Builder
	New(&on).Banner("installer")
	SetSlogan(false)
	if Slogan() != "" {
		t.Fatalf("Slogan() = %q with the switch off", Slogan())
	}
	var off strings.Builder
	New(&off).Banner("installer")

	if !strings.Contains(off.String(), "installer") {
		t.Error("the subtitle went with the slogan")
	}
	if strings.Count(off.String(), "\n") != strings.Count(on.String(), "\n")-1 {
		t.Errorf("switching the slogan off removed %d lines, want exactly one:\n%s",
			strings.Count(on.String(), "\n")-strings.Count(off.String(), "\n"), off.String())
	}

	t.Setenv(EnvSlogan, "pinned for a screenshot")
	if Slogan() != "" && !strings.Contains(Slogan(), "pinned") {
		// sloganOnce may already hold a random pick from an earlier test in this process;
		// the switch is what is under test, so an empty result is the only failure.
		t.Logf("slogan already chosen this process: %q", Slogan())
	}
	if Slogan() == "" {
		t.Error("a pinned $TCHESS_SLOGAN was dropped by the switch")
	}
}

// A tool that wants no wordmark gets none: the banner is the tagline and the subtitle, and no
// box font comes back as the default.
func TestABrandWithNoWordmarkDrawsNone(t *testing.T) {
	t.Setenv(EnvNoBanner, "")
	prev := Brand{Wordmark: brandArt, WordmarkSmall: brandSmallArt, Strip: brandStrip, Tagline: brandTagline, Slogans: slogans}
	placeholder := brandIsPlaceholder
	t.Cleanup(func() {
		setBrand(prev)
		brandIsPlaceholder = placeholder
	})

	SetBrand(Brand{NoWordmark: true, Tagline: "an example"})
	if len(WordmarkRows()) != 0 {
		t.Fatalf("a brand with NoWordmark still has rows: %q", WordmarkRows())
	}
	var buf strings.Builder
	New(&buf).Banner("installer")
	out := buf.String()
	if strings.ContainsAny(out, "╔╗╚╝═║") {
		t.Errorf("the box font was drawn:\n%s", out)
	}
	for _, want := range []string{"an example", "installer"} {
		if !strings.Contains(out, want) {
			t.Errorf("the banner lacks %q:\n%s", want, out)
		}
	}
	var mark strings.Builder
	Reveal(&mark, WordmarkRows())
	if strings.TrimSpace(mark.String()) != "" {
		t.Errorf("revealing no rows printed %q", mark.String())
	}
}
