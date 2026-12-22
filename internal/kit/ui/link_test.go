package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestLinkIsAHyperlinkWithTheLabelVisible(t *testing.T) {
	t.Setenv("TCHESS_FORCE_COLOR", "1")
	InitColor(false)
	t.Cleanup(func() { InitColor(false) })

	got := Link("https://ui.example/t?x=1", "Open the docs!")

	if !strings.HasPrefix(got, "\x1b]8;;https://ui.example/t?x=1\a") || !strings.HasSuffix(got, "\x1b]8;;\a") {
		t.Fatalf("not an OSC 8 hyperlink: %q", got)
	}
	if visible := ansi.Strip(LinkLabel(got)); visible != "Open the docs!" {
		t.Fatalf("visible text is %q", visible)
	}
	// Lip Gloss v2 measures past the OSC, so a link pads like any styled label.
	if w := ansi.StringWidth(got); w != len("Open the docs!") {
		t.Errorf("a link measures %d cells, want %d", w, len("Open the docs!"))
	}
	// An ST-terminated link from elsewhere strips too.
	if s := LinkLabel("\x1b]8;;https://x\x1b\\x\x1b]8;;\x1b\\"); s != "x" {
		t.Errorf("an ST-terminated link stripped to %q", s)
	}
}

func TestLinkPrintsTheURLWhenEscapesAreOff(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("TCHESS_FORCE_COLOR", "")
	InitColor(false)
	t.Cleanup(func() { InitColor(false) })

	if got := Link("https://ui.example/t", "Open the docs!"); got != "Open the docs!  https://ui.example/t" {
		t.Fatalf("got %q", got)
	}
}

// A link label is a run inside a line, so it is one styled run: lipgloss underlines a string
// one character at a time, which turned "Open the docs!" into fourteen escape sequences.
func TestALinkLabelIsOneStyledRun(t *testing.T) {
	forceTruecolor(t)
	t.Cleanup(func() { InitColor(false) })

	label := LinkLabel(Link("https://ui.example/t", "Open the docs!"))
	if n := strings.Count(label, "\x1b["); n > 2 {
		t.Errorf("the label carries %d escape sequences, want one run: %q", n, label)
	}
	if !strings.Contains(label, "Open the docs!") {
		t.Errorf("the label is not one run of text: %q", label)
	}
}
