package ui

import (
	"bytes"
	"strings"
	"testing"

	"tailchess/internal/kit/tool"
)

// Every variable is the tool's own, so two tools in one shell never read each other's.
func TestEnvironmentNamesFollowTheTool(t *testing.T) {
	tool.Set(tool.Identity{Name: "other", EnvPrefix: "OTHER_TOOL"})
	t.Cleanup(func() { tool.Set(tool.Identity{Name: "tchess", EnvPrefix: "TCHESS"}) })
	for got, want := range map[string]string{
		EnvNoAnim:     "OTHER_TOOL_NO_ANIM",
		EnvNoBanner:   "OTHER_TOOL_NO_BANNER",
		EnvForceColor: "OTHER_TOOL_FORCE_COLOR",
		EnvShell:      "OTHER_TOOL_SHELL",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A tool that never set a brand still has a wordmark: its name in the box font, and the name
// in plain letters for a narrow window.
func TestAnUnbrandedToolDrawsItsName(t *testing.T) {
	t.Cleanup(func() { SetBrand(fixtureBrand()) })
	brandIsPlaceholder = true
	setBrand(Brand{})
	want := indented(Mark("tchess"))
	if got := WordmarkLarge(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("WordmarkLarge() = %q, want the tool's name in the box font %q", got, want)
	}
	if got := WordmarkSmall(); len(got) != 1 || strings.TrimSpace(got[0]) != "TCHESS" {
		t.Errorf("WordmarkSmall() = %q, want the tool's name", got)
	}
	if len(slogans) != 0 {
		t.Error("an unbranded tool has slogans")
	}
}

func TestRowListsWithoutAVerdictAndWriterIsTheDestination(t *testing.T) {
	var buf bytes.Buffer
	p := New(&buf)
	p.Row("%s", "steering/a.md")
	if !strings.Contains(buf.String(), "· ") || !strings.Contains(buf.String(), "steering/a.md") {
		t.Errorf("Row printed %q", buf.String())
	}
	if p.Writer() != &buf {
		t.Error("Writer() is not where the Printer writes")
	}
}

// A tool with an amber accent passes an orange WARN; the terminal-following theme inherits it,
// a full theme keeps its own, and an unset option returns to the shared yellow.
func TestTheBaseWarnIsTheTools(t *testing.T) {
	orange := AdaptiveColor{Light: "#c2410c", Dark: "#fb923c"}
	t.Cleanup(func() {
		Configure(Options{Brand: fixtureBrand(), DefaultTheme: Lime})
		_ = SetTheme(DefaultTheme)
	})
	Configure(Options{Brand: fixtureBrand(), DefaultTheme: Lime, Warn: orange})
	_ = SetTheme("violet")
	if ColorYellow != orange {
		t.Errorf("violet's WARN is %+v, want the tool's orange", ColorYellow)
	}
	_ = SetTheme("forest")
	if ColorYellow.Dark != "#fbbf24" {
		t.Errorf("forest's WARN is %+v, want its own", ColorYellow)
	}
	Configure(Options{Brand: fixtureBrand(), DefaultTheme: Lime})
	_ = SetTheme("violet")
	if ColorYellow.Dark != "#facc15" {
		t.Errorf("without the option WARN is %+v, want the shared yellow", ColorYellow)
	}
}
