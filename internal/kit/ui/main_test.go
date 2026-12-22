package ui

import (
	"os"
	"strings"
	"testing"

	"tailchess/internal/kit/tool"
)

// The ui tests run as a tool with a full brand, so every TCHESS_ variable a test sets is the one
// the code reads and the wordmark tests have real art to check. The art spells a fixture word,
// "hello", rather than the tool's name, so the spelling checks do not depend on what the tool is
// called: a six-row proportional block face for the full wordmark and the three-row box font for
// the narrow one.

const fixtureWord = "hello"

const wordmark = `  ██╗  ██╗███████╗██╗     ██╗      ██████╗ 
  ██║  ██║██╔════╝██║     ██║     ██╔═══██╗
  ███████║█████╗  ██║     ██║     ██║   ██║
  ██╔══██║██╔══╝  ██║     ██║     ██║   ██║
  ██║  ██║███████╗███████╗███████╗╚██████╔╝
  ╚═╝  ╚═╝╚══════╝╚══════╝╚══════╝ ╚═════╝ `

const wordmarkSmall = `  ╦ ╦╔═╗╦  ╦  ╔═╗
  ╠═╣║╣ ║  ║  ║ ║
  ╩ ╩╚═╝╩═╝╩═╝╚═╝`

const strip = "  ─── ◆ ─── ◆ ─── ◆ ─── ◆ ─── ◆ ─── ◆ ───"

var fixtureSlogans = []string{
	"Hello from the fixture.",
	"Works on my machine. And now on yours.",
	"Have you tried turning it off and on again?",
	"It compiled. Ship it.",
	"Tabs or spaces? Yes.",
	"Every flag documented. Most of them read.",
	"Exit code zero, as promised.",
	"Now with fewer surprises.",
	"The README was right all along.",
	"One binary, no runtime, no excuses.",
	"Pipes welcome. Colours optional.",
	"Plain text when you need it.",
	"Your terminal, but tidier.",
	"Nothing up my sleeve but a man page.",
	"Faster than reading the docs. Barely.",
	"Batteries included. Charger sold separately.",
	"Small sharp tools, as tradition demands.",
	"Do one thing. Do it with colour.",
	"If it is quiet, it worked.",
	"A widget in the hand is worth two in the cache.",
	"Read the diff before you trust the summary.",
	"Defaults chosen by someone who uses them.",
	"Configured once, forgotten forever.",
	"The flag you wanted is probably --help.",
	"Grep-friendly since the first commit.",
	"No telemetry. No drama.",
	"Cross-platform, cross-fingers.",
	"Measured twice, printed once.",
	"Every error says what to do next.",
	"Hello, world. Again.",
}

func fixtureBrand() Brand {
	return Brand{
		Wordmark:      strings.Split(wordmark, "\n"),
		WordmarkSmall: strings.Split(wordmarkSmall, "\n"),
		Strip:         strip,
		Slogans:       fixtureSlogans,
		Tagline:       "a starter command-line tool",
	}
}

func TestMain(m *testing.M) {
	tool.Set(tool.Identity{Name: "tchess", EnvPrefix: "TCHESS"})
	// Never ask a terminal anything from a test.
	queryBackground = func() bool { return true }
	Configure(Options{Brand: fixtureBrand(), DefaultTheme: Lime})
	os.Exit(m.Run())
}
