package ui

import (
	"fmt"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Prompt segments.
//
// A prompt segment is the one thing this package paints for a reader that is not the
// terminal the tool is running in. `tchess prompt` is called by the shell while it builds
// its prompt, from a command substitution or a prompt function, so stdout is never a
// terminal, and the rule everywhere else here, no colour off a TTY, would make the segment
// plain on every machine. So it decides on its own: colour on unless --plain, --no-color,
// NO_COLOR or TERM=dumb say otherwise, the colour depth read from the environment the way it
// would be for a real terminal, and never a query to the terminal, which from a prompt would
// wait out its timeout on every Enter.
//
// The escapes also have to be marked, because a line editor counts every byte it cannot see
// through as a column and then puts the cursor in the wrong place: zsh wants %{ %} around
// each sequence and a literal % doubled, readline wants \001 and \002. fish measures escapes
// itself, as does anything that is not a line editor.

// PromptShell is the line editor a segment is written for.
type PromptShell string

// The shells a segment can be marked for.
const (
	PromptRaw  PromptShell = ""
	PromptZsh  PromptShell = "zsh"
	PromptBash PromptShell = "bash"
	PromptFish PromptShell = "fish"
)

// PromptShells is every accepted --shell value, for help and completion.
func PromptShells() []string { return []string{"zsh", "bash", "fish"} }

// ParsePromptShell reads a --shell value. An unknown shell is refused rather than treated as
// raw: unmarked escapes in a zsh or bash prompt put the cursor in the wrong column on every
// line, which reads as a broken terminal rather than as a wrong flag.
func ParsePromptShell(s string) (PromptShell, error) {
	switch PromptShell(s) {
	case PromptZsh, PromptBash, PromptFish:
		return PromptShell(s), nil
	}
	return "", fmt.Errorf("unknown shell %q: use %s", s, strings.Join(PromptShells(), ", "))
}

// PromptRole is what a run of text is in a segment, which decides its colour.
type PromptRole int

// The roles. Status keeps its meaning: Warn is only ever something that needs attention
// (a stale cache, an expired login), never decoration.
const (
	// PromptAccent is the segment's subject, the tool's name or the current context, in
	// the prompt accent and bold.
	PromptAccent PromptRole = iota
	// PromptMark is a glyph in the same accent.
	PromptMark
	// PromptText is left in the terminal's own foreground.
	PromptText
	// PromptDim is supporting detail, an age.
	PromptDim
	// PromptWarn is something past its time.
	PromptWarn
)

// The prompt's own palette.
//
// Separate from the palette in force, because that belongs to the active theme and is tuned
// for the background the theme paints, while a prompt is drawn on whatever the terminal's own
// background is. Each colour is an adaptive pair chosen for both, and prompt_test holds them to
// the contrast floor on a dark and a light background.
var (
	promptAccent = AdaptiveColor{Light: "#6d28d9", Dark: "#a78bfa"}
	promptDim    = baseGray
	promptWarn   = AdaptiveColor{Light: "#b45309", Dark: "#fbbf24"}
)

// SetPromptAccent replaces the prompt accent, for a tool whose brand colour is not violet.
// Pick a pair that reads on both a light and a dark terminal: the prompt never knows which.
func SetPromptAccent(c AdaptiveColor) {
	if !c.IsZero() {
		promptAccent = c
	}
}

// PromptPainter renders the runs of one segment.
type PromptPainter struct {
	profile colorprofile.Profile
	dark    bool
	shell   PromptShell
	plain   bool
}

// NewPromptPainter builds a painter for a shell. plain turns colour off outright; NO_COLOR
// and TERM=dumb do too, since a segment that ignored them would be the one surface of the tool
// that did.
func NewPromptPainter(shell PromptShell, plain bool) *PromptPainter {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		plain = true
	}
	return &PromptPainter{profile: promptProfile(), dark: promptDark(), shell: shell, plain: plain}
}

// Paint renders one run in its role's colour, marked for the shell.
func (p *PromptPainter) Paint(role PromptRole, text string) string {
	if text == "" {
		return ""
	}
	if p.plain || role == PromptText {
		return promptWrap(text, p.shell)
	}
	pick := func(c AdaptiveColor) lipgloss.Style {
		hex := c.Light
		if p.dark {
			hex = c.Dark
		}
		return lipgloss.NewStyle().Foreground(p.profile.Convert(lipgloss.Color(hex)))
	}
	var style lipgloss.Style
	switch role {
	case PromptAccent:
		style = pick(promptAccent).Bold(true)
	case PromptMark:
		style = pick(promptAccent)
	case PromptDim:
		style = pick(promptDim)
	case PromptWarn:
		style = pick(promptWarn)
	default:
		style = lipgloss.NewStyle()
	}
	return promptWrap(style.Render(text), p.shell)
}

// promptProfile is the colour depth, read from the environment as if stdout were the terminal
// it is standing in for. A parent's own detection wins when it passed one down, and the floor
// is sixteen colours: a prompt is on a terminal by definition, so "no colour" here would only
// mean the environment did not say.
func promptProfile() colorprofile.Profile {
	if p, ok := inheritedProfile(); ok {
		return max(p, colorprofile.ANSI)
	}
	return max(colorprofile.Env(os.Environ()), colorprofile.ANSI)
}

// promptDark is whether the terminal's background is dark, without asking the terminal: the
// parent's answer when it passed one, then COLORFGBG, then dark, the common case.
func promptDark() bool {
	if dark, ok := inheritedDarkBackground(); ok {
		return dark
	}
	if dark, ok := colorFGBGDark(os.Getenv("COLORFGBG")); ok {
		return dark
	}
	return true
}

// promptWrap marks each escape sequence for the shell's line editor, and doubles a literal %
// for zsh, which would otherwise read it as the start of a prompt escape.
func promptWrap(s string, shell PromptShell) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) {
				j++
			}
			seq := s[i:j]
			switch shell {
			case PromptZsh:
				b.WriteString("%{" + seq + "%}")
			case PromptBash:
				b.WriteString("\x01" + seq + "\x02")
			default:
				b.WriteString(seq)
			}
			i = j
			continue
		}
		if shell == PromptZsh && s[i] == '%' {
			b.WriteString("%%")
			i++
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
