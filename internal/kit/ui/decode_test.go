package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A filler glyph wider than one cell would make a frame wider than the artwork, and the
// redraw moves the cursor by rows, not cells: the frame would wrap or smear.
func TestDecodeGlyphsAreOneCellWide(t *testing.T) {
	for _, g := range decodeGlyphs {
		if w := ansi.StringWidth(string(g)); w != 1 {
			t.Errorf("decode glyph %q is %d cells wide", g, w)
		}
	}
}

// Every frame keeps the artwork's width and cell count, the first is blank, and the last
// reads as the artwork with every letter on the resting shade and every blank cell blank.
func TestDecodeFramesKeepTheWidthAndSettleOnTheArtwork(t *testing.T) {
	forceTruecolor(t)

	for _, art := range [][]string{WordmarkLarge(), WordmarkSmall()} {
		d := newDecode(art, 42)
		trails := 0
		for f := range decodeFrames {
			for y, row := range art {
				got := ansi.Strip(d.row(y, f))
				if ansi.StringWidth(got) != ansi.StringWidth(row) || len([]rune(got)) != len([]rune(row)) {
					t.Fatalf("frame %d row %d is %d cells, want %d", f, y, ansi.StringWidth(got), ansi.StringWidth(row))
				}
				fr := []rune(got)
				for x, ch := range []rune(row) {
					if ch == ' ' && fr[x] != ' ' {
						trails++
					}
				}
			}
		}
		if trails == 0 {
			t.Error("no trail glyph fell through a blank cell")
		}

		last, rest := decodeFrames-1, rampIdx(fracRest)
		for y, row := range art {
			if got := ansi.Strip(d.row(y, 0)); strings.TrimSpace(got) != "" {
				t.Errorf("row %d of the first frame already shows %q", y, got)
			}
			if got := ansi.Strip(d.row(y, last)); got != row {
				t.Errorf("row %d settled as %q, want %q", y, got, row)
			}
			for x, ch := range []rune(row) {
				if _, idx := d.cell(x, y, last, 1); ch != ' ' && idx != rest {
					t.Errorf("cell %d,%d settled on stop %d, want the resting stop %d", x, y, idx, rest)
				}
			}
		}
	}
}

// The randomness is a hash of the seed, so a run can be pinned and every row of one run
// agrees; a different seed is a different run.
func TestDecodeIsDeterministicForASeed(t *testing.T) {
	forceTruecolor(t)

	art := WordmarkLarge()
	a, b, c := newDecode(art, 7), newDecode(art, 7), newDecode(art, 8)
	differs := false
	for f := range decodeFrames {
		for y := range art {
			if a.row(y, f) != b.row(y, f) {
				t.Fatalf("seed 7 frame %d row %d differs between two runs", f, y)
			}
			differs = differs || a.row(y, f) != c.row(y, f)
		}
	}
	if !differs {
		t.Error("seeds 7 and 8 drew the same frames")
	}
}

// Artwork with a wide or zero-width cell cannot have its cells swapped one for one.
func TestOnlySingleCellArtworkIsDecoded(t *testing.T) {
	if !decodable(WordmarkLarge()) || !decodable(WordmarkSmall()) {
		t.Error("the fixture wordmark is reported as not decodable")
	}
	for _, row := range []string{"界", "é", "🙂"} {
		if decodable([]string{"ok", row}) {
			t.Errorf("artwork containing %q is reported as decodable", row)
		}
	}
}

// Configure is the one place a tool states its look, so it also resets the style: a tool
// that stops asking for the decode gets the default back.
func TestConfigureSetsTheRevealStyle(t *testing.T) {
	t.Cleanup(func() { SetRevealStyle(RevealCondense) })

	Configure(Options{Reveal: RevealDecode})
	if revealStyle != RevealDecode {
		t.Errorf("reveal style = %v after Configure asked for the decode", revealStyle)
	}
	Configure(Options{})
	if revealStyle != RevealCondense {
		t.Errorf("reveal style = %v after Configure with no style", revealStyle)
	}
}
